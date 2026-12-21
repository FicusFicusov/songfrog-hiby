package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// The release build pins its own companion executable. An ordinary Go build
// stays lossless-only. No files are created while listening.
var relayDigest, aptxDigest, aptxModule string

const chunkFrames = 96

// Nominal payload rate configured in codec/relay.c for the pinned encoder.
func (f streamFormat) kbps() int {
	perChannel := 224
	if f.rate == 32000 {
		perChannel = 176
	}
	return f.channels * perChannel
}

type streamFormat struct {
	rate, frames, input, channels int
	samples                       uint64
}
type program struct {
	streamFormat
	parts []string
	jump  int
}
type producer struct {
	cmd    *exec.Cmd
	buf    *bufio.Reader
	url    string
	next   int
	levels [chunkFrames]byte
}

func (p *producer) stop() {
	if p.cmd != nil {
		p.cmd.Process.Kill()
		p.cmd.Wait()
	}
	*p = producer{}
}

type converter struct {
	playback   playback
	exe, aptx  string
	aptxSlot   chan struct{}
	active     producer
	timer      *time.Timer
	generation uint64
	slot       chan struct{}
	pulses     [48]struct {
		name   string
		levels [chunkFrames]byte
	}
	recent [2]struct {
		name string
		body []byte
	}
}

func newConverter() *converter {
	if relayDigest == "" {
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return nil
	}
	bin := filepath.Join(filepath.Dir(exe), "stream-aac")
	info, err := os.Lstat(bin)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 1024*1024 || info.Mode().Perm()&0111 == 0 {
		return nil
	}
	raw, err := os.ReadFile(bin)
	if err != nil || fmt.Sprintf("%x", sha256.Sum256(raw)) != relayDigest {
		return nil
	}
	c := &converter{exe: bin, slot: make(chan struct{}, 1)}
	if aptxDigest != "" && aptxModule != "" {
		path := filepath.Join(filepath.Dir(exe), "stream-aptx")
		if st, err := os.Lstat(path); err == nil && st.Mode().IsRegular() && st.Mode().Perm()&0111 != 0 && st.Size() <= 512*1024 {
			if raw, err := os.ReadFile(path); err == nil && fmt.Sprintf("%x", sha256.Sum256(raw)) == aptxDigest {
				c.aptx = path
				c.aptxSlot = make(chan struct{}, 1)
			}
		}
	}
	return c
}
func formatFLAC(f io.ReaderAt) streamFormat {
	var h [42]byte
	if _, err := f.ReadAt(h[:], 0); err != nil || string(h[:4]) != "fLaC" || h[4]&127 != 0 || binary.BigEndian.Uint32(h[4:8])&0xffffff != 34 {
		return streamFormat{}
	}
	word := binary.BigEndian.Uint64(h[18:26])
	hz := int(word >> 44)
	frames := word & ((1 << 36) - 1)
	channels := (word>>41)&7 + 1
	if channels > 2 || frames == 0 {
		return streamFormat{}
	}
	factor := 1
	switch hz {
	case 44100, 48000, 32000:
	case 88200, 96000:
		factor = 2
	case 176400, 192000:
		factor = 4
	default:
		return streamFormat{}
	}
	block := uint64(factor * 1024)
	n := (frames + block - 1) / block
	if n > 5000000 {
		return streamFormat{}
	}
	return streamFormat{rate: hz / factor, frames: int(n), input: hz, channels: int(channels), samples: frames}
}
func (f streamFormat) playlist(afterSeek bool) []byte {
	// Keep the exact EXTINFs, timestamps and small requests. A higher
	// target (RFC 8216 4.3.3.1, an upper bound) lets WebKit build a
	// reserve before resuming a distant seek. A normal first play still
	// starts promptly. Near the end there may be little left to fetch.
	target := (chunkFrames*1024 + f.rate - 1) / f.rate
	if afterSeek && int64(f.frames)*1024 >= int64(f.rate)*6 {
		target = max(target, 8)
	}
	var b bytes.Buffer
	fmt.Fprintf(&b, "#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-PLAYLIST-TYPE:VOD\n#EXT-X-MEDIA-SEQUENCE:0\n#EXT-X-TARGETDURATION:%d\n", target)
	for start := 0; start < f.frames; start += chunkFrames {
		frames := min(chunkFrames, f.frames-start)
		usec := (int64(frames)*1024000000 + int64(f.rate/2)) / int64(f.rate)
		fmt.Fprintf(&b, "#EXTINF:%d.%06d,\n%d.aac\n", usec/1000000, usec%1000000, start/chunkFrames)
	}
	b.WriteString("#EXT-X-ENDLIST\n")
	return b.Bytes()
}

