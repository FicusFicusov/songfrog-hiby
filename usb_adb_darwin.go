//go:build darwin && !songfrogusb

package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

func configureADB(*exec.Cmd) {}
func findBridge() usbADB {
	exe, _ := os.Executable()
	home, _ := os.UserHomeDir()
	a := usbADB{image: filepath.Join(filepath.Dir(exe), "sfusb"), args: []string{"-d"}}
	if filepath.Base(filepath.Dir(exe)) == "MacOS" {
		a.image = filepath.Join(filepath.Dir(exe), "..", "Resources", "sfusb")
	}
	for _, p := range []string{filepath.Join(home, "Library/Android/sdk/platform-tools/adb"), "/opt/homebrew/bin/adb", "/usr/local/bin/adb"} {
		if st, e := os.Stat(p); e == nil && st.Mode().IsRegular() && st.Mode()&0111 != 0 {
			a.binary = p
			break
		}
	}
	return a
}
func readBus(ctx context.Context) usbBus {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	raw, err := exec.CommandContext(ctx, "/usr/sbin/ioreg", "-r", "-c", "IOUSBHostInterface", "-l", "-w0", "-d1").Output()
	if err != nil {
		return usbBus{}
	}
	return parseBus(string(raw))
}
func parseBus(list string) (b usbBus) {
	for _, entry := range strings.Split(list, "+-o ")[1:] {
		head, _, _ := strings.Cut(entry, "\n")
		_, reg, _ := strings.Cut(head, ", id ")
		id, _, _ := strings.Cut(reg, ",")
		if id == "" {
			id = head
		}
		has := func(pair string) bool { return strings.Contains(entry, pair+"\n") }
		if has(`"idVendor" = 12987`) && has(`"bInterfaceClass" = 8`) {
			b.storage = id
		}
		if has(`"bInterfaceClass" = 255`) && has(`"bInterfaceSubClass" = 66`) &&
			(has(`"bInterfaceProtocol" = 1`) || !strings.Contains(entry, `"bInterfaceProtocol"`)) {
			b.adb += id
		}
	}
	return b
}
