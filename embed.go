package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"image/jpeg"
	"io"
	"net/http"
	"os"
	"path"
	"strings"
	"time"
)

var artConflict = errors.New("existing or unsupported metadata")

// All writes use the album selected by the server. Never accept paths or
// tag bytes from the client. Re-encode a bounded square JPEG without EXIF.
func cleanCover(raw []byte) ([]byte, error) {
	c, err := jpeg.DecodeConfig(bytes.NewReader(raw))
	if err != nil || c.Width != c.Height || c.Width < 64 || c.Width > 512 {
		return nil, artConflict
	}
	im, err := jpeg.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, im, &jpeg.Options{Quality: 88}); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// RFC 9639 front cover, with empty description and no indexed palette.
func pictureBlock(photo []byte) ([]byte, error) {
	c, err := jpeg.DecodeConfig(bytes.NewReader(photo))
	if err != nil {
		return nil, err
	}
	b := []byte{6, 0, 0, 0}
	field := func(v int) { b = binary.BigEndian.AppendUint32(b, uint32(v)) }
	field(3)
	field(len("image/jpeg"))
	b = append(b, "image/jpeg"...)
	field(0)
	field(c.Width)
	field(c.Height)
	field(24)
	field(0)
	field(len(photo))
	b = append(b, photo...)
	binary.BigEndian.PutUint32(b, uint32(6<<24|len(b)-4))
	return b, nil
}

type flacEdit struct {
	header   [42]byte
	original os.FileInfo
	done     bool
}

// Reject malformed chains, non-FLAC files and existing pictures. Accept
// the identical block on a retry following an interrupted album transfer.
func inspectFLAC(f *os.File, key string, block []byte) (flacEdit, error) {
	var edit flacEdit
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() < 44 {
		return edit, artConflict
	}
	edit.original = st
	h := edit.header[:]
	if _, e := f.ReadAt(h, 0); e != nil || string(h[:4]) != "fLaC" || h[4]&127 != 0 || !bytes.Equal(h[5:8], []byte{0, 0, 34}) || artID(readFLAC(f)) != key {
		return edit, artConflict
	}
	pos := int64(42)
	last := h[4]&128 != 0
	for count := 1; !last; count++ {
		var field [4]byte
		if count >= 62 || pos > 64<<20 {
			return edit, artConflict
		}
		if _, e := f.ReadAt(field[:], pos); e != nil {
			return edit, e
		}
		kind := field[0] & 127
		if kind == 0 || kind >= 7 {
			return edit, artConflict
		}
		last = field[0]&128 != 0
		length := int64(binary.BigEndian.Uint32(field[:]) & 0xffffff)
		if kind == 6 {
			if length+4 != int64(len(block)) || edit.done {
				return edit, artConflict
			}
			data := make([]byte, length)
			if _, e := f.ReadAt(data, pos+4); e != nil || !bytes.Equal(data, block[4:]) {
				return edit, artConflict
			}
			edit.done = true
		}
		pos += 4 + length
	}
	var frame [2]byte
	if _, e := f.ReadAt(frame[:], pos); e != nil || frame[0] != 0xff || frame[1]&0xfe != 0xf8 {
		return edit, artConflict
	}
	return edit, nil
}

// Stop at a chunk boundary if the session ends. A small buffer bounds
// working memory independently of the song's size.
type cancelReader struct {
	ctx context.Context
	src io.Reader
}

func (r cancelReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.src.Read(p)
}

func editTrack(ctx context.Context, root *os.Root, rel, key string, block []byte) error {
	f, _ := regular(root, rel)
	if f == nil {
		return os.ErrNotExist
	}
	defer f.Close()
	edit, err := inspectFLAC(f, key, block)
	if err != nil || edit.done {
		return err
	}
	return replaceChecked(ctx, root, rel, f, edit, block)
}

