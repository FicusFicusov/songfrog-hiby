package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAlbumClockAndOrder(t *testing.T) {
	const rate = 44100
	input := func(samples uint64, hz, channels int) streamFormat {
		var h [42]byte
		copy(h[:], "fLaC")
		h[7] = 34
		binary.BigEndian.PutUint64(h[18:26], uint64(hz)<<44|uint64(channels-1)<<41|15<<36|samples)
		return formatFLAC(bytes.NewReader(h[:]))
	}
	a := &album{streams: map[string]streamFormat{"A": input(100177, rate, 2), "B": input(120323, rate, 2), "C": input(48000, 48000, 2), "D": input(rate, rate, 1)}, follow: map[string]string{}}
	list := []track{{URL: "C", Disc: 2, Number: 1, AAC: true}, {URL: "B", Disc: 1, Number: 2, AAC: true}, {URL: "A", Disc: 1, Number: 1, AAC: true}, {URL: "D", Group: 1, AAC: true}}
	a.plan(list)
	p := a.program("A")
	if strings.Join(p.parts, "") != "AB" || p.frames != 216 || p.samples != 220500 || !list[2].Follows || list[1].Follows {
		t.Fatal("incorrect chapter boundary")
	}
	if strings.Count(string(p.playlist(false)), ".aac") != 3 || !strings.Contains(string(p.playlist(false)), "#EXTINF:0.557279,") {
		t.Fatal("last segment duration")
	}
	tag := timeTag(96, rate)
	if len(tag) != 10+int(tag[9]) || binary.BigEndian.Uint64(tag[len(tag)-8:]) != 200620 {
		t.Fatal("invalid presentation timestamp")
	}
	if input(48000, 48000, 6).rate != 0 || input(44100, 22050, 1).rate != 0 {
		t.Fatal("unexpected format")
	}
	if f := input(192000, 192000, 2); f.frames != 47 || f.rate != 48000 {
		t.Fatal("wrong conversion ratio")
	}
}

