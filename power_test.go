package main

import (
	"context"
	"errors"
	"image"
	"image/png"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

func TestPowerEdges(t *testing.T) {
	var buttons hardwareButtons
	for _, tc := range []struct {
		event key
		ms    int
		want  key
	}{
		{powerUp, 0, 0}, {powerDown, 1, 0}, {powerUp, 700, powerKey},
		{powerDown, 800, 0}, {powerUp, 1500, askPower}, {powerUp, 1501, 0}, {powerDown, 1502, 0}, {powerUp, 1530, 0},
		{powerDown, 2000, 0}, {powerDown, 2050, 0}, {0, 2699, 0}, {0, 2700, askPower}, {0, 3300, 0}, {powerUp, 3301, 0},
		{powerDown, 3400, 0}, {lostKeys, 3500, 0}, {0, 4400, 0}, {powerUp, 4500, 0},
		{playDown, 5000, 0}, {powerDown, 5300, 0}, {playUp, 5350, 0}, {0, 6000, askPower}, {powerUp, 6100, 0},
		{powerDown, 6300, 0}, {playDown, 6600, 0}, {powerUp, 6800, powerKey}, {playUp, 6900, 0},
		{powerDown, 7100, 0}, {0, 7800, askPower}, {powerDown, 19000, 0}, {powerUp, 19100, powerKey},
	} {
		if got := buttons.update(tc.event, time.UnixMilli(10000+int64(tc.ms))); got != tc.want {
			t.Fatalf("at %d got %d want %d", tc.ms, got, tc.want)
		}
	}
}

func TestSavedTimeouts(t *testing.T) {
	for _, tc := range []struct {
		raw      string
		sec, min int
	}{
		{"", 60, 0},
		{"screen_timeout_enabled=1\nscreen_timeout_seconds=15\nidle_shutdown_enabled=1\nidle_shutdown_minutes=30\nidle_suspend_enabled=1", 15, 30},
		{"screen_timeout_enabled=0\nscreen_timeout_seconds=30\nidle_shutdown_enabled=0\nidle_shutdown_minutes=10", 0, 0},
		{"screen_timeout_enabled=1\nscreen_timeout_seconds=-1\nidle_shutdown_enabled=1\nidle_shutdown_minutes=1", 60, 0},
		{"idle_shutdown_minutes=10\nidle_shutdown_enabled=1", 60, 10},
	} {
		got := readTimeouts(strings.NewReader(tc.raw))
		if got.timeout() != time.Duration(tc.sec)*time.Second || got.idle != time.Duration(tc.min)*time.Minute {
			t.Fatalf("settings %q %+v", tc.raw, got)
		}
	}
}

func TestSupplyEvidence(t *testing.T) {
	const root = "class/power_supply/"
	m := fstest.MapFS{}
	set := func(path, value string) { m[root+path] = &fstest.MapFile{Data: []byte(value + "\n")} }
	if b := readSupply(m); b.known || b.onBattery || b.critical {
		t.Fatal(b)
	}
	set("b/type", "Battery")
	set("b/capacity", "2")
	set("b/status", "Discharging")
	set("b/voltage_now", "3621000")
	if b := readSupply(m); !b.known || b.onBattery || b.critical {
		t.Fatal("no USB sample", b)
	}
	set("u/type", "USB")
	set("u/online", "0")
	if b := readSupply(m); !b.onBattery || !b.critical || b.plugged {
		t.Fatal("battery", b)
	}
	set("b/voltage_now", "3700000")
	if b := readSupply(m); b.critical {
		t.Fatal("false empty", b)
	}
	set("b/voltage_now", "not a number")
	if b := readSupply(m); b.critical {
		t.Fatal("missing voltage", b)
	}
	set("b/voltage_now", "3500000")
	set("u/online", "1")
	if b := readSupply(m); b.onBattery || b.critical || !b.plugged {
		t.Fatal("cable", b)
	}
	set("u/online", "0")
	set("b/status", "Charging")
	if b := readSupply(m); b.onBattery || b.critical || !b.plugged {
		t.Fatal("charging", b)
	}
	set("b/status", "Discharging")
	set("u2/type", "Mains")
	if b := readSupply(m); b.onBattery || b.critical {
		t.Fatal("ambiguous", b)
	}
	set("u2/online", "0")
	m["class/udc/controller/state"] = &fstest.MapFile{Data: []byte("configured")}
	if b := readSupply(m); b.onBattery || b.critical || !b.plugged {
		t.Fatal("active USB", b)
	}
	set("b/capacity", "-1")
	if b := readSupply(m); b.known {
		t.Fatal("unreadable", b)
	}
}

func newPowerTestUI() *controller {
	return &controller{
		power:       screenPower{light: func(bool) error { return nil }, blank: func(bool) error { return nil }, present: func() error { return nil }},
		draw:        func(screen) error { return nil },
		powerPolicy: powerPolicy{activity: &userActivity{}, settings: powerSettings{display: 15 * time.Second, idle: 10 * time.Minute}},
	}
}
func TestPowerIntentAndWake(t *testing.T) {
	at := time.Now()
	for _, initial := range []screen{connecting, codeScreen("test"), noPhone, reading, fetchingUpdate, updateDone, cardError} {
		c := newPowerTestUI()
		c.receive(initial, at)
		c.input(powerKey, at)
		if !c.dark {
			t.Fatal(initial.title)
		}
		c.input(askPower, at)
		if c.dark || c.frame().kind != manualOff {
			t.Fatal("hold while asleep", initial.title)
		}
		c.input(cancelExit, at)
		if !c.dark || c.latest != initial {
			t.Fatal("did not restore", initial.title)
		}
		c.input(askPower, at)
		c.checkPower(at.Add(10 * time.Second))
		if !c.dark || c.notice != noNotice {
			t.Fatal("timeout", initial.title)
		}
		if k, _ := c.input(confirmOff, at); k != 0 {
			t.Fatal("stale action")
		}
		c.input(powerKey, at)
		c.input(askExit, at)
		c.input(askPower, at)
		if c.asking || c.frame().kind != manualOff {
			t.Fatal("exit conflict")
		}
		if k, _ := c.input(powerKey, at.Add(time.Second)); k != confirmOff {
			t.Fatal("fresh confirmation")
		}
		for _, ph := range []phase{down, move, up} {
			x := 160
			if ph == move {
				x = 310
			}
			if k, _ := c.touch(contact{image.Pt(x, 368), ph}, at); k != 0 {
				t.Fatal("drag")
			}
		}
		c.touch(contact{image.Pt(170, 358), down}, at)
		c.receive(applyingUpdate, at)
		if k, _ := c.touch(contact{image.Pt(170, 358), up}, at); k != 0 {
			t.Fatal("stale finger")
		}
		for _, e := range []key{powerKey, askPower, askExit, confirmOff} {
			if k, _ := c.input(e, at); k != 0 || c.dark || c.notice != noNotice || c.asking {
				t.Fatal("install interrupted", k)
			}
		}
	}
	c := newPowerTestUI()
	c.receive(noPhone, at)
	c.sleep()
	c.power.present = func() error { return errors.New("driver busy") }
	c.input(askPower, at)
	if c.notice != noNotice || !c.dark {
		t.Fatal("invisible power off")
	}
	if k, _ := c.input(powerKey, at); k != 0 {
		t.Fatal("wake confirmed a hidden shutdown")
	}
}
func TestStandbyWhileListeningAndCharging(t *testing.T) {
	now := time.Now()
	c := newPowerTestUI()
	day := supply{known: true, onBattery: true, percent: 59}
	c.receive(codeScreen("example"), now)
	c.tick(now.Add(15 * time.Second))
	if !c.dark {
		t.Fatal("QR does not sleep")
	}
	step := func(b supply, n int, keyExpected key) {
		t.Helper()
		for i := 0; i < n; i++ {
			now = now.Add(time.Second)
			c.measured(b, now)
			k, e := c.checkPower(now)
			want := key(0)
			if i == n-1 {
				want = keyExpected
			}
			if k != want || e != nil {
				t.Fatalf("at %d got %v %v want %v", i, k, e, want)
			}
		}
	}
	c.activity.playback("one", "")
	c.receive(playingSignal, now)
	step(day, 1800, 0)
	if c.notice != noNotice || !c.dark {
		t.Fatal("interrupted buffered audio")
	}
	c.activity.playback("one", "paused")
	c.receive(screen{paused: true}, now)
	step(supply{known: true, plugged: true, percent: 60}, 1200, 0)
	if !c.dark || c.notice != noNotice {
		t.Fatal("idle on USB")
	}
	step(day, 571, 0)
	if c.notice != idleReturn || c.dark {
		t.Fatal("no warning")
	}
	step(supply{known: true, plugged: true}, 1, 0)
	if !c.dark || c.notice != noNotice {
		t.Fatal("charging didn't cancel")
	}
	step(day, 571, 0)
	c.activity.enter()
	step(day, 80, 0)
	if c.notice != noNotice {
		t.Fatal("busy screen")
	}
	c.activity.leave()
	step(day, 571, 0)
	c.input(cancelExit, now)
	if c.notice != noNotice || c.dark {
		t.Fatal("stay open")
	}
	c.input(powerKey, now)
	step(day, 601, quit)
	if c.activity.enter() {
		t.Fatal("admission after close")
	}
}
func TestCriticalChargeAndLostSample(t *testing.T) {
	now := time.Now()
	c := newPowerTestUI()
	c.receive(connecting, now)
	low := supply{known: true, onBattery: true, percent: 1, critical: true}
	for i := 0; i < 2; i++ {
		c.measured(low, now)
		c.checkPower(now)
		now = now.Add(time.Second)
	}
	if c.notice != lowReturn {
		t.Fatal("low battery warning missing")
	}
	c.measured(supply{plugged: true}, now)
	c.checkPower(now)
	if c.notice != noNotice {
		t.Fatal("charger ignored")
	}
	c.measured(low, now)
	now = now.Add(17 * time.Second)
	if k, _ := c.checkPower(now); k != 0 || c.notice != noNotice {
		t.Fatal("stale power sample")
	}
	c.receive(applyingUpdate, now)
	for i := 0; i <= 16; i++ {
		now = now.Add(time.Second)
		c.measured(low, now)
		if k, _ := c.checkPower(now); k != 0 || c.notice != noNotice {
			t.Fatal("critical during install")
		}
	}
	c.receive(updateDone, now)
	for i := 0; i <= 15; i++ {
		now = now.Add(time.Second)
		c.measured(low, now)
		k, _ := c.checkPower(now)
		if i < 15 && k != 0 || i == 15 && k != quit {
			t.Fatalf("handoff at %d: %v", i, k)
		}
	}
}
func TestActivitySignals(t *testing.T) {
	a := album{token: "/test/", listening: make(chan struct{}, 1), activity: &userActivity{}}
	h := a.handler(netip.MustParseAddr("192.0.2.1"))
	post := func(id, state string) int {
		r := httptest.NewRequest("POST", "http://example.test/test/listening", nil)
		r.Header.Set("X-SongFrog", "1")
		r.Header.Set("X-SongFrog-Window", id)
		r.Header.Set("X-SongFrog-State", state)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	if post("one", "browse") != 204 || a.activity.playing() || len(a.listening) > 0 {
		t.Fatal("browsing started playback")
	}
	if post("one", "") != 204 || post("two", "") != 204 || post("two", "paused") != 204 || !a.activity.playing() {
		t.Fatal("background tab")
	}
	if post("one", "disconnect") != 400 || !a.activity.playing() {
		t.Fatal("invalid message")
	}
	if post("one", "paused") != 204 || a.activity.playing() {
		t.Fatal("pause")
	}
	if !a.activity.seal() || post("one", "") != 503 {
		t.Fatal("session still admitting writes")
	}
}

func TestPowerOffRequestFailure(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	input := make(chan key, 5)
	frames := make(chan screen, 16)
	done := make(chan error, 1)
	requests := 0
	p := panel{input: input, automatic: true,
		phones:   func(context.Context) ([]pairedDevice, error) { return nil, nil },
		powerOff: func(context.Context) error { requests++; return errors.New("unsupported") },
		display:  func(s screen) error { frames <- s; return nil },
	}
	go func() { done <- p.run(ctx) }()
	waitFor := func(title string) {
		t.Helper()
		for {
			select {
			case f := <-frames:
				if f.title == title {
					return
				}
			case <-ctx.Done():
				t.Fatalf("missing %q", title)
			}
		}
	}
	waitFor(noPhone.title)
	input <- powerDown
	waitFor(powerQuestion(10).title)
	input <- powerUp
	time.Sleep(220 * time.Millisecond)
	input <- powerDown
	input <- powerUp
	waitFor(shuttingDown.title)
	waitFor(shutdownIssue.title)
	input <- playDown
	if err := <-done; err != nil || requests != 1 {
		t.Fatal(requests, err)
	}
}
func TestPowerFrames(t *testing.T) {
	p, e := newPainter()
	if e != nil {
		t.Fatal(e)
	}
	normal := supply{known: true, percent: 76, onBattery: true}
	states := map[string]screen{
		"hold": powerQuestion(10), "charging": powerQuestion(5), "battery-unknown": powerQuestion(1),
		"usb": codeScreen("http://example.local:8090/abcd/"), "ready": codeScreen("http://example.local:8090/abcd/"),
		"idle": returnNotice(idleReturn, 30), "low": returnNotice(lowReturn, 14), "playing": countdown(40), "off": shuttingDown, "failed": shutdownIssue, "exit": exitPrompt,
		"pressed": powerQuestion(9), "cancel": powerQuestion(9),
	}
	for name, s := range states {
		s.battery = normal
		switch name {
		case "low":
			s.battery.percent = 1
		case "battery-unknown":
			s.battery = supply{}
		case "usb", "charging":
			s.battery = supply{known: true, plugged: true, percent: 100}
		case "pressed":
			s.pressed = confirmOff
		case "cancel":
			s.pressed = cancelExit
		}
		for i, str := range []string{s.title, s.first, s.second, s.third} {
			size := []int{-23, 17, 17, 16}[i]
			if s.url != "" && i > 0 {
				size = 16
			}
			if fit(p.faces[size], str, 288) != str {
				t.Errorf("%s doesn't fit: %q", name, str)
			}
		}
		for _, b := range s.buttons() {
			if b.box.Dy() < 44 || b.box.Dx() < 44 || !b.box.In(image.Rect(0, 0, 320, 480)) || s.hit(b.box.Min) != b {
				t.Fatal("target", name, b)
			}
		}
		im, e := p.render(s)
		if e != nil {
			t.Fatal(e)
		}
		if dir := os.Getenv("SONGFROG_SCREENS"); dir != "" {
			f, e := os.Create(filepath.Join(dir, "power-"+name+".png"))
			if e != nil {
				t.Fatal(e)
			}
			if e := png.Encode(f, im); e != nil {
				t.Fatal(e)
			}
			if e := f.Close(); e != nil {
				t.Fatal(e)
			}
		}
	}
}

func TestBrightnessOnDarkLaunch(t *testing.T) {
	s := readTimeouts(strings.NewReader("brightness_percent=0\n"))
	if s.wakeBrightness(0, 100) != 5 || s.wakeBrightness(81, 100) != 81 || s.wakeBrightness(0, 0) != 0 {
		t.Fatal("min or live brightness lost")
	}
	s = readTimeouts(strings.NewReader("brightness_percent=100\n"))
	if s.wakeBrightness(0, 100) != 99 {
		t.Fatal("PWM max")
	}
	if (powerSettings{}).wakeBrightness(0, 100) != 80 {
		t.Fatal("missing slider value")
	}
	c := newPowerTestUI()
	c.dark = true
	if e := c.receive(finding, time.Now()); e != nil || c.dark {
		t.Fatal("first screen was invisible")
	}
}
func TestPhoneGaugeDoesNotPreventIdle(t *testing.T) {
	a := album{token: "/test/", activity: &userActivity{}}
	h := a.handler(netip.MustParseAddr("192.0.2.1"))
	get := func(path string) (int, string) {
		req := httptest.NewRequest("GET", "http://example.test/"+path, nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w.Code, w.Body.String()
	}
	p := powerPolicy{activity: a.activity}
	if code, _ := get("test/power"); code != 204 {
		t.Fatal("unknown charge")
	}
	p.measured(supply{known: true, percent: 8}, time.Now())
	if code, text := get("test/power"); code != 200 || text != `{"percent":8,"plugged":false}` {
		t.Fatal(code, text)
	}
	if code, _ := get("other/power"); code != 404 {
		t.Fatal("unrelated path")
	}
	if !a.activity.idleSince(time.Time{}, false) {
		t.Fatal("read kept player awake")
	}
	p.measured(supply{known: true, percent: 90}, time.Now().Add(-time.Minute))
	if code, _ := get("test/power"); code != 204 {
		t.Fatal("stale gauge")
	}
}
func TestCardBusyOrShutdownCanceled(t *testing.T) {
	for _, busy := range []bool{true, false} {
		a := &userActivity{}
		input := make(chan key, 1)
		called := make(chan struct{}, 1)
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		p := panel{activity: a, input: input, display: func(s screen) error {
			if s.kind == powerFailed {
				input <- playDown
			}
			return nil
		}, powerOff: func(context.Context) error { called <- struct{}{}; cancel(); return nil }}
		if busy {
			a.enter()
		}
		err := p.finishPowerOff(ctx)
		cancel()
		if err != nil || busy && len(called) > 0 || !busy && len(called) != 1 {
			t.Fatalf("busy=%t, called=%d, err=%v", busy, len(called), err)
		}
	}
}
func TestManualPowerTouchAndAutoDisabled(t *testing.T) {
	c := newPowerTestUI()
	now := time.Now()
	c.settings = powerSettings{neverBlank: true}
	c.receive(codeScreen("test"), now)
	c.tick(now.Add(2 * time.Hour))
	if c.dark {
		t.Fatal("timeout disabled")
	}
	c.input(powerKey, now)
	for i := 0; i < 1200; i++ {
		now = now.Add(time.Second)
		c.measured(supply{known: true, onBattery: true, percent: 60}, now)
		if k, _ := c.checkPower(now); k != 0 || c.notice != noNotice {
			t.Fatal("idle disabled")
		}
	}
	c.input(askPower, now)
	c.touch(contact{image.Pt(130, 364), down}, now)
	c.checkPower(now.Add(time.Second))
	k, _ := c.touch(contact{image.Pt(130, 364), up}, now.Add(time.Second))
	if action, _ := c.input(k, now.Add(time.Second)); action != confirmOff {
		t.Fatal("touch not accepted across countdown")
	}
	if action, _ := c.input(k, now.Add(10*time.Second)); action != 0 {
		t.Fatal("timed out")
	}
}

func TestCableAtIdleDeadline(t *testing.T) {
	c := newPowerTestUI()
	c.refresh = make(chan struct{}, 1)
	now := time.Now()
	c.receive(connecting, now)
	c.sleep()
	c.idleSince = now.Add(-10 * time.Minute)
	c.showNotice(idleReturn, now, now.Add(-30*time.Second))
	c.sampled = now.Add(-2 * time.Second)
	c.sample = supply{known: true, onBattery: true, percent: 48}
	if k, e := c.checkPower(now); e != nil || k != 0 || len(c.refresh) != 1 {
		t.Fatal("used stale USB reading", k, e)
	}
	c.measured(supply{known: true, plugged: true, percent: 48}, now.Add(time.Millisecond))
	if k, _ := c.checkPower(now.Add(time.Second)); k != 0 || c.notice != noNotice || !c.activity.enter() {
		t.Fatal("cable failed to cancel")
	}
	c.activity.leave()
}

func TestPowerMissingRelease(t *testing.T) {
	var keys hardwareButtons
	at := time.Now()
	keys.update(powerDown, at)
	if keys.update(0, at.Add(powerHold)) != askPower {
		t.Fatal("missing prompt")
	}
	// No release and no SYN_DROPPED arrived. A forgotten press cannot
	// block touches, display timeouts or the next Play/Pause gesture.
	late := at.Add(11 * time.Second)
	if keys.update(0, late) != 0 || !keys.power.IsZero() {
		t.Fatal("missing release leaves input locked")
	}
	if keys.update(powerUp, late) != 0 {
		t.Fatal("late release triggered an action")
	}
	keys.update(playDown, late)
	if keys.update(playUp, late.Add(50*time.Millisecond)) != confirm {
		t.Fatal("play still blocked")
	}
	keys.update(powerDown, late.Add(time.Second))
	if keys.update(powerUp, late.Add(1100*time.Millisecond)) != powerKey {
		t.Fatal("fresh power press lost")
	}
}
