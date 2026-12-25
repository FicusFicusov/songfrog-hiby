//go:build (darwin || windows || (linux && songfrogdesktop)) && !songfrogusb

package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Use a physical USB transport only. A network device or emulator must
// never receive a helper, even if it is the only target shown by adb.
type usbADB struct {
	binary, image string
	args          []string
}

func (a usbADB) command(ctx context.Context, args ...string) *exec.Cmd {
	c := exec.CommandContext(ctx, a.binary, append(append([]string{}, a.args...), args...)...)
	configureADB(c)
	c.WaitDelay = 2 * time.Second
	// Keep discovery local even when the user also develops for a remote SDK.
	for _, v := range os.Environ() {
		key, _, _ := strings.Cut(v, "=")
		key = strings.ToUpper(key)
		if key != "ADB_SERVER_SOCKET" && !strings.HasPrefix(key, "ANDROID_ADB_SERVER_") && key != "ANDROID_SERIAL" {
			c.Env = append(c.Env, v)
		}
	}
	return c
}
func (a usbADB) run(ctx context.Context, limit time.Duration, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	raw, err := a.command(ctx, args...).Output()
	return strings.TrimSpace(strings.ReplaceAll(string(raw), "\r", "")), err
}

// A controller or a charging cable by itself is not an ADB interface.
// Avoid starting adb until a USB debugging interface actually exists.
// A new registry ID means a physical replug, even when the same cable,
// USB port, device name and mount path are reused.
type usbBus struct{ storage, adb string }

const usbPreflight = `if test "$(uname -m)" != mips || ! pidof compas_player >/dev/null; then echo other
elif pidof songfrog >/dev/null; then
  if grep -Fq ' @` + macLinkName + `' /proc/net/unix; then echo offer; else echo busy; fi
elif pidof sfusb >/dev/null; then echo settling
elif ! grep -q ' /usr/data/mnt/sd_0 ' /proc/mounts && ! grep -q ' /data/mnt/sd_0 ' /proc/mounts; then echo card
elif ! test -f /data/mnt/sd_0/.apps/songfrog/app.json; then echo install
elif ! grep -q ' /tmp tmpfs ' /proc/mounts; then echo memory
else
  awk '/^MemAvailable:/{print $2}' /proc/meminfo
  df -k /tmp |tail -1 |awk '{print $4}'
  cat /data/mnt/sd_0/.apps/songfrog/app.json
fi`

func (a usbADB) probe(ctx context.Context) string {
	if a.binary == "" {
		return "sdk"
	}
	s, e := a.run(ctx, 4*time.Second, "get-state")
	if e != nil || s != "device" {
		return "debug"
	}
	s, e = a.run(ctx, 5*time.Second, "shell", usbPreflight)
	if e != nil {
		return "debug"
	}
	switch s {
	case "offer":
		if a.handoff(ctx) {
			return "handoff"
		}
		return "busy"
	case "other", "busy", "card", "install", "memory", "settling":
		return s
	}
	parts := strings.SplitN(s, "\n", 3)
	if len(parts) != 3 || !usbManifestOK([]byte(parts[2])) {
		return "other"
	}
	mem, _ := strconv.Atoi(parts[0])
	free, _ := strconv.Atoi(parts[1])
	file, e := os.Stat(a.image)
	if e != nil || !file.Mode().IsRegular() {
		return "link"
	}
	size := int(file.Size()/1024) + 1
	if free < size+512 || mem < size+11000 {
		return "memory"
	}
	return "adb"
}

var usbReady = regexp.MustCompile(`^READY ([1-9][0-9]{0,4}) (/[a-z2-7]{13}/)$`)

func usbPort(s string) bool {
	n, e := strconv.ParseUint(s, 10, 16)
	return e == nil && n > 0 && s == strconv.Itoa(int(n))
}

