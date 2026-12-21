package main

import (
	"bytes"
	"context"
	"fmt"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

// Synthetic raw data block with the same ID_FIL suffix as the pinned encoder.
// Keep the prefix opaque to exercise every possible element alignment.
func transportFixture(body string) []byte {
	bits := body + "111"
	b := make([]byte, 7+(len(bits)+7)/8)
	n := len(b)
	copy(b, []byte{0xff, 0xf1, 0x4c, 0x80 | byte(n>>11), byte(n >> 3), byte(n<<5) | 31, 0xfc})
	for i, c := range bits {
		if c == '1' {
			b[7+i/8] |= 0x80 >> uint(i%8)
		}
	}
	return b
}

func TestTransportFillSuffix(t *testing.T) {
	fill := func(n int) string { return fmt.Sprintf("1101111%08b00010000", n-14) + strings.Repeat("10100101", n-1) }
	for i := 0; i < 8; i++ {
		prefix := strings.Repeat("01100011", 10) + strings.Repeat("0", i)
		want := transportFixture(prefix)
		for _, suffix := range []string{fill(14), fill(269), fill(55) + fill(269), fill(269) + fill(14)} {
			in := transportFixture(prefix + suffix)
			in[5] &= 0xe0
			in[6] = 0
			orig := bytes.Clone(in)
			got := appendTransportFrame([]byte{42}, in)
			if got[0] != 42 || !bytes.Equal(got[1:], want) || !bytes.Equal(in, orig) || !bytes.Equal(appendTransportFrame(nil, got[1:]), want) {
				t.Fatalf("bad frame at offset %d, suffix length %d", i, len(suffix))
			}
		}
		for _, damaged := range []string{strings.Replace(fill(35), "10100101", "11100001", 1), fill(38) + "000", fill(99)[8:], fill(22)[:15] + fill(21)[15:]} {
			in := transportFixture(prefix + damaged)
			if !bytes.Equal(appendTransportFrame(nil, in), in) {
				t.Fatalf("removed unrecognized data at offset %d", i)
			}
		}
		for _, k := range []int{1, 4, 6} {
			in := transportFixture(prefix + fill(20))
			in[k] ^= 1
			if !bytes.Equal(appendTransportFrame(nil, in), in) {
				t.Fatalf("accepted bad header byte %d", k)
			}
		}
	}
}

func TestSeekOrderAndProgress(t *testing.T) {
	var p playback
	defer p.stop()
	const page = "0123456789abcdef."
	for _, id := range []string{page, page + "0", page + "01", page + "-1", page + "3&seek=1", page + "9999999999999", "bad.2"} {
		if p.selectStream(id, true) != nil {
			t.Fatal("accepted invalid selection", id)
		}
	}
	old := p.selectStream(page+"1", true)
	w := audioWriter{httptest.NewRecorder(), old}
	if n, err := w.Write(make([]byte, 20000)); n != 20000 || err != nil {
		t.Fatal(n, err)
	}
	rec := httptest.NewRecorder()
	p.progress(rec, old.id)
	if rec.Body.String() != "20000" {
		t.Fatal("progress", rec.Body.String())
	}
	// An out-of-order second seek must not interrupt the third.
	current := p.selectStream(page+"3", true)
	if current == nil || old.ctx.Err() != context.Canceled || p.selectStream(page+"2", true) != nil || p.selectStream(page+"4", false) != nil || p.selectStream(page+"3", false) != current || current.ctx.Err() != nil {
		t.Fatal("stale selection took over")
	}
	if n, err := w.Write([]byte("late")); n != 0 || err != context.Canceled {
		t.Fatal(n, err)
	}
	rec = httptest.NewRecorder()
	p.progress(rec, old.id)
	if rec.Code != 410 {
		t.Fatal(rec.Code)
	}
	if p.selectStream("ffffffffffffffff.1", true) == nil || current.ctx.Err() != context.Canceled {
		t.Fatal("new page could not take over")
	}
}

func TestPlaybackProbeAndFallback(t *testing.T) {
	a := album{aac: &converter{}, streams: map[string]streamFormat{"media/0.flac": {rate: 48000, input: 48000, frames: 301, samples: 301 * 1024}}}
	defer a.aac.playback.stop()
	get := func(method, path string, tag string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(method, "/"+path+"?play="+tag, nil)
		if path == "play.aac" {
			r.Header.Set("Range", "bytes=0-1")
		}
		a.stream(w, r, "stream/0/at/12/"+path)
		return w
	}
	const one = "abcdef1234567890.1"
	const two = "abcdef1234567890.2"
	w := get("GET", "play.aac", one)
	if w.Code != 206 || w.Header().Get("Content-Range") != "bytes 0-1/*" || !bytes.Equal(w.Body.Bytes(), []byte{0xff, 0xf1}) {
		t.Fatal(w.Result().Status, w.Body.Bytes())
	}
	head := get("HEAD", "index.m3u8", two)
	if get("GET", "play.aac", one).Code != 206 {
		t.Fatal("HEAD canceled live audio")
	}
	playlist := get("GET", "index.m3u8", two)
	if playlist.Code != 200 || strings.Count(playlist.Body.String(), ".aac?play="+two+"\n") != 4 || head.Header().Get("Content-Length") != strconv.Itoa(playlist.Body.Len()) {
		t.Fatal(playlist.Body.String())
	}
	for _, path := range []string{"play.aac", "index.m3u8", "1.aac"} {
		if got := get("GET", path, one); got.Code != 410 {
			t.Fatal(path, got.Code)
		}
	}
}
