package main

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"testing"
)

func TestSavedLaunchIsSeparateFromLibrary(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Private song XYZ.mp3"), []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	a, err := openAlbum(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer a.root.Close()
	a.home = remembered(t.TempDir(), phoneMAC)
	a.token = a.home.path
	a.playerName = "compás <HiBy>"
	h := a.handler(netip.MustParseAddr("192.0.2.1"))
	get := func(name, addr, enc string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "http://"+a.home.host+":8090"+a.token+name, nil)
		r.RemoteAddr = addr + ":50421"
		r.Header.Set("Accept-Encoding", enc)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	first := get("", "192.0.2.1", "")
	if first.Code != 200 || first.Header().Get("Cache-Control") != "private, max-age=31536000, immutable" {
		t.Fatal("missing private offline interface")
	}
	for _, s := range []string{a.token, a.home.host, a.revision, "Private song XYZ", a.playerName, "window.library = {"} {
		if bytes.Contains(first.Body.Bytes(), []byte(s)) {
			t.Fatalf("private data in offline interface")
		}
	}
	for _, s := range []string{"library.json", "linkHelp", "apple-touch-icon", "data:image/png;base64", "player.js"} {
		if !bytes.Contains(first.Body.Bytes(), []byte(s)) {
			t.Fatal("incomplete launch page", s)
		}
	}
	for _, item := range []string{"songfrog.png", "frog.png"} {
		raw, err := frontend.ReadFile("docs/" + item)
		if err != nil || !bytes.Contains(first.Body.Bytes(), []byte(base64.StdEncoding.EncodeToString(raw))) {
			t.Fatal("damaged launch asset", item)
		}
	}
	for _, enc := range []string{"", "gzip"} {
		w := get("library.json", "192.0.2.1", enc)
		if w.Code != 200 || w.Header().Get("Cache-Control") != "private, no-store" || w.Header().Get("Content-Type") != "application/json" || w.Header().Get("X-SongFrog-Player") != url.PathEscape(a.playerName) || w.Header().Get("X-SongFrog-UI") != uiRevision {
			t.Fatal("wrong library headers", w.Header())
		}
		var in io.Reader = w.Body
		if enc != "" {
			z, e := gzip.NewReader(in)
			if e != nil {
				t.Fatal(e)
			}
			defer z.Close()
			in = z
		}
		b, e := io.ReadAll(in)
		if e != nil || !json.Valid(b) || !bytes.Contains(b, []byte("Private song XYZ")) || !bytes.Contains(b, []byte(a.revision)) {
			t.Fatal("missing current library")
		}
	}
	for _, f := range []string{"", "library.json", "revision", "catalog.js", "index.html"} {
		if w := get(f, "192.0.2.99", ""); w.Code != 404 || w.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("cached or disclosed to wrong peer: %q", f)
		}
		if f != "" && get(f, "192.0.2.1", "").Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("cached private endpoint: %q", f)
		}
	}
}
