//go:build darwin && !songfrogusb

package main

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestUSBPreflight(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "device")
	image := filepath.Join(dir, "sfusb")
	if e := os.WriteFile(image, []byte("fixture"), 0600); e != nil {
		t.Fatal(e)
	}
	a := usbADB{binary: path, image: image, args: []string{"-d"}}
	for _, test := range []struct{ reply, want string }{
		{"other", "other"}, {"busy", "busy"}, {"install", "install"}, {"card", "card"},
		{"25000\n25000\n{}", "other"},
		{"400\n25000\n" + string(appManifest), "memory"},
		{"24500\n300\n" + string(appManifest), "memory"},
		{"24500\n25000\n" + string(appManifest), "adb"},
	} {
		script := "#!/bin/sh\n[ \"$1\" = -d ] || exit 1\ncase \"$2\" in\n get-state) echo device;;\n shell) cat <<'END'\n" + test.reply + "\nEND\n;;\n *) exit 1;;\nesac\n"
		if e := os.WriteFile(path, []byte(script), 0700); e != nil {
			t.Fatal(e)
		}
		if got := a.probe(t.Context()); got != test.want {
			t.Fatalf("probe got %q, want %q", got, test.want)
		}
	}
	for _, arg := range []string{"0", "65536", "22;echo bad", ":22", "-6", "10.0.0.1:4", "002"} {
		if usbPort(arg) {
			t.Errorf("invalid port %q", arg)
		}
	}
}

func TestUSBInterfaceEvents(t *testing.T) {
	const wired = `+-o Android Debug <class IOUSBHostInterface, id 0xbee, registered>
    "bInterfaceClass" = 255
    "bInterfaceSubClass" = 66
    "bInterfaceProtocol" = 1
`
	const drive = `+-o USB Storage <class IOUSBHostInterface, id 0xfed, registered>
    "idVendor" = 12987
    "bInterfaceClass" = 8
`
	if got := parseBus(wired + drive); got.adb != "0xbee" || got.storage != "0xfed" {
		t.Fatal(got)
	}
	if got := parseBus(strings.Replace(wired, " = 1\n", " = 10\n", 1)); got.adb != "" {
		t.Fatal("non-ADB interface", got)
	}
	if got := parseBus(strings.Replace(wired, " = 66\n", " = 1\n", 1) + strings.Replace(wired, " = 255\n", " = 1\n", 1)); got.adb != "" {
		t.Fatal("combined properties from two devices")
	}
	if got := parseBus(strings.Replace(drive, " = 12987", " = 9999", 1)); got.storage != "" {
		t.Fatal("unrelated drive")
	}
}

func TestUSBReleaseAndPhysicalReturn(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	card := usbFixture(t)
	m := &usbDesktop{card: card, wake: make(chan struct{}, 1), action: make(chan string, 1)}
	done := make(chan struct{})
	go func() { m.watch(ctx); close(done) }()
	wait := func(state string) string {
		t.Helper()
		for ctx.Err() == nil {
			m.mu.RLock()
			v := m.status
			m.mu.RUnlock()
			if v.State == state {
				return v.Path
			}
			time.Sleep(time.Millisecond * 5)
		}
		t.Fatal(state)
		return ""
	}
	path := wait("ready")
	m.action <- "/" + path
	wait("closed")
	m.wake <- struct{}{}
	time.Sleep(60 * time.Millisecond)
	wait("closed")
	if err := os.Rename(card, card+"-detached"); err != nil {
		t.Fatal(err)
	}
	m.wake <- struct{}{}
	wait("waiting")
	if err := os.Rename(card+"-detached", card); err != nil {
		t.Fatal(err)
	}
	m.wake <- struct{}{}
	if wait("ready") == path {
		t.Fatal("old session restored")
	}
	cancel()
	<-done
}

func TestMacHandoffOverForward(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	dir := t.TempDir()
	l, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer l.Close()
	events := make(chan macOffer)
	go acceptMac(ctx, l, events)
	path := filepath.Join(dir, "wire")
	script := fmt.Sprintf(`#!/bin/sh
test "$1" = -d || exit 1
case "$2" in
get-state) echo device;;
shell) echo offer;;
forward)
  if [ "$3" = --remove ]; then echo "$4" > "$0.done"
  elif [ "$5" = localabstract:%s ] && [ "$4" = tcp:0 ] && [ "$3" = --no-rebind ]; then echo %d
  else exit 1; fi;;
esac`, macLinkName, l.Addr().(*net.TCPAddr).Port)
	if e = os.WriteFile(path, []byte(script), 0700); e != nil {
		t.Fatal(e)
	}
	a := usbADB{binary: path, args: []string{"-d"}}
	for _, ok := range []bool{false, true} {
		ch := make(chan string, 1)
		go func() { ch <- a.probe(ctx) }()
		select {
		case r := <-events:
			r.accept <- ok
		case <-ctx.Done():
			t.Fatal("no request")
		}
		if got := <-ch; ok && got != "handoff" || !ok && got != "busy" {
			t.Fatal(got)
		}
		raw, err := os.ReadFile(path + ".done")
		if err != nil || strings.TrimSpace(string(raw)) != fmt.Sprintf("tcp:%d", l.Addr().(*net.TCPAddr).Port) {
			t.Fatal("forward leaked")
		}
	}
}
