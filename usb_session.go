//go:build darwin || windows || songfrogdesktop || songfrogusb

package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Only accept an installed SongFrog card. A corrupt selection file must
// never silently expand the scan to all top-level directories.
const usbManifest = ".apps/songfrog/app.json"
const usbData = ".apps-data/songfrog"

func usbDir(dir string) bool {
	info, err := os.Lstat(dir)
	return err == nil && info.IsDir()
}
func usbCard(dir string) (bool, error) {
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() {
		return false, err
	}
	path := filepath.Join(dir, usbManifest)
	info, e := os.Lstat(path)
	if e != nil {
		return false, e
	}
	if !info.Mode().IsRegular() || info.Size() > 16<<10 ||
		!usbDir(filepath.Join(dir, ".apps")) || !usbDir(filepath.Join(dir, ".apps/songfrog")) {
		return false, nil
	}
	data, e := os.ReadFile(path)
	if e != nil {
		return false, e
	}
	return usbManifestOK(data), nil
}
func usbManifestOK(data []byte) bool {
	var manifest struct{ ID, Exec string }
	return json.Unmarshal(data, &manifest) == nil && manifest.ID == "songfrog" && manifest.Exec == "songfrog"
}

type usbLibrary struct {
	card          string
	mount, marker os.FileInfo
	dataInfo      os.FileInfo
	a             *album
	readOnly      bool
	handler       http.Handler
	gate          sync.RWMutex
	closed        bool
	streams       context.Context
	stopStreams   context.CancelFunc
}

func sameEntry(path string, info os.FileInfo) bool {
	st, err := os.Lstat(path)
	return err == nil && info != nil && os.SameFile(st, info)
}
func (l *usbLibrary) present() bool {
	return sameEntry(l.card, l.mount) && sameEntry(filepath.Join(l.card, usbManifest), l.marker)
}
func (l *usbLibrary) close() {
	// A paused browser may stop draining a large range request. Stop
	// those reads first; a like or listening-time commit is allowed to finish.
	if l.stopStreams != nil {
		l.stopStreams()
	}
	l.gate.Lock()
	defer l.gate.Unlock()
	if !l.closed {
		l.closed = true
		l.a.root.Close()
	}
}
func (l *usbLibrary) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	l.gate.RLock()
	defer l.gate.RUnlock()
	if l.closed || !l.present() {
		w.WriteHeader(http.StatusGone)
		return
	}
	name, ok := strings.CutPrefix(r.URL.Path, l.a.token)
	if !ok {
		http.NotFound(w, r)
		return
	}
	// The USB companion never offers to download or embed art. The only
	// edits allowed on a writable card are likes and listening counters.
	if r.Method != "GET" && r.Method != "HEAD" &&
		(r.Method != "POST" || l.readOnly || (name != "likes" && name != "stats") || !appWrite(r)) {
		http.NotFound(w, r)
		return
	}
	if l.dataInfo != nil && (!usbDir(filepath.Join(l.card, ".apps-data")) || !sameEntry(l.a.likes.dir, l.dataInfo)) {
		if name == "likes" || name == "stats" || strings.HasPrefix(name, "art/") {
			w.WriteHeader(http.StatusGone)
			return
		}
	}
	if r.Method == "GET" && strings.HasPrefix(name, "media/") {
		done := make(chan struct{})
		stop := context.AfterFunc(l.streams, func() {
			_ = http.NewResponseController(w).SetWriteDeadline(time.Now())
			close(done)
		})
		defer func() {
			if !stop() {
				<-done
			}
		}()
	}
	l.handler.ServeHTTP(w, r)
}

func openUSB(ctx context.Context, card, mode string, allowWrites bool) (*usbLibrary, string) {
	l := &usbLibrary{card: card}
	if ok, e := usbCard(card); !ok {
		if errors.Is(e, os.ErrPermission) {
			return nil, "permission"
		}
		return nil, "card"
	}
	l.mount, _ = os.Lstat(card)
	l.marker, _ = os.Lstat(filepath.Join(card, usbManifest))
	data := filepath.Join(card, usbData)
	if !usbDir(filepath.Join(card, ".apps-data")) || !usbDir(data) {
		data = ""
	} else {
		l.dataInfo, _ = os.Lstat(data)
	}
	l.readOnly = !allowWrites || l.dataInfo == nil || !usbWritable(data)
	var err error
	l.a, err = openCardFor(card, libraryOptions{usb: mode, data: data, ctx: ctx, readOnly: l.readOnly})
	if err != nil {
		switch {
		case errors.Is(err, os.ErrPermission):
			return nil, "permission"
		case errors.Is(err, errCatalogLimit):
			return nil, "limit"
		case errors.Is(err, errFolderList):
			return nil, "folders"
		case errors.Is(err, os.ErrNotExist):
			return nil, "empty"
		default:
			return nil, "read"
		}
	}
	if !l.present() || ctx.Err() != nil {
		l.close()
		return nil, "card"
	}
	if len(l.a.files) == 0 {
		l.close()
		return nil, "empty"
	}
	l.streams, l.stopStreams = context.WithCancel(ctx)
	l.handler = l.a.handler(netip.MustParseAddr("127.0.0.1"))
	return l, ""
}
