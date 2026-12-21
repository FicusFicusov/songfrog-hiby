package main

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"hash/fnv"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/alicebob/sqlittle"
	"golang.org/x/text/unicode/norm"
)

const musicCard = "/data/mnt/sd_0"
const stockDatabase = "/data/usrlocal_media.db"

func (a *album) importLikes(tracks []track) {
	if a.cacheDir == "" || !filepath.IsAbs(a.likes.dir) {
		return
	}
	prefix := ""
	if a.root.Name() != a.cacheDir {
		prefix = musicFolder + "/"
	}
	lookup := make(map[string]string, len(tracks))
	for _, t := range tracks {
		rel := norm.NFC.String(prefix + a.files[t.URL])
		if _, exists := lookup[rel]; exists {
			lookup[rel] = ""
		} else {
			lookup[rel] = t.ID
		}
	}
	bits := map[string]uint8{}
	add := func(rel string, source uint8) {
		if !fs.ValidPath(rel) {
			return
		}
		if id := lookup[norm.NFC.String(rel)]; id != "" {
			bits[id] |= source
		}
	}
	if filepath.Clean(a.cacheDir) == musicCard {
		for _, rel := range factoryLikes(stockDatabase) {
			add(rel, 1)
		}
	}
	if card, e := os.OpenRoot(a.cacheDir); e == nil {
		for _, rel := range highRatings(card) {
			add(rel, 2)
		}
		card.Close()
	}
	a.likes.merge(tracks, bits)
}

// The factory database is optional and is never opened for writing.
// A malformed legacy catalog must not prevent playback.
func factoryLikes(file string) (out []string) {
	defer func() {
		if recover() != nil {
			out = nil
		}
	}()
	st, err := os.Lstat(file)
	if err != nil || !st.Mode().IsRegular() || st.Size() < 100 || st.Size() > 128<<20 {
		return nil
	}
	db, err := sqlittle.Open(file)
	if err != nil {
		return nil
	}
	defer db.Close()
	err = db.Select("COLLECT_TABLE", func(row sqlittle.Row) {
		var name string
		if len(out) >= 20000 || row.Scan(&name) != nil || len(name) > 4096 {
			return
		}
		name = strings.ReplaceAll(strings.TrimRight(name, "\x00"), "\\", "/")
		if len(name) > 3 && name[1:3] == ":/" && ((name[0] >= 'A' && name[0] <= 'Z') || (name[0] >= 'a' && name[0] <= 'z')) {
			out = append(out, name[3:])
		}
	}, "path")
	if err != nil {
		return nil
	}
	return out
}

func generation(n uint32) string {
	if n == 0 {
		return ""
	}
	return ".g" + strconv.FormatUint(uint64(n), 10)
}

// A new CompasOS index can reference an older, unchanged filename table.
func tagFiles(card *os.Root) (string, string, bool) {
	var gen uint32
	if f, n := regular(card, ".compas/tagcache.gen"); f != nil {
		defer f.Close()
		if n > 16 {
			return "", "", false
		}
		b, err := io.ReadAll(io.LimitReader(f, 16))
		v, e := strconv.ParseUint(strings.TrimSpace(string(b)), 10, 31)
		if err != nil || e != nil {
			return "", "", false
		}
		gen = uint32(v)
	} else if _, e := card.Lstat(".compas/tagcache.gen"); !os.IsNotExist(e) {
		return "", "", false
	}
	fileGen := gen
	refs := ".compas/tagcache.refs" + generation(gen)
	if f, n := regular(card, refs); f != nil {
		defer f.Close()
		var b [56]byte
		if _, err := io.ReadFull(f, b[:]); err != nil || n != 56 {
			return "", "", false
		}
		u := binary.LittleEndian.Uint32
		h := fnv.New32a()
		h.Write(b[:52])
		if u(b[:]) != 0x54435231 || u(b[4:]) != 1 || u(b[8:]) != gen || u(b[52:]) != h.Sum32() {
			return "", "", false
		}
		fileGen = u(b[48:])
		if fileGen > gen {
			return "", "", false
		}
	} else if _, e := card.Lstat(refs); !os.IsNotExist(e) {
		return "", "", false
	}
	return ".compas/database_idx.tcd" + generation(gen), ".compas/database_4.tcd" + generation(fileGen), true
}

func highRatings(card *os.Root) []string {
	idx, names, ok := tagFiles(card)
	if !ok {
		return nil
	}
	file, n := regular(card, idx)
	if file == nil {
		return nil
	}
	defer file.Close()
	table, size := regular(card, names)
	if table == nil {
		return nil
	}
	defer table.Close()
	u := binary.LittleEndian.Uint32
	var head [24]byte
	var tag [12]byte
	if _, e := io.ReadFull(file, head[:]); e != nil || u(head[:])&^1 != 0x54434810 || u(head[20:]) != 0 {
		return nil
	}
	if _, e := io.ReadFull(table, tag[:]); e != nil || u(tag[:]) != 0x54434810 {
		return nil
	}
	count := u(head[8:])
	if count > 200000 || n != 24+int64(count)*96 {
		return nil
	}
	rows := bufio.NewReader(file)
	var row [96]byte
	var name [4096]byte
	var out []string
	for i := uint32(0); i < count; i++ {
		if _, err := io.ReadFull(rows, row[:]); err != nil {
			return nil
		}
		// tag_rating is stored in inverse order. 1 = five stars, 2 = four.
		if rating := u(row[64:]); (rating != 1 && rating != 2) || u(row[92:])&1 != 0 {
			continue
		}
		pos := int64(u(row[16:]))
		if pos < 12 || pos+8 > size {
			continue
		}
		if _, err := table.ReadAt(tag[:8], pos); err != nil {
			continue
		}
		length := u(tag[:])
		if u(tag[4:]) != i || length == 0 || length > 4096 || pos+8+int64(length) > size {
			continue
		}
		if _, err := table.ReadAt(name[:length], pos+8); err != nil {
			continue
		}
		end := bytes.IndexByte(name[:length], 0)
		if end < 0 {
			continue
		}
		if rel, ok := strings.CutPrefix(string(name[:end]), musicCard+"/"); ok && len(out) < 20000 {
			out = append(out, rel)
		}
	}
	return out
}
