package main

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"testing"
	"time"
)

// Optional desktop preview. This file is never part of the Linux executable.
// The browser talks to localhost. Its requests traverse the emulated phone
// and PAN link before reaching the same handler used on the device.
func TestBrowser(t *testing.T) {
	if os.Getenv("SONGFROG_PREVIEW") != "1" {
		t.Skip("interactive preview not requested")
	}
	dir := os.Getenv("SONGFROG_SAMPLES")
	if dir == "" {
		dir = "docs/demo"
	}
	tr, addr, stop := session(t, dir)
	defer stop()
	target, err := url.Parse(addr)
	if err != nil {
		t.Fatal(err)
	}
	dirPart := target.Path
	target.Path = "/"
	proxy := httputil.NewSingleHostReverseProxy(target)
	proxy.Transport = tr
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-SongFrog-Transport", "simulation")
		proxy.ServeHTTP(w, r)
	})
	s := server(h)
	defer s.Close()
	fmt.Printf("PREVIEW http://%s%s\n", ln.Addr(), dirPart)
	done := make(chan error, 1)
	go func() { done <- s.Serve(ln) }()
	select {
	case <-time.After(4 * time.Minute):
	case <-t.Context().Done():
	case err := <-done:
		t.Fatal(err)
	}
	_ = s.Close()
}
