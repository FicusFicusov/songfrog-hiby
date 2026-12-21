package main

import "encoding/binary"

func wireChecksum(data []byte, seed uint32) uint16 {
	for ; len(data) >= 2; data = data[2:] {
		seed += uint32(binary.BigEndian.Uint16(data))
	}
	if len(data) > 0 {
		seed += uint32(data[0]) << 8
	}
	for seed > 65535 {
		seed = (seed & 65535) + (seed >> 16)
	}
	return ^uint16(seed)
}

// Adapt only the two outgoing BOOTP requests from lneto v0.4.0. The iPhone
// answered when DISCOVER/REQUEST used a broadcast reply, zeroed server
// fields, a 300-byte minimum and an Ethernet client ID (RFC 2132 option 61).
// The underlying client uses option 60 for that ID and fills server fields.
// The transaction ID, server ID and offered address options must survive.
const dhcpMinimum = 300

func prepareDHCP(frame []byte) []byte {
	be := binary.BigEndian
	if len(frame) < 14+20+8+240 || be.Uint16(frame[12:]) != 0x800 {
		return frame
	}
	ip := frame[14:]
	if ip[0] != 0x45 || ip[9] != 17 || be.Uint16(ip[6:])&0x3fff != 0 || int(be.Uint16(ip[2:])) != len(ip) {
		return frame
	}
	u := ip[20:]
	if int(be.Uint16(u[4:])) != len(u) || be.Uint16(u) != 68 || be.Uint16(u[2:]) != 67 || be.Uint32(u[244:]) != 0x63825363 {
		return frame
	}
	boot := u[8:]
	if boot[0] != 1 || boot[1] != 1 || boot[2] != 6 {
		return frame
	}
	msg := byte(0)
	var options []byte
	for op := boot[240:]; len(op) > 0 && op[0] != 255; {
		if op[0] == 0 {
			op = op[1:]
			continue
		}
		if len(op) < 2 || int(op[1])+2 > len(op) {
			return frame
		}
		n := 2 + int(op[1])
		if op[0] == 53 && n == 3 {
			msg = op[2]
		}
		if op[0] != 60 && op[0] != 61 {
			options = append(options, op[:n]...)
		}
		op = op[n:]
	}
	if msg != 1 && msg != 3 {
		return frame
	}
	options = append(options, 61, 7, 1)
	options = append(options, frame[6:12]...)
	options = append(options, 255)
	size := 14 + 20 + 8 + max(dhcpMinimum, 240+len(options))
	if size > cap(frame) {
		return frame
	}
	frame = frame[:size]
	ip = frame[14:]
	u = ip[20:]
	boot = u[8:]
	for i := 0; i < 6; i++ {
		frame[i] = 255
	}
	clear(ip[12:16])
	be.PutUint32(ip[16:20], 0xffffffff)
	be.PutUint16(boot[10:], 0x8000)
	clear(boot[12:28])
	clear(boot[240:])
	copy(boot[240:], options)
	be.PutUint16(ip[2:], uint16(len(ip)))
	be.PutUint16(u[4:], uint16(len(u)))
	clear(ip[10:12])
	clear(u[6:8])
	be.PutUint16(ip[10:], wireChecksum(ip[:20], 0))
	cs := wireChecksum(u, 17+uint32(len(u))+uint32(^wireChecksum(ip[12:20], 0)))
	if cs == 0 {
		cs = 0xffff
	}
	be.PutUint16(u[6:], cs)
	return frame
}
