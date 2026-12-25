//go:build (darwin || windows || (linux && songfrogdesktop)) && !songfrogusb

package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

//go:embed tools/macusb/connect.html
var usbPage []byte

//go:embed tools/macusb/connect.js
var usbConnect []byte

type usbEndpoint struct {
	mode, token string
	handler     http.Handler
	alive       func(context.Context) bool
	close       func()
}
type usbState struct {
	Platform string `json:"platform,omitempty"`
	State    string `json:"state"`
	Mode     string `json:"mode,omitempty"`
	Path     string `json:"path,omitempty"`
}
type usbDesktop struct {
	host, base string
	bridge     usbADB
	card       string
	adbOnly    bool
	events     bool
	publish    func(usbState, bool)
	wake       chan struct{}
	tabs       int
	seen       time.Time
	bus        usbBus
	sample     func(context.Context) usbBus
	action     chan string
	mu         sync.RWMutex
	status     usbState
	active     *usbEndpoint
}

func pickUSB(paths []string) (string, string) {
	found := ""
	code := "waiting"
	for _, dir := range paths {
		if ok, err := usbCard(dir); ok {
			if found != "" {
				return "", "multiple"
			}
			found = dir
		} else if errors.Is(err, os.ErrPermission) {
			code = "permission"
		} else if usbDir(filepath.Join(dir, ".apps")) || usbDir(filepath.Join(dir, ".compas")) {
			code = "install"
		}
	}
	if found != "" {
		return found, "storage"
	}
	return "", code
}
func (m *usbDesktop) find(ctx context.Context) (string, string) {
	var dir, code string
	if m.card != "" {
		return pickUSB([]string{m.card})
	}
	if !m.adbOnly {
		dir, code = pickUSB(usbVolumes())
		if dir != "" || code == "multiple" {
			return dir, code
		}
		if m.bus.adb == "" {
			if code == "waiting" && m.bus.storage != "" {
				return "", "mount"
			}
			return "", code
		}
	}
	return "", m.bridge.probe(ctx)
}
func (m *usbDesktop) set(state, mode string, end *usbEndpoint) {
	m.mu.Lock()
	defer m.mu.Unlock()
	before := m.status
	m.status = usbState{State: state, Mode: mode}
	m.active = end
	if end != nil {
		m.status.Path = strings.TrimPrefix(end.token, "/")
	}
	if before == m.status {
		return
	}
	opened := m.tabs > 0 || time.Since(m.seen) < time.Second
	if m.publish != nil {
		m.publish(m.status, opened)
	}
	if m.events {
		// Only the app's private pipe sees status. Never print song titles,
		// device identifiers or media session tokens.
		fmt.Println("STATE", state, mode, opened)
	}
}
func (m *usbDesktop) attach(ctx context.Context, dir, mode string) (*usbEndpoint, string) {
	if mode == "adb" {
		return m.bridge.attach(ctx)
	}
	lib, code := openUSB(ctx, dir, "storage", true)
	if lib == nil {
		return nil, code
	}
	return &usbEndpoint{"storage", lib.a.token, lib, func(context.Context) bool { return lib.present() }, lib.close}, ""
}

