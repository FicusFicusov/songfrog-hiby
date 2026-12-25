package main

import (
	"archive/zip"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
)

// The endpoint, platform, signing key and installed filenames are all local
// policy. No URL or destination from the network is used as a path.
const releases = "https://github.com/FicusFicusov/songfrog-hiby/releases/"
const packageName = "SongFrog-CompasOS-R3II-2025"
const maxPackage = 24 << 20

//go:embed update/key.pub
var signingKey string

//go:embed update/roots.crt
var updateRoots []byte

var (
	errInvalidUpdate = errors.New("unverified update")
	errUpdateStorage = errors.New("card unavailable for update")
	errOffline       = errors.New("wi-fi unavailable")
	errMissingUpdate = errors.New("release asset unavailable")
	errUpdateSpace   = errors.New("not enough free space for update")
	errUpdateBattery = errors.New("battery critically low")
)

type releaseInfo struct {
	App     string `json:"app"`
	Board   string `json:"board"`
	Version string `json:"version"`
	Bytes   int64  `json:"bytes"`
	Digest  string `json:"sha256"`
}

func versionNumber(v string) int64 {
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return -1
	}
	var result int64
	for _, s := range parts {
		n, e := strconv.Atoi(s)
		if e != nil || n < 0 || n > 999 || strconv.Itoa(n) != s {
			return -1
		}
		result = result*1000 + int64(n)
	}
	return result
}
func appVersion(raw []byte) string {
	var m struct {
		ID, Version, Icon, Exec string
		Protocol                int
		Boards                  []string
	}
	if json.Unmarshal(raw, &m) != nil || m.ID != "songfrog" || m.Exec != "songfrog" || m.Icon != "frog.png" || m.Protocol != 1 || len(m.Boards) != 1 || m.Boards[0] != "r3ii_2025" || versionNumber(m.Version) < 0 {
		return ""
	}
	return m.Version
}
func verifiedRelease(raw []byte, key string) (releaseInfo, error) {
	var msg struct{ Payload, Signature []byte }
	var r releaseInfo
	pub, e := hex.DecodeString(strings.TrimSpace(key))
	if e != nil || len(pub) != ed25519.PublicKeySize || len(raw) > 4096 || json.Unmarshal(raw, &msg) != nil ||
		!ed25519.Verify(pub, msg.Payload, msg.Signature) || json.Unmarshal(msg.Payload, &r) != nil ||
		r.App != "songfrog" || r.Board != "r3ii_2025" || versionNumber(r.Version) < 0 || r.Bytes < 1 || r.Bytes > maxPackage || len(r.Digest) != 64 {
		return releaseInfo{}, errInvalidUpdate
	}
	if _, e := hex.DecodeString(r.Digest); e != nil {
		return releaseInfo{}, errInvalidUpdate
	}
	return r, nil
}

func updateClient() *http.Client {
	// Many R3 II images ship an empty system trust store. Use a small set of
	// public roots for GitHub, with ordinary hostname and expiry verification.
	roots := x509.NewCertPool()
	roots.AppendCertsFromPEM(updateRoots)
	return &http.Client{Transport: &http.Transport{
		TLSClientConfig:     &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12},
		DialContext:         (&net.Dialer{Timeout: 12 * time.Second}).DialContext,
		TLSHandshakeTimeout: 25 * time.Second, ResponseHeaderTimeout: 25 * time.Second,
		DisableCompression: true, MaxResponseHeaderBytes: 32 << 10, IdleConnTimeout: 15 * time.Second},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			u := req.URL
			if len(via) > 5 || u.Scheme != "https" || u.User != nil || (u.Host != "github.com" && u.Host != "release-assets.githubusercontent.com" && u.Host != "objects.githubusercontent.com") {
				return errInvalidUpdate
			}
			return nil
		}}
}
func fetchUpdate(ctx context.Context, c *http.Client, path string) (io.ReadCloser, error) {
	req, e := http.NewRequestWithContext(ctx, http.MethodGet, releases+path, nil)
	if e != nil {
		return nil, e
	}
	req.Header.Set("User-Agent", "SongFrog updater")
	req.Header.Set("Cache-Control", "no-cache")
	res, e := c.Do(req)
	if e != nil {
		return nil, e
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		if res.StatusCode == http.StatusNotFound {
			return nil, errMissingUpdate
		}
		return nil, fmt.Errorf("release HTTP %d", res.StatusCode)
	}
	return res.Body, nil
}
func checkRelease(ctx context.Context, c *http.Client) (releaseInfo, error) {
	body, e := fetchUpdate(ctx, c, "latest/download/SongFrog-update.json")
	if e != nil {
		return releaseInfo{}, e
	}
	defer body.Close()
	raw, e := io.ReadAll(io.LimitReader(body, 4097))
	if e != nil {
		return releaseInfo{}, e
	}
	return verifiedRelease(raw, signingKey)
}

