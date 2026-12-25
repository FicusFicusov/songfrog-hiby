//go:build darwin && !songfrogusb

package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"golang.org/x/sys/unix"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
)

const desktopInterval = 45

func usbVolumes() []string {
	// Use the local mount table. Don't enumerate the contents of people's
	// home directories, network shares, Time Machine disks or disk images.
	n, err := unix.Getfsstat(nil, unix.MNT_NOWAIT)
	if err != nil {
		return nil
	}
	mounts := make([]unix.Statfs_t, n+8)
	n, err = unix.Getfsstat(mounts, unix.MNT_NOWAIT)
	if err != nil {
		return nil
	}
	var paths []string
	for _, m := range mounts[:min(n, len(mounts))] {
		p := unix.ByteSliceToString(m.Mntonname[:])
		format := unix.ByteSliceToString(m.Fstypename[:])
		if filepath.Dir(p) != "/Volumes" || m.Flags&unix.MNT_LOCAL == 0 {
			continue
		}
		switch format {
		case "msdos", "exfat", "msdosfs", "ext4", "ufsd_exfat":
			paths = append(paths, p)
		}
	}
	return paths
}

func main() {
	dir := flag.String("card", "", "use a specific mounted SongFrog card")
	adb := flag.String("adb", "", "explicit USB adb executable")
	child := flag.Bool("app", false, "finish when the companion app exits")
	flag.Parse()
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	m, ln, err := newUSBDesktop(*dir, *adb)
	if err != nil {
		fmt.Fprintln(os.Stderr, "Could not start local player")
		os.Exit(1)
	}
	fmt.Println(m.address())
	if *child {
		m.events = true
		m.wake = make(chan struct{}, 1)
		go func() {
			input := bufio.NewScanner(os.Stdin)
			for input.Scan() {
				if input.Text() == "devices" {
					select {
					case m.wake <- struct{}{}:
					default:
					}
				}
			}
			cancel()
		}()
	}
	m.serveUSB(ctx, ln)
}
