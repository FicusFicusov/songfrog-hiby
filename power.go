package main

import (
	"bufio"
	"context"
	"io"
	"io/fs"
	"strconv"
	"strings"
	"sync"
	"time"
)

const powerHold = 700 * time.Millisecond // CompásOS, hw_buttons.c
const powerPromptDuration = 10 * time.Second

// Physical edges never directly confirm a dialog. In particular the
// release that follows a hold is not a second press.
type hardwareButtons struct {
	play               playButton
	power, ignoreUntil time.Time
	held               bool
}

func (b *hardwareButtons) update(k key, now time.Time) key {
	// A driver may lose the release edge without reporting SYN_DROPPED.
	// Do not leave the panel, touch and other keys locked after the prompt.
	if !b.power.IsZero() && now.Sub(b.power) >= powerHold+powerPromptDuration {
		b.power, b.held = time.Time{}, false
	}
	switch k {
	case lostKeys:
		*b = hardwareButtons{}
		return 0
	case powerDown:
		if now.Before(b.ignoreUntil) {
			return 0
		}
		if b.power.IsZero() {
			b.play = playButton{}
			b.power, b.held = now, false
		}
		return 0
	case powerUp:
		start, held := b.power, b.held
		b.power, b.held = time.Time{}, false
		if held || !start.IsZero() && now.Sub(start) >= powerHold {
			// A contact bounce on release must not confirm the power prompt.
			b.ignoreUntil = now.Add(150 * time.Millisecond)
		}
		if start.IsZero() || held || now.Before(start) {
			return 0
		}
		if now.Sub(start) >= powerHold {
			return askPower
		}
		return powerKey
	}
	if !b.power.IsZero() && k != quit {
		if k == 0 && !b.held && now.Sub(b.power) >= powerHold {
			b.held = true
			return askPower
		}
		return 0
	}
	return b.play.update(k, now)
}

// CompásOS pauses its UI timers while an external app owns the display.
// Read only the settings we understand. A missing preference must not
// silently opt a user into closing the app.
type powerSettings struct {
	display, idle time.Duration
	neverBlank    bool
	brightness    int
	hasBrightness bool
}

func readTimeouts(r io.Reader) powerSettings {
	var settings powerSettings
	var displayOn, idleOn string
	var seconds, minutes int
	s := bufio.NewScanner(io.LimitReader(r, 512<<10))
	for s.Scan() {
		k, v, ok := strings.Cut(s.Text(), "=")
		if !ok {
			continue
		}
		switch k {
		case "brightness_percent":
			n, e := strconv.Atoi(v)
			if e == nil && n >= 0 && n <= 100 {
				settings.brightness, settings.hasBrightness = n, true
			}
		case "screen_timeout_enabled":
			displayOn = v
		case "screen_timeout_seconds":
			seconds, _ = strconv.Atoi(v)
		case "idle_shutdown_enabled":
			idleOn = v
		case "idle_shutdown_minutes":
			minutes, _ = strconv.Atoi(v)
		}
	}
	if s.Err() != nil {
		return powerSettings{}
	}
	settings.neverBlank = displayOn == "0"
	if displayOn == "1" && seconds >= 15 && seconds <= 1800 {
		settings.display = time.Duration(seconds) * time.Second
	}
	if idleOn == "1" {
		switch minutes {
		case 10, 15, 30, 60, 120:
			settings.idle = time.Duration(minutes) * time.Minute
		}
	}
	return settings
}
func (s powerSettings) timeout() time.Duration {
	if s.neverBlank {
		return 0
	}
	if s.display > 0 {
		return s.display
	}
	return time.Minute
}

// A missing or ambiguous power supply is neither empty nor unplugged.
// Voltage and time limits follow CompásOS battery.c and gui_screen_power.c.
type supply struct {
	percent                             int
	known, plugged, onBattery, critical bool
}

