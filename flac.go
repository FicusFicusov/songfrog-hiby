package main

import (
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"
)

// The initial catalog is usable without waiting for thousands of SD reads.
// Deliver optional FLAC names in file order over a single streaming response.
// Each URL still refers to exactly the same file as in the original index.
type flacInfo struct {
	Album, GroupArtist, Year, Number, Disc, Genre string `json:"-"`
	Index                                         int    `json:"index"`
	Artist                                        string `json:"artist,omitempty"`
	Title                                         string `json:"title,omitempty"`
}

func (a *album) tags(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/x-ndjson")
	if r.Method == "HEAD" {
		return
	}
	out := json.NewEncoder(w)
	sent := 0
	for i := 0; i < len(a.files); i++ {
		if r.Context().Err() != nil {
			return
		}
		rel, ok := a.files["media/"+strconv.Itoa(i)+".flac"]
		if !ok {
			continue
		}
		info, err := a.root.Lstat(rel)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		file, err := a.root.Open(rel)
		if err != nil {
			continue
		}
		tags := readFLAC(file)
		file.Close()
		if tags.Artist == "" && tags.Title == "" {
			continue
		}
		tags.Index = i
		if out.Encode(tags) != nil {
			return
		}
		if sent%16 == 0 {
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
		}
		sent++
	}
}

// FLAC metadata uses a 24-bit big-endian block size. Vorbis comment
// fields inside type 4 use little-endian lengths (RFC 9639, section 8.6).
// Seek past artwork with ReadAt. Never load an embedded cover into memory.
func readFLAC(file io.ReaderAt) flacInfo {
	var header [4]byte
	if _, err := file.ReadAt(header[:], 0); err != nil || string(header[:]) != "fLaC" {
		return flacInfo{}
	}
	offset := int64(4)
	for n := 0; n < 64 && offset < 64<<20; n++ {
		if _, err := file.ReadAt(header[:], offset); err != nil {
			break
		}
		size := int64(binary.BigEndian.Uint32(header[:]) & 0xffffff)
		offset += 4
		if header[0]&127 == 4 {
			if size < 8 || size > 256<<10 {
				break
			}
			block := make([]byte, int(size))
			if _, err := file.ReadAt(block, offset); err != nil {
				break
			}
			return comments(block)
		}
		if header[0]&128 != 0 {
			break
		}
		offset += size
	}
	return flacInfo{}
}

func comments(block []byte) flacInfo {
	take := func() ([]byte, bool) {
		if len(block) < 4 {
			return nil, false
		}
		size := binary.LittleEndian.Uint32(block)
		block = block[4:]
		if size > uint32(len(block)) {
			return nil, false
		}
		field := block[:size]
		block = block[size:]
		return field, true
	}
	if _, ok := take(); !ok || len(block) < 4 {
		return flacInfo{}
	}
	count := binary.LittleEndian.Uint32(block)
	block = block[4:]
	var result flacInfo
	for i := uint32(0); i < count && i < 1024; i++ {
		field, ok := take()
		if !ok {
			return flacInfo{}
		}
		if len(field) > 1024 || !utf8.Valid(field) {
			continue
		}
		key, value, ok := strings.Cut(string(field), "=")
		value = strings.TrimSpace(value)
		if !ok || value == "" || strings.ContainsRune(value, 0) {
			continue
		}
		switch strings.ToUpper(key) {
		case "GENRE":
			result.Genre = value
		case "ALBUM":
			if result.Album == "" {
				result.Album = value
			}
		case "ALBUMARTIST", "ALBUM ARTIST":
			if result.GroupArtist == "" {
				result.GroupArtist = value
			}
		case "DATE", "YEAR":
			if result.Year == "" {
				result.Year = value
			}
		case "TRACKNUMBER":
			result.Number = value
		case "DISCNUMBER":
			result.Disc = value
		case "TITLE":
			if result.Title == "" {
				result.Title = value
			}
		case "ARTIST":
			if result.Artist == "" {
				result.Artist = value
			}
		}
	}
	return result
}

// A stream is a view over the original file, never a rewrite on the card.
// Large picture and padding blocks may precede the first audio frame by MB.
// Keep the other metadata (including seek tables) and all encoded frames.
// Byte positions in a seek table are relative to the first audio frame.
type segment struct{ start, size int64 }
type flacView struct {
	source   io.ReaderAt
	parts    []segment
	lastFlag int64
}

func listenFLAC(file io.ReaderAt, size int64) io.ReadSeeker {
	raw := io.NewSectionReader(file, 0, size)
	var header [4]byte
	if _, err := file.ReadAt(header[:], 0); err != nil || string(header[:]) != "fLaC" {
		return raw
	}
	view := flacView{source: file, parts: []segment{{0, 4}}}
	offset, total := int64(4), int64(4)
	for n := 0; n < 64 && offset < 64<<20; n++ {
		if _, err := file.ReadAt(header[:], offset); err != nil {
			return raw
		}
		kind := header[0] & 127
		length := 4 + int64(binary.BigEndian.Uint32(header[:])&0xffffff)
		if (n == 0 && (kind != 0 || length != 38)) || kind == 127 || offset+length >= size {
			return raw
		}
		if !((kind == 6 || kind == 1) && length > 64<<10) {
			view.lastFlag = total
			view.parts = append(view.parts, segment{offset, length})
			total += length
		}
		offset += length
		if header[0]&128 != 0 {
			if total == offset {
				return raw
			}
			view.parts = append(view.parts, segment{offset, size - offset})
			return io.NewSectionReader(&view, 0, total+size-offset)
		}
	}
	return raw
}

func (v *flacView) ReadAt(buf []byte, off int64) (int, error) {
	if off < 0 {
		return 0, io.EOF
	}
	flag := v.lastFlag - off
	used := 0
	for _, part := range v.parts {
		if off >= part.size {
			off -= part.size
			continue
		}
		want := min(int64(len(buf)-used), part.size-off)
		n, err := v.source.ReadAt(buf[used:used+int(want)], part.start+off)
		off = 0
		used += n
		if err != nil {
			return used, err
		}
		if used == len(buf) {
			break
		}
	}
	// The last retained metadata block can change when artwork was last.
	if flag >= 0 && flag < int64(used) {
		buf[flag] |= 128
	}
	if used < len(buf) {
		return used, io.EOF
	}
	return used, nil
}
