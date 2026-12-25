package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"embed"
	"encoding/base32"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"path"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/text/unicode/norm"
)

// No sample files in the device binary. The live catalog is built in memory.
//
//go:embed docs/connect.js docs/aptx.js docs/manifest.webmanifest docs/app-icon.png docs/open.js docs/index.html docs/player.js docs/style.css docs/pond.js docs/inter-tight.woff2 docs/songfrog.png docs/shore.png docs/frog.png
var frontend embed.FS

// A saved tab can survive an app update even if the card did not change.
//
//go:embed compas/app.json
var appManifest []byte

func pageRevision(manifest, catalog []byte) string {
	h := sha256.New()
	h.Write(manifest)
	h.Write([]byte{0})
	h.Write(catalog)
	return fmt.Sprintf("%x", h.Sum(nil)[:12])
}

var types = map[string]string{".mp3": "audio/mpeg", ".m4a": "audio/mp4", ".flac": "audio/flac", ".aac": "audio/aac", ".wav": "audio/wav"}
var uiTypes = map[string]string{"manifest.webmanifest": "application/manifest+json", "app-icon.png": "image/png", "open.js": "text/javascript", "frog.png": "image/png", "index.html": "text/html", "style.css": "text/css", "player.js": "text/javascript", "pond.js": "text/javascript", "inter-tight.woff2": "font/woff2", "songfrog.png": "image/png", "shore.png": "image/png"}

const catalogLimit = 5000
const musicFolder = "SongFrog-Music"

var errCatalogLimit = errors.New("select a smaller music directory (max 5000 tracks for this test)")

type track struct {
	From     uint8 `json:"from,omitempty"`
	Hz       int   `json:"hz,omitempty"`
	Follows  bool  `json:"join,omitempty"`
	format   string
	ID       string  `json:"id"`
	Group    int     `json:"g"`
	Number   int     `json:"n,omitempty"`
	Disc     int     `json:"d,omitempty"`
	Duration float64 `json:"duration,omitempty"`
	Aptx     bool    `json:"aptx,omitempty"`
	AAC      bool    `json:"aac,omitempty"`
	Kbps     uint16  `json:"kbps,omitempty"`
	Title    string  `json:"title"`
	Artist   string  `json:"artist"`
	URL      string  `json:"url"`
}
type album struct {
	usb         bool
	uncovered   map[string][32]byte
	activity    *userActivity
	listening   chan struct{}
	follow      map[string]string
	likes       likeStore
	statsMu     sync.Mutex
	page        *libraryPage
	playerName  string
	catalogJSON []byte
	aac         *converter
	streams     map[string]streamFormat
	art         map[string]coverRef
	artGate     chan struct{}
	cacheDir    string
	root        *os.Root
	files       map[string]string
	index       []byte
	token       string
	home        *bookmark
	revision    string
}

func openAlbum(dir string) (*album, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	return scanAlbum(root, nil)
}

// scanAlbum owns root, including on failure. With a folder selection it only
// descends into the named top-level folders and never serves loose files.
func scanAlbum(root *os.Root, folders map[string]bool) (*album, error) {
	dir := ""
	if folders != nil {
		dir = root.Name()
	}
	return scanLibrary(root, folders, dir, libraryOptions{})
}

type libraryOptions struct {
	usb      string
	data     string
	readOnly bool
	ctx      context.Context
}