func readSupply(sys fs.FS) supply {
	var b supply
	const dir = "class/power_supply/"
	get := func(path string) string {
		v, e := fs.ReadFile(sys, path)
		if e != nil {
			return ""
		}
		return strings.TrimSpace(string(v))
	}
	nodes, err := fs.ReadDir(sys, "class/power_supply")
	if err != nil {
		return b
	}
	offline, unknown := false, false
	var packs int
	for _, node := range nodes {
		base := dir + node.Name() + "/"
		switch get(base + "type") {
		case "Battery":
			if get(base+"present") == "0" {
				continue
			}
			packs++
			level, e := strconv.Atoi(get(base + "capacity"))
			if e == nil && level >= 0 && level <= 100 {
				b.known, b.percent = true, level
				v, err := strconv.Atoi(get(base + "voltage_now"))
				b.critical = level <= 2 && err == nil && v > 0 && v < 3700000
			}
			switch get(base + "status") {
			case "Charging", "Full":
				b.plugged = true
			case "Discharging":
				b.onBattery = true
			}
		case "":
			unknown = true
		default:
			switch get(base + "online") {
			case "1":
				b.plugged = true
			case "0":
				offline = true
			default:
				unknown = true
			}
		}
	}
	devices, _ := fs.ReadDir(sys, "class/udc")
	for _, d := range devices {
		switch get("class/udc/" + d.Name() + "/state") {
		case "configured", "addressed", "powered", "default", "suspended", "attached":
			b.plugged = true
		}
	}
	b.known = b.known && packs == 1
	b.onBattery = b.known && b.onBattery && offline && !unknown && !b.plugged
	b.critical = b.critical && b.onBattery
	return b
}

// Track requests (including artwork writes) and actual playback separately.
// A phone can play a long buffered track with no network activity. Losing
// a pause notification must err towards keeping that session alive.
type userActivity struct {
	mu         sync.Mutex
	last       time.Time
	requests   int
	listeners  map[string]bool
	closing    bool
	level      supply
	measuredAt time.Time
}

