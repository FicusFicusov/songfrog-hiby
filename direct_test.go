package main

import (
	"bytes"
	"context"

	"io"
	"net"
	"net/http"

	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/soypat/lneto/dns"
	"github.com/soypat/lneto/dns/mdns"
	"github.com/soypat/lneto/x/xnet"
)

func TestDirectTransfer(t *testing.T) {
	a, b := pair()
	ctx, stop := context.WithTimeout(context.Background(), 7*time.Second)
	defer stop()
	defer b.Close()
	l := &panLink{wire: a, local: deviceMAC, phone: phoneMAC}
	p := &panLink{wire: b, local: phoneMAC, phone: deviceMAC}
	done := make(chan error, 1)
	payload := bytes.Repeat([]byte("SongFrog"), 64000)
	catalog := &album{token: "/trial/"}
	catalog.likes.dir = t.TempDir()
	catalog.likes.allowed = map[string]bool{"song": true}
	events := catalog.handler(netip.AddrFrom4(peer4))
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/trial/music" {
			http.ServeContent(w, r, "test.bin", time.Time{}, bytes.NewReader(payload))
			return
		}
		events.ServeHTTP(w, r)
	})
	go func() {
		l.incoming = true
		l.home = remembered(catalog.likes.dir, phoneMAC)
		done <- l.transport(ctx, func(ln net.Listener, peer netip.Addr, expiry time.Duration) error {
			if peer != netip.AddrFrom4(peer4) || expiry != 0 {
				t.Error("expected a single phone and renewable lease")
			}
			srv := server(handler)
			defer srv.Close()
			return srv.Serve(ln)
		})
	}()
	if err := p.setup(); err != nil {
		t.Fatal(err)
	}
	// A terminal-only phone accepts a route-free local network. Verify each
	// packet before configuring this peer. lneto's router client rejects such leases.
	for _, step := range []byte{1, 3, 3} {
		f := discoveryFrame(step)
		copy(f[6:], phoneMAC[:])
		copy(f[70:], phoneMAC[:])
		copy(f[285:], []byte{50, 4, 192, 168, 247, 2, 255})
		f = prepareDHCP(f)
		if err := p.send(append([]byte{0}, f...)); err != nil {
			t.Fatal(err)
		}
		var buf [1600]byte
		n, e := b.Read(buf[:])
		if e != nil || n < 343 {
			t.Fatal("short DHCP", n, e)
		}
		reply := buf[1:n]
		want := byte(2)
		if step == 3 {
			want = 5
		}
		if reply[284] != want || [4]byte(reply[58:62]) != peer4 || wireChecksum(reply[14:34], 0) != 0 {
			t.Fatal("invalid response")
		}
		pseudo := append(bytes.Clone(reply[26:34]), 0, 17, reply[38], reply[39])
		if wireChecksum(append(pseudo, reply[34:]...), 0) != 0 {
			t.Fatal("invalid UDP")
		}
		mask := false
		for o := reply[282:]; o[0] != 255; o = o[2+int(o[1]):] {
			switch o[0] {
			case 1:
				mask = bytes.Equal(o[2:6], []byte{255, 255, 255, 252})
			case 53, 54, 51, 61:
			default:
				t.Fatalf("unexpected option %d", o[0])
			}
		}
		if !mask {
			t.Fatal("no subnet")
		}
	}
	var phone xnet.StackAsync
	if err := phone.Reset(xnet.StackConfig{HardwareAddress: phoneMAC, StaticAddress4: peer4, Hostname: "phone-1", RandSeed: 5, MTU: 1500, MaxActiveTCPPorts: 8, MaxActiveUDPPorts: 2, AcceptIPv4Broadcast: true}); err != nil {
		t.Fatal(err)
	}
	phone.SetGatewayHardwareAddr(mac{})
	phone.SetSubnet4(peer4, 30)
	go p.recv(&phone)
	go p.transmit(ctx, &phone)
	if phone.GatewayHardwareAddr() != (mac{}) {
		t.Fatal("client should have no gateway")
	}
	hw, err := resolveOnPhone(&phone, netip.AddrFrom4(host4))
	if err != nil || hw != deviceMAC {
		t.Fatalf("local resolution %v %v", hw, err)
	}
	client := sockets(&phone, 65535)
	// The simulated peer uses a userspace TCP stack. Once the link is
	// stopped there is no packet pump to finish Close or wake Read.
	// Bound the socket itself so a dropped packet fails this test.
	deadline, _ := ctx.Deadline()
	tr := &http.Transport{DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		dst, err := netip.ParseAddrPort(addr)
		if err != nil {
			return nil, err
		}
		s, err := client.SocketNetip(ctx, "tcp4", syscall.AF_INET, 1, netip.AddrPortFrom(netip.AddrFrom4(peer4), 0), dst)
		if err != nil {
			return nil, err
		}
		conn := s.(net.Conn)
		if err := conn.SetDeadline(deadline); err != nil {
			conn.Close()
			return nil, err
		}
		return conn, nil
	}}
	hc := &http.Client{Transport: tr, Timeout: 4 * time.Second}
	const origin = "http://192.168.247.1:8090"
	const base = origin + "/trial/"
	res, err := hc.Get(base + "music")
	if err != nil {
		t.Fatal(err)
	}
	// The web player reports visibility and listening time while it still
	// has a stream open. A control request must not evict the stream.
	for path, body := range map[string]string{
		"aptx-event": "hidden 7 24 1",
		"stats":      `{"day":"2025-01-01","batch":"000000000000000000000001","ms":{"song":7593}}`,
	} {
		req, e := http.NewRequest("POST", base+path, bytes.NewBufferString(body))
		if e != nil {
			t.Fatal(e)
		}
		req.Header.Set("Origin", origin)
		req.Header.Set("X-SongFrog", "1")
		resp, e := hc.Do(req)
		if e != nil {
			t.Fatal(path, e)
		}
		resp.Body.Close()
		if resp.StatusCode != 204 {
			t.Fatal(path, resp.StatusCode)
		}
	}
	data, err := io.ReadAll(res.Body)
	res.Body.Close()
	if err != nil || !bytes.Equal(data, payload) {
		t.Fatal(len(data), err)
	}
	// A paused browser can cancel a fetch, then open a fresh stream at
	// the first unconsumed byte over the same Bluetooth session.
	res, err = hc.Get(base + "music")
	if err != nil {
		t.Fatal(err)
	}
	const offset = 72000
	prefix := make([]byte, offset)
	_, err = io.ReadFull(res.Body, prefix)
	res.Body.Close()
	if err != nil || !bytes.Equal(prefix, payload[:offset]) {
		t.Fatal("early response", err)
	}
	req, err := http.NewRequest("GET", base+"music", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Range", "bytes=72000-")
	res, err = hc.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	data, err = io.ReadAll(res.Body)
	res.Body.Close()
	if err != nil || res.StatusCode != 206 || !bytes.Equal(data, payload[offset:]) {
		t.Fatal("resume", res.StatusCode, len(data), err)
	}
	if phone.GatewayHardwareAddr() != (mac{}) {
		t.Fatal("gateway changed")
	}
	tr.CloseIdleConnections()
	stop()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("stuck on close")
	}
}
func TestDirectRoles(t *testing.T) {
	if !matchPeer(mac{1, 2, 3, 4, 5, 6}, mac{6, 5, 4, 3, 2, 1}) || matchPeer(mac{1, 2, 3, 4, 5, 6}, mac{6, 5, 4, 3, 2, 2}) || matchPeer(mac{}, mac{}) {
		t.Fatal("peer check")
	}
	msg := []byte{1, 1, 2, 0x11, 0x16, 0x11, 0x15}
	if incomingSetup(msg) != 0 {
		t.Fatal("refused")
	}
	for i := 0; i < len(msg); i++ {
		if incomingSetup(msg[:i]) == 0 {
			t.Fatal("truncated")
		}
	}
	msg[4] = 0x15
	if incomingSetup(msg) != 1 {
		t.Fatal("non-NAP")
	}
	msg[4] = 0x16
	msg[6] = 0x16
	if incomingSetup(msg) != 2 {
		t.Fatal("non-PANU")
	}
}