func hashLocal(path string, limit int64) (string, error) {
	info, e := os.Lstat(path)
	if e != nil || !info.Mode().IsRegular() || info.Size() < 1 || info.Size() > limit {
		return "", errUpdateStorage
	}
	f, e := os.Open(path)
	if e != nil {
		return "", e
	}
	defer f.Close()
	h := sha256.New()
	n, e := io.Copy(h, io.LimitReader(f, limit+1))
	if e != nil || n != info.Size() {
		return "", errUpdateStorage
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
func cardErrorForUpdate(err error) error {
	if errors.Is(err, syscall.ENOSPC) || errors.Is(err, errUpdateSpace) {
		return errUpdateSpace
	}
	return errUpdateStorage
}
func saveChecked(path string, src io.Reader, size int64, expected string) error {
	out, e := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0755)
	if e != nil {
		return cardErrorForUpdate(e)
	}
	h := sha256.New()
	n, e := io.Copy(io.MultiWriter(out, h), io.LimitReader(src, size+1))
	syncErr := out.Sync()
	closeErr := out.Close()
	if e != nil {
		return e
	}
	if syncErr != nil || closeErr != nil {
		return cardErrorForUpdate(errors.Join(syncErr, closeErr))
	}
	sum := hex.EncodeToString(h.Sum(nil))
	if n != size || expected != "" && sum != expected {
		return errInvalidUpdate
	}
	if read, e := hashLocal(path, size); e != nil || read != sum {
		return errUpdateStorage
	}
	return nil
}

var updateNames = []string{"stream-aac", "stream-aptx", "frog.png", "app.json", "songfrog"}

func unpackRelease(path, dir, version string) error {
	z, e := zip.OpenReader(path)
	if e != nil {
		return errInvalidUpdate
	}
	defer z.Close()
	var required int64
	files := make([]*zip.File, 0, len(updateNames))
	for _, name := range updateNames {
		var source *zip.File
		for _, f := range z.File {
			if f.Name != packageName+"/songfrog/"+name {
				continue
			}
			if source != nil || !f.Mode().IsRegular() || f.UncompressedSize64 == 0 || f.UncompressedSize64 > maxPackage || (name == "app.json" && f.UncompressedSize64 > 4096) {
				return errInvalidUpdate
			}
			source = f
		}
		if source == nil {
			return errInvalidUpdate
		}
		files = append(files, source)
		required += int64(source.UncompressedSize64)
	}
	if e := checkUpdateSpace(dir, required, len(files)); e != nil {
		return e
	}
	for i, source := range files {
		name := updateNames[i]
		in, e := source.Open()
		if e != nil {
			return errInvalidUpdate
		}
		e = saveChecked(filepath.Join(dir, name), in, int64(source.UncompressedSize64), "")
		in.Close()
		if e != nil {
			return e
		}
	}
	raw, e := os.ReadFile(filepath.Join(dir, "app.json"))
	if e != nil || appVersion(raw) != version {
		return errInvalidUpdate
	}
	return nil
}

type updateReader struct {
	io.Reader
	count *atomic.Int64
}

func (r updateReader) Read(buf []byte) (int, error) {
	n, e := r.Reader.Read(buf)
	r.count.Add(int64(n))
	return n, e
}
func stageRelease(ctx context.Context, c *http.Client, r releaseInfo, dir string) error {
	return stageDownload(ctx, c, r, dir, new(atomic.Int64))
}
func stageDownload(ctx context.Context, c *http.Client, r releaseInfo, dir string, count *atomic.Int64) error {
	if versionNumber(r.Version) <= versionNumber(appVersion(appManifest)) || appVersion(appManifest) == "" {
		return errInvalidUpdate
	}
	if e := checkUpdateSpace(dir, r.Bytes, 1); e != nil {
		return e
	}
	in, e := fetchUpdate(ctx, c, "download/v"+r.Version+"/"+packageName+".zip")
	if e != nil {
		return e
	}
	file := filepath.Join(dir, "download.zip")
	e = saveChecked(file, updateReader{in, count}, r.Bytes, r.Digest)
	in.Close()
	if e != nil {
		return e
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return unpackRelease(file, dir, r.Version)
}

// Include filesystem block rounding and a directory entry for each file.
// Checked writes and fsync still catch a card filling up during the copy.
func needsUpdateSpace(available, block, bytes int64, files int) error {
	if bytes < 1 || block < 1 || available < 0 || bytes > available || (available-bytes)/block < int64(files+1) {
		return errUpdateSpace
	}
	return nil
}
func syncFolder(dir string) error {
	d, e := os.Open(dir)
	if e != nil {
		return e
	}
	defer d.Close()
	return d.Sync()
}
func digestBytes(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }
func installedFiles() map[string]string {
	icon, _ := frontend.ReadFile("docs/frog.png")
	return map[string]string{"stream-aac": relayDigest, "stream-aptx": aptxDigest, "frog.png": digestBytes(icon), "app.json": digestBytes(appManifest)}
}

// The executable is the commit point. If power fails earlier, the old
// executable can recover only the precise files whose hashes it embeds.
// The new executable never needs the previous version's helpers.
func recoverUpdate(app, pending string, known map[string]string) error {
	st, e := os.Lstat(pending)
	if os.IsNotExist(e) {
		return nil
	}
	if e != nil || !st.IsDir() {
		return errUpdateStorage
	}
	for _, name := range updateNames[:4] {
		live := filepath.Join(app, name)
		backup := filepath.Join(pending, name)
		if got, e := hashLocal(live, maxPackage); e == nil && got == known[name] {
			continue
		}
		if got, e := hashLocal(backup, maxPackage); e != nil || got != known[name] {
			return errUpdateStorage
		}
		if os.Rename(backup, live) != nil {
			return errUpdateStorage
		}
	}
	if syncFolder(app) != nil {
		return errUpdateStorage
	}
	// Delete only our own expected backup names, never a user directory tree.
	for _, name := range updateNames[:4] {
		if e := os.Remove(filepath.Join(pending, name)); e != nil && !os.IsNotExist(e) {
			return e
		}
	}
	return os.Remove(pending)
}
func commitRelease(app, stage, pending string, known map[string]string, move func(string, string) error) error {
	backup, e := os.MkdirTemp(filepath.Dir(pending), ".songfrog-backup-")
	if e != nil {
		return cardErrorForUpdate(e)
	}
	defer os.RemoveAll(backup)
	var changes []string
	for _, name := range updateNames {
		live := filepath.Join(app, name)
		current, e := hashLocal(live, maxPackage)
		if e != nil || name != "songfrog" && current != known[name] {
			return errUpdateStorage
		}
		candidate, e := hashLocal(filepath.Join(stage, name), maxPackage)
		if e != nil {
			return errUpdateStorage
		}
		if current == candidate {
			continue
		}
		if name != "songfrog" {
			in, e := os.Open(live)
			if e != nil {
				return errUpdateStorage
			}
			info, e := in.Stat()
			if e == nil {
				e = saveChecked(filepath.Join(backup, name), in, info.Size(), current)
			}
			in.Close()
			if e != nil {
				return cardErrorForUpdate(e)
			}
		}
		changes = append(changes, name)
	}
	if len(changes) == 0 || changes[len(changes)-1] != "songfrog" {
		return errInvalidUpdate
	}
	if _, e := os.Lstat(pending); !os.IsNotExist(e) {
		return errUpdateStorage
	}
	if syncFolder(backup) != nil || os.Rename(backup, pending) != nil || syncFolder(filepath.Dir(pending)) != nil {
		return errUpdateStorage
	}
	for _, name := range changes {
		if move(filepath.Join(stage, name), filepath.Join(app, name)) != nil {
			if e := recoverUpdate(app, pending, known); e != nil {
				return e
			}
			return errUpdateStorage
		}
		if syncFolder(app) != nil {
			if name != "songfrog" {
				_ = recoverUpdate(app, pending, known)
			}
			return errUpdateStorage
		}
	}
	// The next launch verifies the installed files and removes the backup.
	return nil
}
