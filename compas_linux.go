//go:build linux

package main

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"os"
	"os/signal"
	"runtime"
	"runtime/debug"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
)

func framebuffer() (frameLayout, []byte, error) {
	var f frameLayout
	fd, err := unix.Open("/dev/fb0", unix.O_RDWR|unix.O_CLOEXEC, 0)
	if err != nil {
		return f, nil, err
	}
	defer unix.Close(fd)
	// Linux fb.h, native 32-bit struct fb_var_screeninfo / fb_fix_screeninfo.
	var v [64]uint32
	var fix [32]uint32
	if _, _, e := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), 0x4600, uintptr(unsafe.Pointer(&v[0]))); e != 0 {
		return f, nil, e
	}
	if _, _, e := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), 0x4602, uintptr(unsafe.Pointer(&fix[0]))); e != 0 {
		return f, nil, e
	}
	f = frameLayout{x: int(v[4]), y: int(v[5]), stride: int(fix[11]), bpp: int(v[6] / 8), capacity: int(fix[5])}
	for i := range 4 {
		f.format[i] = [2]uint32{v[8+3*i], v[9+3*i]}
	}
	if v[0] != width || v[1] != height || (v[6] != 16 && v[6] != 32) || !f.valid() {
		return f, nil, errors.New("unsupported screen")
	}
	buf, err := unix.Mmap(fd, 0, f.capacity, unix.PROT_READ|unix.PROT_WRITE, unix.MAP_SHARED)
	return f, buf, err
}

// Read ordinary evdev events only while this app is in the foreground.
// The target uses the 16-byte Linux 32-bit input_event layout.
func keys(ctx context.Context, touches chan<- contact) (<-chan key, error) {
	var fds []unix.PollFd
	for i := 0; i < 16; i++ {
		fd, err := unix.Open(fmt.Sprintf("/dev/input/event%d", i), unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NONBLOCK, 0)
		if err == nil {
			fds = append(fds, unix.PollFd{Fd: int32(fd), Events: unix.POLLIN})
		}
	}
	if len(fds) == 0 {
		return nil, errors.New("no player buttons available")
	}
	out := make(chan key, 4)
	go func() {
		defer func() {
			for _, p := range fds {
				if p.Fd >= 0 {
					unix.Close(int(p.Fd))
				}
			}
			select {
			case out <- quit:
			case <-ctx.Done():
			}
		}()
		var event [16]byte
		panels := make([]digitizer, len(fds))
		live := len(fds)
		for ctx.Err() == nil {
			n, err := unix.Poll(fds, 200)
			if err == unix.EINTR {
				continue
			}
			if err != nil {
				return
			}
			if n == 0 {
				continue
			}
			for i, p := range fds {
				if p.Revents&(unix.POLLNVAL|unix.POLLERR|unix.POLLHUP) != 0 {
					// A sleeping touch panel must not disconnect the hardware keys.
					unix.Close(int(p.Fd))
					fds[i].Fd = -1
					live--
					if live == 0 {
						return
					}
					continue
				}
				if p.Revents&unix.POLLIN == 0 {
					continue
				}
				n, err := unix.Read(int(p.Fd), event[:])
				if err != nil || n != len(event) {
					continue
				}
				kind, code, v := binary.LittleEndian.Uint16(event[8:]), binary.LittleEndian.Uint16(event[10:]), int32(binary.LittleEndian.Uint32(event[12:]))
				if e, ok := panels[i].read(kind, code, v); ok {
					select {
					case touches <- e:
					case <-ctx.Done():
						return
					}
				}
				k := inputAction(kind, code, v)
				if k == 0 {
					continue
				}
				select {
				case out <- k:
				case <-ctx.Done():
					return
				}
			}
		}
	}()
	return out, nil
}

func compas() error {
	if runtime.GOARCH != "mipsle" || len(os.Args) != 1 || os.Getenv("COMPAS_APP_PROTOCOL") != "1" || os.Getenv("COMPAS_BOARD") != "r3ii_2025" || os.Getenv("COMPAS_APP_ID") != "songfrog" || os.Getenv("COMPAS_SCREEN_WIDTH") != "320" || os.Getenv("COMPAS_SCREEN_HEIGHT") != "480" {
		return errors.New("requires HiBy R3 II 2025 and CompásOS app protocol 1")
	}
	debug.SetMemoryLimit(14 << 20)
	runtime.GOMAXPROCS(1)
	paint, err := newPainter()
	if err != nil {
		return err
	}
	f, pixels, err := framebuffer()
	if err != nil {
		return err
	}
	defer unix.Munmap(pixels)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	touches := make(chan contact, 8)
	input, err := keys(ctx, touches)
	if err != nil {
		return err
	}
	updates := deviceUpdater()
	if updates != nil {
		// Keep Updates accessible so recovery can be retried after a card error.
		updates.recovery = updates.recover()
	}
	settings := playerPowerSettings()
	p := panel{listenMac: func() (net.Listener, error) { return net.Listen("unix", "@"+macLinkName) }, settings: settings, battery: func() supply { return readSupply(os.DirFS("/sys")) }, powerOff: requestSystemOff,
		update: updates, input: input, touches: touches, power: displayPower(f, pixels, settings), phones: listDevices, dial: awaitPhone, onLaunch: resumePhone, automatic: true, library: cardLibrary("/data/mnt/sd_0"), display: func(s screen) error {
			im, err := paint.render(s)
			if err != nil {
				return err
			}
			return f.paint(pixels, im)
		}}
	return p.run(ctx)
}