func TestDirectLeaseSafety(t *testing.T) {
	packet := func(req [4]byte) []byte {
		f := discoveryFrame(3)
		copy(f[285:], []byte{50, 4, req[0], req[1], req[2], req[3], 255})
		return prepareDHCP(f)
	}
	f := packet(peer4)
	for i := 0; i < len(f); i++ {
		if directDHCP(f[:i], phoneMAC, deviceMAC) != nil {
			t.Fatal("truncated DHCP accepted")
		}
	}
	if directDHCP(f, deviceMAC, phoneMAC) != nil {
		t.Fatal("accepted another peer")
	}
	q := packet([4]byte{192, 168, 4, 3})
	if r := directDHCP(q, phoneMAC, deviceMAC); len(r) < 285 || r[284] != 6 {
		t.Fatal("did not reject invalid lease")
	}
	for _, index := range []int{14, 18, 23, 37, 43, 70, 278, 282} {
		broke := bytes.Clone(f)
		broke[index] ^= 1
		if directDHCP(broke, phoneMAC, deviceMAC) != nil {
			t.Fatalf("corrupted client packet %d", index)
		}
	}
}

func TestBookmarkAfterRoleChange(t *testing.T) {
	// Make a synthetic installation and save a URL while the PHONE provides PAN.
	dir := t.TempDir()
	first := remembered(dir, phoneMAC)
	oldIP := [4]byte{172, 20, 10, 4}
	first.rememberIP(oldIP)
	saved := first.host + ":8090"
	oldURL := "http://" + saved + first.path
	first.direct = "172.20.10.4:8090"
	// Now the PLAYER provides the PAN. Only the virtual network is used.
	a := &album{page: buildPage([]byte("window.library={};")), revision: "demo"}
	a.likes.dir = dir
	left, right := pair()
	defer right.Close()
	l := &panLink{local: deviceMAC, phone: phoneMAC, wire: left, incoming: true}
	p := &panLink{local: phoneMAC, phone: deviceMAC, wire: right}
	ctx, stop := context.WithTimeout(t.Context(), 8*time.Second)
	defer stop()
	done := make(chan error, 1)
	shown := make(chan string, 1)
	go func() {
		done <- playSession(ctx, a, phoneMAC, func(context.Context, mac) (*panLink, error) { return l, nil }, func(url string) error { shown <- url; return nil })
	}()
	if err := p.setup(); err != nil {
		t.Fatal(err)
	}

	var phone xnet.StackAsync
	if err := phone.Reset(xnet.StackConfig{HardwareAddress: phoneMAC, StaticAddress4: peer4, Hostname: "phone1", RandSeed: 11, MTU: 1500, MaxActiveTCPPorts: 8, MaxActiveUDPPorts: 2, AcceptMulticast: true}); err != nil {
		t.Fatal(err)
	}
	phone.SetGatewayHardwareAddr(mac{})
	phone.SetSubnet4(peer4, 30)
	group := mdns.IPv4MulticastAddr()
	client := new(mdns.Client)
	if err := client.Configure(mdns.ClientConfig{LocalPort: mdns.Port, MulticastAddr: group[:]}); err != nil {
		t.Fatal(err)
	}
	if err := client.StartResolve(mdns.ResolveConfig{Questions: []dns.Question{{Name: dns.MustNewName(first.host), Type: dns.TypeA, Class: dns.ClassINET}}, MaxResponseAnswers: 4}); err != nil {
		t.Fatal(err)
	}
	if err := phone.RegisterUDP4(client, group, mdns.Port); err != nil {
		t.Fatal(err)
	}
	var q [1700]byte
	n, err := phone.EgressEthernet(q[1:])
	if err != nil || n < 42 {
		t.Fatal("no question", err)
	}
	if err = p.send(q[:1+n]); err != nil {
		t.Fatal(err)
	}
	timer := time.AfterFunc(2*time.Second, func() { right.Close() })
	defer timer.Stop()
	n, err = right.Read(q[:])
	timer.Stop()
	if err != nil || n < 43 {
		t.Fatal("no mDNS reply", n, err)
	}
	var f [1600]byte
	n, err = p.decode(q[:n], f[:])
	if err != nil || n < 42 || f[22] != 255 {
		t.Fatal("bad multicast reply", n, err)
	}
	if err := phone.IngressEthernet(f[:n]); err != nil {
		t.Fatal(err)
	}
	var ans [4]dns.Resource
	nr, complete, e := client.AnswersCopyTo(ans[:])
	if e != nil || nr != 1 || !complete || !bytes.Equal(ans[0].RawData(), host4[:]) {
		t.Fatal("address not resolved", nr, complete, e)
	}
	ip := netip.AddrFrom4([4]byte(ans[0].RawData()))
	go p.recv(&phone)
	go p.transmit(ctx, &phone)
	hw, err := resolveOnPhone(&phone, ip)
	if err != nil || hw != deviceMAC {
		t.Fatal("local discovery", err)
	}
	sock := sockets(&phone, 65535)
	tr := &http.Transport{DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		if addr != saved {
			return nil, net.UnknownNetworkError(addr)
		}
		c, err := sock.SocketNetip(ctx, "tcp4", syscall.AF_INET, 1, netip.AddrPortFrom(netip.AddrFrom4(peer4), 0), netip.AddrPortFrom(ip, port))
		if err != nil {
			return nil, err
		}
		return c.(net.Conn), nil
	}}
	defer tr.CloseIdleConnections()
	h := &http.Client{Transport: tr, Timeout: 3 * time.Second}
	get := func(url string, want int, part string) {
		t.Helper()
		resp, err := h.Get(url)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil || resp.StatusCode != want || !bytes.Contains(body, []byte(part)) || resp.Request.URL.String() != url {
			t.Fatal("unexpected bookmark result", resp.StatusCode, err)
		}
	}
	select {
	case actual := <-shown:
		if actual != oldURL {
			t.Fatal("direct QR differs from saved URL")
		}
	case <-time.After(time.Second):
		t.Fatal("no QR")
	}
	get(oldURL, 200, "apple-touch-icon")
	get(oldURL+"manifest.webmanifest", 200, "start_url")
	get(oldURL+"revision", 200, "demo")
	other := remembered(dir, mac{2, 3, 4, 5, 6, 7})
	get("http://"+saved+other.path, 404, "")
	if phone.GatewayHardwareAddr() != (mac{}) || remembered(dir, phoneMAC).requested != oldIP {
		t.Fatal("changed original lease or gateway")
	}
	tr.CloseIdleConnections()
	stop()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("shutdown")
	}
}

