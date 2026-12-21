package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image/png"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

func TestDevices(t *testing.T) {
	v := dbus.MakeVariant
	const a = "org.bluez.Adapter1"
	const d = "org.bluez.Device1"
	const path = dbus.ObjectPath("/adapter")
	objects := inventory{path: {a: {"Powered": v(true), "Address": v(net.HardwareAddr(deviceMAC[:]).String())}}}
	add := func(s string, id byte, class uint32, paired bool) {
		addr := net.HardwareAddr{2, 0, 0, 0, 1, id}
		objects[dbus.ObjectPath("/"+s)] = map[string]map[string]dbus.Variant{d: {
			"Alias": v(s + "\n"), "Paired": v(paired), "Address": v(addr.String()), "Adapter": v(path), "Class": v(class),
		}}
	}
	add("phone", 1, 0x5a020c, true)
	add("NAP", 2, 0, true)
	objects["/NAP"][d]["UUIDs"] = v([]string{"00001116-0000-1000-8000-00805F9B34FB"})
	add("unpaired", 3, 0x200, false)
	add("headphones", 4, 0x404, true)
	add("blocked", 5, 0x200, true)
	objects["/blocked"][d]["Blocked"] = v(true)
	add("random", 6, 0x200, true)
	objects["/random"][d]["AddressType"] = v("random")
	list := pairedPhones(objects)
	if len(list) != 2 || list[0].name != "phone" || list[1].name != "NAP" || list[0].local != deviceMAC {
		t.Fatal("wrong paired phone list")
	}
	objects["/NAP"][d]["Connected"] = v(true)
	list = pairedPhones(objects)
	if len(list) != 2 || list[0].name != "NAP" || list[1].name != "phone" {
		t.Fatal("a connected phone should be offered before a previous pairing")
	}
	objects[path][a]["Powered"] = v(false)
	if phones, err := availablePhones(objects); err == nil || len(phones) != 0 {
		t.Fatal("adapter is off")
	}
}

func TestPanel(t *testing.T) {
	keys := make(chan key, 4)
	events := make(chan screen, 8)
	done := make(chan error, 1)
	got := make(chan mac, 1)
	a, b := pair()
	defer b.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	p := panel{input: keys, library: cardLibrary(sampleCard(t)),
		display: func(s screen) error { events <- s; return nil },
		phones: func(context.Context) ([]pairedDevice, error) {
			return []pairedDevice{{name: "Other phone", peer: mac{7}}, {name: "iPhone", peer: phoneMAC}}, nil
		},
		dial: func(ctx context.Context, m mac) (*panLink, error) {
			got <- m
			return &panLink{wire: a, local: deviceMAC, phone: m}, nil
		},
	}
	go func() { done <- p.run(ctx) }()
	want := func(title string) {
		t.Helper()
		select {
		case s := <-events:
			if s.title != title {
				t.Fatalf("got %q, want %q", s.title, title)
			}
		case <-ctx.Done():
			t.Fatal("timed out waiting for", title)
		}
	}
	want(reading.title)
	want(finding.title)
	want("Other phone")
	keys <- inputAction(1, 163, 1)
	want("iPhone")
	keys <- confirm
	want(connecting.title)
	select {
	case m := <-got:
		if m != phoneMAC {
			t.Fatal("connected to wrong phone")
		}
	case <-ctx.Done():
		t.Fatal("no dial")
	}
	b.Write([]byte{1, 2, 0, 4})
	want(panError.title)
	keys <- quit
	if err := <-done; err != nil || ctx.Err() != nil {
		t.Fatal("failed to close panel", err)
	}
	if inputAction(1, 116, 0) != 0 || inputAction(3, 57, -1) != 0 || inputAction(3, 57, 0) != 0 || inputAction(1, 330, 1) != 0 {
		t.Fatal("input state")
	}
}

func TestFirstRunErrors(t *testing.T) {
	for _, tc := range []struct {
		dir  string
		err  error
		want screen
	}{
		{t.TempDir(), nil, noMusic}, {sampleCard(t), errors.New("Bluetooth service unavailable"), noBT}, {sampleCard(t), nil, noPhone},
	} {
		var shown screen
		keys := make(chan key, 1)
		p := panel{input: keys, library: cardLibrary(tc.dir),
			display: func(s screen) error {
				shown = s
				if s.problem {
					keys <- quit
				}
				return nil
			},
			phones: func(context.Context) ([]pairedDevice, error) { return nil, tc.err },
		}
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		err := p.run(ctx)
		cancel()
		if err != nil || shown != tc.want {
			t.Fatal("unexpected first-run message", shown.title)
		}
	}
}

func TestScreens(t *testing.T) {
	p, err := newPainter()
	if err != nil {
		t.Fatal(err)
	}
	out := os.Getenv("SONGFROG_SCREENS")
	phones := []pairedDevice{{name: "Studio iPhone"}, {name: "Travel iPhone"}, {name: "iPhone 15"}}
	pressed := chooseScreen(phones[:2], 0)
	pressed.pressed = confirm
	states := map[string]screen{
		"20": chooseScreen(phones[:2], 0), "21": chooseScreen(phones[:2], 1), "22": chooseScreen(phones, 0), "23": chooseScreen(phones, 2), "24": pressed, "25": finding,
		"17": countdown(40), "18": exitPrompt, "19": countdown(9), "01": reading, "02": chooseScreen(phones[:1], 0),
		"03": chooseScreen([]pairedDevice{{name: "Studio iPhone"}, {name: strings.Repeat("Long device name ", 8) + "16 Pro"}}, 1), "04": connecting.forPhone(phones[0].name),
		"05": codeScreen("http://172.20.10.2:8090/abcdefghijklm/"), "06": noMusic,
		"07": noPhone, "08": noBT, "09": cardError, "10": tooMany, "11": radioError.forPhone(phones[0].name), "12": panError.forPhone(phones[0].name),
		"13": disconnected.forPhone(phones[0].name), "14": expired.forPhone(phones[0].name), "16": badFolders, "15": codeScreen("http://192.168.200.129:8090/abcdefghijklm/"),
	}
	for label, state := range states {
		im, err := p.render(state)
		if err != nil {
			t.Fatal(err)
		}
		if out != "" {
			f, err := os.Create(filepath.Join(out, "r3-"+label+".png"))
			if err != nil {
				t.Fatal(err)
			}
			err = png.Encode(f, im)
			f.Close()
			if err != nil {
				t.Fatal(err)
			}
		}
		for _, bpp := range []int{2, 4} {
			f := frameLayout{x: 3, y: height, stride: (width + 8) * bpp, bpp: bpp, format: [4][2]uint32{{11, 5}, {5, 6}, {0, 5}, {0, 0}}}
			if bpp == 4 {
				f.format = [4][2]uint32{{16, 8}, {8, 8}, {0, 8}, {24, 8}}
			}
			f.capacity = f.stride * height * 2
			buf := bytes.Repeat([]byte{91}, f.capacity)
			if err := f.paint(buf, im); err != nil {
				t.Fatal(err)
			}
			if buf[f.stride*height-1] != 91 || buf[len(buf)-1] != 91 {
				t.Fatal("wrote outside visible area")
			}
			at := f.stride*height + 3*bpp
			val := binary.LittleEndian.Uint32(buf[at:])
			if bpp == 2 && uint16(val) != 0x0862 || bpp == 4 && val != 0xff0c0e14 {
				t.Fatalf("unexpected color %x", val)
			}
			if f.paint(buf[:5], im) == nil {
				t.Fatal("short screen buffer")
			}
		}
	}
}
