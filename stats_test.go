package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestListeningHistory(t *testing.T) {
	dir := t.TempDir()
	create := func() http.Handler {
		a := &album{token: "/abc/"}
		a.likes.dir = dir
		a.likes.allowed = map[string]bool{"song": true}
		return a.handler(netip.MustParseAddr("192.0.2.1"))
	}
	h := create()
	request := func(method, day, body, origin string, code int) string {
		r := httptest.NewRequest(method, "/abc/stats?day="+day, strings.NewReader(body))
		if origin != "" {
			r.Header.Set("Origin", origin)
			r.Header.Set("X-SongFrog", "1")
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		if rec.Code != code {
			t.Errorf("got %d expected %d, %q", rec.Code, code, rec.Body.String())
		}
		return rec.Body.String()
	}
	body := func(day string, id int) string {
		return fmt.Sprintf(`{"day":"%s","batch":"%024x","ms":{"song":1000}}`, day, id)
	}
	total := func(day string, expected int) {
		var payload map[string]int
		raw := request("GET", day, "", "", 200)
		if json.Unmarshal([]byte(raw), &payload) != nil || payload["song"] != expected {
			t.Fatalf("on %s: %v, want %d", day, payload, expected)
		}
	}
	const origin = "http://example.com"
	total("2027-01-01", 0)
	request("POST", "", body("2026-12-31", 1), "", 404)
	request("POST", "", body("2026-12-31", 1), "http://other.example", 404)
	for _, raw := range []string{body("2026-02-29", 1), body("../../tmp", 1), strings.ReplaceAll(body("2026-01-01", 1), "song", "absent"), strings.ReplaceAll(body("2026-01-01", 1), ":1000", ":-999"), strings.Repeat("A", 9000)} {
		request("POST", "", raw, origin, 400)
	}
	if files, _ := os.ReadDir(dir); len(files) > 0 {
		t.Fatal(files)
	}
	for i, day := range []string{"2026-10-01", "2026-10-02", "2026-12-31", "2027-01-01", "2027-01-02", "2028-02-29", "2028-03-01"} {
		request("POST", "", body(day, i), origin, 204)
	}
	h = create()
	request("POST", "", body("2026-12-31", 2), origin, 204)
	total("2027-01-01", 3000)
	total("2027-01-02", 3000)
	total("2028-05-31", 1000)
	total("2028-05-28", 2000)
	var wg sync.WaitGroup
	for n := 0; n < 20; n++ {
		wg.Add(1)
		go func() { defer wg.Done(); request("POST", "", body("2027-01-01", 20+n%5), origin, 204) }()
	}
	wg.Wait()
	total("2027-01-01", 8000)
	request("GET", "2027-13-01", "", "", 400)
	file := filepath.Join(dir, "songfrog-time-v1-2027-01.json")
	if err := os.WriteFile(file, []byte("corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	request("POST", "", body("2027-01-01", 100), origin, 503)
	request("GET", "2027-01-01", "", "", 503)
	if raw, _ := os.ReadFile(file); string(raw) != "corrupt" {
		t.Fatal("overwrote invalid month")
	}
	if err := os.Symlink(file, filepath.Join(dir, "songfrog-time-v1-2027-02.json")); err != nil {
		t.Fatal(err)
	}
	request("POST", "", body("2027-02-01", 100), origin, 503)
}
