//go:build songfrogusb

package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
)

// This entry point is only in the desktop companion's temporary MIPS helper.
// It cannot run the CompásOS UI, start a radio, or change power settings.
func main() {
	runtime.GOMAXPROCS(1)
	debug.SetMemoryLimit(10 << 20)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	if len(os.Args) != 1 {
		return
	}
	// The uploader verified these bytes and created a unique private staging
	// directory. Release only this running image, even on a cable pull.
	if exe, e := os.Executable(); e == nil && filepath.Base(exe) == "sfusb" {
		dir := filepath.Dir(exe)
		if filepath.Dir(dir) == "/tmp" && strings.HasPrefix(filepath.Base(dir), "songfrog-usb-") {
			if os.Remove(exe) == nil {
				_ = os.Remove(dir)
			}
		}
	}
	if code := serveUSBDevice(ctx, musicCard, phoneSessionActive); code != "" {
		fmt.Println("ERROR", code)
	}
}

func phoneSessionActive() bool {
	ids, e := os.ReadDir("/proc")
	if e != nil {
		return true
	}
	for _, id := range ids {
		if !id.IsDir() || id.Name()[0] < '0' || id.Name()[0] > '9' {
			continue
		}
		b, _ := os.ReadFile(filepath.Join("/proc", id.Name(), "comm"))
		if strings.TrimSpace(string(b)) == "songfrog" {
			return true
		}
	}
	return false
}

func serveUSBDevice(ctx context.Context, card string, busy func() bool) string {
	if busy() {
		return "busy"
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	l, code := openUSB(ctx, card, "adb", true)
	if code != "" {
		return code
	}
	defer l.close()
	ln, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		return "link"
	}
	var last atomic.Int64
	start := time.Now()
	token := l.a.token
	srv := server(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, token) {
			http.NotFound(w, r)
			return
		}
		if r.URL.Path == token+"usb-stop" && r.Method == "POST" && appWrite(r) {
			w.WriteHeader(http.StatusNoContent)
			cancel()
			return
		}
		if r.URL.Path == token+"usb-alive" && r.Method == "GET" {
			if !l.present() || busy() {
				w.WriteHeader(http.StatusGone)
				cancel()
				return
			}
			last.Store(int64(time.Since(start)))
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.Method == "POST" && busy() {
			w.WriteHeader(http.StatusConflict)
			cancel()
			return
		}
		l.ServeHTTP(w, r)
	}))
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	done := make(chan struct{})
	go func() { _ = srv.Serve(ln); close(done) }()
	fmt.Printf("READY %d %s\n", ln.Addr().(*net.TCPAddr).Port, token)
running:
	for {
		select {
		case <-ctx.Done():
			break running
		case <-done:
			break running
		case <-ticker.C:
			if time.Since(start)-time.Duration(last.Load()) > 16*time.Second {
				break running
			}
		}
	}
	timeout, finish := context.WithTimeout(context.Background(), 2*time.Second)
	defer finish()
	_ = srv.Shutdown(timeout)
	_ = srv.Close()
	return ""
}