// RFC 8216 section 3.4. Each packed ADTS segment starts with its own
// 90 kHz clock, including a segment fetched directly after a long seek.
func timeTag(frame, rate int) []byte {
	const owner = "com.apple.streaming.transportStreamTimestamp\x00"
	const payload = len(owner) + 8
	b := append([]byte("ID3\x04\x00\x00\x00\x00\x00"), byte(10+payload))
	b = append(b, []byte("PRIV\x00\x00\x00")...)
	b = append(b, byte(payload), 0, 0)
	b = append(b, owner...)
	return binary.BigEndian.AppendUint64(b, ((uint64(frame)*1024*90000+uint64(rate/2))/uint64(rate))&((1<<33)-1))
}

func validAAC(data []byte, frames int) bool {
	for len(data) >= 7 && frames > 0 {
		if data[0] != 255 || data[1]&0xf6 != 0xf0 {
			return false
		}
		n := int(data[3]&3)<<11 | int(data[4])<<3 | int(data[5]>>5)
		if n < 7 || n > len(data) {
			return false
		}
		data = data[n:]
		frames--
	}
	return frames == 0 && len(data) == 0
}

// Only sequential tracks with the same source rate and channels share
// an encoder. Never pad an individual track or restart audio at a chapter.
func (a *album) plan(tracks []track) {
	groups := map[int][]int{}
	for i, t := range tracks {
		groups[t.Group] = append(groups[t.Group], i)
	}
	for _, idx := range groups {
		sort.SliceStable(idx, func(i, j int) bool {
			l, r := tracks[idx[i]], tracks[idx[j]]
			if l.Disc != r.Disc {
				return l.Disc < r.Disc
			}
			if l.Number == 0 || r.Number == 0 {
				return l.Number != 0
			}
			return l.Number < r.Number
		})
		for k, n := range idx {
			t := &tracks[n]
			if !t.AAC {
				continue
			}
			if k+1 < len(idx) {
				u := tracks[idx[k+1]]
				l, r := a.streams[t.URL], a.streams[u.URL]
				if u.AAC && l.input == r.input && l.channels == r.channels {
					a.follow[t.URL] = u.URL
					t.Follows = true
				}
			}
		}
	}
}

func (a *album) program(route string) program {
	f := a.streams[route]
	p := program{streamFormat: f}
	p.samples = 0
	for next := route; next != "" && len(p.parts) < 128; next = a.follow[next] {
		part := a.streams[next]
		sum := p.samples + part.samples
		block := uint64(f.input/f.rate) * 1024
		frames := (sum + block - 1) / block
		if frames > 5000000 {
			break
		}
		p.samples = sum
		p.frames = int(frames)
		p.parts = append(p.parts, next)
	}
	return p
}

