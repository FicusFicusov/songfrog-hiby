package main

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"sync"
	"syscall"
	"time"

	"github.com/soypat/lneto"
	"github.com/soypat/lneto/dns/mdns"
	"github.com/soypat/lneto/tcp"
	"github.com/soypat/lneto/tcp/rto"
	"github.com/soypat/lneto/x/xnet"
)

// CompásOS accepts the selected phone on one protected BNEP channel.
// The command-line client can still use a phone-provided network.
// The virtual IP stack owns only that channel, never a machine-wide interface.
const (
	bnepMTU = 1691
	port    = 8090
)

type mac = [6]byte
type panLink struct {
	wire         io.ReadWriteCloser // packet preserving, one message per Read or Write
	local, phone mac
	tx           sync.Mutex
	home         *bookmark
	playerName   string
	incoming     bool // HiBy hosts the local network
	negotiated   bool // accepted outgoing request to a PAN user
	profile      io.Closer
}

func (l *panLink) send(p []byte) error {
	l.tx.Lock()
	defer l.tx.Unlock()
	n, err := l.wire.Write(p)
	if err == nil && n != len(p) {
		return io.ErrShortWrite
	}
	return err
}

func (l *panLink) setup() error {
	// BNEP SETUP_CONNECTION_REQUEST, 16-bit NAP and PANU service IDs.
	return l.requestRoles(0x16, 0x15)
}

func (l *panLink) requestRoles(dest, source byte) error {
	if err := l.send([]byte{1, 1, 2, 0x11, dest, 0x11, source}); err != nil {
		return err
	}
	var b [bnepMTU]byte
	n, err := l.wire.Read(b[:])
	if err != nil {
		return fmt.Errorf("PAN setup: %w", err)
	}
	if n < 4 || b[0]&127 != 1 || b[1] != 2 {
		return errors.New("unexpected PAN setup response")
	}
	if reason := binary.BigEndian.Uint16(b[2:4]); reason != 0 {
		return fmt.Errorf("phone declined PAN (status %d)", reason)
	}
	return nil
}

// Decode the four Ethernet header forms in BNEP 1.0 section 2. Accept only
// untagged ARP and IPv4 for the one local endpoint. No packet forwarding.
func (l *panLink) decode(p, frame []byte) (int, error) {
	if len(p) < 1 || len(frame) < 14 {
		return 0, nil
	}
	kind, ext := p[0]&127, p[0]&128 != 0
	p = p[1:]
	var src, dst = l.phone, l.local
	switch kind {
	case 0:
		if len(p) < 14 {
			return 0, nil
		}
		dst = mac(p[:6])
		src = mac(p[6:12])
		p = p[12:]
	case 1:
		if len(p) < 1 {
			return 0, nil
		}
		switch p[0] {
		case 3, 5: // No optional multicast or network filters on this point-to-point link.
			return 0, l.send([]byte{1, p[0] + 1, 0, 1})
		case 0, 2, 4, 6:
			return 0, nil
		default:
			return 0, l.send([]byte{1, 0, p[0]})
		}
	case 2:
	case 3, 4:
		if len(p) < 8 {
			return 0, nil
		}
		if kind == 3 {
			src = mac(p[:6])
		} else {
			dst = mac(p[:6])
		}
		p = p[6:]
	default:
		return 0, nil
	}
	if len(p) < 2 {
		return 0, nil
	}
	etherType := binary.BigEndian.Uint16(p)
	if etherType != 0x0800 && etherType != 0x0806 {
		return 0, nil
	}
	p = p[2:]
	for ext {
		if len(p) < 2 || int(p[1])+2 > len(p) {
			return 0, nil
		}
		ext = p[0]&128 != 0
		if p[0]&127 == 0 && p[1] > 0 { // Optional BNEP control extension.
			if _, err := l.decode(append([]byte{1}, p[2:2+int(p[1])]...), frame); err != nil {
				return 0, err
			}
		}
		p = p[2+int(p[1]):]
	}
	if (dst != l.local && dst != mdns.IPv4MulticastMAC() && dst != (mac{255, 255, 255, 255, 255, 255})) || len(p) > 1500 || len(p) > len(frame)-14 {
		return 0, nil
	}
	copy(frame, dst[:])
	copy(frame[6:], src[:])
	binary.BigEndian.PutUint16(frame[12:], etherType)
	return 14 + copy(frame[14:], p), nil
}

