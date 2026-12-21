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
		"phones": picker, "checking": checkingUpdate, "downloading": fetchingUpdate, "applying": applyingUpdate, "done": updateDone,
		"offline": updateIssue(errOffline), "unreachable": updateIssue(io.ErrUnexpectedEOF), "invalid": updateIssue(errInvalidUpdate),
		"space": updateIssue(errUpdateStorage), "available": availableUpdate("0.2.17", releaseInfo{Version: "0.2.18", Bytes: 5070000}),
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
			if b.action == askExit || b.action == pickTop || b.action == pickBottom || b.action == confirm {
				continue
			}
			if k, _ := ui.input(b.action, time.Now()); k != b.action {
				t.Fatal(name, b.action, k)
			}
		}
		for _, line := range []string{s.first, s.second, s.third} {
			if s.kind != pickPhone && fit(paint.faces[17], line, 288) != line {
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