func (a *album) produce(route string, p program, start int) error {
	c := a.aac
	c.active.stop()
	// A seek restarts a few frames early to warm up the codec.
	first := max(-p.jump, start-6)
	skip := uint64(first+p.jump) * 1024 * uint64(p.input/p.rate)
	var files []*os.File
	defer func() {
		for _, f := range files {
			f.Close()
		}
	}()
	offset := skip
	for _, part := range p.parts {
		n := a.streams[part].samples
		if len(files) == 0 && offset >= n {
			offset -= n
			continue
		}
		f, _ := regular(a.root, a.files[part])
		if f == nil {
			return errors.New("track unavailable")
		}
		files = append(files, f)
	}
	if len(files) == 0 {
		return errors.New("no track")
	}
	cmd := exec.Command(c.exe, strconv.FormatUint(offset, 10), strconv.Itoa(p.frames-first), strconv.Itoa(len(files)))
	cmd.ExtraFiles = files
	cmd.Env = []string{"LANG=C", "SONGFROG_PULSE=1"}
	reader, e := cmd.StdoutPipe()
	if e != nil {
		return e
	}
	prepareStreamPipe(reader)
	if e = cmd.Start(); e != nil {
		return e
	}
	c.active = producer{cmd: cmd, buf: bufio.NewReaderSize(reader, 16384), url: route, next: first}
	return nil
}

func (p *producer) read(n int, data []byte) ([]byte, error) {
	first := len(data)
	for i := 0; i < n; i++ {
		level, err := p.buf.ReadByte()
		if err != nil {
			return nil, err
		}
		// The first segment can be read in several bursts. Ignore any
		// negative preroll and index the envelope on the stream clock.
		if p.next >= 0 {
			p.levels[p.next%chunkFrames] = level
		}
		h, err := p.buf.Peek(7)
		if err != nil {
			return nil, err
		}
		size := int(h[3]&3)<<11 | int(h[4])<<3 | int(h[5]>>5)
		if size < 7 || size > 2048 {
			return nil, errors.New("invalid packet length")
		}
		frame, err := p.buf.Peek(size)
		if err != nil {
			return nil, err
		}
		data = append(data, frame...)
		p.buf.Discard(size)
		p.next++
	}
	if !validAAC(data[first:], n) {
		return nil, errors.New("invalid AAC frames")
	}
	return data, nil
}

// Start the new encoder while the phone downloads the seek playlist.
// Never queue speculative work behind a real request or restart the
// decoder on a playlist retry. A canceled seek leaves just one bounded
// pipe, reclaimed on the next request or after the idle timeout.
func (a *album) primeSeek(route string, p program) {
	c := a.aac
	if c.exe == "" || p.jump == 0 {
		return
	}
	select {
	case c.slot <- struct{}{}:
		defer func() { <-c.slot }()
	default:
		return
	}
	if c.active.url == route {
		return
	}
	if err := a.produce(route, p, 0); err == nil {
		c.expireAfter(12 * time.Second)
	}
}

func (c *converter) expireAfter(delay time.Duration) {
	if c.timer != nil {
		c.timer.Stop()
	}
	c.generation++
	gen := c.generation
	c.timer = time.AfterFunc(delay, func() {
		c.slot <- struct{}{}
		if c.generation == gen {
			c.active.stop()
		}
		<-c.slot
	})
}

