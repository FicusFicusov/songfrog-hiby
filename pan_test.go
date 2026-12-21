package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/soypat/lneto/dhcp/dhcpv4"
	"github.com/soypat/lneto/ipv4"
	"github.com/soypat/lneto/x/xnet"
)

// Two in-memory packet endpoints substitute only for the radio. The two
// stacks still exchange real PAN, DHCP, ARP, TCP and HTTP messages.
type endpoint struct {
	in, out chan []byte
	closed  chan struct{}
	once    *sync.Once
}

func pair() (*endpoint, *endpoint) {
	a, b := make(chan []byte, 128), make(chan []byte, 128)
	done := make(chan struct{})
	once := new(sync.Once)
	return &endpoint{a, b, done, once}, &endpoint{b, a, done, once}
}
func (e *endpoint) Read(dst []byte) (int, error) {
	select {
	case p := <-e.in:
		return copy(dst, p), nil
	case <-e.closed:
		return 0, io.EOF
	}
}
func (e *endpoint) Write(p []byte) (int, error) {
	// Pace bulk packets so an in-process sender cannot fill a receive
	// window in a single scheduler turn. This is not a radio speed estimate.
	if len(p) > 256 {
		time.Sleep(time.Millisecond)
	}
	select {
	case e.out <- bytes.Clone(p):
		return len(p), nil
	case <-e.closed:
		return 0, io.EOF
	}
}
func (e *endpoint) Close() error { e.once.Do(func() { close(e.closed) }); return nil }

var deviceMAC = mac{2, 0, 0, 0, 0, 2}
var phoneMAC = mac{2, 0, 0, 0, 0, 1}
var router = [4]byte{172, 20, 10, 1}

func TestFrameHeaders(t *testing.T) {
	a, b := pair()
	defer b.Close()
	link := &panLink{wire: a, local: deviceMAC, phone: phoneMAC}
	var f [1600]byte
	expected := append(append(bytes.Clone(deviceMAC[:]), phoneMAC[:]...), 8, 0, 8, 9)
	for _, msg := range [][]byte{
		append([]byte{0}, expected...), {2, 8, 0, 8, 9},
		append([]byte{3}, expected[6:]...),
		append(append([]byte{4}, deviceMAC[:]...), 8, 0, 8, 9), {0x82, 8, 0, 1, 1, 0, 8, 9},
	} {
		n, err := link.decode(msg, f[:])
		if err != nil || !bytes.Equal(f[:n], expected) {
			t.Fatalf("header %x => %x: %v", msg, f[:n], err)
		}
	}
	for _, msg := range [][]byte{nil, {3, 0}, {0x82, 8, 0, 0, 9}, {2, 0x86, 0xdd, 1}, {4, 0, 0, 0, 0, 0, 1, 8, 0}} {
		n, err := link.decode(msg, f[:])
		if n != 0 || err != nil {
			t.Fatal("unexpected frame", msg)
		}
	}
}