func TestSavedChoice(t *testing.T) {
	dir := t.TempDir()
	phones := []pairedDevice{{peer: deviceMAC}, {peer: phoneMAC}}
	if previousPhone(dir, phones) != -1 {
		t.Fatal("selected without history")
	}
	if _, e := os.Stat(filepath.Join(dir, "songfrog-home-v1")); !os.IsNotExist(e) {
		t.Fatal("created a key during lookup")
	}
	first := remembered(dir, deviceMAC)
	second := remembered(dir, phoneMAC)
	second.rememberIP(router)
	if previousPhone(dir, phones) != 1 {
		t.Fatal("single returning phone")
	}
	first.rememberIP(router)
	if previousPhone(dir, phones) != -1 {
		t.Fatal("ambiguous hints")
	}
	second.saveSelection(dir)
	if previousPhone(dir, phones) != 1 || previousPhone(dir, phones[:1]) != -1 {
		t.Fatal("selected a different device")
	}
	first.saveSelection(dir)
	if previousPhone(dir, phones) != 0 {
		t.Fatal("explicit selection not respected")
	}
	if err := os.WriteFile(filepath.Join(dir, selectedFile), []byte("bad"), 0600); err != nil {
		t.Fatal(err)
	}
	if previousPhone(dir, phones) != -1 {
		t.Fatal("corrupt selection")
	}
}

