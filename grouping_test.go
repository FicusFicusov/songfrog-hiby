package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/jpeg"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func creditFile(tags ...string) []byte {
	raw := taggedTrack("Example")
	var b bytes.Buffer
	binary.Write(&b, binary.LittleEndian, uint32(0))
	binary.Write(&b, binary.LittleEndian, uint32(len(tags)))
	for _, v := range tags {
		binary.Write(&b, binary.LittleEndian, uint32(len(v)))
		b.WriteString(v)
	}
	h := binary.BigEndian.AppendUint32(raw[:42:42], 0x84000000|uint32(b.Len()))
	return append(append(h, b.Bytes()...), 0xff, 0xf8, 0, 1)
}

func TestGuestsRemainInAlbum(t *testing.T) {
	dir := t.TempDir()
	data := t.TempDir()
	t.Setenv("COMPAS_APP_DATA", data)
	writeFixture(t, dir, ".apps/songfrog/library-mode.txt", "all-music-v1")
	credits := []string{"Waves feat. River", "Waves", "Waves & Surf", "Waves, Lily", "Waves/Fern"}
	for i, credit := range credits {
		artist := credit
		if i == 3 {
			artist = "Waves"
		}
		n := string(rune('1' + i))
		writeFixture(t, dir, "X/"+n+".flac", string(creditFile("ALBUM=One", "ARTIST="+artist, "ALBUMARTIST="+credit, "TRACKNUMBER="+n)))
	}
	a, r, tracks := artLibrary(t, dir)
	if len(r) != 1 || r[0].Artist != "Waves" || len(tracks) != len(credits) || !r[0].Embed {
		t.Fatal("album not assembled")
	}
	for i, tr := range tracks {
		if tr.Group != 0 || tr.Number != i+1 || tr.Artist != credits[i] {
			t.Fatal("credit or track lost", tr)
		}
	}
	ref := a.art[r[0].Art]
	if len(ref.paths()) != len(credits) {
		t.Fatal("lost files")
	}
	for i, rel := range ref.paths() {
		if ref.fileKey(rel) != artID(flacInfo{Album: "One", GroupArtist: credits[i]}) {
			t.Fatal("merged file preflight key")
		}
	}
	var picture bytes.Buffer
	jpeg.Encode(&picture, image.NewGray(image.Rect(0, 0, 96, 96)), nil)
	preview := "songfrog-preview-" + filepath.Base(r[0].Art)
	writeFixture(t, data, preview, picture.String())
	get := func(s string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		a.handler(netip.MustParseAddr("192.0.2.1")).ServeHTTP(w, httptest.NewRequest("GET", a.token+r[0].Art+s, nil))
		return w
	}
	if w := get("?suggestion=1"); w.Code != 404 {
		t.Fatal("no missing record")
	}
	if w := get(""); w.Code != 204 || w.Header().Get("X-SongFrog-Suggestion") != "1" {
		t.Fatal("suggestion not advertised")
	}
	if w := get("?suggestion=1"); w.Code != 200 || !bytes.Equal(w.Body.Bytes(), picture.Bytes()) || w.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatal("wrong preview")
	}
	w := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "http://player"+a.token+r[0].Art, bytes.NewReader(picture.Bytes()))
	req.Header.Set("X-SongFrog", "1")
	req.Header.Set("Origin", "http://player")
	req.Header.Set("Content-Type", "image/jpeg")
	req.Header.Set("X-SongFrog-Action", "embed-flac")
	a.handler(netip.MustParseAddr("192.0.2.1")).ServeHTTP(w, req)
	if w.Code != 200 {
		t.Fatal("guest edit rejected", w.Code)
	}
	_, after, again := artLibrary(t, dir)
	if len(after) != 1 || after[0].ID != r[0].ID || after[0].Art == r[0].Art || len(again) != len(tracks) {
		t.Fatal("unstable identity after art change")
	}
	for i, v := range again {
		if v.ID != tracks[i].ID || v.Artist != tracks[i].Artist {
			t.Fatal("song or credits lost")
		}
	}
}

func TestAvoidFalseGuestMerges(t *testing.T) {
	for _, v := range []struct{ credit, album, year, number, folder string }{
		{"Other", "One", "2025", "2", "A"}, {"Blue Sky", "One", "2025", "2", "A"},
		{"Blue & Red", "Other", "2025", "2", "A"}, {"Blue feat. Red", "One", "2024", "2", "A"},
		{"Blue & Red", "One", "2025", "1", "A"}, {"Blue, Red", "One", "2025", "2", "B"},
	} {
		dir := t.TempDir()
		writeFixture(t, dir, ".apps/songfrog/library-mode.txt", "all-music-v1")
		writeFixture(t, dir, "A/1.flac", string(creditFile("ALBUM=One", "ARTIST=Blue", "DATE=2025", "TRACKNUMBER=1")))
		writeFixture(t, dir, v.folder+"/2.flac", string(creditFile("ALBUM="+v.album, "ARTIST="+v.credit, "DATE="+v.year, "TRACKNUMBER="+v.number)))
		_, r, _ := artLibrary(t, dir)
		if len(r) != 2 {
			t.Fatal("unrelated releases combined", v)
		}
	}
}
func TestDateOrderSurvivesWeek(t *testing.T) {
	dir := t.TempDir()
	now := time.Unix(1712000000, 0)
	records := []record{{ID: "a"}}
	arrivals(dir, records, now)
	records = append(records, record{ID: "b"})
	arrivals(dir, records, now.Add(time.Hour))
	arrivals(dir, records, now.Add(12*24*time.Hour))
	if records[0].Added != 0 || records[1].Added != 0 || records[1].FirstSeen != now.Add(time.Hour).Unix() {
		t.Fatal("date sort lost or changed the weekly shelf")
	}
	if _, e := os.Stat(filepath.Join(dir, "songfrog-albums-v1.json")); e != nil {
		t.Fatal(e)
	}
}
