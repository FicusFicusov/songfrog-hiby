package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"hash/fnv"
	"image"
	"image/jpeg"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func artLibrary(t *testing.T, dir string) (*album, []record, []track) {
	t.Helper()
	a, e := openCard(dir)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { a.root.Close() })
	var lib struct {
		Albums []record
		Tracks []track
	}
	if e := json.Unmarshal(bytes.TrimSuffix(bytes.TrimPrefix(a.index, []byte("window.library = ")), []byte(";")), &lib); e != nil {
		t.Fatal(e)
	}
	return a, lib.Albums, lib.Tracks
}

func TestThumbVersions(t *testing.T) {
	dir := t.TempDir()
	writeFixture(t, dir, ".apps/songfrog/library-mode.txt", "all-music-v1")
	writeFixture(t, dir, "B/song.mp3", "fixture")
	pic, _ := frontend.ReadFile("docs/app-icon.png")
	writeFixture(t, dir, "B/cover.png", string(pic))
	a, r, _ := artLibrary(t, dir)
	w := httptest.NewRecorder()
	a.handler(netip.MustParseAddr("192.0.2.1")).ServeHTTP(w, httptest.NewRequest("GET", a.token+r[0].Art, nil))
	if w.Code != 200 || !strings.Contains(w.Header().Get("Cache-Control"), "immutable") {
		t.Fatal("cache disabled")
	}
	writeFixture(t, dir, "A/song.mp3", "other")
	_, r2, _ := artLibrary(t, dir)
	if len(r2) != 2 || r2[1].Art != r[0].Art || r2[0].Art == r2[1].Art {
		t.Fatal("unstable cover keys")
	}
	writeFixture(t, dir, "B/cover.png", "changed")
	_, r3, _ := artLibrary(t, dir)
	if r3[0].Art != r2[0].Art || r3[1].Art == r2[1].Art {
		t.Fatal("incorrect invalidation")
	}
}

