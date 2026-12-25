//go:build linux && songfrogdesktop && !songfrogusb

package main

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const desktopInterval = 3

func configureADB(*exec.Cmd) {}
func adbCandidates() []string {
	home, _ := os.UserHomeDir()
	paths := []string{"/usr/bin/adb", "/usr/local/bin/adb", filepath.Join(home, "Android/Sdk/platform-tools/adb")}
	if sdk := os.Getenv("ANDROID_HOME"); sdk != "" {
		paths = append(paths, filepath.Join(sdk, "platform-tools/adb"))
	}
	if adb, e := exec.LookPath("adb"); e == nil {
		paths = append(paths, adb)
	}
	return paths
}

func usbVolumes() []string {
	raw, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return nil
	}
	return mountedCards(string(raw))
}
func readBus(ctx context.Context) (bus usbBus) {
	items, _ := filepath.Glob("/sys/bus/usb/devices/*:*")
	for _, entry := range items {
		if ctx.Err() != nil {
			break
		}
		value := func(dir, key string) string {
			data, _ := os.ReadFile(filepath.Join(dir, key))
			return strings.ToLower(strings.TrimSpace(string(data)))
		}
		dev, _, _ := strings.Cut(entry, ":")
		id := filepath.Base(entry) + "." + value(dev, "devnum")
		switch value(entry, "bInterfaceClass") {
		case "ff":
			if value(entry, "bInterfaceSubClass") == "42" && value(entry, "bInterfaceProtocol") == "01" {
				bus.adb += id + ";"
			}
		case "08":
			if value(dev, "idVendor") == "32bb" {
				bus.storage = id
			}
		}
	}
	return
}

// Linux uses the browser itself as the visible companion. Leave the card
// free once the last tab is closed. A second click reopens the same server.
func runDesktop(parent context.Context, quiet bool) {
	name := fmt.Sprintf("@songfrog-usb-%d", os.Geteuid())
	single, e := net.Listen("unix", name)
	if e != nil {
		if !quiet {
			if conn, err := net.DialTimeout("unix", name, time.Second); err == nil {
				conn.Close()
			}
		}
		return
	}
	defer single.Close()
	reopen := make(chan struct{}, 1)
	go func() {
		for {
			conn, e := single.Accept()
			if e != nil {
				return
			}
			conn.Close()
			select {
			case reopen <- struct{}{}:
			default:
			}
		}
	}()
	m, ln, e := newUSBDesktop("", "")
	if e != nil {
		fmt.Fprintln(os.Stderr, e)
		return
	}
	ctx, cancel := context.WithCancel(parent)
	done := make(chan struct{})
	defer func() { cancel(); <-done }()
	go func() { m.servePortable(ctx, ln); close(done); cancel() }()
	var gate launchGate
	var idle time.Time
	open := func() {
		gate.last = time.Now()
		idle = gate.last.Add(2 * time.Minute)
		cmd := exec.CommandContext(ctx, "xdg-open", m.address())
		go func() {
			if e := cmd.Run(); e != nil {
				fmt.Fprintln(os.Stderr, "Open SongFrog USB in a browser on this computer:", m.address())
			}
		}()
	}
	if !quiet {
		open()
	}
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-reopen:
			m.rescan()
			open()
		case now := <-tick.C:
			m.mu.RLock()
			seen, state := m.tabs > 0 || time.Since(m.seen) < time.Second, m.status.State
			m.mu.RUnlock()
			if seen {
				idle = now.Add(20 * time.Second)
			}
			if quiet && gate.shouldOpen(state, seen, now) {
				open()
			}
			if !quiet && !seen && now.After(idle) {
				return
			}
		}
	}
}