func TestMissingBookmarkFailsClosed(t *testing.T) {
	for _, data := range []string{"short", strings.Repeat("\x00", 32)} {
		dir := t.TempDir()
		if e := os.WriteFile(filepath.Join(dir, "songfrog-home-v1"), []byte(data), 0600); e != nil {
			t.Fatal(e)
		}
		a, b := pair()
		album := new(album)
		album.likes.dir = dir
		err := playSession(t.Context(), album, phoneMAC, func(context.Context, mac) (*panLink, error) {
			return &panLink{wire: a, local: deviceMAC, phone: phoneMAC, incoming: true}, nil
		}, func(string) error { t.Error("rotating private address"); return nil })
		if !errors.Is(err, errBookmark) {
			t.Fatal(err)
		}
		select {
		case <-b.closed:
		default:
			t.Fatal("socket still open")
		}
	}
}

func TestAutomaticSamePhone(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("COMPAS_APP_DATA", dir)
	saved := remembered(dir, phoneMAC)
	saved.rememberIP(router)
	wantURL := "http://" + saved.host + ":8090" + saved.path
	keys := make(chan key, 4)
	frames := make(chan screen, 16)
	accept := make(chan *panLink)
	dials := make(chan mac, 8)
	ctx, cancel := context.WithTimeout(t.Context(), 7*time.Second)
	defer cancel()
	p := panel{input: keys, automatic: true, library: cardLibrary(sampleCard(t)),
		display: func(s screen) error {
			if s.beat == 0 {
				frames <- s
			}
			return nil
		},
		phones: func(context.Context) ([]pairedDevice, error) {
			return []pairedDevice{{name: "Other", peer: deviceMAC}, {name: "Work Phone", playerName: "compás", peer: phoneMAC}}, nil
		},
		dial: func(ctx context.Context, m mac) (*panLink, error) {
			dials <- m
			select {
			case l := <-accept:
				return l, nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		},
	}
	done := make(chan error, 1)
	go func() { done <- p.run(ctx) }()
	want := func(title string) screen {
		t.Helper()
		select {
		case s := <-frames:
			if s.title != title {
				t.Fatalf("got %q, want %q", s.title, title)
			}
			return s
		case <-ctx.Done():
			t.Fatal("waiting for", title)
			return screen{}
		}
	}
	nextDial := func(want mac) {
		t.Helper()
		select {
		case m := <-dials:
			if m != want {
				t.Fatal("listened for another phone")
			}
		case <-ctx.Done():
			t.Fatal("not listening")
		}
	}
	want(finding.title)
	want(reading.title)
	if s := want(connecting.title); s.phone != "Work Phone" || s.second != "select compás." || s.command != backToPhones {
		t.Fatal("wrong saved device or hint", s)
	}
	for i := 0; i < 2; i++ {
		nextDial(phoneMAC)
		a, b := pair()
		defer b.Close()
		timeout := time.AfterFunc(2*time.Second, func() { b.Close() })
		select {
		case accept <- &panLink{wire: a, local: deviceMAC, phone: phoneMAC, incoming: true}:
		case <-ctx.Done():
			t.Fatal("no listener")
		}
		phone := &panLink{wire: b, local: phoneMAC, phone: deviceMAC}
		if err := phone.setup(); err != nil {
			t.Fatal(err)
		}
		// The profile alone cannot make the saved icon accessible.
		select {
		case s := <-frames:
			t.Fatal("premature QR", s.title)
		case <-time.After(20 * time.Millisecond):
		}
		f := discoveryFrame(3)
		copy(f[6:], phoneMAC[:])
		copy(f[70:], phoneMAC[:])
		copy(f[285:], []byte{50, 4, 192, 168, 247, 2, 255})
		if err := phone.send(append([]byte{0}, prepareDHCP(f)...)); err != nil {
			t.Fatal(err)
		}
		var buf [1600]byte
		if n, e := b.Read(buf[:]); n < 343 || e != nil || buf[285] != 5 {
			t.Fatal("no lease", n, e)
		}
		if s := want("Open SongFrog"); s.url != wantURL {
			t.Fatal("URL changed")
		}
		timeout.Stop()
		b.Close()
		want(disconnected.title)
	}
	nextDial(phoneMAC)
	keys <- backToPhones
	want("Work Phone")
	keys <- pickTop
	want(connecting.title)
	nextDial(deviceMAC)
	keys <- backToPhones
	want("Other")
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("cancel did not return")
	}
}

