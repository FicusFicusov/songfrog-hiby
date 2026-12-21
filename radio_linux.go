//go:build linux

package main

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"os"

	"github.com/godbus/dbus/v5"
	"golang.org/x/sys/unix"
)

// The owner pairs the iPhone using the system UI. Do not start device
// discovery, change pairing, turn on radios or interfere with audio profiles.
func listDevices(ctx context.Context) ([]pairedDevice, error) {
	bus, err := dbus.ConnectSystemBus()
	if err != nil {
		return nil, err
	}
	defer bus.Close()
	var objects inventory
	err = bus.Object("org.bluez", "/").CallWithContext(ctx, "org.freedesktop.DBus.ObjectManager.GetManagedObjects", 0).Store(&objects)
	if err != nil {
		return nil, err
	}
	return availablePhones(objects)
}

func radio(ctx context.Context, phone mac) (*panLink, error) {
	devices, err := listDevices(ctx)
	if err != nil {
		return nil, err
	}
	var local mac
	for _, d := range devices {
		if d.peer == phone {
			local = d.local
			break
		}
	}
	if local == (mac{}) {
		return nil, errors.New("paired phone unavailable in BlueZ")
	}
	fd, err := unix.Socket(unix.AF_BLUETOOTH, unix.SOCK_SEQPACKET|unix.SOCK_CLOEXEC|unix.SOCK_NONBLOCK, unix.BTPROTO_L2CAP)
	if err != nil {
		return nil, err
	}
	opened := false
	defer func() {
		if !opened {
			unix.Close(fd)
		}
	}()
	if err = unix.Bind(fd, &unix.SockaddrL2{Addr: local}); err != nil {
		return nil, err
	}
	// Linux L2CAP_OPTIONS starts with omtu, imtu. Leave peer MTU negotiation
	// to the kernel. BNEP requires an incoming MTU of at least 1691 bytes.
	var mtu [4]byte
	binary.NativeEndian.PutUint16(mtu[2:], bnepMTU)
	if err = unix.SetsockoptString(fd, unix.SOL_L2CAP, 1, string(mtu[:])); err != nil {
		return nil, fmt.Errorf("L2CAP MTU: %w", err)
	}
	const btSecurity = 4
	if err = unix.SetsockoptString(fd, unix.SOL_BLUETOOTH, btSecurity, string([]byte{2, 0})); err != nil {
		return nil, err
	}
	// Bluetooth SIG assigned PSM for BNEP.
	err = unix.Connect(fd, &unix.SockaddrL2{Addr: phone, PSM: 0x000f})
	if err == unix.EINPROGRESS {
		for {
			if err = ctx.Err(); err != nil {
				return nil, err
			}
			fds := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLOUT}}
			n, e := unix.Poll(fds, 250)
			if e == unix.EINTR || (e == nil && n == 0) {
				continue
			}
			if e != nil {
				return nil, e
			}
			errno, e := unix.GetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_ERROR)
			if e != nil {
				return nil, e
			}
			if errno != 0 {
				return nil, fmt.Errorf("Bluetooth PAN: %w", unix.Errno(errno))
			}
			break
		}
	} else if err != nil {
		return nil, err
	}
	level, err := unix.GetsockoptByte(fd, unix.SOL_BLUETOOTH, btSecurity)
	if err != nil || level < 2 {
		return nil, errors.New("no protected Bluetooth link")
	}
	file := os.NewFile(uintptr(fd), "iPhone-PAN")
	if file == nil {
		return nil, errors.New("L2CAP descriptor unavailable")
	}
	opened = true
	return &panLink{wire: file, local: local, phone: phone}, nil
}

func main() {
	if os.Getenv("COMPAS_APP_PROTOCOL") != "" {
		if err := compas(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if err := startPlayer(radio); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
