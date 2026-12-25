package main

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

// Use the same panel blank and PWM nodes as CompasOS. This never invokes
// system suspend. Remember the exact raw setting, including custom levels.
func displayPower(f frameLayout, pixels []byte, settings powerSettings) screenPower {
	const blank = "/sys/class/graphics/fb0/blank"
	entries, _ := filepath.Glob("/sys/class/backlight/*/brightness")
	initiallyDark := false
	level := ""
	path := ""
	if len(entries) == 1 {
		raw, e := os.ReadFile(entries[0])
		n, err := strconv.Atoi(strings.TrimSpace(string(raw)))
		if e == nil && err == nil && n == 0 {
			v, _ := os.ReadFile(filepath.Join(filepath.Dir(entries[0]), "max_brightness"))
			limit, _ := strconv.Atoi(strings.TrimSpace(string(v)))
			n = settings.wakeBrightness(n, limit)
			initiallyDark = true
		}
		if e == nil && err == nil && n > 0 {
			level = strconv.Itoa(n)
			path = entries[0]
		}
	}
	write := func(name, value string) error {
		f, e := os.OpenFile(name, os.O_WRONLY, 0)
		if e != nil {
			return e
		}
		_, err := f.WriteString(value)
		return errors.Join(err, f.Close())
	}
	return screenPower{initiallyDark: initiallyDark,
		blank: func(off bool) error {
			if off {
				return write(blank, "4")
			}
			return write(blank, "0")
		},
		light: func(on bool) error {
			if path == "" {
				return nil
			}
			if on {
				return write(path, level)
			}
			return write(path, "0")
		},
		present: func() error { return presentPanel(f, pixels) },
	}
}

// Re-read the active mode after unblanking. The R3 II 2025's jzfb needs
// FBIOPAN_DISPLAY after sleep even when the old mmap still contains a QR.
func presentPanel(f frameLayout, pixels []byte) error {
	fd, err := unix.Open("/dev/fb0", unix.O_RDWR|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer unix.Close(fd)
	var v [64]uint32
	ioctl := func(request uintptr) error {
		for i := 0; ; i++ {
			_, _, e := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), request, uintptr(unsafe.Pointer(&v[0])))
			if e == 0 {
				return nil
			}
			if i == 2 {
				return e
			}
			time.Sleep(40 * time.Millisecond)
		}
	}
	if err := ioctl(0x4600); err != nil {
		return err
	}
	if v[0] != width || v[1] != height || int(v[2]) < f.x+width || int(v[6]) != 8*f.bpp {
		return errors.New("screen mode changed")
	}
	err = f.presentWake(pixels, int(v[3]), func(y int) error {
		v[4], v[5] = uint32(f.x), uint32(y)
		if err := ioctl(0x4606); err != nil {
			return err
		}
		// Allow the 45 Hz panel to scan each page before the next flip.
		time.Sleep(30 * time.Millisecond)
		return nil
	})
	if err != nil {
		return err
	}
	if err := ioctl(0x4600); err != nil {
		return err
	}
	if int(v[4]) != f.x || int(v[5]) != f.y {
		return errors.New("display did not switch back")
	}
	return nil
}
