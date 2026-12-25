//go:build (windows || (linux && songfrogdesktop)) && !songfrogusb

package main

import (
	"context"
	"flag"
	"fmt"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"
)

// Normal launches always discover a real card or wired ADB interface.
// The optional console mode also permits an explicit SongFrog card path.
var portableImage []byte

func findBridge() usbADB {
	a := usbADB{args: []string{"-d"}}
	exe, _ := os.Executable()
	a.image = filepath.Join(filepath.Dir(exe), "resources", "sfusb")
	for _, candidate := range adbCandidates() {
		if !filepath.IsAbs(candidate) || filepath.VolumeName(candidate) != "" && len(filepath.VolumeName(candidate)) != 2 {
			continue
		}
		if file, err := exec.LookPath(candidate); err == nil {
			a.binary = file
			break
		}
	}
	return a
}
func (m *usbDesktop) rescan() {
	select {
	case m.wake <- struct{}{}:
	default:
	}
}
func (m *usbDesktop) servePortable(ctx context.Context, ln net.Listener) {
	if m.bridge.binary != "" && len(portableImage) > 0 {
		// ADB push expects a file. Keep the MIPS program off the music card.
		m.bridge.image = ""
		if f, err := os.CreateTemp("", "songfrog-usb-*.bin"); err == nil {
			defer os.Remove(f.Name())
			_, err = f.Write(portableImage)
			if f.Close() == nil && err == nil {
				m.bridge.image = f.Name()
			}
		}
	}
	m.serveUSB(ctx, ln)
}
func main() {
	headless := flag.Bool("headless", false, "serve locally without launching a browser")
	dir := flag.String("card", "", "SongFrog card path for console mode")
	quiet := flag.Bool("background", false, "wait for a player before opening the library")
	flag.Parse()
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if *headless {
		m, ln, err := newUSBDesktop(*dir, "")
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return
		}
		fmt.Println(m.address())
		m.servePortable(ctx, ln)
		return
	}
	runDesktop(ctx, *quiet)
}

// Never relaunch on a heartbeat or when a waiting browser tab owns the connection.
type launchGate struct {
	notified bool
	last     time.Time
}

func (g *launchGate) shouldOpen(state string, hasTab bool, now time.Time) bool {
	switch state {
	case "waiting", "lost", "closed", "other":
		g.notified = false
	case "scanning", "ready", "busy", "handoff", "card", "memory":
		if g.notified {
			return false
		}
		g.notified = true
		if !hasTab && now.Sub(g.last) > 2*time.Second {
			g.last = now
			return true
		}
	}
	return false
}
func desktopStatus(s usbState) string {
	switch s.State {
	case "waiting", "other":
		return "Waiting for HiBy"
	case "lost", "closed":
		return "HiBy disconnected"
	case "ready":
		if s.Mode == "adb" {
			return "Connected via ADB"
		}
		return "Connected via USB Storage"
	case "scanning":
		return "Opening your library…"
	case "busy":
		return "SongFrog is open on HiBy"
	case "handoff":
		return "Switching to USB…"
	case "settling":
		return "Waiting for HiBy…"
	case "closing":
		return "Disconnecting…"
	case "card":
		return "Card unavailable"
	case "permission":
		return "Allow card access"
	case "sdk":
		return "Can’t find ADB"
	case "debug":
		return "Waiting for USB access"
	case "multiple":
		return "Two libraries found"
	case "mount":
		return "Waiting for USB Storage"
	default:
		return "Check your HiBy"
	}
}