func (a *album) encode(ctx context.Context, route string, p program, name string, start int, emit func([]byte)) ([]byte, error) {
	c := a.aac
	select {
	case c.slot <- struct{}{}:
		defer func() { <-c.slot }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	for _, item := range c.recent {
		if item.name == name && item.body != nil {
			return item.body, nil
		}
	}
	if c.timer != nil {
		c.timer.Stop()
	}
	c.generation++
	// A primed seek starts up to six preroll frames before frame zero.
	primed := start == 0 && c.active.next < 0
	if c.active.url != route || (c.active.next != start && !primed) {
		if e := a.produce(route, p, start); e != nil {
			return nil, e
		}
	}
	count := min(chunkFrames, p.frames-start)
	cmd := c.active.cmd
	deadline := time.AfterFunc(12*time.Second, func() { cmd.Process.Kill() })
	defer deadline.Stop()
	if c.active.next != start {
		if _, e := c.active.read(start-c.active.next, nil); e != nil {
			c.active.stop()
			return nil, e
		}
	}
	// Reserve the nominal segment size plus the AAC bit reservoir.
	// The buffer is bounded by the ADTS frame limit in producer.read.
	tag := timeTag(start, p.rate)
	payload := (int64(count)*int64(p.kbps())*128000 + int64(p.rate) - 1) / int64(p.rate)
	data := make([]byte, len(tag), len(tag)+int(payload)+2048)
	copy(data, tag)
	data, err := c.active.segment(ctx, count, data, emit)
	if err != nil {
		c.active.stop()
		return nil, err
	}
	slot := &c.pulses[(start/chunkFrames)%len(c.pulses)]
	slot.name, slot.levels = name, c.active.levels
	if c.active.next == p.frames {
		c.active.stop()
	} else {
		c.expireAfter(50 * time.Second)
	}
	c.recent[1] = c.recent[0]
	c.recent[0].name = name
	c.recent[0].body = data
	return data, nil
}

const (
	firstBurst = 4
	nextBurst  = 12
)

// Start the radio as soon as the codec produces the first few frames.
// The same bytes back the small HTTP chunks and the normal retry cache.
func (p *producer) segment(ctx context.Context, count int, data []byte, emit func([]byte)) ([]byte, error) {
	for step := firstBurst; count > 0; step = nextBurst {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		n := min(step, count)
		var err error
		data, err = p.read(n, data)
		if err != nil {
			return nil, err
		}
		count -= n
		if count > 0 && emit != nil {
			emit(data[:len(data):len(data)])
		}
	}
	return data, nil
}

// Never hold the codec slot while writing to a slow or abandoned socket.
// The channel holds every prefix plus the final result, even if the HTTP
// handler exits early. HEAD and byte ranges still go through ServeContent.
func (a *album) firstParts(ctx context.Context, route string, f program, name string) <-chan []byte {
	parts := make(chan []byte, 2+chunkFrames/nextBurst)
	go func() {
		defer close(parts)
		data, err := a.encode(ctx, route, f, name, 0, func(b []byte) { parts <- b })
		if err != nil {
			parts <- nil
			return
		}
		parts <- data
	}()
	return parts
}

func (a *album) startSegment(w http.ResponseWriter, r *http.Request, route string, f program, name string) {
	parts := a.firstParts(r.Context(), route, f, name)
	w.Header().Set("Content-Type", "audio/aac")
	sent := 0
	for data := range parts {
		// Never mark a partial segment as a successful chunked transfer.
		if data == nil {
			if sent > 0 {
				panic(http.ErrAbortHandler)
			}
			break
		}
		if _, err := w.Write(data[sent:]); err != nil {
			return
		}
		sent = len(data)
		if err := http.NewResponseController(w).Flush(); err != nil {
			return
		}
	}
	if sent == 0 {
		w.Header().Del("Content-Type")
		http.Error(w, "Could not prepare audio", http.StatusServiceUnavailable)
	}
}

func (a *album) stopCodec() {
	if c := a.aac; c != nil {
		c.playback.stop()
		c.slot <- struct{}{}
		if c.timer != nil {
			c.timer.Stop()
		}
		c.generation++
		c.active.stop()
		<-c.slot
	}
}

func (a *album) stream(w http.ResponseWriter, r *http.Request, name string) {
	miss := func() { http.NotFound(w, r) }
	idTag := r.URL.Query().Get("play")
	if name == "stream/progress" && a.aac != nil {
		a.aac.playback.progress(w, idTag)
		return
	}
	id, part, ok := strings.Cut(strings.TrimPrefix(name, "stream/"), "/")
	route := "media/" + id + ".flac"
	_, playable := a.streams[route]
	if !ok || !playable || a.aac == nil {
		miss()
		return
	}
	firstFrames := a.streams[route].frames
	f := a.program(route)
	if rest, one := strings.CutPrefix(part, "one/"); one {
		f = program{streamFormat: a.streams[route], parts: []string{route}}
		route += "/one"
		part = rest
	}
	// Each distant seek gets a fresh VOD timeline starting at zero.
	// Keep the following chapters and preroll on the source clock.
	if rest, jump := strings.CutPrefix(part, "at/"); jump {
		token, tail, ok := strings.Cut(rest, "/")
		n, err := strconv.Atoi(token)
		if !ok || err != nil || strconv.Itoa(n) != token || n <= 0 || n >= firstFrames || n >= f.frames {
			miss()
			return
		}
		f.jump = n
		f.frames -= n
		route += "/at/" + token
		part = tail
	}
	if part == "pulse" {
		// Fetching the animation must never start the encoder or stall audio.
		w.Header().Set("Content-Type", "application/json")
		c := a.aac
		select {
		case c.slot <- struct{}{}:
			defer func() { <-c.slot }()
		default:
			w.WriteHeader(http.StatusNoContent)
			return
		}
		prefix := strings.TrimSuffix(name, "pulse")
		at, _ := strconv.Atoi(r.URL.Query().Get("at"))
		items := map[int][]byte{}
		if at >= 0 && at < f.frames/chunkFrames+1 {
			for n := at; n < at+6; n++ {
				p := &c.pulses[n%len(c.pulses)]
				if p.name == prefix+strconv.Itoa(n)+".aac" {
					items[n] = p.levels[:]
				}
			}
		}
		json.NewEncoder(w).Encode(items)
		return
	}
	apt := part == "play.aptx"
	var span aptxSpan
	if apt {
		// Reject invalid offsets before they can cancel a playing selection.
		var offset uint64
		if values, found := r.URL.Query()["resume"]; found {
			n, err := strconv.ParseUint(values[0], 10, 64)
			if len(values) != 1 || err != nil || strconv.FormatUint(n, 10) != values[0] {
				miss()
				return
			}
			offset = n
		}
		span, ok = aptxResume(f, offset)
		if !ok {
			miss()
			return
		}
		if _, _, valid := parseSelection(idTag); !valid || a.aac.aptx == "" || f.channels != 2 {
			miss()
			return
		}
	}
	playlist := part == "index.m3u8"
	direct := part == "play.aac"
	seq := 0
	if !direct && !playlist && !apt {
		token, ok := strings.CutSuffix(part, ".aac")
		var err error
		seq, err = strconv.Atoi(token)
		if !ok || err != nil || strconv.Itoa(seq) != token || seq < 0 || seq > (f.frames-1)/chunkFrames {
			miss()
			return
		}
	}
	// Untagged HLS remains available for an already open older player.
	if idTag != "" && r.Method == http.MethodGet {
		if r.Context().Err() != nil {
			return
		}
		t := a.aac.playback.selectStream(idTag, playlist || direct || apt)
		if t == nil {
			w.WriteHeader(http.StatusGone)
			return
		}
		ctx, cancel := context.WithCancel(r.Context())
		stop := context.AfterFunc(t.ctx, cancel)
		defer func() { stop(); cancel() }()
		r = r.WithContext(ctx)
		if !playlist {
			w = &audioWriter{w, t}
		}
	}
	if apt {
		a.serveAptx(w, r, f, span)
		return
	}
	if direct {
		a.continuous(w, r, route, f, name)
		return
	}
	if playlist {
		if r.Method == http.MethodGet && r.Context().Err() == nil {
			a.primeSeek(route, f)
		}
		body := f.playlist(f.jump > 0 || r.URL.Query().Get("seek") == "1")
		if idTag != "" {
			if _, _, ok := parseSelection(idTag); !ok {
				w.WriteHeader(http.StatusGone)
				return
			}
			body = bytes.ReplaceAll(body, []byte(".aac\n"), []byte(".aac?play="+idTag+"\n"))
		}
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		http.ServeContent(w, r, part, time.Time{}, bytes.NewReader(body))
		return
	}
	if seq == 0 && r.Method == http.MethodGet && r.ProtoAtLeast(1, 1) && r.Header.Get("Range") == "" {
		a.startSegment(w, r, route, f, name)
		return
	}
	data, err := a.encode(r.Context(), route, f, name, seq*chunkFrames, nil)
	if err != nil {
		http.Error(w, "Could not prepare audio", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "audio/aac")
	http.ServeContent(w, r, part, time.Time{}, bytes.NewReader(data))
}
