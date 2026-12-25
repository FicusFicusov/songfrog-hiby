package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestReleaseTrust(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	key := hex.EncodeToString(pub)
	good := releaseInfo{"songfrog", "r3ii_2025", "0.2.99", 100, digestBytes([]byte("zip"))}
	sign := func(r releaseInfo) []byte {
		raw, _ := json.Marshal(r)
		result, _ := json.Marshal(map[string][]byte{"payload": raw, "signature": ed25519.Sign(priv, raw)})
		return result
	}
	if out, e := verifiedRelease(sign(good), key); e != nil || out != good {
		t.Fatal(e)
	}
	if _, e := verifiedRelease(sign(good), signingKey); e == nil {
		t.Fatal("wrong key accepted")
	}
	for _, mutate := range []func(*releaseInfo){
		func(r *releaseInfo) { r.Board = "r1" }, func(r *releaseInfo) { r.App = "different" },
		func(r *releaseInfo) { r.Version = "../main" }, func(r *releaseInfo) { r.Version = "1.02.1" },
		func(r *releaseInfo) { r.Bytes = maxPackage + 1 }, func(r *releaseInfo) { r.Digest = "wrong" },
	} {
		bad := good
		mutate(&bad)
		if _, e := verifiedRelease(sign(bad), key); e == nil {
			t.Fatal("invalid parameters accepted", bad)
		}
	}
	for _, u := range []string{"http://github.com/", "https://github.com.example.org/", "https://example.com/", "https://git@github.com/"} {
		parsed, _ := url.Parse(u)
		if updateClient().CheckRedirect(&http.Request{URL: parsed}, nil) == nil {
			t.Fatal(u)
		}
	}
	if versionNumber("0.2.9") >= versionNumber("0.2.10") {
		t.Fatal("version order")
	}
	if availableUpdate(good.Version, good).command != endUpdate {
		t.Fatal("current build offered")
	}
}

type updateTransport func(*http.Request) (*http.Response, error)

