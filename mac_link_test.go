package main

import (
	"context"
	"errors"
	"image"
	"io"
	"net"
	"testing"
	"time"
)

func TestMacLinkNoRadio(t *testing.T) {
	addr := make(chan string, 1)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	p := panel{automatic: true, phones: func(context.Context) ([]pairedDevice, error) { return nil, errors.New("off") },
		listenMac: func() (net.Listener, error) {
			l, e := net.Listen("tcp", "127.0.0.1:0")
			if e == nil {
				addr <- l.Addr().String()
			}
			return l, e
		},
		display: func(s screen) error {
			if s.title != finding.title && s.title != noBT.title {
				t.Error("unexpected screen", s.title)
			}
			return nil
		}}
	done := make(chan error, 1)
	go func() { done <- p.run(ctx) }()
	var a string
	select {
	case a = <-addr:
	case <-ctx.Done():
		t.Fatal("no USB offer")
	}
	for _, line := range []string{"bad\n", macRequest} {
		c, err := net.DialTimeout("tcp", a, time.Second)
		if err != nil {
			t.Fatal(err)
		}
		c.SetDeadline(time.Now().Add(time.Second))
		io.WriteString(c, line)
		c.(*net.TCPConn).CloseWrite()
		b, _ := io.ReadAll(c)
		if (line == macRequest) != (string(b) == "OK\n") {
			t.Fatal("ack", string(b))
		}
		c.Close()
	}
	select {
	case e := <-done:
		if e != nil || ctx.Err() != nil {
			t.Fatal(e, ctx.Err())
		}
	case <-ctx.Done():
		t.Fatal("Mac could not take over")
	}
}

func TestMacChoiceAndProtection(t *testing.T) {
	now := time.Now()
	for _, s := range []screen{noBT, noPhone, phoneStandby(pairedDevice{name: "Test"}, true, true, false), chooseScreen([]pairedDevice{{name: "Test"}}, 0), radioError} {
		c := controller{latest: s, draw: func(screen) error { return nil }}
		y := 370
		if s.kind == pickPhone {
			y = 434
		}
		if s.hit(image.Pt(142, y)).action != macHelp {
			t.Fatal("missing USB", s)
		}
		if k, e := c.input(macHelp, now); k != 0 || e != nil || c.frame() != macGuide {
			t.Fatal("no Mac instructions")
		}
		if k, _ := c.input(closeSetup, now); k != 0 || c.frame() != s {
			t.Fatal("lost selection")
		}
		if k, _ := c.input(returnToCompas, now); k != 0 {
			t.Fatal("stale touch exits")
		}
		c.input(macHelp, now)
		if k, _ := c.input(returnToCompas, now); k != quit {
			t.Fatal("no return to CompásOS")
		}
		if c.canHandoff() != (s.kind == chooseOutput) {
			t.Fatal("handoff outside first lookup")
		}
	}
	c := controller{latest: noBT, draw: func(screen) error { return nil }}
	c.input(openPhoneHelp, now)
	if c.canHandoff() || c.frame() != phoneGuide {
		t.Fatal("phone guide")
	}
	c.input(closeSetup, now)
	c.input(macHelp, now)
	c.receive(codeScreen("phone"), now)
	if c.frame().url != "phone" || c.canHandoff() {
		t.Fatal("phone session hidden")
	}
	for _, s := range []screen{codeScreen("qr"), applyingUpdate, reading, connecting, checkingUpdate, macGuide, phoneGuide, exitPrompt, playingSignal} {
		c.latest = s
		if c.canHandoff() {
			t.Fatal("unsafe handoff", s.title)
		}
	}
	c.latest = noBT
	c.notice = manualOff
	if c.canHandoff() {
		t.Fatal("power")
	}
	c.notice = noNotice
	c.asking = true
	if c.canHandoff() {
		t.Fatal("exit")
	}
	c.asking = false
	c.finger.target = c.latest.hit(image.Pt(142, 370))
	if c.canHandoff() {
		t.Fatal("touch")
	}
}

func TestConnectionLabels(t *testing.T) {
	for _, s := range []screen{noBT, noPhone} {
		usb := s.hit(image.Pt(144, 370))
		bt := s.hit(image.Pt(144, 435))
		if usb.label != "USB" || usb.icon != "usb" || usb.label != macGuide.title ||
			bt.label != "Bluetooth" || bt.icon != "bluetooth" || bt.label != phoneGuide.title {
			t.Fatal("The connection picker and instructions must describe the transport", usb, bt)
		}
	}
	if item := chooseScreen([]pairedDevice{{name: "Laptop"}}, 0).hit(image.Pt(148, 293)); item.icon != "bluetooth" {
		t.Fatal("Device type was inferred from the connection")
	}
}