func (a *userActivity) enter() bool {
	if a == nil {
		return true
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closing {
		return false
	}
	a.requests++
	return true
}
func (a *userActivity) leave() {
	if a == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.requests--
	a.last = time.Now()
}
func (a *userActivity) playback(id, state string) {
	if a == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	switch state {
	case "disconnect":
		a.listeners = nil
	case "paused":
		delete(a.listeners, id)
	default:
		if a.listeners == nil {
			a.listeners = make(map[string]bool)
		}
		if len(a.listeners) < 16 {
			a.listeners[id] = true
		} else {
			a.listeners["overflow"] = true
		}
	}
	a.last = time.Now()
}
func (a *userActivity) idleSince(start time.Time, commit bool) bool {
	if a == nil {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closing || len(a.listeners) != 0 || a.requests != 0 || a.last.After(start) {
		return false
	}
	if commit {
		a.closing = true
	}
	return true
}

const noNotice stage = normal

func powerQuestion(seconds int) screen {
	return screen{kind: manualOff, title: "Power off HiBy?", first: "This will stop streaming.", second: "Press Power again to confirm.", third: cancelTimer(seconds), action: "Cancel", style: "secondary", command: cancelExit}
}
func cancelTimer(n int) string { return "Cancels in " + secondsLabel(n) + "." }
func secondsLabel(n int) string {
	if n == 1 {
		return "1 second"
	}
	return strconv.Itoa(n) + " seconds"
}
func returnNotice(mode stage, seconds int) screen {
	s := screen{kind: mode, title: "Keep SongFrog open?", first: "Your HiBy has been idle.", second: "Back to CompásOS in " + secondsLabel(seconds) + ".", action: "Keep SongFrog open", command: cancelExit}
	if mode == lowReturn {
		s.title = "Battery almost empty"
		s.first = "Plug in your HiBy to keep listening."
		s.action = "Return to CompásOS"
		s.style = "secondary"
		s.command = returnNow
	}
	return s
}

var shuttingDown = screen{kind: stopping, title: "Powering off…", first: "Keep the card in your HiBy."}
var shutdownIssue = screen{kind: powerFailed, title: "HiBy is still on", first: "Return to CompásOS and hold", second: "Power there to turn off your HiBy.", action: "Return to CompásOS", command: returnNow}

type powerPolicy struct {
	refresh                        chan struct{}
	settings                       powerSettings
	activity                       *userActivity
	sample                         supply
	sampled, idleSince, emptySince time.Time
	notice                         stage
	until                          time.Time
	remaining                      int
	wasDark                        bool
}

func (p *powerPolicy) measured(b supply, now time.Time) {
	if now.Sub(p.sampled) > 8*time.Second || !b.critical {
		p.emptySince = time.Time{}
	}
	if now.Sub(p.sampled) > 8*time.Second || !b.onBattery {
		p.idleSince = time.Time{}
	}
	if b.critical && p.emptySince.IsZero() {
		p.emptySince = now
	}
	p.sample, p.sampled = b, now
	if a := p.activity; a != nil {
		a.mu.Lock()
		a.level, a.measuredAt = b, now
		a.mu.Unlock()
	}
}

func (c *controller) noticeScreen() screen {
	switch c.notice {
	case manualOff:
		return powerQuestion(c.remaining)
	case idleReturn, lowReturn:
		return returnNotice(c.notice, c.remaining)
	}
	return c.latest
}

func (c *controller) showNotice(mode stage, until, now time.Time) error {
	c.wasDark = c.wasDark || c.dark
	c.asking = false
	c.finger.target = button{}
	c.notice, c.until = mode, until
	c.remaining = secondsUntil(until, now)
	return c.present(true)
}
func secondsUntil(until, now time.Time) int {
	return max(1, int((until.Sub(now)+time.Second-1)/time.Second))
}
func (c *controller) dismiss(now time.Time, restoreDark bool) error {
	dark := restoreDark && c.wasDark
	c.notice, c.wasDark = noNotice, false
	c.idleSince = time.Time{}
	if dark && !c.dark && c.sleep() {
		return nil
	}
	return c.reset(now)
}
func (c *controller) noticeInput(k key, now time.Time) (key, error) {
	switch c.notice {
	case manualOff:
		if now.Before(c.until) && (k == confirmOff || k == powerKey) {
			return confirmOff, nil
		}
		return 0, c.dismiss(now, true)
	case lowReturn:
		if k == returnNow {
			return quit, nil
		}
		return 0, nil
	case idleReturn:
		return 0, c.dismiss(now, false)
	}
	return 0, nil
}

// Only an explicit, local confirmation requests system poweroff. Idle and
// battery warnings hand back control to CompásOS and never issue that request.
func (c *controller) checkPower(now time.Time) (key, error) {
	fresh := !c.sampled.IsZero() && now.Sub(c.sampled) <= 8*time.Second
	if !fresh && c.sample.known {
		c.sample = supply{}
		if !c.dark && c.finger.target.action == 0 {
			if e := c.present(false); e != nil {
				return 0, e
			}
		}
	}
	if !fresh || !c.sample.onBattery {
		c.idleSince = time.Time{}
		c.emptySince = time.Time{}
	}
	if c.latest.kind == applying {
		c.idleSince = time.Time{}
		c.emptySince = time.Time{}
		return 0, nil
	}
	if fresh && c.sample.critical {
		if c.emptySince.IsZero() {
			c.emptySince = now
		}
		if now.Sub(c.emptySince) >= 15*time.Second && !c.sampled.Before(c.emptySince.Add(15*time.Second)) {
			return quit, nil
		}
		if c.notice != lowReturn && c.sampled.Sub(c.emptySince) >= time.Second {
			return 0, c.showNotice(lowReturn, c.emptySince.Add(15*time.Second), now)
		}
	} else if c.notice == lowReturn {
		return 0, c.dismiss(now, true)
	}
	if c.notice == idleReturn {
		if c.finger.target.action != 0 && !now.Before(c.until) {
			return 0, c.dismiss(now, false)
		}
		// A charger may have arrived in the last polling interval. Require
		// a new hardware reading, taken after the deadline, before exiting.
		due := !now.Before(c.until)
		if due && c.sampled.Before(c.until) {
			select {
			case c.refresh <- struct{}{}:
			default:
			}
			due = false
		}
		if c.idleSince.IsZero() || !c.activity.idleSince(c.idleSince, due) {
			return 0, c.dismiss(now, true)
		}
		if due {
			return quit, nil
		}
	}
	if c.notice != noNotice {
		if c.notice == manualOff && !now.Before(c.until) {
			return 0, c.dismiss(now, true)
		}
		if sec := secondsUntil(c.until, now); c.remaining != sec && !c.dark {
			c.remaining = sec
			s := c.frame()
			s.pressed = c.finger.target.action
			return 0, c.draw(s)
		}
		return 0, nil
	}
	if !fresh || !c.sample.onBattery || c.settings.idle <= 0 || !c.dark || c.asking || c.latest.kind == updating || c.latest.kind == loading {
		c.idleSince = time.Time{}
		return 0, nil
	}
	if c.idleSince.IsZero() || !c.activity.idleSince(c.idleSince, false) {
		c.idleSince = now
		return 0, nil
	}
	deadline := c.idleSince.Add(c.settings.idle)
	if now.Before(deadline.Add(-30 * time.Second)) {
		return 0, nil
	}
	// Even after a blocked driver, give the full thirty seconds to cancel.
	return 0, c.showNotice(idleReturn, now.Add(30*time.Second), now)
}

// Keep sysfs I/O off the input loop. Every sample expires even if the
// driver stalls. Sample faster only while a warning could be on screen.
type readingAt struct {
	level supply
	at    time.Time
}

func samplePower(ctx context.Context, read func() supply, refresh <-chan struct{}) <-chan readingAt {
	if read == nil {
		return nil
	}
	readings := make(chan readingAt)
	go func() {
		for ctx.Err() == nil {
			at := time.Now()
			b := read()
			select {
			case readings <- readingAt{b, at}:
			case <-ctx.Done():
				return
			}
			delay := 5 * time.Second
			if b.critical {
				delay = time.Second
			}
			select {
			case <-refresh:
			case <-time.After(delay):
			case <-ctx.Done():
				return
			}
		}
	}()
	return readings
}

// By now the listener, artwork writes and any outstanding update have
// drained. The first catalog scan can still be unwinding on a slow card.
func (p panel) finishPowerOff(ctx context.Context) error {
	if ctx.Err() != nil {
		return nil
	}
	if p.powerOff != nil && p.activity.seal() {
		// The system call may spend time flushing a card. Keep the display
		// responsive. Never queue a retry, even on timeout.
		job, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		response := make(chan error, 1)
		go func() { response <- p.powerOff(job) }()
		tick := time.NewTicker(125 * time.Millisecond)
		defer tick.Stop()
		screen := shuttingDown
		var result <-chan error = response
	wait:
		for {
			select {
			case <-job.Done():
				break wait
			case e := <-result:
				if e != nil {
					break wait
				}
				// Success may only mean that init received a request. Wait for
				// the system's termination signal before declaring a failure.
				result = nil
			case <-tick.C:
				screen.beat = (screen.beat + 1) % 12
				_ = p.display(screen)
			}
		}
	}
	if ctx.Err() != nil {
		return nil
	}
	if err := p.display(shutdownIssue); err != nil {
		return err
	}
	var fingerDown bool
	timer := time.NewTimer(30 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-timer.C:
			return nil
		case k, ok := <-p.input:
			if !ok || k == quit || k == powerDown || k == playDown {
				return nil
			}
		case t, ok := <-p.touches:
			if !ok {
				p.touches = nil
				continue
			}
			if shutdownIssue.hit(t.Point).action != returnNow || t.phase == lost {
				fingerDown = false
				continue
			}
			if t.phase == down {
				fingerDown = true
			}
			if t.phase == up && fingerDown {
				return nil
			}
		}
	}
}
func (a *userActivity) seal() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.requests != 0 || a.closing {
		return false
	}
	a.closing = true
	return true
}

func (a *userActivity) playing() bool {
	if a == nil {
		return true
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.listeners) != 0
}

func (a *userActivity) batteryLevel() supply {
	if a == nil {
		return supply{}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if time.Since(a.measuredAt) > 8*time.Second {
		return supply{}
	}
	return a.level
}

// CompásOS maps its logical slider to 5–99% of the PWM range.
// Use it only on an already black panel. Preserve all live nonzero values.
func (s powerSettings) wakeBrightness(raw, maximum int) int {
	if raw != 0 || maximum < 2 || maximum > 1000000 {
		return raw
	}
	value := 80
	if s.hasBrightness {
		value = s.brightness
	}
	low, high := maximum*5/100, maximum*99/100
	return max(1, low+(high-low)*value/100)
}