func TestDirectCancelDuringSetup(t *testing.T) {
	for _, setup := range []bool{false, true} {
		a, b := pair()
		ctx, cancel := context.WithCancel(t.Context())
		l := &panLink{wire: a, local: deviceMAC, phone: phoneMAC, incoming: true, home: remembered(t.TempDir(), phoneMAC)}
		done := make(chan error, 1)
		go func() {
			done <- l.transport(ctx, func(net.Listener, netip.Addr, time.Duration) error { t.Error("no phone address"); return nil })
		}()
		if setup {
			p := &panLink{wire: b, local: phoneMAC, phone: deviceMAC}
			if err := p.setup(); err != nil {
				t.Fatal(err)
			}
		}
		cancel()
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Fatal("cancel stuck")
		}
		b.Close()
	}
}

// lneto v0.4.0's blocking helper removes cache entries without taking the
// stack lock. Use the synchronized async API with the simulated radio on.
func resolveOnPhone(stack *xnet.StackAsync, ip netip.Addr) (mac, error) {
	if err := stack.StartResolveHardwareAddress6(ip); err != nil {
		return mac{}, err
	}
	defer stack.DiscardResolveHardwareAddress6(ip)
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if hw, err := stack.ResultResolveHardwareAddress6(ip); err == nil {
			return hw, nil
		}
		time.Sleep(time.Millisecond)
	}
	return mac{}, context.DeadlineExceeded
}

