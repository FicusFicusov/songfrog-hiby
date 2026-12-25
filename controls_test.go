package main

import (
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"
)

func TestLongPlayOnly(t *testing.T) {
	start := time.Unix(1, 0)
	for _, code := range []uint16{164, 200, 201, 207} {
		var b playButton
		down, up := inputAction(1, code, 1), inputAction(1, code, 0)
		if down != playDown || up != playUp || inputAction(1, code, 2) != 0 {
			t.Fatal(code)
		}
		for _, tc := range []struct {
			k    key
			ms   int
			want key
		}{
			{down, 0, 0}, {up, 350, confirm}, {up, 360, 0},
			{down, 500, 0}, {down, 1600, 0}, {0, 2499, 0}, {0, 2500, askExit}, {0, 3000, 0}, {up, 3500, 0},
			{down, 3900, 0}, {up, 5901, askExit}, {up, 5950, 0},
		} {
			if got := b.update(tc.k, start.Add(time.Duration(tc.ms)*time.Millisecond)); got != tc.want {
				t.Fatalf("code %d after %d ms got %v", code, tc.ms, got)
			}
		}
	}
	if inputAction(1, 116, 1) != powerDown || inputAction(1, 116, 2) != 0 || inputAction(1, 116, 0) != powerUp {
		t.Fatal("Power needs both edges, never repeats")
	}
}

func TestScreenAndExit(t *testing.T) {
	var events []bool
	var frames []screen
	c := controller{power: screenPower{
		light: func(on bool) error { events = append(events, on); return nil },
		blank: func(bool) error { return nil }, present: func() error { return nil }}, draw: func(s screen) error { frames = append(frames, s); return nil }}
	at := func(n int) time.Time { return time.Unix(10+int64(n), 0) }
	press := func(k key, n int) key {
		t.Helper()
		got, e := c.input(k, at(n))
		if e != nil {
			t.Fatal(e)
		}
		return got
	}
	qr := codeScreen("http://127.0.0.1:1234/example/")
	c.receive(qr, at(0))
	c.tick(at(59))
	if c.dark || len(events) != 0 {
		t.Fatal("must give the user time to scan")
	}
	c.receive(playingSignal, at(100))
	c.tick(at(104))
	c.receive(playingSignal, at(104))
	if frames[1].animation != 40 || frames[2].animation != 8 || c.dark {
		t.Fatal("countdown")
	}
	c.tick(at(105))
	if !c.dark || len(events) != 1 || events[0] || press(confirm, 106) != 0 {
		t.Fatal("sleep/touch")
	}
	if press(powerKey, 107) != 0 || c.dark || frames[len(frames)-1] != qr {
		t.Fatal("wake QR")
	}
	c.tick(at(138))
	press(confirm, 139)
	c.tick(at(143))
	if c.dark || frames[len(frames)-1] != qr {
		t.Fatal("tap to postpone")
	}
	if press(powerKey, 150) != 0 || !c.dark {
		t.Fatal("power stopped session")
	}
	if press(askExit, 151) != 0 || c.dark || !c.asking || frames[len(frames)-1] != exitPrompt {
		t.Fatal("ask while dark")
	}
	if press(confirm, 152) != 0 || c.asking || frames[len(frames)-1] != qr {
		t.Fatal("tap should only cancel")
	}
	press(askExit, 153)
	c.tick(at(163))
	if c.asking || press(powerKey, 164) != 0 || !c.dark {
		t.Fatal("timeout")
	}
	press(askExit, 165)
	if press(powerKey, 166) != quit {
		t.Fatal("power after hold")
	}
}

func TestPlaybackMessage(t *testing.T) {
	const host = "http://example.test"
	a := album{token: "/test/", listening: make(chan struct{}, 1)}
	h := a.handler(netip.MustParseAddr("192.0.2.1"))
	for _, tc := range []struct {
		origin, header string
		status         int
	}{{"http://remote.test", "1", 405}, {host, "", 405}, {host, "1", 204}} {
		r := httptest.NewRequest("POST", host+"/test/listening", nil)
		r.Header.Set("Origin", tc.origin)
		r.Header.Set("X-SongFrog", tc.header)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.status || (len(a.listening) > 0) != (tc.status == 204) {
			t.Fatal(w.Code, tc)
		}
	}
}

func TestJumpPlaylists(t *testing.T) {
	const one = "media/0.flac"
	const two = "media/1.flac"
	fmt := streamFormat{rate: 44100, input: 88200, frames: 101, samples: 100*2048 + 1}
	a := album{aac: &converter{}, streams: map[string]streamFormat{one: fmt, two: fmt}, follow: map[string]string{one: two}}
	for _, tc := range []struct {
		prefix string
		length int
	}{
		{"", 201}, {"one/", 101}, {"at/100/", 101}, {"one/at/100/", 1}, {"at/1/", 200},
		{"at/101/", 0}, {"at/-1/", 0}, {"at/0/", 0}, {"at/01/", 0}, {"at/1/one/", 0}, {"at/1/at/4/", 0}, {"at/99999999999999999999/", 0},
	} {
		w := httptest.NewRecorder()
		a.stream(w, httptest.NewRequest("GET", "/", nil), "stream/0/"+tc.prefix+"index.m3u8")
		if tc.length == 0 {
			if w.Code != 404 {
				t.Fatal(tc.prefix, w.Code)
			}
			continue
		}
		f := fmt
		f.frames = tc.length
		if w.Code != 200 || strings.TrimSpace(w.Body.String()) != strings.TrimSpace(string(f.playlist(false))) {
			t.Fatal(tc.prefix, w.Body.String())
		}
	}
}

func TestSeekReserveKeepsAudioAndEndTime(t *testing.T) {
	for _, rate := range []int{32000, 44100, 48000} {
		f := streamFormat{rate: rate, input: rate, channels: 2, frames: rate / 10}
		plain := string(f.playlist(false))
		seek := string(f.playlist(true))
		if !strings.Contains(seek, "#EXT-X-TARGETDURATION:8\n") ||
			strings.Contains(plain, "#EXT-X-TARGETDURATION:8\n") ||
			plain[strings.Index(plain, "#EXTINF:"):] != seek[strings.Index(seek, "#EXTINF:"):] {
			t.Fatalf("%d: seek may change the target only", rate)
		}
		f.frames = rate * 6 / 1024
		if string(f.playlist(true)) != string(f.playlist(false)) {
			t.Fatalf("%d: short tail should start immediately", rate)
		}
	}
	a := album{aac: &converter{}, streams: map[string]streamFormat{
		"media/0.flac": {rate: 48000, input: 48000, frames: 1200, samples: 1200 * 1024},
	}}
	for _, tc := range []struct {
		path, query string
		long        bool
	}{
		{"", "", false}, {"", "?seek=1", true}, {"one/", "?seek=1", true},
		{"at/200/", "", true}, {"one/at/200/", "", true}, {"at/1199/", "", false},
	} {
		w := httptest.NewRecorder()
		a.stream(w, httptest.NewRequest("GET", "/index.m3u8"+tc.query, nil), "stream/0/"+tc.path+"index.m3u8")
		if w.Code != 200 || strings.Contains(w.Body.String(), "#EXT-X-TARGETDURATION:8\n") != tc.long {
			t.Fatal(tc, w.Code)
		}
	}
}
