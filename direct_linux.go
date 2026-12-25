//go:build linux

package main

import (
	"context"
	"encoding/binary"
	"errors"
	"os"
	"time"

	"golang.org/x/sys/unix"
)

// A normal retry only reopens the listener. Only a saved phone can
// trigger the one-time startup checks below.
func awaitPhone(ctx context.Context, phone mac) (*panLink, error) {
	return listenForPhone(ctx, phone, nil)
}

func resumePhone(ctx context.Context, saved pairedDevice) (*panLink, error) {
	return listenForPhone(ctx, saved.peer, &saved)
}

func listenForPhone(ctx context.Context, phone mac, saved *pairedDevice) (*panLink, error) {
	d, err := selectedPhone(ctx, phone)
	if err != nil {
		return nil, err
	}
	fd, err := listenBNEP(d.local)
	if err != nil {
		return nil, err
	}
	defer unix.Close(fd)
	profile, err := advertise(ctx)
	if err != nil {
		return nil, err
	}
	// Keep the registration until the channel closes. No persistent adapter changes.
	defer func() {
		if profile != nil {
			profile.Close()
		}
	}()
	var staleAt time.Time
	if saved != nil && d.local == saved.local && d.peer == saved.peer {
		if d.acceptsPAN && saved.acceptsPAN {
			// Only ask peers advertising PANU. A phone providing NAP alone
			// is not offering this service. Never request tethering.
			if link := requestDirect(ctx, fd, d); link != nil {
				link.profile = profile
				profile = nil
				return link, nil
			}
		} else if d.idleAtStartup && saved.idleAtStartup {
			staleAt = time.Now().Add(4 * time.Second)
		}
	}
	for ctx.Err() == nil {
		if !staleAt.IsZero() && time.Now().After(staleAt) {
			staleAt = time.Time{}
			releaseStale(ctx, profile, fd, d)
		}
		poll := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
		n, e := unix.Poll(poll, 200)
		if e == unix.EINTR || (n == 0 && e == nil) {
			continue
		}
		if e != nil {
			return nil, e
		}
		if poll[0].Revents&unix.POLLIN == 0 {
			return nil, errors.New("Bluetooth listener closed")
		}
		link, e := incoming(ctx, fd, d)
		if errors.Is(e, errOtherPhone) || e == unix.EAGAIN || e == unix.EINTR || e == unix.ECONNABORTED {
			continue
		}
		if e != nil {
			return nil, e
		}
		link.profile = profile
		profile = nil
		return link, nil
	}
	return nil, ctx.Err()
}

var errOtherPhone = errors.New("not the selected phone")

func listenBNEP(local mac) (int, error) {
	fd, err := unix.Socket(unix.AF_BLUETOOTH, unix.SOCK_SEQPACKET|unix.SOCK_NONBLOCK|unix.SOCK_CLOEXEC, unix.BTPROTO_L2CAP)
	if err != nil {
		return -1, err
	}
	var mtu [4]byte
	binary.NativeEndian.PutUint16(mtu[2:], bnepMTU)
	err = unix.Bind(fd, &unix.SockaddrL2{Addr: local, PSM: 15})
	if err == nil {
		err = unix.SetsockoptString(fd, unix.SOL_L2CAP, 1, string(mtu[:]))
	}
	if err == nil {
		err = unix.SetsockoptString(fd, unix.SOL_BLUETOOTH, 4, string([]byte{2, 0}))
	}
	if err == nil {
		err = unix.Listen(fd, 1)
	}
	if err != nil {
		unix.Close(fd)
		return -1, err
	}
	return fd, nil
}
func incoming(ctx context.Context, fd int, d pairedDevice) (*panLink, error) {
	c, from, err := unix.Accept4(fd, unix.SOCK_CLOEXEC|unix.SOCK_NONBLOCK)
	if err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			unix.Close(c)
		}
	}()
	addr, yes := from.(*unix.SockaddrL2)
	// In x/sys v0.51, accept returns kernel byte order (unlike bind).
	if !yes || addr.AddrType != 0 || !matchPeer(addr.Addr, d.peer) {
		return nil, errOtherPhone
	}
	sec, e := unix.GetsockoptByte(c, unix.SOL_BLUETOOTH, 4)
	if e != nil || sec < 2 {
		return nil, errors.New("link is not protected")
	}
	now, e := selectedPhone(ctx, d.peer)
	if e != nil || now.local != d.local || now.peer != d.peer {
		return nil, errors.New("pair changed")
	}
	file := os.NewFile(uintptr(c), "direct")
	if file == nil {
		return nil, errors.New("socket unavailable")
	}
	ok = true
	return &panLink{incoming: true, playerName: now.playerName, wire: file, local: d.local, phone: d.peer}, nil
}

// Prefer a phone-initiated connection in a simultaneous open.
func noIncoming(fd int) bool {
	n, e := unix.Poll([]unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}, 0)
	return n == 0 && e == nil
}

// End only a stale Classic link. This does not power-cycle the adapter,
// remove the pairing, or connect any audio profile. Fail closed on any
// uncertainty about the peer's role or current connection.
func releaseStale(parent context.Context, profile *advertised, fd int, d pairedDevice) {
	if !noIncoming(fd) {
		return
	}
	ctx, cancel := context.WithTimeout(parent, 2*time.Second)
	defer cancel()
	var objects inventory
	if err := profile.Object("org.bluez", "/").CallWithContext(ctx, "org.freedesktop.DBus.ObjectManager.GetManagedObjects", 0).Store(&objects); err != nil {
		return
	}
	path := idleClassic(objects, d)
	if path == "" || ctx.Err() != nil || !noIncoming(fd) {
		return
	}
	profile.Object("org.bluez", path).CallWithContext(ctx, "org.bluez.Bearer.BREDR1.Disconnect", 0)
}

func requestDirect(parent context.Context, fd int, d pairedDevice) *panLink {
	if !d.acceptsPAN || !noIncoming(fd) {
		return nil
	}
	ctx, cancel := context.WithTimeout(parent, 4*time.Second)
	defer cancel()
	link, e := radio(ctx, d.peer)
	if e != nil {
		return nil
	}
	keep := false
	defer func() {
		if !keep {
			link.wire.Close()
		}
	}()
	if link.local != d.local || !noIncoming(fd) {
		return nil
	}
	stop := context.AfterFunc(ctx, func() { link.wire.Close() })
	err := link.requestRoles(0x15, 0x16)
	if !stop() || err != nil || !noIncoming(fd) {
		return nil
	}
	now, e := selectedPhone(ctx, d.peer)
	if e != nil || now.local != d.local || !now.acceptsPAN || !noIncoming(fd) {
		return nil
	}
	link.playerName = now.playerName
	link.incoming = true
	link.negotiated = true
	keep = true
	return link
}
