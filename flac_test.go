package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"testing"
)

func sampleTags() []byte {
	var fields bytes.Buffer
	stringField := func(s string) {
		binary.Write(&fields, binary.LittleEndian, uint32(len(s)))
		fields.WriteString(s)
	}
	stringField("demo")
	binary.Write(&fields, binary.LittleEndian, uint32(3))
	stringField("artist=A & B")
	stringField("TITLE=Café 樹")
	stringField("secret=private")
	body := append([]byte("fLaC"), []byte{0, 0, 0, 34}...)
	body = append(body, make([]byte, 34)...)
	body = append(body, 6, 1, 0, 0)
	body = append(body, make([]byte, 65536)...)
	body = append(body, 132, 0, 0, byte(fields.Len()))
	return append(body, fields.Bytes()...)
}

func TestFLAC(t *testing.T) {
	raw := sampleTags()
	got := readFLAC(bytes.NewReader(raw))
	if got.Artist != "A & B" || got.Title != "Café 樹" {
		t.Fatal(got)
	}
	for _, n := range []int{0, 4, 8, 14, 55, 65570, len(raw) - 1} {
		if readFLAC(bytes.NewReader(raw[:n])) != (flacInfo{}) {
			t.Fatal("incomplete block", n)
		}
	}
	if comments([]byte{255, 255, 255, 255, 1, 2, 3, 4}) != (flacInfo{}) {
		t.Fatal("invalid vendor size")
	}
	dir := t.TempDir()
	for _, name := range []string{"01.mp3", "02.FLAC", ".hidden.flac", "03.wav"} {
		if err := os.WriteFile(filepath.Join(dir, name), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	a, err := openAlbum(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer a.root.Close()
	req := httptest.NewRequest("GET", a.token+"tags.ndjson", nil)
	req.RemoteAddr = "172.20.10.1:9000"
	w := httptest.NewRecorder()
	h := a.handler(netip.AddrFrom4(router))
	h.ServeHTTP(w, req)
	if w.Code != 200 || bytes.Contains(w.Body.Bytes(), []byte("private")) || bytes.Count(w.Body.Bytes(), []byte("\n")) != 1 {
		t.Fatal("unexpected metadata")
	}
	var tag flacInfo
	if json.Unmarshal(w.Body.Bytes(), &tag) != nil || tag.Index != 1 || tag.Title != got.Title || tag.Artist != got.Artist {
		t.Fatal("wrong tag or track")
	}
	req.RemoteAddr = "172.20.10.3:9000"
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != 404 {
		t.Fatal("wrong client")
	}
}

func TestListenFLAC(t *testing.T) {
	prefix := sampleTags()[:42]
	audio := bytes.Repeat([]byte{0xff, 0xf8, 2, 3}, 10000)
	picture := append([]byte{6, 1, 0, 1}, make([]byte, 65537)...)
	tags := []byte{4, 0, 0, 8, 0, 0, 0, 0, 0, 0, 0, 0}
	for _, end := range []bool{true, false} {
		last := func(block []byte) []byte { b := bytes.Clone(block); b[0] |= 128; return b }
		parts := [][]byte{picture, last(tags)}
		if end {
			parts = [][]byte{tags, last(picture)}
		}
		file := bytes.Join([][]byte{prefix, parts[0], parts[1], audio}, nil)
		expected := bytes.Join([][]byte{prefix, last(tags), audio}, nil)
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "Test.flac"), file, 0600); err != nil {
			t.Fatal(err)
		}
		a, err := openAlbum(dir)
		if err != nil {
			t.Fatal(err)
		}
		defer a.root.Close()
		h := a.handler(netip.AddrFrom4(router))
		for _, test := range []struct {
			query, part string
			code        int
			want        []byte
		}{
			{"", "", 200, file}, {"?listen=1", "", 200, expected}, {"?listen=1", "bytes=0-1", 206, expected[:2]},
			{"?listen=1", "bytes=38-66", 206, expected[38:67]}, {"?listen=1", "bytes=42-42", 206, expected[42:43]},
			{"?listen=1", "bytes=-600", 206, expected[len(expected)-600:]},
		} {
			req := httptest.NewRequest("GET", a.token+"media/0.flac"+test.query, nil)
			req.RemoteAddr = "172.20.10.1:9000"
			req.Header.Set("Range", test.part)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			if w.Code != test.code || !bytes.Equal(w.Body.Bytes(), test.want) {
				t.Fatal("mismatched FLAC stream", end, test.part, w.Code, w.Body.Len())
			}
		}
	}
}
