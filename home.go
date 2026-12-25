package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"

	"github.com/soypat/lneto/dns"
	"github.com/soypat/lneto/dns/mdns"
	"github.com/soypat/lneto/x/xnet"
)

// A bookmark belongs to one installation and one paired phone. Keep the
// seed in private Compas app data, outside every selectable music folder.
// Direct connections require a stable address. Only the legacy command-line
// transport allows a temporary URL when no data directory is available.
type bookmark struct {
	host, path, probe, direct, hint string
	requested                       [4]byte
}

func remembered(dir string, peer mac) *bookmark {
	if !filepath.IsAbs(dir) {
		return nil
	}
	info, e := os.Lstat(dir)
	if e != nil || !info.IsDir() {
		return nil
	}
	name := filepath.Join(dir, "songfrog-home-v1")
	var seed [32]byte
	st, e := os.Lstat(name)
	if os.IsNotExist(e) {
		rand.Read(seed[:])
		out, e := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if e != nil {
			return nil
		}
		_, e = out.Write(seed[:])
		if e == nil {
			e = out.Sync()
		}
		if out.Close() != nil || e != nil {
			return nil
		}
	} else if e == nil && st.Mode().IsRegular() && st.Size() == int64(len(seed)) {
		in, e := os.Open(name)
		if e != nil {
			return nil
		}
		_, e = io.ReadFull(in, seed[:])
		in.Close()
		if e != nil || seed == [32]byte{} {
			return nil
		}
	} else {
		return nil
	}
	sum := hmac.New(sha256.New, seed[:])
	sum.Write(peer[:])
	key := sum.Sum(nil)
	tag := hex.EncodeToString(key[16:21])
	var check [16]byte
	rand.Read(check[:])
	b := &bookmark{
		host:  "songfrog-" + tag + ".local",
		path:  "/" + strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(key[:16])) + "/",
		probe: hex.EncodeToString(check[:]), hint: filepath.Join(dir, "songfrog-ip-"+tag),
	}
	if f, e := os.Lstat(b.hint); e == nil && f.Mode().IsRegular() && f.Size() == 4 {
		raw, e := os.ReadFile(b.hint)
		if e == nil && len(raw) == 4 && netip.AddrFrom4([4]byte(raw)).IsPrivate() {
			b.requested = [4]byte(raw)
		}
	}
	return b
}

// Ask DHCP for the previous assignment. Never claim it unless the phone
// grants it again. A changed address only updates this four-byte hint.
func (b *bookmark) rememberIP(addr [4]byte) {
	if b.hint == "" || b.requested == addr || !netip.AddrFrom4(addr).IsPrivate() {
		return
	}
	if st, e := os.Lstat(b.hint); !os.IsNotExist(e) && (e != nil || !st.Mode().IsRegular() || st.Size() != 4) {
		return
	}
	tmp, e := os.CreateTemp(filepath.Dir(b.hint), ".ip-")
	if e != nil {
		return
	}
	defer os.Remove(tmp.Name())
	_, e = tmp.Write(addr[:])
	if tmp.Close() == nil && e == nil {
		_ = os.Rename(tmp.Name(), b.hint)
	}
}

func (b *bookmark) announce(stack *xnet.StackAsync, ip [4]byte) error {
	group := mdns.IPv4MulticastAddr()
	c := new(mdns.Client)
	service := mdns.Service{Host: dns.MustNewName(b.host), Addr: ip[:], TTL: 20, Port: port,
		Name: dns.MustNewName(strings.TrimSuffix(b.host, ".local") + "._http._tcp.local")}
	if e := c.Configure(mdns.ClientConfig{LocalPort: mdns.Port, MulticastAddr: group[:], Services: []mdns.Service{service}}); e != nil {
		return e
	}
	return stack.RegisterUDP4(c, group, mdns.Port)
}

// Only the initial QR uses this landing page. Test Bonjour with a public,
// per-session marker before sending the private path to the new origin.
// A Home Screen icon opens the final address directly on subsequent visits.
func (b *bookmark) landing(w http.ResponseWriter, r *http.Request) bool {
	if b == nil {
		return false
	}
	alias := fmt.Sprintf("%s:%d", b.host, port)
	if !strings.EqualFold(r.Host, alias) && r.Host != b.direct {
		http.NotFound(w, r)
		return true
	}
	if r.Method != "GET" && r.Method != "HEAD" {
		return false
	}
	if r.URL.Path == "/.well-known/songfrog" {
		if !strings.EqualFold(r.Host, alias) || r.Header.Get("Origin") != "http://"+b.direct {
			http.NotFound(w, r)
			return true
		}
		w.Header().Set("Access-Control-Allow-Origin", "http://"+b.direct)
		w.Header().Set("Content-Type", "text/plain")
		io.WriteString(w, b.probe)
		return true
	}
	if r.URL.Path != b.path+"open" {
		return false
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; connect-src http://"+alias+"; base-uri 'none'; frame-ancestors 'none'")
	fmt.Fprintf(w, `<!doctype html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1,viewport-fit=cover"><meta name="referrer" content="no-referrer"><title>SongFrog</title><link rel="stylesheet" href="style.css"><main class="opening"><img src="frog.png" width="64" height="64" alt=""><h1>SongFrog</h1><a href="./">Open your library</a></main><script src="open.js" data-host="%s" data-check="%s"></script></html>`, alias, b.probe)
	return true
}

// Persist only an opaque installation-specific host, never the private
// path or hardware address. Older cards may have a single DHCP hint.
const selectedFile = "songfrog-selected-v1"

func previousPhone(dir string, phones []pairedDevice) int {
	if !filepath.IsAbs(dir) {
		return -1
	}
	seed, err := os.Lstat(filepath.Join(dir, "songfrog-home-v1"))
	if err != nil || !seed.Mode().IsRegular() || seed.Size() != 32 {
		return -1
	}
	name := filepath.Join(dir, selectedFile)
	st, err := os.Lstat(name)
	var saved string
	if err == nil {
		if !st.Mode().IsRegular() || st.Size() != int64(len("songfrog-0123456789.local")) {
			return -1
		}
		raw, e := os.ReadFile(name)
		if e != nil {
			return -1
		}
		saved = string(raw)
	} else if !os.IsNotExist(err) {
		return -1
	}
	selected := -1
	for i, d := range phones {
		b := remembered(dir, d.peer)
		if b == nil {
			return -1
		}
		if saved == b.host || (saved == "" && b.requested != [4]byte{}) {
			if selected >= 0 {
				return -1
			}
			selected = i
		}
	}
	return selected
}

// A failed preference write may require choosing the phone next time,
// but cannot invalidate the existing bookmark or interrupt playback.
func (b *bookmark) saveSelection(dir string) {
	if !filepath.IsAbs(dir) || b.host == "" {
		return
	}
	name := filepath.Join(dir, selectedFile)
	if st, e := os.Lstat(name); e == nil {
		if !st.Mode().IsRegular() || st.Size() > 256 {
			return
		}
		if data, err := os.ReadFile(name); err != nil || string(data) == b.host {
			return
		}
	} else if !os.IsNotExist(e) {
		return
	}
	tmp, e := os.CreateTemp(dir, ".selected-")
	if e != nil {
		return
	}
	defer os.Remove(tmp.Name())
	_, e = tmp.WriteString(b.host)
	if e == nil {
		e = tmp.Sync()
	}
	if tmp.Close() == nil && e == nil {
		_ = os.Rename(tmp.Name(), name)
	}
}