func TestListenDuringScan(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("COMPAS_APP_DATA", dir)
	saved := remembered(dir, phoneMAC)
	saved.saveSelection(dir)
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
	defer cancel()
	listen := make(chan *endpoint, 1)
	release := make(chan struct{})
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	scanning := make(chan struct{})
	done := make(chan error, 1)
	frames := make(chan screen, 8)
	keys := make(chan key, 4)
	root := sampleCard(t)
	p := panel{automatic: true, input: keys,
		display: func(s screen) error {
			if s.url != "" || s.problem || s.kind == dialing && s.beat == 0 {
				frames <- s
			}
			return nil
		},
		library: func() (*album, error) {
			close(scanning)
			select {
			case <-release:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
			return cardLibrary(root)()
		},
		phones: func(context.Context) ([]pairedDevice, error) {
			return []pairedDevice{{name: "Phone", playerName: "compás", peer: phoneMAC}}, nil
		},
		dial: func(ctx context.Context, peer mac) (*panLink, error) {
			a, b := pair()
			select {
			case listen <- b:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
			return &panLink{wire: a, phone: peer, local: deviceMAC, incoming: true}, nil
		},
	}
	go func() { done <- p.run(ctx) }()
	select {
	case <-scanning:
	case <-ctx.Done():
		t.Fatal("scan not started")
	}
	for i := 0; i < 2; i++ {
		var wire *endpoint
		select {
		case wire = <-listen:
		case <-ctx.Done():
			t.Fatal("no listener during scan")
		}
		defer wire.Close()
		guard := time.AfterFunc(2*time.Second, func() { wire.Close() })
		phone := &panLink{wire: wire, local: phoneMAC, phone: deviceMAC}
		if err := phone.setup(); err != nil {
			t.Fatal(err)
		}
		f := discoveryFrame(3)
		copy(f[6:], phoneMAC[:])
		copy(f[70:], phoneMAC[:])
		copy(f[285:], []byte{50, 4, 192, 168, 247, 2, 255})
		if err := phone.send(append([]byte{0}, prepareDHCP(f)...)); err != nil {
			t.Fatal(err)
		}
		var response [1600]byte
		if n, err := wire.Read(response[:]); err != nil || n < 343 || response[285] != 5 {
			t.Fatal("no early DHCP", err)
		}
		guard.Stop()
		select {
		case s := <-frames:
			t.Fatal("premature ready", s.title)
		case <-time.After(25 * time.Millisecond):
		}
		if i == 0 {
			wire.Close()
			continue
		}
		close(release)
		for {
			select {
			case s := <-frames:
				if s.kind == dialing {
					if s.action != "" {
						t.Fatal("unnecessary phone picker")
					}
					continue
				}
				if s.url != "http://"+saved.host+":8090"+saved.path {
					t.Fatal("saved icon not ready")
				}
			case <-ctx.Done():
				t.Fatal("link did not survive scan")
			}
			break
		}
	}
	keys <- quit
	select {
	case e := <-done:
		if e != nil {
			t.Fatal(e)
		}
	case <-ctx.Done():
		t.Fatal("could not exit")
	}
}

func TestRequestDirectRole(t *testing.T) {
	for _, status := range []byte{0, 4} {
		a, b := pair()
		defer a.Close()
		defer b.Close()
		link := panLink{wire: a, local: deviceMAC, phone: phoneMAC}
		done := make(chan error, 1)
		go func() { done <- link.requestRoles(0x15, 0x16) }()
		var request [16]byte
		n, e := b.Read(request[:])
		if e != nil || !bytes.Equal(request[:n], []byte{1, 1, 2, 17, 21, 17, 22}) {
			t.Fatal("wrong service roles")
		}
		b.Write([]byte{1, 2, 0, status})
		if err := <-done; (err == nil) != (status == 0) {
			t.Fatal("misread PAN response")
		}
	}
}