func replaceChecked(ctx context.Context, root *os.Root, rel string, f *os.File, edit flacEdit, block []byte) error {
	dir := path.Dir(rel)
	var nonce [12]byte
	if _, e := rand.Read(nonce[:]); e != nil {
		return e
	}
	name := path.Join(dir, ".songfrog-"+hex.EncodeToString(nonce[:])+".tmp")
	tmp, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, edit.original.Mode().Perm())
	if err != nil {
		return err
	}
	defer root.Remove(name)
	// Insert immediately after STREAMINFO. Keep every original block and
	// every audio frame in order. No decoding, recompression or in-place edits.
	insert := append([]byte(nil), block...)
	insert[0] |= edit.header[4] & 128
	edit.header[4] &= 127
	expected := func() io.Reader {
		return cancelReader{ctx, io.MultiReader(bytes.NewReader(edit.header[:]), bytes.NewReader(insert), io.NewSectionReader(f, 42, edit.original.Size()-42))}
	}
	var buf [32768]byte
	n, err := io.CopyBuffer(struct{ io.Writer }{tmp}, expected(), buf[:])
	if err == nil {
		err = tmp.Sync()
	}
	if e := tmp.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	if n != edit.original.Size()+int64(len(insert)) {
		return io.ErrShortWrite
	}
	copyFile, size := regular(root, name)
	if copyFile == nil {
		return os.ErrNotExist
	}
	defer copyFile.Close()
	if size != n {
		return io.ErrUnexpectedEOF
	}
	// Compare the actual read-back to the original, not to a digest of the
	// write buffer. The original remains in place through the entire check.
	var check [32768]byte
	want := expected()
	for remaining := n; remaining > 0; {
		count := min(int64(len(buf)), remaining)
		if _, e := io.ReadFull(want, buf[:count]); e != nil {
			return e
		}
		if _, e := io.ReadFull(copyFile, check[:count]); e != nil {
			return e
		}
		if !bytes.Equal(buf[:count], check[:count]) {
			return artConflict
		}
		remaining -= count
	}
	st, err := root.Lstat(rel)
	if err != nil || !os.SameFile(st, edit.original) || st.Size() != edit.original.Size() || !st.ModTime().Equal(edit.original.ModTime()) {
		return artConflict
	}
	candidate, err := root.Lstat(name)
	written, e := copyFile.Stat()
	if err != nil || e != nil || !os.SameFile(candidate, written) || candidate.Size() != n {
		return artConflict
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := root.Rename(name, rel); err != nil {
		return err
	}
	if parent, e := root.Open(dir); e == nil {
		_ = parent.Sync()
		parent.Close()
	}
	return nil
}

func (a *album) embed(w http.ResponseWriter, r *http.Request, name string) {
	ref, ok := a.art[name]
	if !ok || !ref.writable || len(name) != 32 || !appWrite(r) || r.Header.Get("Content-Type") != "image/jpeg" || r.Header.Get("X-SongFrog-Action") != "embed-flac" {
		http.NotFound(w, r)
		return
	}
	defer r.Body.Close()
	ctl := http.NewResponseController(w)
	ctl.SetReadDeadline(time.Now().Add(30 * time.Second))
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 256<<10))
	ctl.SetReadDeadline(time.Time{})
	if err != nil {
		http.Error(w, "Upload failed", 413)
		return
	}
	select {
	case a.artGate <- struct{}{}:
		defer func() { <-a.artGate }()
	case <-r.Context().Done():
		return
	}
	// Only allow a confirmed missing cover for this session. A slow
	// download or an arbitrary POST must never be taken as permission.
	prior, missing := a.uncovered[name]
	hash := sha256.Sum256(raw)
	if !missing || (prior != [32]byte{} && prior != hash) {
		http.Error(w, "Artwork already present", 409)
		return
	}
	clean, err := cleanCover(raw)
	if err != nil {
		http.Error(w, "Invalid JPEG", 400)
		return
	}
	block, err := pictureBlock(clean)
	if err != nil {
		http.Error(w, "Invalid picture", 400)
		return
	}
	files := ref.paths()
	for _, rel := range files {
		if r.Context().Err() != nil {
			return
		}
		f, _ := regular(a.root, rel)
		if f == nil || !strings.EqualFold(path.Ext(rel), ".flac") {
			if f != nil {
				f.Close()
			}
			http.Error(w, "File unavailable", 409)
			return
		}
		_, e := inspectFLAC(f, ref.fileKey(rel), block)
		f.Close()
		if e != nil {
			http.Error(w, "Check the original files", 409)
			return
		}
	}
	a.uncovered[name] = hash
	w.Header().Set("Content-Type", "application/json")
	count := 0
	for _, rel := range files {
		if err := editTrack(r.Context(), a.root, rel, ref.fileKey(rel), block); err != nil {
			w.WriteHeader(507)
			json.NewEncoder(w).Encode(map[string]int{"saved": count, "total": len(files)})
			return
		}
		count++
	}
	json.NewEncoder(w).Encode(map[string]int{"saved": count, "total": len(files)})
}