func session(t *testing.T, dir string) (*http.Transport, string, func()) {
	t.Helper()
	a, b := pair()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	t.Cleanup(func() { b.Close() })
	var err error
	player := &panLink{wire: a, local: deviceMAC, phone: phoneMAC}
	peer := &panLink{wire: b, local: phoneMAC, phone: deviceMAC}
	var phone xnet.StackAsync
	if err = phone.Reset(xnet.StackConfig{
		HardwareAddress: phoneMAC, Hostname: "phone-1", StaticAddress4: router, RandSeed: 5,
		MTU: 1500, MaxActiveTCPPorts: 16, MaxActiveUDPPorts: 1, AcceptIPv4Broadcast: true,
	}); err != nil {
		t.Fatal(err)
	}
	phone.SetGatewayHardwareAddr(deviceMAC)
	dhcp := new(dhcpv4.Server)
	if err = dhcp.Configure(dhcpv4.ServerConfig{ServerAddr: router, Gateway: router, Subnet: ipv4.PrefixFrom(router, 28), LeaseSeconds: 3600}); err != nil {
		t.Fatal(err)
	}
	if err = phone.RegisterUDP4(dhcp, [4]byte{}, dhcpv4.DefaultClientPort); err != nil {
		t.Fatal(err)
	}
	address := make(chan string, 1)
	done := make(chan error, 3)
	input := make(chan key, 1)
	ui := panel{input: input, library: func() (*album, error) {
		a, err := openAlbum(dir)
		if err == nil && os.Getenv("SONGFROG_PREVIEW") == "1" {
			a.index = append(a.index, []byte("\nwindow.library.source='Simulation';")...)
			a.page = buildPage(a.index)
		}
		return a, err
	},
		phones: func(context.Context) ([]pairedDevice, error) {
			return []pairedDevice{{name: "Pair", peer: phoneMAC, local: deviceMAC}}, nil
		},
		dial: func(ctx context.Context, m mac) (*panLink, error) {
			if m != phoneMAC {
				return nil, errors.New("wrong simulated phone")
			}
			return player, nil
		},
		display: func(s screen) error {
			if s.title == "Pair" {
				input <- confirm
			}
			if s.url != "" {
				address <- s.url
			}
			if s.problem {
				return fmt.Errorf("preview closed: %s", s.title)
			}
			return nil
		},
	}
	go func() { defer a.Close(); done <- ui.run(ctx) }()
	var setup [20]byte
	n, err := b.Read(setup[:])
	if err != nil || !bytes.Equal(setup[:n], []byte{1, 1, 2, 17, 22, 17, 21}) {
		t.Fatal("bad PANU request")
	}
	b.Write([]byte{1, 2, 0, 0})
	go func() { done <- peer.recv(&phone) }()
	go func() { done <- peer.transmit(ctx, &phone) }()
	var base string
	select {
	case base = <-address:
	case err := <-done:
		t.Fatal("session ended", err)
	case <-time.After(16 * time.Second):
		t.Fatal("DHCP timed out")
	}
	// Allow a full stream burst plus the desktop proxy read buffer
	// before this simulated receiver advertises a zero window.
	sg := sockets(&phone, 65535)
	tr := &http.Transport{MaxConnsPerHost: 5, MaxIdleConnsPerHost: 5,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			remote, err := netip.ParseAddrPort(addr)
			if err != nil {
				return nil, err
			}
			c, err := sg.SocketNetip(ctx, "tcp4", syscall.AF_INET, 1, netip.AddrPortFrom(netip.AddrFrom4(router), 0), remote)
			if err != nil {
				return nil, err
			}
			return c.(net.Conn), nil
		}}
	stop := func() {
		tr.CloseIdleConnections()
		b.Close()
		cancel()
		for range 3 {
			select {
			case <-done:
			case <-time.After(3 * time.Second):
				t.Fatal("session still running")
			}
		}
	}
	return tr, base, stop
}

func TestMusicBytes(t *testing.T) {
	dir := t.TempDir()
	blob, err := os.ReadFile("docs/demo/01.mp3")
	if err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(dir, "Artist - Sea #1.MP3")
	if err = os.WriteFile(name, blob, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(name, filepath.Join(dir, "link.mp3")); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "note.txt"), []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	tr, base, stop := session(t, dir)
	defer stop()
	client := http.Client{Transport: tr, Timeout: 10 * time.Second}
	get := func(url, part string, code int) []byte {
		t.Helper()
		r, err := http.NewRequest("GET", url, nil)
		if err != nil {
			t.Fatal(err)
		}
		if part != "" {
			r.Header.Set("Range", "bytes="+part)
		}
		res, err := client.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != code {
			t.Fatalf("HTTP %d for %s", res.StatusCode, r.URL.Path)
		}
		content, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		return content
	}
	if !bytes.Contains(get(base, "", 200), []byte("player.js")) {
		t.Fatal("missing player")
	}
	index := get(base+"catalog.js", "", 200)
	if bytes.Contains(index, []byte(dir)) || bytes.Contains(index, []byte("link")) || !bytes.Contains(index, []byte("Sea #1")) {
		t.Fatal("catalog error")
	}
	song := base + "media/0.mp3"
	for _, tc := range []struct {
		span  string
		bytes []byte
	}{
		{"0-1", blob[:2]}, {"350000-351023", blob[350000:351024]}, {"-97", blob[len(blob)-97:]}, {"", blob},
	} {
		code := 206
		if tc.span == "" {
			code = 200
		}
		data := get(song, tc.span, code)
		if !bytes.Equal(data, tc.bytes) {
			t.Fatalf("wrong bytes for %s: %d vs %d", tc.span, len(data), len(tc.bytes))
		}
	}
	get(song, "9999999-", 416)
	get(base+"../note.txt", "", 404)
	get(base+"media/1.mp3", "", 404)
	get(base+"demo/01.mp3", "", 404)
	get(base[:len(base)-14]+"catalog.js", "", 404)
}

func TestDeclined(t *testing.T) {
	a, b := pair()
	l := panLink{wire: a, local: deviceMAC, phone: phoneMAC}
	b.Write([]byte{1, 2, 0, 4})
	err := l.transport(context.Background(), func(net.Listener, netip.Addr, time.Duration) error { t.Error("unexpected server"); return nil })
	if err == nil || errors.Is(err, io.EOF) {
		t.Fatal("declined PAN was accepted")
	}
}

func TestPhoneOnly(t *testing.T) {
	a, err := openAlbum("docs/demo")
	if err != nil {
		t.Fatal(err)
	}
	defer a.root.Close()
	req := httptest.NewRequest("GET", a.token+"catalog.js", nil)
	req.RemoteAddr = "172.20.10.7:5000"
	rec := httptest.NewRecorder()
	a.handler(netip.AddrFrom4(router)).ServeHTTP(rec, req)
	if rec.Code != 404 {
		t.Fatal("wrong peer accepted")
	}
}