func (f updateTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestStageRelease(t *testing.T) {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	v := "1.0.0"
	for _, name := range append(append([]string{}, updateNames...), "../../other", "folders.txt") {
		f, e := z.Create(packageName + "/songfrog/" + name)
		if e != nil {
			t.Fatal(e)
		}
		if name == "app.json" {
			f.Write(bytes.Replace(appManifest, []byte(appVersion(appManifest)), []byte(v), 1))
		} else {
			f.Write([]byte("data"))
		}
	}
	if e := z.Close(); e != nil {
		t.Fatal(e)
	}
	blob := buf.Bytes()
	r := releaseInfo{"songfrog", "r3ii_2025", v, int64(len(blob)), digestBytes(blob)}
	c := &http.Client{Transport: updateTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.String() != releases+"download/v1.0.0/"+packageName+".zip" {
			t.Error("wrong asset")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(blob)), Header: http.Header{}}, nil
	})}
	dir := t.TempDir()
	if e := stageRelease(t.Context(), c, r, dir); e != nil {
		t.Fatal(e)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 6 {
		t.Fatal("extracted non-app paths")
	}
	// A disconnect from the charger while downloading must prevent a commit.
	hub := t.TempDir()
	calls := 0
	p := panel{update: &updater{data: hub}, battery: func() supply {
		calls++
		return supply{onBattery: calls > 1, critical: calls > 1, known: true, plugged: calls == 1}
	}, display: func(s screen) error {
		if s.kind == applying {
			t.Fatal("installing on a critical battery")
		}
		return nil
	}}
	for attempt := 0; attempt < 2; attempt++ {
		if ok, e := p.download(t.Context(), c, r); ok || !errors.Is(e, errUpdateBattery) {
			t.Fatal("low battery", ok, e)
		}
		if left, e := os.ReadDir(hub); e != nil || len(left) > 0 {
			t.Fatal("stage left after low battery")
		}
	}
	if calls != 3 {
		t.Fatal("missing battery check")
	}
	blob[1] ^= 1
	if e := stageRelease(t.Context(), c, r, t.TempDir()); !errors.Is(e, errInvalidUpdate) {
		t.Fatal("corrupt package", e)
	}
	blob = blob[:12]
	if e := stageRelease(t.Context(), c, r, t.TempDir()); !errors.Is(e, errInvalidUpdate) {
		t.Fatal("truncated package", e)
	}
	r.Version = "0.1.1"
	if e := stageRelease(t.Context(), c, r, t.TempDir()); !errors.Is(e, errInvalidUpdate) {
		t.Fatal("downgrade")
	}
}
func TestUpgradeCommitAndRecovery(t *testing.T) {
	for stop := -1; stop <= len(updateNames); stop++ {
		app, stage := t.TempDir(), t.TempDir()
		pending := filepath.Join(t.TempDir(), "pending")
		prev, next := map[string]string{}, map[string]string{}
		for _, n := range updateNames {
			for dir, tag := range map[string]string{app: "old", stage: "new"} {
				if e := os.WriteFile(filepath.Join(dir, n), []byte(tag+n), 0755); e != nil {
					t.Fatal(e)
				}
			}
			prev[n] = digestBytes([]byte("old" + n))
			next[n] = digestBytes([]byte("new" + n))
		}
		writeFixture(t, app, "folders.txt", "my folders")
		moves := 0
		func() {
			defer func() {
				if r := recover(); r != nil && r != "power off" {
					panic(r)
				}
			}()
			e := commitRelease(app, stage, pending, prev, func(a, b string) error {
				if moves == stop {
					panic("power off")
				}
				if stop < 0 && moves == 2 {
					return os.ErrPermission
				}
				moves++
				return os.Rename(a, b)
			})
			if (e != nil) != (stop < 0) {
				t.Fatalf("stop %d: %v", stop, e)
			}
		}()
		want := prev
		if stop == len(updateNames) {
			want = next
		}
		if e := recoverUpdate(app, pending, want); e != nil {
			t.Fatal(e)
		}
		for _, n := range updateNames {
			if got, _ := hashLocal(filepath.Join(app, n), maxPackage); got != want[n] {
				t.Fatal("mixed version", stop, n)
			}
		}
		if got, _ := os.ReadFile(filepath.Join(app, "folders.txt")); string(got) != "my folders" {
			t.Fatal("settings changed")
		}
	}
}
func TestUpdateUI(t *testing.T) {
	picker := chooseScreen([]pairedDevice{{name: "iPhone"}, {name: "Second phone"}}, 0)
	picker.updates = true
	if picker.hit(image.Pt(207, 21)).action != openUpdates {
		t.Fatal("missing updates")
	}
	paint, _ := newPainter()
	views := map[string]screen{
		"waiting": phoneStandby(pairedDevice{name: "Studio phone", playerName: "compás"}, true, true, false), "phones": picker, "checking": checkingUpdate, "downloading": fetchingUpdate, "applying": applyingUpdate, "done": updateDone,
		"offline": updateIssue(errOffline), "unreachable": updateIssue(io.ErrUnexpectedEOF), "invalid": updateIssue(errInvalidUpdate),
		"card": updateIssue(errUpdateStorage), "power": updateIssue(errUpdateBattery), "missing": updateIssue(errMissingUpdate),
		"newer": availableUpdate("0.2.22", releaseInfo{Version: "0.2.17"}), "received": downloadProgress(2100000, 5400000), "verify": downloadProgress(5400000, 5400000),
		"unavailable": updateIssue(errors.New("dns")), "space": updateIssue(errUpdateSpace), "available": availableUpdate("0.2.20", releaseInfo{Version: "0.2.22", Bytes: 5070000}),
		"current": availableUpdate("0.2.17", releaseInfo{Version: "0.2.17"})}
	for name, s := range views {
		for i, b := range s.buttons() {
			if b.box.Dx() < 44 || b.box.Dy() < 44 || !b.box.In(image.Rect(0, 0, width, height)) {
				t.Fatal("button", b)
			}
			for _, other := range s.buttons()[:i] {
				if b.box.Overlaps(other.box) {
					t.Fatal(name, "overlap")
				}
			}
			ui := controller{latest: s, draw: func(screen) error { return nil }}
			if b.action == returnToCompas {
				if k, _ := ui.input(b.action, time.Now()); k != quit {
					t.Fatal("cannot return to Wi-Fi settings")
				}
				continue
			}
			if b.action == macHelp {
				if k, _ := ui.input(b.action, time.Now()); k != 0 || ui.frame() != macGuide {
					t.Fatal("USB help did not open")
				}
				continue
			}
			if b.action == backToPhones || b.action == askExit || b.action == pickTop || b.action == pickBottom || b.action == confirm {
				continue
			}
			if k, _ := ui.input(b.action, time.Now()); k != b.action {
				t.Fatal(name, b.action, k)
			}
		}
		for _, line := range []string{s.first, s.second, s.third} {
			if s.kind != pickPhone && s.kind != dialing && fit(paint.faces[17], line, 288) != line {
				t.Error(name, "clipped", line)
			}
		}
		if fit(paint.faces[-23], s.title, 288) != s.title {
			t.Error(name, "clipped heading")
		}
		im, e := paint.render(s)
		if e != nil {
			t.Fatal(e)
		}
		if out := os.Getenv("SONGFROG_SCREEN_TEST"); out != "" {
			f, e := os.Create(filepath.Join(out, name+".png"))
			if e != nil {
				t.Fatal(e)
			}
			if png.Encode(f, im) != nil {
				t.Fatal("render")
			}
			f.Close()
		}
	}
	k := make(chan key, 1)
	k <- endUpdate
	p := panel{input: k, display: func(s screen) error { return nil }}
	e := p.workUpdate(context.Background(), fetchingUpdate, time.Second, func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() })
	if !errors.Is(e, context.Canceled) {
		t.Fatal("cancel", e)
	}
	if !strings.Contains(updateDone.action, "CompásOS") {
		t.Fatal("missing return")
	}
}

