package main

import (
	"crypto/sha256"
	"fmt"
	"hash"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"
)

var artNames = []string{"cover", "front", "folder", "album", "albumart"}

func artRank(name string) int {
	lower := strings.ToLower(name)
	ext := path.Ext(lower)
	if ext != ".jpg" && ext != ".jpeg" && ext != ".png" {
		return -1
	}
	return slices.Index(artNames, strings.TrimSuffix(lower, ext))
}

func (ref coverRef) compasArt() string { return ".compas/albumart/v4-" + ref.key + ".480x480.bmp" }

// Only version inputs used by the thumbnailer. Numeric routes used by
// older clients remain uncacheable. No media bytes are read for this key.
func markArt(h hash.Hash, rel string, st fs.FileInfo) {
	fmt.Fprintf(h, "%s\x00%d/%d\x00", rel, st.Size(), st.ModTime().UnixNano())
}
func (a *album) versionArt(records []record, sidecars map[string][]string, stamps map[string]fs.FileInfo) {
	var card *os.Root
	if a.cacheDir != "" {
		card, _ = os.OpenRoot(a.cacheDir)
		if card != nil {
			defer card.Close()
		}
	}
	for i, rec := range records {
		ref := a.art[rec.Art]
		h := sha256.New()
		fmt.Fprintf(h, "thumb1/%s\x00", rec.ID)
		for _, name := range sidecars[path.Dir(ref.rel)] {
			markArt(h, name, stamps[name])
		}
		if card != nil && ref.key != "" {
			if st, err := card.Lstat(ref.compasArt()); err == nil && st.Mode().IsRegular() {
				markArt(h, ref.compasArt(), st)
			}
		}
		for _, rel := range ref.paths() {
			if st := stamps[rel]; st != nil {
				markArt(h, rel, st)
			}
		}
		version := fmt.Sprintf("art/%x.jpg", h.Sum(nil)[:12])
		records[i].Art = version
		records[i].Embed = ref.writable
		a.art[version] = ref
	}
}

func (ref coverRef) paths() []string { return append([]string{ref.rel}, ref.other...) }