func scanLibrary(root *os.Root, folders map[string]bool, card string, opts libraryOptions) (*album, error) {
	a := &album{uncovered: map[string][32]byte{}, root: root, listening: make(chan struct{}, 1), files: make(map[string]string), streams: make(map[string]streamFormat), art: make(map[string]coverRef), artGate: make(chan struct{}, 1)}
	a.cacheDir = card
	a.follow = map[string]string{}
	a.likes.allowed = map[string]bool{}
	if opts.usb == "" {
		a.aac = newConverter()
		a.likes.dir = os.Getenv("COMPAS_APP_DATA")
	} else {
		a.usb = true
		a.likes.dir = opts.data
	}
	var parts []albumPart
	sidecars := map[string][]string{}
	stamps := map[string]fs.FileInfo{}
	catalog := struct {
		USB       string   `json:"usb,omitempty"`
		ReadOnly  bool     `json:"readOnly,omitempty"`
		OnlineArt bool     `json:"onlineArt,omitempty"`
		Source    string   `json:"source"`
		Records   []record `json:"albums"`
		Tracks    []track  `json:"tracks"`
		ViaPlayer bool     `json:"viaPlayer"`
	}{Source: "HiBy · Bluetooth", Tracks: []track{}, ViaPlayer: true}
	if opts.usb != "" {
		catalog.Source = "HiBy · USB"
		catalog.USB, catalog.ReadOnly = opts.usb, opts.readOnly
	} else if filepath.IsAbs(a.likes.dir) {
		pref := filepath.Join(a.likes.dir, "songfrog-search-v1")
		if st, e := os.Lstat(pref); e == nil && st.Mode().IsRegular() && st.Size() < 32 {
			if b, e := os.ReadFile(pref); e == nil && strings.TrimSpace(string(b)) == "musicbrainz" {
				catalog.OnlineArt = true
			}
		}
	}
	// macOS returns decomposed names for FAT/exFAT. The card itself and
	// the HiBy scanner use composed names. Keep the original path for I/O.
	identity := func(name string) string {
		if opts.usb == "storage" {
			return norm.NFC.String(name)
		}
		return name
	}
	if opts.usb == "storage" && folders != nil {
		normalized := make(map[string]bool, len(folders))
		for folder := range folders {
			normalized[identity(folder)] = true
		}
		folders = normalized
	}
	err := fs.WalkDir(root.FS(), ".", func(rel string, e fs.DirEntry, err error) error {
		if opts.ctx != nil && opts.ctx.Err() != nil {
			return opts.ctx.Err()
		}
		if err != nil {
			return err
		}
		if rel != "." && strings.HasPrefix(e.Name(), ".") {
			if e.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if folders[""] && rel != "." && !strings.Contains(rel, "/") && e.IsDir() {
			switch strings.ToLower(rel) {
			case "songfrog-music", "system volume information", "lost.dir", "recycler", "$recycle.bin":
				return fs.SkipDir
			}
		}
		if folders != nil && !folders[""] && rel != "." && !strings.Contains(rel, "/") {
			if e.IsDir() && !folders[identity(rel)] {
				return fs.SkipDir
			}
			return nil
		}
		if !e.Type().IsRegular() {
			return nil
		}
		ext := strings.ToLower(path.Ext(rel))
		if _, ok := types[ext]; !ok {
			if artRank(e.Name()) >= 0 {
				if st, e := e.Info(); e == nil {
					sidecars[path.Dir(rel)] = append(sidecars[path.Dir(rel)], rel)
					stamps[rel] = st
				}
			}
			return nil
		}
		if len(a.files) >= catalogLimit {
			return errCatalogLimit
		}
		stamps[rel], _ = e.Info()
		title := strings.TrimSuffix(identity(e.Name()), path.Ext(rel))
		artist, song, ok := strings.Cut(title, " - ")
		if !ok || song == "" {
			song = title
			artist = ""
		}
		url := "media/" + strconv.Itoa(len(a.files)) + ext
		item := track{Title: song, Artist: artist, URL: url}
		sum := sha256.Sum256([]byte(identity(rel)))
		item.ID = fmt.Sprintf("%x", sum[:10])
		if a.likes.allowed[item.ID] {
			return errFolderList
		}
		a.likes.allowed[item.ID] = true
		meta := a.metadata(rel, ext, &item)
		key, rec := makeRecord(identity(rel), meta, item)
		parts = append(parts, albumPart{rec, key, artID(meta), rel})
		catalog.Tracks = append(catalog.Tracks, item)
		a.files[url] = rel
		return nil
	})
	if err != nil {
		root.Close()
		return nil, err
	}
	catalog.Records = a.groupAlbums(parts, catalog.Tracks)
	a.versionArt(catalog.Records, sidecars, stamps)
	if opts.usb == "" {
		a.importLikes(catalog.Tracks)
		a.plan(catalog.Tracks)
		arrivals(a.likes.dir, catalog.Records, time.Now())
	} else {
		// Mounting a card must not import, re-index or rewrite anything.
		if state, e := a.likes.read(); e == nil {
			for i, t := range catalog.Tracks {
				catalog.Tracks[i].From = state.Imported[t.ID]
			}
		}
		for i := range catalog.Records {
			catalog.Records[i].Embed = false
		}
		loadArrivals(a.likes.dir, catalog.Records, time.Now(), false)
	}
	data, err := json.Marshal(catalog)
	if err != nil {
		root.Close()
		return nil, err
	}
	a.index = append([]byte("window.library = "), data...)
	a.revision = pageRevision(appManifest, data)
	a.index = fmt.Appendf(a.index[:len(a.index)-1], `,"revision":%q};`, a.revision)
	a.catalogJSON = a.index[len("window.library = ") : len(a.index)-1]
	a.page = buildPage(a.index)
	// Only the selected phone on this link is allowed in.
	// An additional random path avoids exposing the library from the root URL.
	a.token = sessionPath()
	return a, nil
}
func sessionPath() string {
	var nonce [8]byte
	rand.Read(nonce[:])
	return "/" + strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(nonce[:])) + "/"
}
func (a *album) handler(phone netip.Addr) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; connect-src 'self' https://musicbrainz.org https://coverartarchive.org https://archive.org https://*.archive.org; media-src 'self' blob:; img-src 'self' data: blob:; style-src 'self' 'unsafe-inline'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'")
		if a.usb {
			w.Header().Set("Content-Security-Policy", "default-src 'self'; connect-src 'self'; media-src 'self' blob:; img-src 'self' data: blob:; style-src 'self' 'unsafe-inline'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'")
		}
		from, err := netip.ParseAddrPort(r.RemoteAddr)
		if err != nil || from.Addr().Unmap() != phone {
			http.NotFound(w, r)
			return
		}
		if a.home.landing(w, r) {
			return
		}
		// A status refresh is never an interaction. Keep it read-only and
		// restricted to the same private URL as the library.
		if r.URL.Path == a.token+"power" && r.Method == "GET" {
			b := a.activity.batteryLevel()
			if !b.known {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"percent":%d,"plugged":%t}`, b.percent, b.plugged)
			return
		}
		if !strings.HasPrefix(r.URL.Path, a.token) && r.URL.Path != strings.TrimSuffix(a.token, "/") {
			http.NotFound(w, r)
			return
		}
		if !a.activity.enter() {
			http.Error(w, "Session ended", http.StatusServiceUnavailable)
			return
		}
		defer a.activity.leave()
		if r.URL.Path == a.token+"revision" && r.Method == "GET" {
			w.Header().Set("Content-Type", "text/plain")
			io.WriteString(w, a.revision)
			return
		}
		if r.URL.Path == a.token+"aptx-event" && r.Method == "POST" && r.Header.Get("X-SongFrog") == "1" &&
			(r.Header.Get("Origin") == "" || strings.EqualFold(r.Header.Get("Origin"), "http://"+r.Host)) {
			aptxEvent(w, r)
			return
		}
		if r.URL.Path == a.token+"listening" && r.Method == "POST" && r.Header.Get("X-SongFrog") == "1" &&
			(r.Header.Get("Origin") == "" || strings.EqualFold(r.Header.Get("Origin"), "http://"+r.Host)) {
			state := r.Header.Get("X-SongFrog-State")
			id := r.Header.Get("X-SongFrog-Window")
			if len(id) > 32 || state != "" && state != "paused" && state != "browse" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if state != "browse" {
				a.activity.playback(id, state)
				select {
				case a.listening <- struct{}{}:
				default:
				}
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.URL.Path == a.token+"stats" && (r.Method == "POST" || r.Method == "GET") {
			a.serveStats(w, r)
			return
		}
		if r.URL.Path == a.token+"likes" && (r.Method == "POST" || r.Method == "GET") {
			a.likes.serve(w, r)
			return
		}
		if r.Method == "POST" && strings.HasPrefix(r.URL.Path, a.token+"art/") {
			a.embed(w, r, strings.TrimPrefix(r.URL.Path, a.token))
			return
		}
		if r.Method != "GET" && r.Method != "HEAD" {
			w.Header().Set("Allow", "GET, HEAD")
			w.WriteHeader(405)
			return
		}
		if r.URL.Path == strings.TrimSuffix(a.token, "/") {
			http.Redirect(w, r, a.token, 302)
			return
		}
		name, ok := strings.CutPrefix(r.URL.Path, a.token)
		if !ok {
			http.NotFound(w, r)
			return
		}
		// Only the static interface at the pinned address is reusable offline.
		// Keep the self-contained player for temporary addresses and rollbacks.
		if a.home != nil && len(a.catalogJSON) > 0 && name == "" && strings.EqualFold(r.Host, fmt.Sprintf("%s:%d", a.home.host, port)) {
			// The UI checks the player version on every launch, even with a
			// fresh HTTP cache. A week away should not force an online start.
			w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
			launchPage().serve(w, r)
			return
		}
		if name == "library.json" && len(a.catalogJSON) > 0 {
			a.serveCatalog(w, r)
			return
		}
		if name == "" || name == "index.html" {
			a.page.serve(w, r)
			return
		}
		if strings.HasPrefix(name, "art/") {
			a.cover(w, r, name)
			return
		}
		if strings.HasPrefix(name, "stream/") {
			a.stream(w, r, name)
			return
		}
		if name == "tags.ndjson" {
			a.tags(w, r)
			return
		}
		raw, mime := a.index, "text/javascript"
		if t, ok := uiTypes[name]; ok {
			raw, err = frontend.ReadFile("docs/" + name)
			if err != nil {
				http.NotFound(w, r)
				return
			}
			mime = t
		} else if name != "catalog.js" {
			rel, ok := a.files[name]
			if !ok {
				http.NotFound(w, r)
				return
			}
			info, err := a.root.Lstat(rel)
			if err != nil || !info.Mode().IsRegular() {
				http.NotFound(w, r)
				return
			}
			file, err := a.root.Open(rel)
			if err != nil {
				http.NotFound(w, r)
				return
			}
			defer file.Close()
			w.Header().Set("Content-Type", types[path.Ext(name)])
			if path.Ext(name) == ".flac" && r.URL.Query().Get("listen") == "1" {
				http.ServeContent(w, r, name, info.ModTime(), listenFLAC(file, info.Size()))
			} else {
				http.ServeContent(w, r, name, info.ModTime(), file)
			}
			return
		}
		if strings.HasPrefix(mime, "text/") {
			mime += "; charset=utf-8"
		}
		w.Header().Set("Content-Type", mime)
		w.Header().Set("Content-Length", strconv.Itoa(len(raw)))
		if r.Method == "GET" {
			_, _ = w.Write(raw)
		}
	})
}

func server(h http.Handler) *http.Server {
	return &http.Server{Handler: h, ReadHeaderTimeout: 12 * time.Second, IdleTimeout: 35 * time.Second, MaxHeaderBytes: 16384}
}

// Resolve both names for the card. Compás mounts it below /usr/data
// and exposes /data as an alias. Reject the mount itself and symlink escapes.
func cardFolder(dir string, roots ...string) (string, error) {
	folder, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", err
	}
	for _, root := range roots {
		resolved, e := filepath.EvalSymlinks(root)
		if e != nil || resolved == "/" {
			continue
		}
		rel, e := filepath.Rel(resolved, folder)
		if e == nil && rel != "." && filepath.IsLocal(rel) {
			return folder, nil
		}
	}
	return "", errors.New("choose a music subfolder on the microSD card")
}

func startPlayer(dial func(context.Context, mac) (*panLink, error)) error {
	debug.SetMemoryLimit(14 << 20)
	phone := flag.String("phone", "", "address of an already paired device")
	directory := flag.String("music", "", "override the card's folder selection with one music subfolder")
	flag.Parse()
	addr, err := net.ParseMAC(*phone)
	if err != nil || len(addr) != 6 || flag.NArg() != 0 {
		return errors.New("select a paired device with -phone AA:BB:CC:DD:EE:FF")
	}
	var a *album
	if *directory == "" {
		card := "/data/mnt/sd_0"
		if _, e := os.Stat(card); os.IsNotExist(e) {
			card = "/mnt/sd_0"
		}
		a, err = openCard(card)
	} else {
		folder, e := cardFolder(*directory, "/data/mnt/sd_0", "/mnt/sd_0")
		if e != nil {
			return e
		}
		a, err = openAlbum(folder)
	}
	if err != nil {
		return err
	}
	defer a.root.Close()
	defer a.stopCodec()
	if len(a.files) == 0 {
		return errors.New("no supported music files in selected directory")
	}
	session, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	return playSession(session, a, mac(addr), dial, func(address string) error {
		fmt.Println("Open in a browser on the paired device:", address)
		return nil
	})
}

var errBookmark = errors.New("saved address unavailable")
var errDial = errors.New("Bluetooth channel unavailable")

func playSession(ctx context.Context, a *album, peer mac, dial func(context.Context, mac) (*panLink, error), show func(string) error) error {
	return playWhenReady(ctx, a.likes.dir, peer, dial, func(context.Context) *album { return a }, show)
}

// Bluetooth and the local address can be ready before the scan finishes.
// No request can reach the catalog before the card is validated.
func playWhenReady(ctx context.Context, dir string, peer mac, dial func(context.Context, mac) (*panLink, error), library func(context.Context) *album, show func(string) error) error {
	link, err := dial(ctx, peer)
	if err != nil {
		return fmt.Errorf("%w: %w", errDial, err)
	}
	link.home = remembered(dir, peer)
	return link.serveLink(ctx, func(session context.Context, ln net.Listener, phone netip.Addr, lease time.Duration) error {
		a := library(session)
		if a == nil {
			return session.Err()
		}
		a.home = link.home
		a.playerName = link.playerName
		address := ln.Addr().String()
		var suffix string
		if a.home != nil {
			a.home.direct = ln.Addr().String()
			a.token = a.home.path
			if link.incoming {
				// The QR and an icon saved before the role change now open exactly the same URL.
				address = fmt.Sprintf("%s:%d", a.home.host, port)
			} else {
				suffix = "open"
			}
		} else {
			a.token = sessionPath()
		}
		// The library survives retries. Block late requests from this link
		// before handing its files and stream converter to another link.
		handler := a.handler(phone)
		var requests sync.RWMutex
		closed := false
		srv := server(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			requests.RLock()
			defer requests.RUnlock()
			if !closed {
				handler.ServeHTTP(w, r)
			}
		}))
		if err := show(fmt.Sprintf("http://%s%s", address, a.token+suffix)); err != nil {
			return err
		}
		if lease > 0 {
			expire := time.AfterFunc(lease, func() { srv.Close() })
			defer expire.Stop()
		}
		defer func() {
			srv.Close()
			// Include any pending cover write in the shutdown.
			requests.Lock()
			closed = true
			requests.Unlock()
		}()
		return srv.Serve(ln)
	})
}