func TestUpdateConnectionBreak(t *testing.T) {
	for _, status := range []int{http.StatusNotFound, http.StatusServiceUnavailable, http.StatusOK} {
		c := &http.Client{Transport: updateTransport(func(req *http.Request) (*http.Response, error) {
			if req.URL.String() != releases+"latest/download/SongFrog-update.json" {
				t.Fatal("unexpected request")
			}
			if status == http.StatusOK {
				return nil, io.ErrUnexpectedEOF
			}
			return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("not a release"))}, nil
		})}
		if _, e := checkRelease(t.Context(), c); e == nil || updateIssue(e).command != installUpdate {
			t.Fatal("broken connection must allow retry")
		}
	}
	if updateIssue(errOffline).command != installUpdate {
		t.Fatal("missing offline retry")
	}
}

func TestPublishedPackage(t *testing.T) {
	dir := os.Getenv("SONGFROG_RELEASE_TEST")
	if dir == "" {
		t.Skip("set SONGFROG_RELEASE_TEST to the folder with the release assets")
	}
	data, e := os.ReadFile(filepath.Join(dir, "SongFrog-update.json"))
	if e != nil {
		t.Fatal(e)
	}
	meta, e := verifiedRelease(data, signingKey)
	if e != nil || meta.Version != appVersion(appManifest) {
		t.Fatal("signature or version mismatch", e)
	}
	zipPath := filepath.Join(dir, packageName+".zip")
	st, e := os.Stat(zipPath)
	sum, err := hashLocal(zipPath, maxPackage)
	if e != nil || err != nil || sum != meta.Digest || st.Size() != meta.Bytes {
		t.Fatal("wrong asset")
	}
	dst := t.TempDir()
	if e := unpackRelease(zipPath, dst, meta.Version); e != nil {
		t.Fatal(e)
	}
	for _, n := range updateNames {
		before, e := hashLocal(filepath.Join("build", "songfrog", n), maxPackage)
		after, err := hashLocal(filepath.Join(dst, n), maxPackage)
		if e != nil || err != nil || before != after {
			t.Fatal(n)
		}
	}
}

func TestReleaseDirections(t *testing.T) {
	for _, tc := range []struct {
		version, title string
		action         key
	}{
		{"0.2.9", "Your version is newer", endUpdate},
		{"0.2.22", "You’re up to date", endUpdate},
		{"0.2.23", "SongFrog 0.2.23", installUpdate},
		{"0.3.0", "SongFrog 0.3.0", installUpdate},
	} {
		s := availableUpdate("0.2.22", releaseInfo{Version: tc.version, Bytes: 12345678})
		if s.title != tc.title || s.command != tc.action || !strings.Contains(s.first, "0.2.22") {
			t.Error(s)
		}
		if tc.version == "0.2.9" && !strings.Contains(s.second, tc.version) {
			t.Fatal("unpublished version must show both versions")
		}
	}
	if updateIssue(&os.PathError{Err: syscall.ENOSPC}).title != "Not enough space" || updateIssue(errUpdateStorage) == updateIssue(errUpdateSpace) {
		t.Fatal("wrong space warning")
	}
	if needsUpdateSpace(4096, 4096, 1, 1) == nil || needsUpdateSpace(3*4096, 4096, 4096, 1) != nil {
		t.Fatal("card block rounding")
	}
	if updateIssue(errOffline).hit(image.Pt(50, 371)).action != returnToCompas {
		t.Fatal("missing Wi-Fi shortcut")
	}
}

func TestUpdateProgressAndCancel(t *testing.T) {
	at := time.Now()
	ui := controller{latest: fetchingUpdate, draw: func(screen) error { return nil }}
	ui.finger.target = fetchingUpdate.hit(image.Pt(60, 440))
	if e := ui.receive(downloadProgress(1000, 2000), at); e != nil || ui.finger.target.action != endUpdate {
		t.Fatal("refresh dropped Cancel")
	}
	if e := ui.receive(applyingUpdate, at); e != nil || ui.finger.target.action != 0 {
		t.Fatal("Cancel touched install")
	}
	k := make(chan key, 1)
	p := panel{input: k, update: &updater{data: t.TempDir()}, display: func(screen) error { return nil }}
	c := &http.Client{Transport: updateTransport(func(req *http.Request) (*http.Response, error) {
		k <- endUpdate
		<-req.Context().Done()
		return nil, req.Context().Err()
	})}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	ok, e := p.download(ctx, c, releaseInfo{Version: "1.0.0", Bytes: 1000})
	if ok || !errors.Is(e, context.Canceled) {
		t.Fatal("cancel while waiting for archive", e)
	}
	if files, e := os.ReadDir(p.update.data); e != nil || len(files) > 0 {
		t.Fatal("stage left after cancellation")
	}
}
