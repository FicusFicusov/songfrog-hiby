package main

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"
)

func TestPresentWake(t *testing.T) {
	for _, y := range []int{0, height} {
		for _, bytesPerPixel := range []int{2, 4} {
			pitch := (width + 5) * bytesPerPixel
			layout := frameLayout{x: 2, y: y, stride: pitch, bpp: bytesPerPixel, capacity: pitch * height * 2, format: [4][2]uint32{{11, 5}, {5, 6}, {0, 5}, {0, 0}}}
			buf := bytes.Repeat([]byte{71}, layout.capacity)
			size := pitch * height
			src := buf[y*pitch:][:size]
			for i := range height {
				for j := range width * bytesPerPixel {
					src[i*pitch+layout.x*bytesPerPixel+j] = byte(i + j)
				}
			}
			var pans []int
			flip := func(at int) error {
				if !bytes.Equal(buf[:size], buf[size:]) {
					t.Fatal("flipped before the full image was ready")
				}
				pans = append(pans, at)
				return nil
			}
			if e := layout.presentWake(buf, 2*height, flip); e != nil || !slices.Equal(pans, []int{height - y, y}) {
				t.Fatal("wrong page", pans, e)
			}
			if e := layout.presentWake(buf[:size], 2*height, flip); e == nil {
				t.Fatal("short mapping")
			}
			if e := layout.presentWake(buf, 2*height, func(int) error { return errors.New("busy") }); e == nil {
				t.Fatal("ignored a failed flip")
			}
			layout.y = 0
			layout.capacity = size
			pans = nil
			if e := layout.presentWake(buf[:size], height, flip); e != nil || !slices.Equal(pans, []int{0}) {
				t.Fatal("single page", pans, e)
			}
		}
	}
}

func TestWakeBeforeLight(t *testing.T) {
	at := time.Unix(1, 0)
	var events []string
	fail := false
	record := func(name string) func(bool) error {
		return func(on bool) error { events = append(events, fmt.Sprint(name, on)); return nil }
	}
	c := controller{
		power: screenPower{light: record("light"), blank: record("blank"), present: func() error {
			events = append(events, "flip")
			if fail {
				return errors.New("busy")
			}
			return nil
		}},
		draw: func(s screen) error { events = append(events, s.title); return nil },
	}
	check := func(want ...string) {
		t.Helper()
		if !slices.Equal(events, want) {
			t.Fatalf("got %v want %v", events, want)
		}
		events = nil
	}
	qr := codeScreen("http://example.test/")
	c.receive(qr, at)
	c.receive(playingSignal, at)
	c.tick(at.Add(5 * time.Second))
	check(qr.title, "Connected", "lightfalse", "blanktrue")
	for i := range 3 {
		at = at.Add(time.Minute)
		if k, e := c.input(powerKey, at); k != 0 || e != nil || c.dark || !c.playing {
			t.Fatal("wake", i)
		}
		check("blankfalse", qr.title, "flip", "lighttrue")
		c.input(powerKey, at.Add(time.Millisecond))
		check("lightfalse", "blanktrue")
	}
	fail = true
	c.input(askExit, at)
	check("blankfalse", exitPrompt.title, "flip", "lightfalse", "blanktrue")
	if c.asking || !c.dark {
		t.Fatal("invisible prompt")
	}
	fail = false
	if k, _ := c.input(powerKey, at); k != 0 || c.dark {
		t.Fatal("must retry wake, not quit")
	}
	check("blankfalse", qr.title, "flip", "lighttrue")
	c.input(powerKey, at)
	c.input(askExit, at)
	check("lightfalse", "blanktrue", "blankfalse", exitPrompt.title, "flip", "lighttrue")
	c.input(confirm, at)
	c.input(powerKey, at)
	c.receive(disconnected, at)
	check(qr.title, "lightfalse", "blanktrue", "blankfalse", disconnected.title, "flip", "lighttrue")
	if c.dark || c.playing || c.asking {
		t.Fatal("link loss while dark")
	}
}
