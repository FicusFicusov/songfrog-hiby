package main

import (
	"context"
	"math/bits"
	"net/http"
	"strconv"
	"strings"
)

// Return a byte of the raw_data_block ending just before bit end.
func preceding(b []byte, end int) byte {
	i := (end - 1) / 8
	if end%8 == 0 {
		return b[i]
	}
	n := uint(end % 8)
	return b[i-1]<<n | b[i]>>(8-n)
}

// The pinned FDK AAC-LC encoder pads CBR frames with ID_FIL, byte count,
// EXT_FILL_DATA, a zero nibble and 0xa5 bytes (bitenc.cpp). Drop only
// complete, length-checked, long fill elements immediately before ID_END.
// Never search inside the spectrum. Leave short, unrecognized or protected
// frames intact. Update length and signal variable transport buffer fullness.
// src aliases the retry cache and must stay byte-for-byte intact.
func appendTransportFrame(dst, src []byte) []byte {
	if len(src) < 26 || src[0] != 0xff || src[1] != 0xf1 || src[2]>>6 != 1 || src[6]&3 != 0 || src[len(src)-1] == 0 {
		return append(dst, src...)
	}
	end := 8*len(src) - bits.TrailingZeros8(src[len(src)-1])
	if int(src[3]&3)<<11|int(src[4])<<3|int(src[5]>>5) != len(src) || preceding(src, end)&7 != 7 {
		return append(dst, src...)
	}
	end -= 3
	boundary := end
	for {
		at := boundary
		for at >= 8*8 && boundary-at < 269*8 && preceding(src, at) == 0xa5 {
			at -= 8
		}
		count := 1 + (boundary-at)/8
		// The first byte is the extension type and zero nibble.
		// FDK uses the escaped count for 14 through 269 bytes.
		if count < 14 || count > 269 || at < 7*8+24 || preceding(src, at) != 0x10 ||
			int(preceding(src, at-8))+14 != count || preceding(src, at-16)&127 != 0x6f {
			break
		}
		boundary = at - 23
	}
	if boundary == end {
		return append(dst, src...)
	}
	start := len(dst)
	n := (boundary + 3 + 7) / 8
	dst = append(dst, src[:n]...)
	frame := dst[start:]
	j := boundary / 8
	frame[j] &= byte(uint16(0xff00) >> uint(boundary%8))
	if j+1 < n {
		frame[j+1] = 0
	}
	for i := boundary; i < boundary+3; i++ {
		frame[i/8] |= 0x80 >> uint(i%8)
	}
	frame[3] = frame[3]&0xfc | byte(n>>11)
	frame[4] = byte(n >> 3)
	frame[5] = byte(n<<5) | 0x1f
	frame[6] = 0xfc
	return dst
}

// A single progressive response avoids WebKit's full-playlist bandwidth
// estimate after a seek. Send the same frames and pulse clock as HLS. No
// ID3 segment clocks are needed in a continuous ADTS stream.
func (a *album) continuous(w http.ResponseWriter, r *http.Request, route string, f program, name string) {
	w.Header().Set("Content-Type", "audio/aac")
	if r.Method == http.MethodHead || r.Context().Err() != nil {
		return
	}
	// Native WebKit sniffs the ADTS sync word before requesting the
	// body. Pinned MPEG-4 ADTS, no CRC. Length after fill removal is
	// unknown. Do not encode or send a full segment for the probe.
	if r.Header.Get("Range") == "bytes=0-1" {
		w.Header().Set("Content-Range", "bytes 0-1/*")
		w.Header().Set("Content-Length", "2")
		w.WriteHeader(http.StatusPartialContent)
		w.Write([]byte{0xff, 0xf1})
		return
	}
	w.Header().Set("Accept-Ranges", "none")
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	out := http.NewResponseController(w)
	w.WriteHeader(http.StatusOK)
	if err := out.Flush(); err != nil {
		return
	}
	scratch := make([]byte, 0, chunkFrames*1220)
	prefix := strings.TrimSuffix(name, "play.aac")
	send := func(data []byte) bool {
		if ctx.Err() != nil {
			return false
		}
		scratch = scratch[:0]
		// These are whole validated frames from producer.read.
		for len(data) > 0 {
			n := int(data[3]&3)<<11 | int(data[4])<<3 | int(data[5]>>5)
			scratch = appendTransportFrame(scratch, data[:n])
			data = data[n:]
		}
		n, err := w.Write(scratch)
		return err == nil && n == len(scratch) && out.Flush() == nil
	}
	// Share the normal HLS prefix producer and its retry cache. Each
	// prefix extends the previous one. Omit exactly one ID3 per segment.
	sent := 0
	for data := range a.firstParts(ctx, route, f, prefix+"0.aac") {
		if ctx.Err() != nil {
			return
		}
		if data == nil {
			panic(http.ErrAbortHandler)
		}
		if sent == 0 {
			sent = 10 + int(data[9])
		}
		if !send(data[sent:]) {
			return
		}
		sent = len(data)
	}
	for start := chunkFrames; start < f.frames; start += chunkFrames {
		key := prefix + strconv.Itoa(start/chunkFrames) + ".aac"
		data, err := a.encode(ctx, route, f, key, start, nil)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			panic(http.ErrAbortHandler)
		}
		if !send(data[10+int(data[9]):]) {
			return
		}
	}
}
