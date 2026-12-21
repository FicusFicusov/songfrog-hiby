package main

import (
	"bytes"
	"context"
	"encoding/binary"
	xdraw "golang.org/x/image/draw"
	"image"
	"image/jpeg"
	_ "image/png"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// Optional, unselected preview in the app's private data directory. The
// filename comes only from the current versioned art map. This is never
// treated as an album cover or substituted for a listener's choice.
func (a *album) suggestion(name string) (*os.File, int64) {
	if len(name) != 32 || !filepath.IsAbs(a.likes.dir) {
		return nil, 0
	}
	root, err := os.OpenRoot(a.likes.dir)
	if err != nil {
		return nil, 0
	}
	defer root.Close()
	f, size := regular(root, "songfrog-preview-"+path.Base(name))
	if f == nil {
		return nil, 0
	}
	if size > 256<<10 || size < 4 {
		f.Close()
		return nil, 0
	}
	return f, size
}

func (a *album) cover(w http.ResponseWriter, r *http.Request, name string) {
	ref, ok := a.art[name]
	if !ok {
		http.NotFound(w, r)
		return
	}
	select {
	case a.artGate <- struct{}{}:
		defer func() { <-a.artGate }()
	case <-r.Context().Done():
		return
	}
	if r.URL.Query().Get("suggestion") == "1" {
		if _, missing := a.uncovered[name]; missing {
			if f, size := a.suggestion(name); f != nil {
				defer f.Close()
				w.Header().Set("Content-Type", "image/jpeg")
				http.ServeContent(w, r, name, time.Time{}, io.NewSectionReader(f, 0, size))
				return
			}
		}
		http.NotFound(w, r)
		return
	}
	cover := a.thumbnail(ref)
	if cover == nil {
		if a.uncovered != nil {
			if _, ok := a.uncovered[name]; !ok {
				a.uncovered[name] = [32]byte{}
			}
			if f, _ := a.suggestion(name); f != nil {
				f.Close()
				w.Header().Set("X-SongFrog-Suggestion", "1")
			}
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	var b bytes.Buffer
	if jpeg.Encode(&b, cover, &jpeg.Options{Quality: 82}) != nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	if len(name) == len("art/")+24+len(".jpg") {
		w.Header().Set("Cache-Control", "private, max-age=2592000, immutable")
	}
	http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(b.Bytes()))
}

func regular(root *os.Root, rel string) (*os.File, int64) {
	st, err := root.Lstat(rel)
	if err != nil || !st.Mode().IsRegular() {
		return nil, 0
	}
	f, err := root.Open(rel)
	if err != nil {
		return nil, 0
	}
	return f, st.Size()
}

func (a *album) thumbnail(ref coverRef) image.Image {
	if a.cacheDir != "" && ref.key != "" {
		if card, e := os.OpenRoot(a.cacheDir); e == nil {
			defer card.Close()
			if f, size := regular(card, ref.compasArt()); f != nil {
				im := readBMP(f, size)
				f.Close()
				if im != nil {
					return im
				}
			}
		}
	}
	// Only conventional artwork names in the same selected folder qualify.
	dir := path.Dir(ref.rel)
	entries, _ := fs.ReadDir(a.root.FS(), dir)
	for rank := range artNames {
		for _, entry := range entries {
			if !entry.Type().IsRegular() || artRank(entry.Name()) != rank {
				continue
			}
			if f, size := regular(a.root, path.Join(dir, entry.Name())); f != nil {
				im := a.photo(f, segment{0, size})
				f.Close()
				if im != nil {
					return im
				}
			}
		}
	}
	if im := a.embedded(ref.rel); im != nil {
		return im
	}
	for _, rel := range ref.other {
		if im := a.embedded(rel); im != nil {
			return im
		}
	}
	return nil
}
func (a *album) embedded(rel string) image.Image {
	f, _ := regular(a.root, rel)
	if f == nil {
		return nil
	}
	defer f.Close()
	var art segment
	switch strings.ToLower(path.Ext(rel)) {
	case ".flac":
		art = picture(f)
	case ".mp3":
		readMP3(f, &art)
	}
	return a.photo(f, art)
}

func picture(f io.ReaderAt) segment {
	var b [4]byte
	if _, e := f.ReadAt(b[:], 0); e != nil || string(b[:]) != "fLaC" {
		return segment{}
	}
	field := func(pos int64) int64 {
		if _, e := f.ReadAt(b[:], pos); e != nil {
			return 1 << 32
		}
		return int64(binary.BigEndian.Uint32(b[:]))
	}
	off := int64(4)
	for i := 0; i < 64 && off < 64<<20; i++ {
		if _, e := f.ReadAt(b[:], off); e != nil {
			break
		}
		last, kind, n := b[0]&128 != 0, b[0]&127, int64(binary.BigEndian.Uint32(b[:])&0xffffff)
		off += 4
		if kind == 6 && n >= 32 {
			pos := off + 8 + field(off+4)
			if pos+24 <= off+n {
				pos += 20 + field(pos)
				if pos+4 <= off+n {
					size := field(pos)
					if size > 0 && pos+4+size <= off+n {
						return segment{pos + 4, size}
					}
				}
			}
		}
		off += n
		if last {
			break
		}
	}
	return segment{}
}

func boundedPhoto(f io.ReaderAt, s segment) image.Image {
	if s.size <= 0 || s.size > 6<<20 {
		return nil
	}
	r := io.NewSectionReader(f, s.start, s.size)
	cfg, kind, e := image.DecodeConfig(r)
	if e != nil || (kind != "jpeg" && kind != "png") || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 3000 || cfg.Height > 3000 {
		return nil
	}
	limit := 1600000
	if kind == "png" {
		limit = 650000
	}
	if cfg.Width*cfg.Height > limit {
		return nil
	}
	r.Seek(0, io.SeekStart)
	im, _, e := image.Decode(r)
	if e != nil {
		return nil
	}
	bounds := im.Bounds()
	side := min(bounds.Dx(), bounds.Dy())
	x, y := (bounds.Dx()-side)/2, (bounds.Dy()-side)/2
	dst := image.NewRGBA(image.Rect(0, 0, 180, 180))
	xdraw.NearestNeighbor.Scale(dst, dst.Bounds(), im, image.Rect(x, y, x+side, y+side), xdraw.Src, nil)
	return dst
}

// v4 cache files have 24-bit BGR rows and a standard bottom-up DIB.
// Reduce 480 to 240 with a two-line buffer on the small player.
func readBMP(f io.Reader, size int64) image.Image {
	if size != 54+480*480*3 {
		return nil
	}
	var head [54]byte
	if _, e := io.ReadFull(f, head[:]); e != nil {
		return nil
	}
	u := func(n int) uint32 { return binary.LittleEndian.Uint32(head[n:]) }
	if string(head[:2]) != "BM" || u(10) != 54 || u(14) != 40 || u(18) != 480 || u(22) != 480 || u(26) != 24<<16|1 || u(30) != 0 {
		return nil
	}
	dst := image.NewRGBA(image.Rect(0, 0, 240, 240))
	var rows [2880]byte
	for y := 239; y >= 0; y-- {
		if _, e := io.ReadFull(f, rows[:]); e != nil {
			return nil
		}
		for x := 0; x < 240; x++ {
			out := y*dst.Stride + 4*x
			for c := 0; c < 3; c++ {
				p := x*6 + 2 - c
				dst.Pix[out+c] = byte((int(rows[p]) + int(rows[p+3]) + int(rows[p+1440]) + int(rows[p+1443]) + 2) / 4)
			}
			dst.Pix[out+3] = 255
		}
	}
	return dst
}

// The small player cannot allocate an entire high-resolution JPEG.
// Keep the image helper separate from the audio process and bound its input.
func (a *album) photo(f *os.File, s segment) image.Image {
	if s.size <= 0 || s.size > 24<<20 {
		return nil
	}
	if im := boundedPhoto(f, s); im != nil {
		return im
	}
	if a.aac == nil {
		return nil
	}
	var h [3]byte
	if _, e := f.ReadAt(h[:], s.start); e != nil || h != [3]byte{255, 216, 255} {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, a.aac.exe, "thumbnail")
	cmd.Stdin = io.NewSectionReader(f, s.start, s.size)
	cmd.Env = []string{"LANG=C"}
	data, e := cmd.Output()
	if e != nil || len(data) != 240*240*3 {
		return nil
	}
	im := image.NewRGBA(image.Rect(0, 0, 240, 240))
	for i := 0; i < 240*240; i++ {
		copy(im.Pix[4*i:4*i+3], data[3*i:3*i+3])
		im.Pix[4*i+3] = 255
	}
	return im
}
