// Command package builds the manual install kit and Wi-Fi payload.
// All input files are enumerated. A local music folder is never copied.
package main

import (
	"archive/zip"
	"crypto/sha256"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const name = "SongFrog-CompasOS-R3II-2025"

func check(e error) {
	if e != nil {
		log.Fatal(e)
	}
}
func main() {
	files := map[string]string{
		"README.md":                                  "compas/TEST.md",
		"licenses/InterTight-OFL.txt":                "docs/InterTight-OFL.txt",
		"SongFrog-Music/Short Waves - Waterline.mp3": "docs/demo/01.mp3",
	}
	for _, n := range []string{"app.json", "frog.png", "songfrog", "stream-aac", "stream-aptx"} {
		files["songfrog/"+n] = "build/songfrog/" + n
	}
	check(filepath.WalkDir("licenses", func(path string, d fs.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if !d.IsDir() && !strings.HasPrefix(d.Name(), ".") {
			files[filepath.ToSlash(path)] = path
		}
		return nil
	}))
	var keys []string
	for k := range files {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out, e := os.Create("build/" + name + ".zip")
	check(e)
	z := zip.NewWriter(out)
	var sums strings.Builder
	add := func(path string, data []byte, mode fs.FileMode) {
		h := &zip.FileHeader{Name: name + "/" + path, Method: zip.Deflate}
		h.SetMode(mode)
		h.SetModTime(time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC))
		w, e := z.CreateHeader(h)
		check(e)
		_, e = w.Write(data)
		check(e)
		fmt.Fprintf(&sums, "%x  %s\n", sha256.Sum256(data), path)
	}
	for _, k := range keys {
		meta, e := os.Lstat(files[k])
		check(e)
		if !meta.Mode().IsRegular() || meta.Size() == 0 {
			log.Fatal("invalid input ", k)
		}
		data, e := os.ReadFile(files[k])
		check(e)
		mode := fs.FileMode(0644)
		if k == "songfrog/songfrog" || strings.HasPrefix(k, "songfrog/stream-") {
			mode = 0755
		}
		add(k, data, mode)
	}
	add("library-mode.txt", []byte("all-music-v1\n"), 0644)
	add("SHA256SUMS", []byte(sums.String()), 0644)
	check(z.Close())
	check(out.Close())
}