func (m *usbDesktop) watch(ctx context.Context) {
	var current *usbEndpoint
	var blocked, lastDir, lastMode string
	var held bool
	var released os.FileInfo
	var previousBus usbBus
	var lastProbe time.Time
	var lastMount os.FileInfo
	var retryAt time.Time
	var failures int
	defer func() {
		if current != nil {
			current.close()
		}
	}()
	for ctx.Err() == nil {
		if m.sample != nil && (lastProbe.IsZero() || time.Since(lastProbe) > desktopInterval*time.Second) {
			m.bus = m.sample(ctx)
			lastProbe = time.Now()
		}
		// Disconnect releases ownership until a new physical attachment or
		// "Connect again". Do not lock an ejected disk by re-scanning it.
		if held && ((lastMode == "storage" && (!sameEntry(lastDir, released) || previousBus.storage != "" && m.bus.storage != "" && m.bus.storage != previousBus.storage)) ||
			(lastMode == "adb" && previousBus.adb != m.bus.adb)) {
			held = false
			lastDir, lastMode, blocked = "", "", ""
			m.set("waiting", "", nil)
		}
		if current != nil && !current.alive(ctx) {
			m.set("lost", current.mode, nil)
			current.close()
			current = nil
			lastDir, lastMode, blocked = "", "", ""
		}
		if current == nil && !held && ctx.Err() == nil {
			dir, mode := m.find(ctx)
			if mode != lastMode || dir != lastDir || (mode == "adb" && previousBus.adb != m.bus.adb) || (mode == "storage" && !sameEntry(dir, lastMount)) {
				blocked = ""
				failures = 0
			}
			if blocked != "" && failures <= 2 && (blocked == "link" || blocked == "read") && time.Now().After(retryAt) {
				blocked = ""
			}
			lastDir, lastMode, previousBus = dir, mode, m.bus
			if mode == "storage" {
				lastMount, _ = os.Lstat(dir)
			}

			if blocked != "" {
				m.set(blocked, mode, nil)
			} else if mode == "storage" || mode == "adb" {
				m.set("scanning", mode, nil)
				current, blocked = m.attach(ctx, dir, mode)
				if current == nil {
					failures++
					retryAt = time.Now().Add(time.Duration(failures) * 2 * time.Second)
					m.set(blocked, mode, nil)
				} else {
					m.set("ready", mode, current)
				}
			} else {
				m.set(mode, "", nil)
			}
		}
		delay := 2500 * time.Millisecond
		// The native watcher signals USB attach/detach, mount and wake. Keep
		// a slow fallback in case a notification is lost. ADB needs heartbeats.
		if m.sample != nil && (held || (current == nil && lastMode == "waiting")) {
			delay = desktopInterval * time.Second
		}
		if current == nil && !held && (lastMode == "busy" || lastMode == "settling") {
			delay = 1500 * time.Millisecond
		}
		if !held && lastMode == "handoff" {
			delay = 350 * time.Millisecond
		}
		tick := time.After(delay)
		select {
		case <-ctx.Done():
			return
		case <-tick:
		case <-m.wake:
			lastProbe = time.Time{}
		case action := <-m.action:
			if action == "check" {
				held = false
				lastProbe = time.Time{}
				failures = 0
				blocked = ""
				continue
			}
			if current != nil && current.token == action {
				held = true
				released = lastMount
				m.set("closing", current.mode, nil)
				current.close()
				m.set("closed", current.mode, nil)
				current = nil
			}
		}
	}
}