func TestStreamRateAndLargeSegment(t *testing.T) {
	for rate, perChannel := range map[int]int{32000: 176, 44100: 224, 48000: 224} {
		for _, channels := range []int{1, 2} {
			if got := (streamFormat{rate: rate, channels: channels}).kbps(); got != channels*perChannel {
				t.Fatalf("%d Hz, %d channels: got %d kbps", rate, channels, got)
			}
		}
	}
	// Exercise two consecutive 448 kbps segments, including a short tail.
	var pipe bytes.Buffer
	var frames [][]byte
	for i := 0; i < chunkFrames+3; i++ {
		n := 1299 + i%3
		frame := bytes.Repeat([]byte{byte(i)}, n)
		copy(frame, []byte{0xff, 0xf1, 0x50, 0x80, byte(n >> 3), byte(n<<5) | 0x1f, 0xfc})
		frames = append(frames, frame)
		pipe.WriteByte(byte(i + 1))
		pipe.Write(frame)
	}
	for _, limit := range []int{1, firstBurst, firstBurst + 1, chunkFrames - 1, chunkFrames} {
		burst := producer{buf: bufio.NewReader(bytes.NewReader(pipe.Bytes()))}
		tag := timeTag(0, 44100)
		want := append(bytes.Clone(tag), bytes.Join(frames[:limit], nil)...)
		var prefixes [][]byte
		got, err := burst.segment(context.Background(), limit, append([]byte{}, tag...), func(b []byte) {
			prefixes = append(prefixes, b)
		})
		if err != nil || !bytes.Equal(got, want) || len(prefixes)+1 > 2+chunkFrames/nextBurst {
			t.Fatal("unexpected streamed segment", limit, err)
		}
		for _, prefix := range prefixes {
			if !bytes.HasPrefix(want, prefix) || cap(prefix) != len(prefix) {
				t.Fatal("partial payload changed")
			}
		}
		for i := 0; i < limit; i++ {
			if burst.levels[i] != byte(i+1) {
				t.Fatal("misaligned pulse after streamed read", i)
			}
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stopped := producer{buf: bufio.NewReader(bytes.NewReader(pipe.Bytes()))}
	_, err := stopped.segment(ctx, chunkFrames, nil, func([]byte) { cancel() })
	if err != context.Canceled || stopped.next != firstBurst {
		t.Fatal("canceled burst kept reading", err, stopped.next)
	}
	p := producer{buf: bufio.NewReader(&pipe)}
	for _, n := range []int{chunkFrames, 3} {
		start := p.next
		tag := timeTag(start, 44100)
		data, err := p.read(n, append([]byte{}, tag...))
		if err != nil {
			t.Fatal(err)
		}
		if p.next != start+n || !bytes.Equal(data[:len(tag)], tag) || !bytes.Equal(data[len(tag):], bytes.Join(frames[start:start+n], nil)) {
			t.Fatal("lost timestamp or AAC bytes")
		}
		if p.levels[0] != byte(start+1) || p.levels[n-1] != byte(start+n) {
			t.Fatal("beat data misaligned")
		}
	}
	if _, err := p.read(1, nil); err == nil {
		t.Fatal("accepted a missing frame")
	}
}

func TestPictureAndTruncatedData(t *testing.T) {
	im := image.NewRGBA(image.Rect(0, 0, 12, 12))
	im.Set(0, 0, color.White)
	var buf bytes.Buffer
	jpeg.Encode(&buf, im, nil)
	raw := make([]byte, 40)
	copy(raw, "fLaC")
	binary.BigEndian.PutUint32(raw[4:8], uint32(buf.Len()+32)|0x86000000)
	binary.BigEndian.PutUint32(raw[36:], uint32(buf.Len()))
	raw = append(raw, buf.Bytes()...)
	sec := picture(bytes.NewReader(raw))
	if sec.start != 40 || sec.size != int64(buf.Len()) {
		t.Fatal("picture offset")
	}
	if boundedPhoto(bytes.NewReader(raw), sec) == nil {
		t.Fatal("missing image")
	}
	for i := 0; i < 40; i++ {
		if picture(bytes.NewReader(raw[:i])).size != 0 {
			t.Fatal("truncated metadata accepted")
		}
	}
	if img := readBMP(bytes.NewReader(raw), int64(len(raw))); img != nil {
		t.Fatal("malformed cache record")
	}
}

func TestArrivalWindow(t *testing.T) {
	dir := t.TempDir()
	now := time.Unix(1712000000, 0)
	set := []record{{ID: "catalog"}}
	arrivals(dir, set, now)
	if set[0].Added != 0 {
		t.Fatal("initial library is not new")
	}
	set = append(set, record{ID: "added"})
	arrivals(dir, set, now.Add(time.Hour))
	if set[1].Added != now.Add(time.Hour).Unix() {
		t.Fatal("arrival not tracked")
	}
	arrivals(dir, set, now.Add(7*24*time.Hour))
	if set[1].Added == 0 {
		t.Fatal("expired too soon")
	}
	arrivals(dir, set, now.Add(7*24*time.Hour+time.Hour))
	if set[1].Added != 0 {
		t.Fatal("past seven days")
	}
}

func TestDiscoveryAndLikes(t *testing.T) {
	dir := sampleCard(t)
	data := t.TempDir()
	t.Setenv("COMPAS_APP_DATA", data)
	writeFixture(t, dir, ".apps/songfrog/library-mode.txt", "all-music-v1\n")
	writeFixture(t, dir, ".hidden/a.mp3", "ignore")
	writeFixture(t, dir, "System Volume Information/other.mp3", "ignore")
	writeFixture(t, dir, "One/A.mp3", "original")
	a, e := openCard(dir)
	if e != nil || len(a.files) != 1 {
		t.Fatal("card discovery")
	}
	defer a.root.Close()
	var id string
	for k := range a.likes.allowed {
		id = k
	}
	req := func(a *album, verb, origin, value string) (int, []string) {
		r := httptest.NewRequest(verb, "http://device"+a.token+"likes?id="+id+"&value="+value, nil)
		r.RemoteAddr = "127.0.0.1:8010"
		r.Header.Set("X-SongFrog", "1")
		r.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		a.handler(netip.MustParseAddr("127.0.0.1")).ServeHTTP(w, r)
		var out []string
		json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	if code, _ := req(a, "POST", "http://other", "1"); code != 404 {
		t.Fatal("foreign origin")
	}
	if code, keys := req(a, "POST", "http://device", "1"); code != 200 || len(keys) != 1 {
		t.Fatal("like failed")
	}
	writeFixture(t, dir, "New/B.mp3", "new")
	b, err := openCard(dir)
	if err != nil || len(b.files) != 2 || !bytes.Contains(b.index, []byte(`"added":`)) {
		t.Fatal("did not rescan")
	}
	defer b.root.Close()
	if code, keys := req(b, "GET", "", ""); code != 200 || len(keys) != 1 || keys[0] != id {
		t.Fatal("like lost on rescan")
	}
	if code, keys := req(b, "POST", "http://device", "0"); code != 200 || len(keys) != 0 {
		t.Fatal("unlike failed")
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "One", "A.mp3")); string(data) != "original" {
		t.Fatal("changed track")
	}
}
