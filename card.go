package main

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

const (
	folderList  = ".apps/songfrog/folders.txt"
	listMaxSize = 256 << 10
)

var errFolderList = errors.New("check the folder names in " + folderList)

// A card with no list keeps the single-folder behavior. An invalid or
// empty list never falls back to a broader scan. Only exact top-level
// directory names are eligible, never paths or individual files.
func selectedFolders(card *os.Root) (map[string]bool, error) {
	// Auto-discovery is an explicit installation choice for a dedicated music card.
	const auto = ".apps/songfrog/library-mode.txt"
	if st, err := card.Lstat(auto); err == nil {
		if !st.Mode().IsRegular() || st.Size() > 64 {
			return nil, errFolderList
		}
		raw, e := card.ReadFile(auto)
		if e != nil || strings.TrimSpace(string(raw)) != "all-music-v1" {
			return nil, errFolderList
		}
		return map[string]bool{"": true}, nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, errFolderList
	}
	st, err := card.Lstat(folderList)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil || !st.Mode().IsRegular() || st.Size() > listMaxSize {
		return nil, errFolderList
	}
	f, err := card.Open(folderList)
	if err != nil {
		return nil, errFolderList
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, listMaxSize+1))
	if err != nil || len(raw) > listMaxSize || !utf8.Valid(raw) {
		return nil, errFolderList
	}
	folders := make(map[string]bool)
	for line := range strings.SplitSeq(strings.TrimPrefix(string(raw), "\uFEFF"), "\n") {
		name := strings.TrimSuffix(line, "\r")
		if name == "" {
			continue
		}
		if strings.HasPrefix(name, ".") || strings.ContainsAny(name, "/\\\r\x00") ||
			strings.TrimSpace(name) == "" || !fs.ValidPath(name) {
			return nil, errFolderList
		}
		folders[name] = true
		if len(folders) > catalogLimit {
			return nil, errFolderList
		}
	}
	if len(folders) == 0 {
		return nil, errFolderList
	}
	return folders, nil
}

func openCard(dir string) (*album, error) {
	return openCardFor(dir, libraryOptions{})
}
func openCardFor(dir string, opts libraryOptions) (*album, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	folders, err := selectedFolders(root)
	if err != nil {
		root.Close()
		return nil, err
	}
	if folders == nil {
		info, e := root.Lstat(musicFolder)
		root.Close()
		if e != nil {
			return nil, e
		}
		if !info.IsDir() {
			return nil, errors.New("expected a music folder")
		}
		single, e := os.OpenRoot(filepath.Join(dir, musicFolder))
		if e != nil {
			return nil, e
		}
		return scanLibrary(single, nil, dir, opts)
	}
	a, err := scanLibrary(root, folders, dir, opts)
	if err == nil && len(a.files) == 0 && !folders[""] {
		a.root.Close()
		return nil, errFolderList
	}
	return a, err
}

func cardLibrary(dir string) func() (*album, error) {
	return func() (*album, error) { return openCard(dir) }
}