func (m *usbDesktop) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data: blob:; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'; object-src 'none'; base-uri 'none'")
	path, ok := strings.CutPrefix(r.URL.Path, m.base)
	origin := r.Header.Get("Origin")
	if !ok || r.Host != m.host || (origin != "" && origin != "http://"+m.host) ||
		strings.Contains(path, "..") || strings.Contains(path, "//") || r.URL.RawPath != "" {
		http.NotFound(w, r)
		return
	}
	m.mu.RLock()
	state, current := m.status, m.active
	m.mu.RUnlock()
	if r.Method == "POST" {
		if !appWrite(r) {
			http.NotFound(w, r)
			return
		}
		if path == "check" || path == state.Path+"disconnect" && current != nil {
			job := "check"
			if path != "check" {
				job = current.token
			}
			m.mu.Lock()
			defer m.mu.Unlock()
			if m.active != current || m.status.State == "closing" {
				w.WriteHeader(409)
				return
			}
			select {
			case m.action <- job:
				if job != "check" {
					// A quick browser redirect must never reopen the old session.
					m.active = nil
					m.status = usbState{State: "closing", Mode: current.mode}
				}
				w.WriteHeader(202)
			default:
				w.WriteHeader(409)
			}
			return
		}
	} else if r.Method == "GET" || r.Method == "HEAD" {
		switch path {
		case "":
			m.mu.Lock()
			m.seen = time.Now()
			m.mu.Unlock()
			h.Set("Content-Type", "text/html; charset=utf-8")
			w.Write(usbPage)
			return
		case "usb.js":
			h.Set("Content-Type", "text/javascript; charset=utf-8")
			w.Write(usbConnect)
			return
		case "tab":
			if r.Method != "GET" {
				w.WriteHeader(405)
				return
			}
			m.tab(w, r)
			return
		case "usb.json":
			h.Set("Content-Type", "application/json")
			state.Platform = runtime.GOOS
			json.NewEncoder(w).Encode(state)
			return
		case "style.css", "pond.js", "frog.png", "songfrog.png", "app-icon.png", "inter-tight.woff2", "shore.png":
			data, _ := frontend.ReadFile("docs/" + path)
			h.Set("Content-Type", uiTypes[path])
			w.Write(data)
			return
		}
	} else {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if current == nil || !strings.HasPrefix(path, state.Path) {
		// A numeric media ID belongs to exactly one scan. Old pages must
		// return through discovery, never play or like that ID on another card.
		if r.Method == "GET" && strings.HasSuffix(path, "/") {
			http.Redirect(w, r, m.base, http.StatusFound)
			return
		}
		w.WriteHeader(http.StatusGone)
		return
	}
	name := strings.TrimPrefix(path, state.Path)
	if strings.HasPrefix(name, "usb-") || (r.Method == "POST" && name != "likes" && name != "stats") {
		http.NotFound(w, r)
		return
	}
	// The library supplies its own CSP with digests for inline scripts.
	// Stacking the landing-page policy here blocks the verified scripts.
	for _, key := range []string{"Content-Security-Policy", "Cache-Control", "Referrer-Policy", "X-Content-Type-Options"} {
		h.Del(key)
	}
	http.StripPrefix(strings.TrimSuffix(m.base, "/"), current.handler).ServeHTTP(w, r)
}

// A tab can be backgrounded for much longer than its polling interval.
// One local event stream keeps the launcher from opening duplicates.
func (m *usbDesktop) tab(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream")
	m.mu.Lock()
	m.tabs++
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		m.tabs--
		if m.tabs == 0 {
			m.seen = time.Time{}
		}
		m.mu.Unlock()
	}()
	tick := time.NewTicker(20 * time.Second)
	defer tick.Stop()
	for {
		if _, e := fmt.Fprint(w, ": open\n\n"); e != nil {
			return
		}
		if http.NewResponseController(w).Flush() != nil {
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-tick.C:
		}
	}
}

func newUSBDesktop(dir, adb string) (*usbDesktop, net.Listener, error) {
	ln, err := net.Listen("tcp4", "127.0.0.1:17943")
	if err != nil {
		ln, err = net.Listen("tcp4", "127.0.0.1:0")
	}
	if err != nil {
		return nil, nil, err
	}
	m := &usbDesktop{host: ln.Addr().String(), base: sessionPath(), bridge: findBridge(), action: make(chan string, 1), wake: make(chan struct{}, 1)}
	if dir != "" {
		m.card, _ = filepath.Abs(dir)
	}
	if adb != "" {
		m.bridge.binary = adb
		m.adbOnly = true
	}
	if !m.adbOnly && m.card == "" {
		m.sample = readBus
	}
	m.set("waiting", "", nil)
	return m, ln, nil
}
func (m *usbDesktop) address() string { return "http://" + m.host + m.base }
func (m *usbDesktop) serveUSB(ctx context.Context, ln net.Listener) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	srv := server(m)
	done := make(chan struct{})
	go func() { m.watch(ctx); close(done) }()
	go func() { _ = srv.Serve(ln); cancel() }()
	<-ctx.Done()
	_ = srv.Close()
	<-done
}
