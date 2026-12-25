//go:build (darwin || windows || (linux && songfrogdesktop)) && !songfrogusb

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/text/unicode/norm"
)

func usbFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, sub := range []string{".apps/songfrog", usbData, "Тёплый май", "Unselected"} {
		if e := os.MkdirAll(filepath.Join(dir, sub), 0700); e != nil {
			t.Fatal(e)
		}
	}
	for name, raw := range map[string]string{
		usbManifest: string(appManifest), folderList: "Тёплый май\n", "Тёплый май/계절.flac": "fLaC0123456789",
		"Unselected/other.mp3": "not selected",
	} {
		if e := os.WriteFile(filepath.Join(dir, name), []byte(raw), 0600); e != nil {
			t.Fatal(e)
		}
	}
	return dir
}
func usbDo(t *testing.T, h http.Handler, method, url, body string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(method, "http://127.0.0.1:17943"+url, strings.NewReader(body))
	r.RemoteAddr = "127.0.0.1:41000"
	r.Header.Set("X-SongFrog", "1")
	r.Header.Set("Origin", "http://"+r.Host)
	r.Header.Set("Content-Type", "application/json")
	if strings.Contains(url, "media/") {
		r.Header.Set("Range", "bytes=3-7")
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestUSBSharedCardAndMedia(t *testing.T) {
	dir := usbFixture(t)
	t.Setenv("COMPAS_APP_DATA", filepath.Join(dir, usbData))
	// Simulate macOS returning different bytes from those on exFAT.
	nfd := norm.NFD.String("Тёплый май")
	if e := os.Rename(filepath.Join(dir, "Тёплый май"), filepath.Join(dir, nfd)); e != nil {
		t.Fatal(e)
	}
	lib, code := openUSB(t.Context(), dir, "storage", true)
	if code != "" {
		t.Fatal(code)
	}
	defer lib.close()
	a := lib.a
	if a.aac != nil || len(a.files) != 1 || lib.readOnly {
		t.Fatal("unexpected USB playback mode")
	}
	if entries, e := os.ReadDir(a.likes.dir); e != nil || len(entries) > 0 {
		t.Fatal("scan wrote data")
	}
	var c struct {
		Tracks []track
		USB    string
	}
	if e := json.Unmarshal(a.catalogJSON, &c); e != nil || c.USB != "storage" || c.Tracks[0].AAC || c.Tracks[0].Aptx {
		t.Fatal("unexpected transport")
	}
	got := usbDo(t, lib, "GET", a.token+c.Tracks[0].URL, "")
	if got.Code != 206 || got.Body.String() != "C0123" {
		t.Fatal("range", got.Code, got.Body.String())
	}
	id := c.Tracks[0].ID
	u := a.token + "likes?id=" + id + "&value=1"
	if got := usbDo(t, lib, "POST", u, ""); got.Code != 200 || !strings.Contains(got.Body.String(), id) {
		t.Fatal(got.Code)
	}
	day := "2026-01-21"
	delta := fmt.Sprintf(`{"day":"%s","batch":"0123456789abcdef01234567","ms":{"%s":3500}}`, day, id)
	for range 2 {
		if got := usbDo(t, lib, "POST", a.token+"stats", delta); got.Code != 204 {
			t.Fatal(got.Code)
		}
	}
	for _, route := range []string{"art/test.jpg", "stream/0", "listening"} {
		if got := usbDo(t, lib, "POST", a.token+route, ""); got.Code < 400 {
			t.Fatal("unexpected write", route)
		}
	}
	lib.close()
	if e := os.Rename(filepath.Join(dir, nfd), filepath.Join(dir, "Тёплый май")); e != nil {
		t.Fatal(e)
	}
	for _, mode := range []string{"adb", "phone"} {
		var a *album
		if mode == "adb" {
			check, code := openUSB(t.Context(), dir, mode, true)
			if code != "" {
				t.Fatal(code)
			}
			defer check.close()
			a = check.a
		} else {
			var e error
			a, e = openCard(dir)
			if e != nil {
				t.Fatal(e)
			}
			defer a.root.Close()
			if a.usb || !strings.Contains(string(a.catalogJSON), "HiBy · Bluetooth") {
				t.Fatal("phone transport changed")
			}
		}
		state, e := a.likes.read()
		if !a.likes.allowed[id] || e != nil || len(state.Liked) != 1 || state.Liked[0] != id {
			t.Fatal("likes mismatch", mode, e)
		}
		date, _ := statsDate(day)
		times, e := a.recentTime(date)
		if e != nil || times[id] != 3500 {
			t.Fatal("duplicate or missing time", mode, times, e)
		}
	}
}

func TestUSBLimitsAndDetachedCard(t *testing.T) {
	dir := usbFixture(t)
	if _, s := pickUSB([]string{dir, usbFixture(t)}); s != "multiple" {
		t.Fatal(s)
	}
	if _, s := pickUSB([]string{t.TempDir()}); s != "waiting" {
		t.Fatal(s)
	}
	lib, code := openUSB(t.Context(), dir, "storage", false)
	if code != "" {
		t.Fatal(code)
	}
	defer lib.close()
	if !lib.readOnly {
		t.Fatal("should be read only")
	}
	a := lib.a
	m := &usbDesktop{host: "127.0.0.1:17943", base: "/test/"}
	m.set("ready", "storage", &usbEndpoint{token: a.token, handler: lib, close: lib.close})
	base := "/test" + a.token
	for _, bad := range []string{"/", "/test/old/media/0.flac", base + "../.apps/songfrog/app.json", base + "usb-alive", base + "media/1.mp3"} {
		if got := usbDo(t, m, "GET", bad, ""); got.Code < 400 {
			t.Fatal("unexpected access", bad)
		}
	}
	if w := usbDo(t, m, "POST", base+"likes?id=ignored&value=1", ""); w.Code != 404 {
		t.Fatal("read-only mutation")
	}
	for _, field := range []string{"host", "origin"} {
		req := httptest.NewRequest("GET", "http://"+m.host+base, nil)
		req.RemoteAddr = "127.0.0.1:10000"
		if field == "host" {
			req.Host = "remote.invalid"
		} else {
			req.Header.Set("Origin", "https://remote.invalid")
		}
		w := httptest.NewRecorder()
		m.ServeHTTP(w, req)
		if w.Code != 404 {
			t.Fatal(field)
		}
	}
	if e := os.Rename(filepath.Join(dir, usbManifest), filepath.Join(dir, "gone")); e != nil {
		t.Fatal(e)
	}
	if w := usbDo(t, m, "GET", base+"media/0.flac", ""); w.Code != 410 {
		t.Fatal("detached", w.Code)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, s := openUSB(ctx, usbFixture(t), "storage", true); s == "" {
		t.Fatal("cancelled scan opened")
	}
}

func TestUSBSwitch(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	d := &usbDesktop{card: usbFixture(t), action: make(chan string, 1)}
	done := make(chan struct{})
	go func() { d.watch(ctx); close(done) }()
	status := func(state string) string {
		t.Helper()
		for ctx.Err() == nil {
			d.mu.RLock()
			s := d.status
			d.mu.RUnlock()
			if s.State == state {
				return s.Path
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatal("timeout", state)
		return ""
	}
	first := status("ready")
	d.action <- "/" + first
	status("closed")
	d.action <- "check"
	if next := status("ready"); first == next {
		t.Fatal("session reused")
	}
	cancel()
	<-done
}

func TestUSBCorruptStateIsPreserved(t *testing.T) {
	dir := usbFixture(t)
	p := filepath.Join(dir, usbData, stateFile)
	if e := os.WriteFile(p, []byte("{broken"), 0600); e != nil {
		t.Fatal(e)
	}
	lib, code := openUSB(t.Context(), dir, "storage", true)
	if code != "" {
		t.Fatal(code)
	}
	defer lib.close()
	var id string
	for key := range lib.a.likes.allowed {
		id = key
	}
	w := usbDo(t, lib, "POST", lib.a.token+"likes?id="+id+"&value=1", "")
	if w.Code != 409 {
		t.Fatal("invalid state accepted", w.Code)
	}
	if data, e := os.ReadFile(p); e != nil || string(data) != "{broken" {
		t.Fatal("state overwritten")
	}
	st := filepath.Join(dir, usbData, "songfrog-time-v1-2026-01.json")
	if e := os.WriteFile(st, []byte("{broken"), 0600); e != nil {
		t.Fatal(e)
	}
	delta := fmt.Sprintf(`{"day":"2026-01-21","batch":"0123456789abcdef01234567","ms":{"%s":1700}}`, id)
	if w := usbDo(t, lib, "POST", lib.a.token+"stats", delta); w.Code != 503 {
		t.Fatal("invalid month accepted", w.Code)
	}
	if data, e := os.ReadFile(st); e != nil || string(data) != "{broken" {
		t.Fatal("stats overwritten")
	}
}

func TestUSBMountLocations(t *testing.T) {
	mounts := "10 1 3:5 / /run/media/user/Music\\040Card rw - exfat /dev/sdb1 rw\n" +
		"12 1 1:9 / /media/other rw - nfs host:/music rw\n" +
		"13 1 3:2 / /mnt/External rw - vfat /dev/sdc1 rw\n" +
		"17 1 1:1 / / rw - ext4 /dev/sda1 rw\n" +
		"18 1 1:1 / /mnt/cd rw - iso9660 /dev/sr0 ro\n"
	if s := strings.Join(mountedCards(mounts), "|"); s != "/run/media/user/Music Card|/mnt/External" {
		t.Fatal(s)
	}
}
