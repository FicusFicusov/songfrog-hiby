package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFixture(t *testing.T, dir, name, data string) {
	t.Helper()
	f := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(f), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func sampleCard(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeFixture(t, dir, musicFolder+"/Sample.mp3", "sample")
	return dir
}

func TestCardFolders(t *testing.T) {
	dir := sampleCard(t)
	for _, name := range []string{"Café/Concert/01.flac", "Café/cover.jpg", "Side B/Two.MP3", "Side B/.unused/Secret.mp3", "Side B/.hidden.mp3", "Other/Unlisted.flac", "Loose.mp3", ".hidden/File.wav"} {
		writeFixture(t, dir, name, "fixture")
	}
	for _, s := range [][2]string{{"Other", "Alias"}, {"../Other", "Side B/Other"}} {
		if err := os.Symlink(s[0], filepath.Join(dir, s[1])); err != nil {
			t.Fatal(err)
		}
	}
	a, err := openCard(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(a.files) != 1 || a.files["media/0.mp3"] != "Sample.mp3" {
		t.Fatal("wrong default library")
	}
	a.root.Close()
	// Use the on-disk spelling on systems that normalize file names.
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var cafe string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "Caf") {
			cafe = e.Name()
		}
	}
	if cafe == "" {
		t.Fatal("missing album")
	}
	writeFixture(t, dir, folderList, "\uFEFFSide B\r\n\r\n"+cafe+"\r\nSide B\nMissing\nAlias\nLoose.mp3")
	a, err = openCard(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer a.root.Close()
	if len(a.files) != 2 || a.files["media/0.flac"] != cafe+"/Concert/01.flac" || a.files["media/1.mp3"] != "Side B/Two.MP3" {
		t.Fatal("wrong folder selection")
	}
	if bytes.Contains(a.index, []byte("Side B")) || bytes.Contains(a.index, []byte(cafe)) {
		t.Fatal("folder names in web response")
	}
}

func TestInvalidCardFolders(t *testing.T) {
	dir := sampleCard(t)
	for _, list := range []string{"", "\n", " ", ".", "..", "/root", "A/B", "A\\B", "\x00", "\xff", ".hidden", musicFolder + "\n../Other", "Missing", strings.Repeat("a", listMaxSize+1)} {
		writeFixture(t, dir, folderList, list)
		if a, err := openCard(dir); a != nil || !errors.Is(err, errFolderList) {
			t.Fatal("unexpected fallback for an invalid selection")
		}
	}
	link := sampleCard(t)
	writeFixture(t, link, ".apps/songfrog/reserved", "")
	if err := os.Symlink("reserved", filepath.Join(link, folderList)); err != nil {
		t.Fatal(err)
	}
	if _, err := openCard(link); !errors.Is(err, errFolderList) {
		t.Fatal("followed list symlink")
	}
}
