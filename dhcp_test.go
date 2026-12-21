package main

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

func discoveryFrame(kind byte) []byte {
	f := make([]byte, 14+20+8+288, 1500)
	copy(f[6:], deviceMAC[:])
	f[12] = 8
	ip := f[14:]
	ip[0], ip[8], ip[9] = 0x45, 64, 17
	binary.BigEndian.PutUint16(ip[2:], uint16(len(ip)))
	udp := ip[20:]
	udp[1], udp[3] = 68, 67
	binary.BigEndian.PutUint16(udp[4:], uint16(len(udp)))
	b := udp[8:]
	b[0], b[1], b[2] = 1, 1, 6
	copy(b[4:], []byte{8, 7, 6, 5})
	copy(b[20:], []byte{255, 255, 255, 255})
	copy(b[28:], deviceMAC[:])
	copy(b[236:], []byte{99, 130, 83, 99, 53, 1, kind, 60, 2, 10, 11, 54, 4, 172, 20, 10, 1, 255})
	return f
}
func TestAppleDHCP(t *testing.T) {
	for _, kind := range []byte{1, 3} {
		f := prepareDHCP(discoveryFrame(kind))
		ip := f[14:]
		udp := ip[20:]
		b := udp[8:]
		if len(b) != 300 || len(ip) != int(binary.BigEndian.Uint16(ip[2:])) || len(udp) != int(binary.BigEndian.Uint16(udp[4:])) {
			t.Fatal("DHCP length")
		}
		if !bytes.Equal(f[:6], bytes.Repeat([]byte{255}, 6)) || !bytes.Equal(b[4:8], []byte{8, 7, 6, 5}) || !bytes.Equal(ip[16:20], bytes.Repeat([]byte{255}, 4)) || wireChecksum(ip[:20], 0) != 0 {
			t.Fatal("bad address, transaction or IPv4 checksum")
		}
		if b[10] != 128 || !bytes.Equal(b[12:28], make([]byte, 16)) || !bytes.Equal(b[28:34], deviceMAC[:]) {
			t.Fatal("invalid initial BOOTP fields")
		}
		want := append([]byte{53, 1, kind, 54, 4, 172, 20, 10, 1, 61, 7, 1}, deviceMAC[:]...)
		if !bytes.HasPrefix(b[240:], append(want, 255)) {
			t.Fatal("client identifier or option lost")
		}
		pseudo := append(bytes.Clone(ip[12:20]), 0, 17, udp[4], udp[5])
		if wireChecksum(append(pseudo, udp...), 0) != 0 {
			t.Fatal("invalid UDP checksum")
		}
		prev := bytes.Clone(f)
		if !bytes.Equal(prepareDHCP(f), prev) {
			t.Fatal("not idempotent")
		}
	}
	for _, mutate := range []func([]byte){
		func(b []byte) { b[23] = 6 }, func(b []byte) { b[37] = 68 }, func(b []byte) { b[282] = 0; b[283] = 252 }, func(b []byte) { b[284] = 2 }, func(b []byte) { b[20] = 32 },
	} {
		f := discoveryFrame(1)
		mutate(f)
		prev := bytes.Clone(f)
		if !bytes.Equal(prepareDHCP(f), prev) {
			t.Fatal("unrelated frame changed")
		}
	}
}
func TestCompasCardMount(t *testing.T) {
	base := t.TempDir()
	real := filepath.Join(base, "internal", "sd_0")
	dir := filepath.Join(real, musicFolder)
	alias := filepath.Join(base, "alias")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, alias); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(base, filepath.Join(real, "outside")); err != nil {
		t.Fatal(err)
	}
	if _, err := cardFolder(filepath.Join(alias, musicFolder), filepath.Join(base, "absent"), alias); err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{base, alias, real, filepath.Join(alias, "outside")} {
		if _, err := cardFolder(s, alias); err == nil {
			t.Fatal("non-card directory accepted")
		}
	}
}