// The companion is staged entirely in tmpfs. Do not replace an installed
// app or depend on a shell session surviving a USB mode switch.
func (a usbADB) attach(ctx context.Context) (*usbEndpoint, string) {
	raw, e := os.ReadFile(a.image)
	if e != nil {
		return nil, "link"
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(raw))
	dir := "/tmp/songfrog-usb-" + strings.Trim(sessionPath(), "/")
	path := dir + "/sfusb"
	if s, e := a.run(ctx, 4*time.Second, "shell", "umask 077; mkdir "+dir+" && cd "+dir+" && pwd -P"); e != nil || s != dir {
		return nil, "link"
	}
	cleanup := true
	defer func() {
		if cleanup {
			_, _ = a.run(context.Background(), 3*time.Second, "shell", "if test -d "+dir+" && ! test -L "+dir+"; then rm -f "+path+"; rmdir "+dir+"; fi")
		}
	}()
	if _, e = a.run(ctx, 45*time.Second, "push", a.image, path); e != nil {
		return nil, "link"
	}
	checked, e := a.run(ctx, 8*time.Second, "shell", "chmod 700 "+path+" && sha256sum "+path)
	if e != nil || !strings.HasPrefix(checked, digest+" ") {
		return nil, "link"
	}
	// Never interpolate a serial number, a song name or a value read from
	// the device into a shell command. Only our own random staging path.
	procCtx, cancel := context.WithCancel(context.Background())
	started := false
	defer func() {
		if !started {
			cancel()
		}
	}()
	cmd := a.command(procCtx, "shell", "exec "+path)
	out, e := cmd.StdoutPipe()
	if e != nil {
		return nil, "link"
	}
	if e = cmd.Start(); e != nil {
		return nil, "link"
	}
	first := make(chan string, 1)
	done := make(chan struct{})
	go func() {
		r := bufio.NewReader(io.LimitReader(out, 8192))
		line, _ := r.ReadString('\n')
		first <- strings.TrimSpace(line)
		_, _ = io.Copy(io.Discard, r)
		_ = cmd.Wait()
		close(done)
	}()
	var line string
	select {
	case <-ctx.Done():
		return nil, "link"
	case <-time.After(150 * time.Second):
		return nil, "read"
	case line = <-first:
	}
	if code, ok := strings.CutPrefix(line, "ERROR "); ok {
		switch code {
		case "card", "permission", "limit", "empty", "folders", "busy", "read":
			return nil, code
		}
	}
	match := usbReady.FindStringSubmatch(line)
	if match == nil || !usbPort(match[1]) {
		return nil, "link"
	}
	cleanup = false
	port, e := a.run(ctx, 5*time.Second, "forward", "--no-rebind", "tcp:0", "tcp:"+match[1])
	if e != nil || !usbPort(port) {
		return nil, "link"
	}
	target := &url.URL{Scheme: "http", Host: "127.0.0.1:" + port}
	tr := &http.Transport{Proxy: nil, MaxIdleConnsPerHost: 6, IdleConnTimeout: 15 * time.Second, ResponseHeaderTimeout: 20 * time.Second, DisableCompression: true}
	client := &http.Client{Transport: tr, Timeout: 2500 * time.Millisecond, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	token := match[2]
	control := func(ctx context.Context, method, name string) bool {
		req, _ := http.NewRequestWithContext(ctx, method, target.String()+token+name, nil)
		req.Header.Set("X-SongFrog", "1")
		res, e := client.Do(req)
		if e != nil {
			return false
		}
		res.Body.Close()
		return res.StatusCode == http.StatusNoContent
	}
	proxy := &httputil.ReverseProxy{Transport: tr, Rewrite: func(p *httputil.ProxyRequest) {
		p.SetURL(target)
		p.Out.Host = p.In.Host
		p.Out.Header.Del("Cookie")
		p.Out.Header.Del("Authorization")
	}, ErrorHandler: func(w http.ResponseWriter, r *http.Request, e error) { w.WriteHeader(http.StatusBadGateway) }}
	end := &usbEndpoint{mode: "adb", token: token, handler: proxy}
	end.alive = func(ctx context.Context) bool {
		select {
		case <-done:
			return false
		default:
		}
		return control(ctx, "GET", "usb-alive")
	}
	end.close = func() {
		control(context.Background(), "POST", "usb-stop")
		tr.CloseIdleConnections()
		_, _ = a.run(context.Background(), 3*time.Second, "forward", "--remove", "tcp:"+port)
		select {
		case <-done:
		case <-time.After(time.Second):
		}
		cancel()
	}
	if !end.alive(ctx) {
		end.close()
		return nil, "link"
	}
	started = true
	return end, ""
}

// Ask only a player advertising its pre-connection screen. The receiver
// checks the UI again. A reply never authorizes a transfer by itself:
// the ordinary preflight must pass after CompásOS regains the card.
func (a usbADB) handoff(ctx context.Context) bool {
	port, e := a.run(ctx, 3*time.Second, "forward", "--no-rebind", "tcp:0", "localabstract:"+macLinkName)
	if e != nil || !usbPort(port) {
		return false
	}
	defer a.run(context.Background(), 2*time.Second, "forward", "--remove", "tcp:"+port)
	d := net.Dialer{Timeout: time.Second}
	c, e := d.DialContext(ctx, "tcp4", "127.0.0.1:"+port)
	if e != nil {
		return false
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(time.Second))
	if _, e = io.WriteString(c, macRequest); e != nil {
		return false
	}
	var reply [3]byte
	_, e = io.ReadFull(c, reply[:])
	// The app may have already exited and closed the forward before its
	// acknowledgement. Recheck promptly, never signal a process.
	return e == nil && string(reply[:]) == "OK\n"
}