func (l *panLink) recv(stack *xnet.StackAsync) error {
	var p [bnepMTU]byte
	var f [1536]byte
	for {
		n, err := l.wire.Read(p[:])
		if err != nil {
			return err
		}
		if n == 0 {
			return io.EOF
		}
		size, err := l.decode(p[:n], f[:])
		if err != nil {
			return err
		}
		if size > 0 {
			_ = stack.IngressEthernet(f[:size])
		}
	}
}

func (l *panLink) transmit(ctx context.Context, stack *xnet.StackAsync) error {
	var buf [bnepMTU]byte
	buf[0] = 0 // General Ethernet, addresses included.
	var idle uint
	for ctx.Err() == nil {
		n, err := stack.EgressEthernet(buf[1:])
		if n == 0 {
			if err != nil && !errors.Is(err, lneto.ErrPacketDrop) {
				return err
			}
			time.Sleep(backoff(idle))
			idle++
			continue
		}
		idle = 0
		frame := prepareDHCP(buf[1 : 1+n])
		n = len(frame)
		// RFC 6762: replies on the local link should use a TTL of 255.
		if n >= 42 && mac(frame[:6]) == mdns.IPv4MulticastMAC() && frame[14] == 0x45 && frame[23] == 17 && binary.BigEndian.Uint16(frame[34:36]) == mdns.Port {
			ip := frame[14:34]
			ip[8] = 255
			clear(ip[10:12])
			binary.BigEndian.PutUint16(ip[10:], wireChecksum(ip, 0))
		}
		if err := l.send(buf[:1+n]); err != nil {
			return err
		}
	}
	return ctx.Err()
}

func backoff(n uint) time.Duration { return time.Millisecond << min(n, 3) }
func sockets(s *xnet.StackAsync, receive int) xnet.StackGo {
	start := time.Now()
	return s.StackGo(backoff, xnet.StackGoConfig{ListenerPoolConfig: xnet.TCPPoolConfig{
		PoolSize: 8, QueueSize: 32, TxBufSize: 24576, RxBufSize: receive,
		EstablishedTimeout: 12 * time.Second, ClosingTimeout: 4 * time.Second,
		NewBackoff: func() lneto.BackoffStrategy { return backoff },
		NewPolicy: func() tcp.Policy {
			timer := new(rto.Timer)
			if err := timer.Configure(func() int64 { return time.Since(start).Nanoseconds() }); err != nil {
				panic(err)
			}
			return timer
		},
	}})
}

// The PAN stack stops pumping packets as soon as the session ends. A
// normal listener close leaves accepted sockets waiting for ACKs forever.
// Abort the session's sockets before HTTP waits for its writers to finish.
type sessionListener struct {
	net.Listener
	once sync.Once
}

func (l *sessionListener) Close() error {
	l.once.Do(func() {
		if stack, ok := l.Listener.(interface{ LnetoListener() *tcp.Listener }); ok {
			stack.LnetoListener().Abort()
		} else {
			l.Listener.Close()
		}
	})
	return nil
}

func (l *panLink) transport(ctx context.Context, ready func(net.Listener, netip.Addr, time.Duration) error) error {
	return l.serveLink(ctx, func(_ context.Context, ln net.Listener, peer netip.Addr, lease time.Duration) error {
		return ready(ln, peer, lease)
	})
}