// A failed live PAN session must return to a usable recovery screen.
// Exercise two different phones and a retry on a single loaded library.
func TestLiveReconnect(t *testing.T) {
	t.Setenv("COMPAS_APP_DATA", t.TempDir())
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	keys := make(chan key, 4)
	screens := make(chan screen, 40)
	links := make(chan *panLink, 1)
	done := make(chan error, 1)
	other := mac{2, 0, 0, 0, 0, 4}
	var scans int
	p := panel{input: keys, library: func() (*album, error) { scans++; return openAlbum("docs/demo") },
		display: func(s screen) error {
			if !s.waiting() || s.beat == 0 {
				screens <- s
			}
			return nil
		},
		phones: func(context.Context) ([]pairedDevice, error) {
			return []pairedDevice{{name: "First", peer: phoneMAC}, {name: "Second", peer: other}}, nil
		},
		dial: func(_ context.Context, to mac) (*panLink, error) {
			a, b := pair()
			links <- &panLink{wire: b, local: to, phone: deviceMAC}
			return &panLink{wire: a, local: deviceMAC, phone: to}, nil
		}}
	go func() { done <- p.run(ctx) }()
	wait := func() screen {
		t.Helper()
		select {
		case s := <-screens:
			return s
		case <-ctx.Done():
			t.Fatal("screen timed out")
			return screen{}
		}
	}
	if wait().title != reading.title || wait().title != finding.title || wait().title != "First" {
		t.Fatal("initial page")
	}
	var first string
	for i := 0; i < 3; i++ {
		if i == 2 {
			keys <- backToPhones
			if wait().title != "First" {
				t.Fatal("selection lost")
			}
			keys <- next
			if wait().title != "Second" {
				t.Fatal("wrong selection")
			}
		}
		keys <- confirm
		if wait().kind != dialing {
			t.Fatal("not connecting")
		}
		var peer *panLink
		select {
		case peer = <-links:
		case <-ctx.Done():
			t.Fatal("no new link")
		}
		var phone xnet.StackAsync
		if err := phone.Reset(xnet.StackConfig{HardwareAddress: peer.local, Hostname: "phone", StaticAddress4: router, RandSeed: 5, MTU: 1500, MaxActiveTCPPorts: 16, MaxActiveUDPPorts: 1, AcceptIPv4Broadcast: true}); err != nil {
			t.Fatal(err)
		}
		phone.SetGatewayHardwareAddr(deviceMAC)
		dhcp := new(dhcpv4.Server)
		if e := dhcp.Configure(dhcpv4.ServerConfig{ServerAddr: router, Gateway: router, Subnet: ipv4.PrefixFrom(router, 28), LeaseSeconds: 3600}); e != nil {
			t.Fatal(e)
		}
		if e := phone.RegisterUDP4(dhcp, [4]byte{}, dhcpv4.DefaultClientPort); e != nil {
			t.Fatal(e)
		}
		var req [16]byte
		if n, e := peer.wire.Read(req[:]); e != nil || n != 7 {
			t.Fatal("no PAN setup", e)
		}
		peer.wire.Write([]byte{1, 2, 0, 0})
		sessionCtx, stop := context.WithCancel(ctx)
		go peer.recv(&phone)
		go peer.transmit(sessionCtx, &phone)
		s := wait()
		if s.url == "" {
			stop()
			t.Fatal("no QR", s.title)
		}
		if i == 0 {
			first = s.url
		}
		if (s.url == first) != (i < 2) {
			stop()
			t.Fatal("wrong saved link across phones")
		}
		peer.wire.Close()
		stop()
		if issue := wait(); issue.title != disconnected.title || issue.kind != reconnect || issue.command != confirm {
			t.Fatal("missing retry after loss", issue.title)
		}
	}
	keys <- quit
	if err := <-done; err != nil || ctx.Err() != nil || scans != 1 {
		t.Fatal("library rescanned or session timed out")
	}
}

// Exit while the phone is paused with a full receive window. No more
// acknowledgements will arrive after Bluetooth disconnects.
func TestExitDuringStreaming(t *testing.T) {
	dir := t.TempDir()
	blob, err := os.ReadFile("docs/demo/01.mp3")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "Track.mp3"), blob, 0600); err != nil {
		t.Fatal(err)
	}
	tr, base, stop := session(t, dir)
	client := http.Client{Transport: tr, Timeout: 10 * time.Second}
	res, err := client.Get(base + "media/0.mp3")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK || res.ContentLength < 256*1024 {
		t.Fatal("expected a large response")
	}
	stop()
}
