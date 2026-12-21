package main

import (
	"context"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestAptxPacing(t *testing.T) {
	const rate, block = 48000, 4096
	var p aptxPacer
	start := time.Unix(100, 0)
	now := start
	for sent := uint64(0); sent < rate*600; sent += block {
		if sent == block*600 {
			now = now.Add(6 * time.Second) // a blocked radio write
		}
		due := p.deadline(now, sent, block)
		d := due.Sub(now)
		if d < 0 || d > 86*time.Millisecond || sent < 4*rate && d != 0 {
			t.Fatalf("pacing at %d: %s", sent, d)
		}
		now = due
		lead := float64(sent)/rate - now.Sub(start).Seconds()
		if lead > 9.001 || sent > rate*20 && lead < 2.99 || sent > rate*85 && lead < 8.99 {
			t.Fatalf("lead at %d: %f", sent, lead)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	p.refill = time.Now().Add(time.Hour)
	if err := p.wait(ctx, rate*30, block); err != context.Canceled {
		t.Fatal("seek didn't cancel pacing")
	}
}

func TestAptxClock(t *testing.T) {
	for _, hz := range []int{32000, 44100, 48000, 88200, 96000, 176400, 192000} {
		down := 1
		for hz/down > 48000 {
			down *= 2
		}
		for _, jump := range []int{0, 1, 8, 1688, 6501} {
			for _, left := range []uint64{1, 2, 5, 173921, uint64(hz)} {
				at := uint64(jump * 1024 * down)
				p := program{streamFormat: streamFormat{input: hz, rate: hz / down, channels: 2, samples: at + left}, jump: jump}
				span, ok := aptxRange(p)
				frames := uint64((left*48000 + uint64(hz) - 1) / uint64(hz))
				if !ok || span.offset > at || span.preroll > 2880 || span.offset*48000+span.preroll*uint64(hz) != at*48000 ||
					span.count != frames+span.preroll || span.bytes%4 != 0 || span.bytes-span.count < 92 || span.bytes-span.count > 95 {
					t.Fatalf("%d Hz, jump %d, tail %d: %+v", hz, jump, left, span)
				}
			}
		}
	}
}
func TestAptxRoute(t *testing.T) {
	const path = "media/0.flac"
	a := &album{aac: &converter{aptx: "test-only"}, streams: map[string]streamFormat{path: {input: 96000, rate: 48000, frames: 47, samples: 96000, channels: 2}}}
	const tag = "?play=0123456789abcdef."
	for _, tc := range []struct {
		route, query string
		code         int
	}{
		{"play.aptx", "", 404}, {"play.aptx", tag + "0", 404}, {"at/47/play.aptx", tag + "1", 404},
		{"play.aptx", tag + "1", 200}, {"one/at/3/play.aptx", tag + "1", 200},
		{"index.m3u8", "", 200},
	} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("HEAD", "/stream/0/"+tc.route+tc.query, nil)
		a.stream(w, r, "stream/0/"+tc.route)
		if w.Code != tc.code {
			t.Fatalf("route %q: %d", tc.route, w.Code)
		}
		if tc.code != 200 || tc.route == "index.m3u8" {
			continue
		}
		want, skip := 48000, 0
		if tc.route != "play.aptx" {
			want -= 3072
			skip = 2880
		}
		if w.Body.Len() != 0 || w.Header().Get("X-SongFrog-Frames") != strconv.Itoa(want) || w.Header().Get("X-SongFrog-Skip") != strconv.Itoa(skip) || w.Header().Get("Content-Length") != strconv.Itoa(want+skip+92) {
			t.Fatalf("wrong response %v", w.Header())
		}
	}
	a.aac.playback.selectStream("0123456789abcdef.3", true)
	w := httptest.NewRecorder()
	a.stream(w, httptest.NewRequest("GET", "/stream/0/play.aptx"+tag+"2", nil), "stream/0/play.aptx")
	if w.Code != 410 {
		t.Fatal("stale seek admitted")
	}
}

func TestAptxResume(t *testing.T) {
	for _, hz := range []int{32000, 44100, 48000, 88200, 96000, 176400, 192000} {
		down := 1
		for hz/down > 48000 {
			down *= 2
		}
		for _, frame := range []int{0, 1, 3001} {
			at := uint64(frame * 1024 * down)
			p := program{streamFormat: streamFormat{input: hz, rate: hz / down, channels: 2, samples: at + uint64(hz)*9 + 1}, jump: frame}
			full, _ := aptxRange(p)
			length := full.count - full.preroll
			for _, r := range []uint64{0, 1, 479, 480, 2881, 375734, length - 1, length, ^uint64(0)} {
				span, ok := aptxResume(p, r)
				if r >= length {
					if ok {
						t.Fatal("invalid resume accepted")
					}
					continue
				}
				if !ok || span.count-span.preroll != length-r || span.preroll >= 3360 || span.offset*48000+span.preroll*uint64(hz) != at*48000+r*uint64(hz) || span.bytes%4 != 0 || span.bytes-span.count < 92 || span.bytes-span.count > 95 {
					t.Fatalf("resume %d at %d Hz after %d: %+v", r, hz, frame, span)
				}
			}
		}
	}
}

func TestResumeRequest(t *testing.T) {
	const route = "stream/0/play.aptx"
	const id = "0123456789abcdef."
	a := &album{aac: &converter{aptx: "test-only"}, streams: map[string]streamFormat{"media/0.flac": {input: 44100, rate: 44100, channels: 2, samples: 44100, frames: 44}}}
	prev := a.aac.playback.selectStream(id+"1", true)
	for _, suffix := range []string{"-1", "48000", "0001", "48001", "3&resume=0", "18446744073709551616"} {
		w := httptest.NewRecorder()
		a.stream(w, httptest.NewRequest("GET", "/"+route+"?play="+id+"2&resume="+suffix, nil), route)
		if w.Code != 404 || prev.ctx.Err() != nil {
			t.Fatal("bad resume interrupted working stream")
		}
	}
	w := httptest.NewRecorder()
	a.stream(w, httptest.NewRequest("HEAD", "/"+route+"?play="+id+"2&resume=14701", nil), route)
	if w.Code != 200 || w.Header().Get("X-SongFrog-Frames") != "33299" || w.Header().Get("X-SongFrog-Skip") != "3181" {
		t.Fatal(w.Header())
	}
}

func TestAptxEvent(t *testing.T) {
	a := &album{token: "/test/"}
	h := a.handler(netip.MustParseAddr("192.0.2.1"))
	for _, test := range []struct {
		body, origin string
		ok           bool
	}{
		{"quota 16 50 0", "http://example.com", true},
		{"waiting 61 0 0", "http://example.com", true},
		{"resumed 61 18 1", "", true},
		{"slow 9 25 0", "", true},
		{"network 3 16 1", "", true},
		{"network 0 1 1", "https://other.example", false},
		{"network 0 1 3", "", false},
		{"quota 2 25 1\nextra", "", false},
		{strings.Repeat("x", 56), "", false},
		{"not-a-diagnostic 0 0 0", "", false},
	} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/test/aptx-event", strings.NewReader(test.body))
		r.Header.Set("X-SongFrog", "1")
		r.Header.Set("Origin", test.origin)
		h.ServeHTTP(w, r)
		if (w.Code == 204) != test.ok {
			t.Errorf("body %q got %d", test.body, w.Code)
		}
	}
}
