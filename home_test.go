package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/soypat/lneto/dns"
	"github.com/soypat/lneto/dns/mdns"
	"github.com/soypat/lneto/x/xnet"
)

func TestHomescreen(t *testing.T) {
	dir := t.TempDir()
	b := remembered(dir, phoneMAC)
	if b == nil {
		t.Fatal("no link")
	}
	addr := [4]byte{172, 20, 10, 4}
	b.rememberIP(addr)
	c := remembered(dir, phoneMAC)
	if b.host != c.host || b.path != c.path || b.probe == c.probe || c.requested != addr {
		t.Fatal("home did not survive restart")
	}
	if other := remembered(dir, mac{4}); other.path == b.path || other.host == b.host || other.requested == addr {
		t.Fatal("shared phone link")
	}
	if remembered("", phoneMAC) != nil {
		t.Fatal("expected temporary link")
	}
	b.direct = "172.20.10.4:8090"
	a := album{home: b, token: b.path, page: buildPage([]byte("window.library = {};"))}
	h := a.handler(netip.AddrFrom4(router))
	get := func(host, path, origin string, want int) string {
		t.Helper()
		r := httptest.NewRequest("GET", "http://"+host+path, nil)
		r.RemoteAddr = "172.20.10.1:58100"
		r.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("unexpected response %d", w.Code)
		}
		return w.Body.String()
	}
	alias := b.host + ":8090"
	if !strings.Contains(get(b.direct, b.path+"open", "", 200), b.probe) {
		t.Fatal("no handoff")
	}
	if get(alias, "/.well-known/songfrog", "http://"+b.direct, 200) != b.probe {
		t.Fatal("identity")
	}
	get(alias, "/.well-known/songfrog", "http://other", 404)
	get("unrelated.example", b.path, "", 404)
	get(b.direct, "/catalog.js", "", 404)
	for _, host := range []string{alias, b.direct} {
		if !strings.Contains(get(host, b.path, "", 200), "apple-touch-icon") {
			t.Fatal("missing home icon")
		}
		get(host, b.path+"app-icon.png", "", 200)
		get(host, b.path+"manifest.webmanifest", "", 200)
	}
	bad := t.TempDir()
	if e := os.Symlink(filepath.Join(dir, "songfrog-home-v1"), filepath.Join(bad, "songfrog-home-v1")); e != nil {
		t.Fatal(e)
	}
	if remembered(bad, phoneMAC) != nil {
		t.Fatal("invalid seed")
	}
}

func TestLocalName(t *testing.T) {
	// Confirm a real multicast question and answer on two isolated PAN stacks.
	b := remembered(t.TempDir(), phoneMAC)
	for _, addr := range [][4]byte{{172, 20, 10, 2}, {172, 20, 10, 6}} {
		var src, dst xnet.StackAsync
		for i, s := range []*xnet.StackAsync{&src, &dst} {
			if err := s.Reset(xnet.StackConfig{Hostname: "host", RandSeed: 1234, StaticAddress4: [][4]byte{router, addr}[i],
				HardwareAddress: []mac{phoneMAC, deviceMAC}[i], MTU: 1500, MaxActiveUDPPorts: 2, AcceptMulticast: true}); err != nil {
				t.Fatal(err)
			}
			s.SetGatewayHardwareAddr([]mac{deviceMAC, phoneMAC}[i])
		}
		if err := b.announce(&dst, addr); err != nil {
			t.Fatal(err)
		}
		group := mdns.IPv4MulticastAddr()
		client := new(mdns.Client)
		if err := client.Configure(mdns.ClientConfig{LocalPort: mdns.Port, MulticastAddr: group[:]}); err != nil {
			t.Fatal(err)
		}
		if err := client.StartResolve(mdns.ResolveConfig{Questions: []dns.Question{{Name: dns.MustNewName(b.host), Type: dns.TypeA, Class: dns.ClassINET}}, MaxResponseAnswers: 4}); err != nil {
			t.Fatal(err)
		}
		if err := src.RegisterUDP4(client, group, mdns.Port); err != nil {
			t.Fatal(err)
		}
		exchange := func(a, z *xnet.StackAsync, local, remote mac) {
			t.Helper()
			var in, out [1600]byte
			n, e := a.EgressEthernet(in[1:])
			if e != nil || n < 42 {
				t.Fatal("empty DNS packet", n, e)
			}
			l := panLink{local: local, phone: remote}
			n, e = l.decode(in[:n+1], out[:])
			if e != nil || n < 42 {
				t.Fatal("multicast dropped", e)
			}
			if e = z.IngressEthernet(out[:n]); e != nil {
				t.Fatal("DNS ingress", e)
			}
		}
		exchange(&src, &dst, deviceMAC, phoneMAC)
		exchange(&dst, &src, phoneMAC, deviceMAC)
		var ans [4]dns.Resource
		n, done, e := client.AnswersCopyTo(ans[:])
		if e != nil || !done || n != 1 || !strings.Contains(string(ans[0].RawData()), string(addr[:])) {
			t.Fatal("DNS response", n, done, e)
		}
	}
}

func TestLaunchTwice(t *testing.T) {
	t.Setenv("COMPAS_APP_DATA", t.TempDir())
	var previous string
	for i := 0; i < 2; i++ {
		tr, address, stop := session(t, "docs/demo")
		func() {
			defer stop()
			if !strings.HasSuffix(address, "/open") || i > 0 && address != previous {
				t.Fatal("unusable bookmark")
			}
			previous = address
			c := http.Client{Transport: tr, Timeout: 6 * time.Second}
			for _, p := range []string{"open", "open.js", "", "manifest.webmanifest", "revision", "catalog.js"} {
				r, e := c.Get(strings.TrimSuffix(address, "open") + p)
				if e != nil {
					t.Fatal(e)
				}
				raw, e := io.ReadAll(r.Body)
				r.Body.Close()
				if e != nil || r.StatusCode != 200 || len(raw) == 0 {
					t.Fatal(p, r.StatusCode, e)
				}
			}
		}()
	}
}
