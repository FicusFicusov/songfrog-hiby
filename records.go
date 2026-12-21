package main

import (
	"encoding/binary"
	"fmt"
	"hash/fnv"
	"io"
	"path"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

type record struct {
	Embed     bool   `json:"embed,omitempty"`
	ID        string `json:"id"`
	FirstSeen int64  `json:"firstSeen,omitempty"`
	Added     int64  `json:"added,omitempty"`
	Genre     string `json:"genre,omitempty"`
	Format    string `json:"format,omitempty"`
	Title     string `json:"title"`
	Artist    string `json:"artist"`
	Year      string `json:"year,omitempty"`
	Art       string `json:"art"`
}
type coverRef struct {
	trackKeys map[string]string
	writable  bool
	rel, key  string
	other     []string
}

func number(s string) int {
	n, _, _ := strings.Cut(s, "/")
	v, e := strconv.Atoi(n)
	if e != nil || v < 0 || v > 10000 {
		return 0
	}
	return v
}
func (a *album) metadata(rel, ext string, t *track) flacInfo {
	var m flacInfo
	if ext != ".flac" && ext != ".mp3" {
		return m
	}
	f, err := a.root.Open(rel)
	if err != nil {
		return m
	}
	defer f.Close()
	if ext == ".flac" {
		m = readFLAC(f)
		sf := formatFLAC(f)
		var header [8]byte
		if _, e := f.ReadAt(header[:], 18); e == nil && sf.rate > 0 {
			word := binary.BigEndian.Uint64(header[:])
			t.Hz = sf.rate
			t.format = fmt.Sprintf("%d-bit · %g kHz", (word>>36&31)+1, float64(word>>44)/1000)
		}
		if sf.rate != 0 {
			t.Duration = float64(sf.samples) / float64(sf.input)
			if a.aac != nil {
				a.streams[t.URL] = sf
				t.AAC = true
				t.Aptx = a.aac.aptx != "" && sf.channels == 2
				t.Kbps = uint16(sf.kbps())
			}
		}
	} else {
		m = readMP3(f, nil)
	}
	if m.Title != "" {
		t.Title = m.Title
	}
	if m.Artist != "" {
		t.Artist = m.Artist
	}
	t.Number = number(m.Number)
	t.Disc = number(m.Disc)
	return m
}
func makeRecord(rel string, meta flacInfo, t track) (string, record) {
	group := meta.GroupArtist
	if group == "" {
		group = meta.Artist
	}
	title := meta.Album
	key := "tags/" + strings.ToLower(group) + "\x00" + strings.ToLower(title)
	if title == "" {
		key = "untagged/" + path.Dir(rel)
		title = "Singles"
		if group == "" {
			group = t.Artist
		}
		if path.Dir(rel) != "." {
			title = "Untitled album"
		}
	}
	year := ""
	if len(meta.Year) >= 4 && number(meta.Year[:4]) >= 1000 {
		year = meta.Year[:4]
	}
	return key, record{Title: title, Artist: group, Year: year, Genre: meta.Genre, Format: t.format}
}

// Match the existing CompásOS 1.6.5 cover cache. Only album and album artist
// participate in the key. No browser-supplied file names are accepted.
func artID(m flacInfo) string {
	artist := m.GroupArtist
	if artist == "" {
		artist = m.Artist
	}
	if artist == "" || m.Album == "" {
		return ""
	}
	h := fnv.New64a()
	b := []byte(m.Album + "\x00" + artist)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 32
		}
	}
	h.Write(b)
	return fmt.Sprintf("%016x", h.Sum64())
}
func parseText(b []byte) string {
	if len(b) < 2 {
		return ""
	}
	enc, b := b[0], b[1:]
	var text string
	switch enc {
	case 0:
		r := make([]rune, len(b))
		for i, c := range b {
			r[i] = rune(c)
		}
		text = string(r)
	case 1, 2:
		var order binary.ByteOrder = binary.BigEndian
		if len(b) > 1 && b[0] == 255 && b[1] == 254 {
			order = binary.LittleEndian
			b = b[2:]
		} else if len(b) > 1 && b[0] == 254 && b[1] == 255 {
			b = b[2:]
		}
		r := make([]uint16, len(b)/2)
		for i := range r {
			r[i] = order.Uint16(b[i*2:])
		}
		text = string(utf16.Decode(r))
	case 3:
		if utf8.Valid(b) {
			text = string(b)
		}
	}
	field, _, _ := strings.Cut(text, "\x00")
	return strings.TrimSpace(field)
}
func syncInt(b []byte) int {
	var n int
	for _, c := range b {
		if c&128 != 0 {
			return -1
		}
		n = n*128 + int(c)
	}
	return n
}
func readMP3(f io.ReaderAt, art *segment) flacInfo {
	var m flacInfo
	var h [10]byte
	if _, e := f.ReadAt(h[:], 0); e != nil || string(h[:3]) != "ID3" || (h[3] != 3 && h[3] != 4) || h[5]&0xc0 != 0 {
		return m
	}
	version := h[3]
	end := 10 + syncInt(h[6:])
	if end > 32<<20 {
		return m
	}
	for i, off := 0, 10; i < 200 && off+10 <= end; i++ {
		if _, e := f.ReadAt(h[:], int64(off)); e != nil || h[0] == 0 {
			break
		}
		tag := string(h[:4])
		n := int(binary.BigEndian.Uint32(h[4:8]))
		if version == 4 {
			n = syncInt(h[4:8])
		}
		off += 10
		if n <= 0 || n > end-off {
			break
		}
		if tag == "APIC" && art != nil {
			b := make([]byte, min(n, 512))
			if _, e := f.ReadAt(b, int64(off)); e == nil {
				for k := 2; k+4 < len(b); k++ {
					if string(b[k:k+3]) == "\xff\xd8\xff" || string(b[k:k+4]) == "\x89PNG" {
						*art = segment{int64(off + k), int64(n - k)}
						return m
					}
				}
			}
		}
		if h[9] == 0 && n <= 2048 && tag[0] == 'T' {
			b := make([]byte, n)
			if _, e := f.ReadAt(b, int64(off)); e != nil {
				break
			}
			v := parseText(b)
			switch tag {
			case "TCON":
				m.Genre = v
			case "TALB":
				m.Album = v
			case "TPE1":
				m.Artist = v
			case "TPE2":
				m.GroupArtist = v
			case "TIT2":
				m.Title = v
			case "TYER", "TDRC":
				m.Year = v
			case "TRCK":
				m.Number = v
			case "TPOS":
				m.Disc = v
			}
		}
		off += n
	}
	return m
}