func taggedTrack(album string) []byte {
	body := []byte("fLaC\x00\x00\x00\x22")
	body = append(body, make([]byte, 34)...)
	var fields bytes.Buffer
	for _, s := range []string{"test", "ARTIST=Test", "ALBUM=" + album, "TITLE=Signal", "UNKNOWN=x"} {
		binary.Write(&fields, binary.LittleEndian, uint32(len(s)))
		fields.WriteString(s)
		if s == "test" {
			binary.Write(&fields, binary.LittleEndian, uint32(4))
		}
	}
	body = append(body, 132, 0, 0, byte(fields.Len()))
	body = append(body, fields.Bytes()...)
	return append(body, bytes.Repeat([]byte{0xff, 0xf8, 0, 123, 17}, 30000)...)
}
func TestVerifiedEmbed(t *testing.T) {
	dir := t.TempDir()
	writeFixture(t, dir, ".apps/songfrog/library-mode.txt", "all-music-v1")
	raw := taggedTrack("Record")
	for _, name := range []string{"A/01.flac", "A/02.flac"} {
		writeFixture(t, dir, name, string(raw))
	}
	other := taggedTrack("Other")
	writeFixture(t, dir, "A/03.flac", string(other))
	a, r, _ := artLibrary(t, dir)
	if !r[0].Embed || len(r) != 2 {
		t.Fatal("missing album grouping")
	}
	var photo bytes.Buffer
	jpeg.Encode(&photo, image.NewGray(image.Rect(0, 0, 100, 100)), nil)
	request := func(method, origin string, b []byte) int {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(method, "http://player"+a.token+r[0].Art, bytes.NewReader(b))
		req.Header.Set("X-SongFrog", "1")
		req.Header.Set("Origin", origin)
		req.Header.Set("X-SongFrog-Action", "embed-flac")
		req.Header.Set("Content-Type", "image/jpeg")
		a.handler(netip.MustParseAddr("192.0.2.1")).ServeHTTP(w, req)
		return w.Code
	}
	post := func() int { return request("POST", "http://player", photo.Bytes()) }
	if post() != 409 || request("GET", "", nil) != 204 || request("POST", "http://other", photo.Bytes()) != 404 || request("POST", "", []byte("bad")) != 400 || request("POST", "", make([]byte, 270000)) != 413 {
		t.Fatal("unsafe request accepted")
	}
	check := func(rel string) []byte {
		b, e := a.root.ReadFile(rel)
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	block, _ := pictureBlock(photo.Bytes())
	if editTrack(ctx, a.root, "A/01.flac", a.art[r[0].Art].key, block) == nil || !bytes.Equal(check("A/01.flac"), raw) {
		t.Fatal("interrupted write")
	}
	writeFixture(t, dir, "A/02.flac", "broken")
	if post() != 409 || !bytes.Equal(check("A/01.flac"), raw) {
		t.Fatal("preflight failed")
	}
	writeFixture(t, dir, "A/02.flac", string(raw))
	if status := post(); status != 200 {
		t.Fatalf("write failed %d", status)
	}
	if post() != 200 || request("GET", "", nil) != 200 {
		t.Fatal("retry or read")
	}
	for _, rel := range []string{"A/01.flac", "A/02.flac"} {
		saved := check(rel)
		if !bytes.Equal(saved[:42], raw[:42]) || !bytes.Equal(saved[len(saved)-len(raw)+42:], raw[42:]) || picture(bytes.NewReader(saved)).size == 0 || readFLAC(bytes.NewReader(saved)).Album != "Record" {
			t.Fatal("changed original bytes")
		}
		if err := editTrack(context.Background(), a.root, rel, a.art[r[0].Art].key, append(block, 0)); err == nil {
			t.Fatal("replaced existing art")
		}
	}
	if !bytes.Equal(check("A/03.flac"), other) {
		t.Fatal("wrong album")
	}
	if names, _ := os.ReadDir(filepath.Join(dir, "A")); len(names) != 3 {
		t.Fatal("temporary copy left behind")
	}
	_, r2, _ := artLibrary(t, dir)
	if r2[0].Art == r[0].Art || r2[1].Art != r[1].Art {
		t.Fatal("thumbnail not refreshed")
	}
}

func TestRatingSources(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("COMPAS_APP_DATA", t.TempDir())
	writeFixture(t, dir, ".apps/songfrog/library-mode.txt", "all-music-v1")
	put := binary.LittleEndian.PutUint32
	idx := make([]byte, 24+96*6)
	put(idx, 0x54434811)
	put(idx[8:], 6)
	names := make([]byte, 12)
	put(names, 0x54434810)
	for i, rating := range []byte{1, 2, 3, 0, 1, 2} {
		name := "Band/" + string(rune('A'+i)) + ".flac"
		writeFixture(t, dir, name, "test")
		rel := musicCard + "/" + name + "\x00"
		if i == 4 {
			rel = "/ignored/" + name + "\x00"
		}
		row := idx[24+i*96:]
		put(row[16:], uint32(len(names)))
		row[64] = rating
		if i == 5 {
			row[92] = 1
		}
		names = binary.LittleEndian.AppendUint32(names, uint32(len(rel)))
		names = binary.LittleEndian.AppendUint32(names, uint32(i))
		names = append(names, rel...)
	}
	refs := make([]byte, 56)
	put(refs, 0x54435231)
	put(refs[4:], 1)
	put(refs[8:], 2)
	put(refs[48:], 1)
	h := fnv.New32a()
	h.Write(refs[:52])
	put(refs[52:], h.Sum32())
	writeFixture(t, dir, ".compas/tagcache.gen", "2\n")
	writeFixture(t, dir, ".compas/tagcache.refs.g2", string(refs))
	writeFixture(t, dir, ".compas/database_idx.tcd.g2", string(idx))
	writeFixture(t, dir, ".compas/database_4.tcd.g1", string(names))
	a, _, tracks := artLibrary(t, dir)
	for i, v := range tracks {
		if (v.From == 2) != (i < 2) {
			t.Fatal("rating mismatch", i)
		}
	}
	id := tracks[0].ID
	a.likes.merge(tracks, map[string]uint8{id: 1})
	st, e := a.likes.read()
	if e != nil || len(st.Liked) != 2 || st.Imported[id] != 3 {
		t.Fatal("double import")
	}
	st.Liked = st.Liked[1:]
	if e := a.likes.write(st); e != nil {
		t.Fatal(e)
	}
	a.likes.merge(tracks, map[string]uint8{id: 3})
	st, _ = a.likes.read()
	if len(st.Liked) != 1 || st.Liked[0] == id {
		t.Fatal("unlike lost")
	}
	refs[52] ^= 1
	writeFixture(t, dir, ".compas/tagcache.refs.g2", string(refs))
	if highRatings(a.root) != nil {
		t.Fatal("bad checksum")
	}
}

func TestUpgradeLikes(t *testing.T) {
	dir := t.TempDir()
	writeFixture(t, dir, "songfrog-likes-v1.json", `["mine","both"]`)
	s := likeStore{dir: dir, allowed: map[string]bool{"both": true, "new": true}}
	tracks := []track{{ID: "both"}, {ID: "new"}}
	s.merge(tracks, map[string]uint8{"both": 1, "new": 2})
	st, e := s.read()
	if e != nil || strings.Join(st.Liked, ",") != "new,mine,both" {
		t.Fatal("lost manual likes")
	}
}
