package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"

	"github.com/soypat/lneto/dns/mdns"
	"github.com/soypat/lneto/x/xnet"
)

// A /30 on a private, packet-only channel has exactly two usable addresses.
// Deliberately do not offer a default route, DNS, IPv6 RA, NAT or forwarding.
var host4 = [4]byte{192, 168, 247, 1}
var peer4 = [4]byte{192, 168, 247, 2}

// The kernel returns little-endian bdaddr_t, whereas D-Bus uses display order.
func matchPeer(kernel, paired mac) bool {
	return paired != [6]byte{} && paired == (mac{kernel[5], kernel[4], kernel[3], kernel[2], kernel[1], kernel[0]})
}

func serviceID(p []byte) uint16 {
	if len(p) == 2 {
		return binary.BigEndian.Uint16(p)
	}
	if len(p) == 16 && !bytes.Equal(p[4:], []byte{0, 0, 16, 0, 128, 0, 0, 128, 95, 155, 52, 251}) {
		return 0
	}
	if len(p) == 4 || len(p) == 16 {
		v := binary.BigEndian.Uint32(p)
		if v <= 65535 {
			return uint16(v)
		}
	}
	return 0
}
func incomingSetup(p []byte) uint16 {
	if len(p) < 3 || p[0]&127 != 1 || p[1] != 1 {
		return 3
	}
	w := int(p[2])
	if (w != 2 && w != 4 && w != 16) || len(p) < 3+2*w {
		return 3
	}
	if serviceID(p[3:3+w]) != 0x1116 {
		return 1
	}
	if serviceID(p[3+w:3+2*w]) != 0x1115 {
		return 2
	}
	return 0
}

func (l *panLink) acceptRole() error {
	var p [bnepMTU]byte
	n, err := l.wire.Read(p[:])
	if err != nil {
		return err
	}
	if n < 2 || p[0]&127 != 1 || p[1] != 1 {
		return errors.New("missing BNEP setup")
	}
	status := incomingSetup(p[:n])
	if err := l.send([]byte{1, 2, 0, byte(status)}); err != nil {
		return err
	}
	if status != 0 {
		return fmt.Errorf("peer requested other role: status %d", status)
	}
	return nil
}

