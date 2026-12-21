package main

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/base64"
	"io"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func TestLibraryDocument(t *testing.T) {
	dir := t.TempDir()
	// Metadata and filenames may contain HTML-like text.
	if err := os.WriteFile(filepath.Join(dir, "A - <script> & <!--.mp3"), []byte("123"), 0600); err != nil {
		t.Fatal(err)
	}
	a, err := openAlbum(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer a.root.Close()
	h := a.handler(netip.MustParseAddr("192.0.2.1"))
	get := func(method, encoding string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, a.token, nil)
		r.Header.Set("Accept-Encoding", encoding)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 200 || w.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatal("missing private player document")
		}
		if method == "GET" && w.Header().Get("Content-Length") != strconv.Itoa(w.Body.Len()) {
			t.Fatal("wrong document length")
		}
		return w
	}
	w := get("GET", "gzip;q=0")
	raw := w.Body.Bytes()
	if bytes.Contains(raw, []byte("<script defer")) || bytes.Contains(raw, []byte(`href="style.css"`)) || !bytes.Contains(raw, a.index) || !bytes.Contains(raw, []byte(`\u003cscript\u003e`)) {
		t.Fatal("incomplete or unescaped catalog")
	}
	scripts := regexp.MustCompile(`(?s)<script data-module="[^"]+">(.+?)</script>`).FindAllSubmatch(raw, -1)
	policy := w.Header().Get("Content-Security-Policy")
	if len(scripts) != 3 || !strings.Contains(policy, "; script-src 'sha256-") {
		t.Fatal("incorrect embedded scripts")
	}
	for _, s := range scripts {
		sum := sha256.Sum256(s[1])
		if !strings.Contains(policy, "'sha256-"+base64.StdEncoding.EncodeToString(sum[:])+"'") {
			t.Fatal("unapproved script")
		}
	}
	z := get("GET", "br, gzip")
	zipped, err := gzip.NewReader(z.Body)
	if err != nil {
		t.Fatal(err)
	}
	unpacked, err := io.ReadAll(zipped)
	if err != nil || !bytes.Equal(raw, unpacked) {
		t.Fatal("gzip changed the document")
	}
	zipped.Close()
	head := get("HEAD", "gzip")
	if head.Body.Len() != 0 || head.Header().Get("Content-Length") != z.Header().Get("Content-Length") {
		t.Fatal("incorrect HEAD")
	}
}

// A saved icon reuses the same origin and the same numeric cover paths
// when another album sorts ahead of the previous one.
func TestCoverAfterReindex(t *testing.T) {
	var previous []byte
	for _, cover := range []string{"frog.png", "app-icon.png"} {
		dir := t.TempDir()
		png, err := frontend.ReadFile("docs/" + cover)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(dir, "cover.png"), png, 0600); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(dir, "sample.mp3"), []byte("123"), 0600); err != nil {
			t.Fatal(err)
		}
		a, err := openAlbum(dir)
		if err != nil {
			t.Fatal(err)
		}
		a.token = "/same/"
		w := httptest.NewRecorder()
		a.handler(netip.MustParseAddr("192.0.2.1")).ServeHTTP(w, httptest.NewRequest("GET", "/same/art/0.jpg", nil))
		a.root.Close()
		if w.Code != 200 || w.Header().Get("Cache-Control") != "private, no-store" || bytes.Equal(previous, w.Body.Bytes()) {
			t.Fatal("stale artwork", w.Code)
		}
		previous = w.Body.Bytes()
	}
}

func TestSavedPageRevision(t *testing.T) {
	catalog := []byte("one song")
	saved := pageRevision(appManifest, catalog)
	if len(saved) != 24 || saved != pageRevision(appManifest, catalog) {
		t.Fatal("unstable revision")
	}
	if saved == pageRevision([]byte("next release"), catalog) || saved == pageRevision(appManifest, []byte("another song")) {
		t.Fatal("a saved tab missed an update")
	}
}
