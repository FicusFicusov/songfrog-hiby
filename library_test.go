package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/text/unicode/norm"
)

func TestCardReadOnly(t *testing.T) {
	root := t.TempDir()
	for _, d := range []string{"Album 1", ".hidden"} {
		if err := os.Mkdir(filepath.Join(root, d), 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{"Album 1/A & B - <Café>.Mp3", ".private.aac", ".hidden/Track.wav", "notes.txt"} {
		if err := os.WriteFile(filepath.Join(root, f), []byte("audio data"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	album, err := openAlbum(root)
	if err != nil {
		t.Fatal(err)
	}
	defer album.root.Close()
	// HFS+ returns decomposed accents. Compare the displayed name, leaving the path intact.
	normalized := norm.NFC.Bytes(album.index)
	if !bytes.Contains(normalized, []byte(`"viaPlayer":true`)) || len(album.files) != 1 || bytes.Contains(normalized, []byte("<Café>")) || !bytes.Contains(normalized, []byte("Café")) {
		t.Fatal("unexpected catalog")
	}
	h := album.handler(netip.AddrFrom4(router))
	request := func(method, path string, code int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, nil)
		r.RemoteAddr = "172.20.10.1:8201"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != code {
			t.Fatalf("%s returned %d, expected %d", method, w.Code, code)
		}
		return w
	}
	link := album.token + "media/0.mp3"
	w := request("HEAD", link, 200)
	if w.Body.Len() != 0 || w.Header().Get("Content-Length") != "10" || w.Header().Get("Accept-Ranges") != "bytes" {
		t.Fatal("HEAD did not describe song")
	}
	request("PUT", link, http.StatusMethodNotAllowed)
	request("GET", album.token+"media/1.aac", 404)
	request("GET", "/catalog.js", 404)
	request("GET", album.token+"../notes.txt", 404)
	request("GET", album.token+"docs/demo/01.mp3", 404)
	w = request("GET", link, 200)
	if w.Body.String() != "audio data" {
		t.Fatal("music changed")
	}
	from := filepath.Join(root, album.files["media/0.mp3"])
	if err := os.Rename(from, from+".bak"); err != nil {
		t.Fatal(err)
	}
	request("GET", link, 404)
	if err := os.Symlink(filepath.Join(root, "notes.txt"), from); err != nil {
		t.Fatal(err)
	}
	request("GET", link, 404)
	second, err := openAlbum(root)
	if err != nil {
		t.Fatal(err)
	}
	defer second.root.Close()
	if album.token == second.token {
		t.Fatal("reused session link")
	}
}