// One lease for the authenticated peer. Handle broadcasts, a new transaction
// ID on REQUEST, lost ACKs, INIT-REBOOT and renewal after reconnecting.
func directDHCP(f []byte, local, peer mac) []byte {
	be := binary.BigEndian
	if len(f) < 282 || mac(f[6:12]) != peer || be.Uint16(f[12:]) != 0x800 {
		return nil
	}
	ip := f[14:]
	size := int(be.Uint16(ip[2:]))
	if ip[0] != 0x45 || ip[9] != 17 || be.Uint16(ip[6:])&0x3fff != 0 || size > len(ip) || size < 268 || wireChecksum(ip[:20], 0) != 0 {
		return nil
	}
	u := ip[20:size]
	if be.Uint16(u) != 68 || be.Uint16(u[2:]) != 67 || int(be.Uint16(u[4:])) != len(u) {
		return nil
	}
	if be.Uint16(u[6:]) != 0 && wireChecksum(u, uint32(^wireChecksum(ip[12:20], 0))+17+uint32(len(u))) != 0 {
		return nil
	}
	b := u[8:]
	if b[0] != 1 || b[1] != 1 || b[2] != 6 || mac(b[28:34]) != peer || be.Uint32(b[24:]) != 0 || be.Uint32(b[236:]) != 0x63825363 {
		return nil
	}
	var kind byte
	var req [4]byte
	var client []byte
	for o := b[240:]; len(o) > 0 && o[0] != 255; {
		if o[0] == 0 {
			o = o[1:]
			continue
		}
		if len(o) < 2 || int(o[1])+2 > len(o) {
			return nil
		}
		value := o[2 : 2+int(o[1])]
		switch o[0] {
		case 53:
			if len(value) != 1 {
				return nil
			}
			kind = value[0]
		case 50:
			if len(value) != 4 {
				return nil
			}
			req = [4]byte(value)
		case 54:
			if len(value) != 4 || [4]byte(value) != host4 {
				return nil
			}
		case 61:
			if len(value) >= 2 && len(value) <= 96 {
				client = value
			}
		}
		o = o[2+len(value):]
	}
	answer := byte(2)
	if kind == 3 {
		answer = 5
		if req == [4]byte{} {
			req = [4]byte(b[12:16])
		}
		if req == [4]byte{} {
			return nil
		}
		if req != peer4 {
			answer = 6
		}
	} else if kind != 1 {
		return nil
	}
	opt := []byte{53, 1, answer, 54, 4}
	opt = append(opt, host4[:]...)
	if answer != 6 {
		opt = append(opt, 1, 4, 255, 255, 255, 252, 51, 4, 0, 0, 14, 16)
	}
	if client != nil {
		opt = append(opt, 61, byte(len(client)))
		opt = append(opt, client...)
	}
	opt = append(opt, 255)
	out := make([]byte, 14+20+8+max(300, 240+len(opt)))
	dst, dstIP := peer, peer4
	if b[10]&128 != 0 || answer == 6 {
		dst = mac{255, 255, 255, 255, 255, 255}
		dstIP = [4]byte{255, 255, 255, 255}
	}
	copy(out, dst[:])
	copy(out[6:], local[:])
	out[12] = 8
	h := out[14:34]
	h[0], h[8], h[9] = 0x45, 64, 17
	be.PutUint16(h[2:], uint16(len(out)-14))
	copy(h[12:], host4[:])
	copy(h[16:], dstIP[:])
	be.PutUint16(h[10:], wireChecksum(h, 0))
	d := out[34:]
	be.PutUint16(d, 67)
	be.PutUint16(d[2:], 68)
	be.PutUint16(d[4:], uint16(len(d)))
	r := d[8:]
	r[0], r[1], r[2] = 2, 1, 6
	copy(r[4:8], b[4:8])
	copy(r[10:12], b[10:12])
	if answer != 6 {
		copy(r[16:20], peer4[:])
	}
	copy(r[28:34], peer[:])
	copy(r[236:240], b[236:240])
	copy(r[240:], opt)
	sum := wireChecksum(d, uint32(^wireChecksum(h[12:20], 0))+17+uint32(len(d)))
	if sum == 0 {
		sum = 65535
	}
	be.PutUint16(d[6:], sum)
	return out
}

// Deliver a single readiness signal after an ACK or traffic from an
// already configured client. A bare Bluetooth connection is not enough.
// Service renewals on the live link without restarting HTTP or playback.
func (l *panLink) receivePhone(s *xnet.StackAsync, configured chan struct{}) error {
	var p [bnepMTU]byte
	var frame [1536]byte
	markReady := func() {
		if configured != nil {
			close(configured)
			configured = nil
		}
	}
	for {
		n, err := l.wire.Read(p[:])
		if err != nil {
			return err
		}
		if n == 0 {
			return io.EOF
		}
		if n >= 2 && p[0]&127 == 1 && p[1] == 1 {
			if err = l.send([]byte{1, 2, 0, byte(incomingSetup(p[:n]))}); err != nil {
				return err
			}
			continue
		}
		size, err := l.decode(p[:n], frame[:])
		if err != nil {
			return err
		}
		if size < 14 || mac(frame[6:12]) != l.phone {
			continue
		}
		f := frame[:size]
		if f[13] == 6 { // ARP
			if size >= 42 && mac(f[22:28]) == l.phone {
				_ = s.IngressEthernet(f)
			}
			continue
		}
		if size < 34 || f[14] != 0x45 {
			continue
		}
		if f[23] == 17 && size >= 42 && binary.BigEndian.Uint16(f[36:38]) == 67 {
			if reply := directDHCP(f, l.local, l.phone); reply != nil {
				if err = l.send(append([]byte{0}, reply...)); err != nil {
					return err
				}
				if reply[284] == 5 {
					markReady()
				}
			}
			continue
		}
		if [4]byte(f[26:30]) != peer4 {
			continue
		}
		dst := [4]byte(f[30:34])
		discovery := size >= 42 && f[23] == 17 && dst == mdns.IPv4MulticastAddr() && mac(f[:6]) == mdns.IPv4MulticastMAC() && binary.BigEndian.Uint16(f[36:38]) == mdns.Port
		if !discovery && (dst != host4 || f[23] != 6) {
			continue
		}
		if s.IngressEthernet(f) == nil {
			markReady()
		}
	}
}