func (l *panLink) serveLink(ctx context.Context, ready func(context.Context, net.Listener, netip.Addr, time.Duration) error) error {
	ctx, cancel := context.WithCancel(ctx)
	if l.profile != nil {
		defer l.profile.Close()
	}
	// A canceled DHCP lookup can finish late. Fence off its callback and
	// drain the previous HTTP server before letting the panel retry.
	var serving sync.Mutex
	defer func() {
		cancel()
		l.wire.Close()
		serving.Lock()
		serving.Unlock()
	}()
	setup := make(chan error, 1)
	if l.incoming && l.home == nil {
		return errBookmark
	}
	go func() {
		if l.negotiated && l.incoming {
			setup <- nil
		} else if l.incoming {
			setup <- l.acceptRole()
		} else {
			setup <- l.setup()
		}
	}()
	select {
	case err := <-setup:
		if err != nil {
			return err
		}
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(12 * time.Second):
		return errors.New("PAN setup timed out")
	}
	var stack xnet.StackAsync
	cfg := xnet.StackConfig{
		Hostname: "songfrog-1", RandSeed: time.Now().UnixNano() | 1, Entropy: rand.Read, HardwareAddress: l.local, MTU: 1500,
		MaxActiveTCPPorts: 1, MaxActiveUDPPorts: 2, PassivePeers: 2, AcceptIPv4Broadcast: true, AcceptMulticast: l.home != nil,
	}
	if l.incoming {
		cfg.StaticAddress4 = host4
	}
	err := stack.Reset(cfg)
	if err != nil {
		return err
	}

	events := make(chan error, 3)
	var configured chan struct{}
	if l.incoming {
		stack.SetGatewayHardwareAddr(l.phone)
		if err = l.home.announce(&stack, host4); err != nil {
			return err
		}
		configured = make(chan struct{})
		go func() { events <- l.receivePhone(&stack, configured) }()
	} else {
		go func() { events <- l.recv(&stack) }()
	}
	go func() { events <- l.transmit(ctx, &stack) }()
	go func() {
		addr, phone := netip.AddrFrom4(host4), netip.AddrFrom4(peer4)
		var lease time.Duration // direct leases renew in place
		if !l.incoming {
			var e error
			addr, phone, lease, e = l.requestLease(ctx, &stack)
			if e != nil {
				events <- e
				return
			}
		}
		serving.Lock()
		defer serving.Unlock()
		if ctx.Err() != nil {
			return
		}
		if !l.incoming && l.home != nil {
			l.home.rememberIP(addr.As4())
			_ = l.home.announce(&stack, addr.As4())
		}
		socket, err := sockets(&stack, 8192).SocketNetip(ctx, "tcp4", syscall.AF_INET, 1, netip.AddrPortFrom(addr, port), netip.AddrPort{})
		if err != nil {
			events <- err
			return
		}
		ln := &sessionListener{Listener: socket.(net.Listener)}
		if ctx.Err() != nil {
			ln.Close()
			return
		}
		closeOnExit := context.AfterFunc(ctx, func() { ln.Close() })
		defer closeOnExit()
		defer ln.Close()
		if l.incoming {
			select {
			case <-ctx.Done():
				return
			case <-configured:
			case <-time.After(20 * time.Second):
				events <- errors.New("phone did not configure the local link")
				return
			}
			if ctx.Err() != nil {
				return
			}
		}
		events <- ready(ctx, ln, phone, lease)
	}()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case err := <-events:
		return err
	}
}

// Only the older outbound transport obtains an address from the phone.
func (l *panLink) requestLease(ctx context.Context, stack *xnet.StackAsync) (addr, phone netip.Addr, lease time.Duration, err error) {
	select {
	case <-ctx.Done():
		return addr, phone, 0, ctx.Err()
	case <-time.After(400 * time.Millisecond):
	}
	var request [4]byte
	if l.home != nil {
		request = l.home.requested
	}
	res, err := stack.StackBlocking(backoff).DoDHCPv4(request, 14*time.Second)
	if err != nil {
		return addr, phone, 0, fmt.Errorf("Bluetooth DHCP: %w", err)
	}
	if err = stack.AssimilateDHCPResults(res); err != nil {
		return addr, phone, 0, err
	}
	stack.SetGatewayHardwareAddr(l.phone)
	addr, phone = netip.AddrFrom4(res.AssignedAddr4), res.Router
	if !addr.IsPrivate() || !phone.IsPrivate() {
		return addr, phone, 0, errors.New("expected a private PAN lease")
	}
	lease = time.Duration(res.TLease) * time.Second
	if lease == 0 {
		lease = 10 * time.Minute
	}
	return addr, phone, lease, nil
}
