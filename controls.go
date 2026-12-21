package main

import (
	"context"
	"fmt"
	"time"
)

// The long press belongs to the physical play key. Ignore autorepeat and
// never use a touch or track key as exit confirmation.
type playButton struct {
	down time.Time
	held bool
}

func (b *playButton) update(k key, at time.Time) key {
	switch k {
	case playDown:
		if b.down.IsZero() {
			b.down = at
			b.held = false
		}
		return 0
	case playUp:
		heldFor := at.Sub(b.down)
		tap := !b.down.IsZero() && !b.held
		b.down = time.Time{}
		if tap && heldFor >= 2*time.Second {
			return askExit
		}
		if tap {
			return confirm
		}
		return 0
	}
	if k == 0 && !b.down.IsZero() && !b.held && at.Sub(b.down) >= 2*time.Second {
		b.held = true
		return askExit
	}
	return k
}

const steps = 40

func countdown(remaining int) screen {
	return screen{title: "Connected", first: fmt.Sprintf("Screen off in %d s", (remaining+7)/8), second: "Music keeps playing.", action: "Show QR code", icon: "qr", style: "secondary", command: confirm, animation: remaining}
}

var exitPrompt = screen{title: "Exit SongFrog?", first: "Return to CompásOS.", second: "Cancels after 10 seconds.", action: "Cancel", style: "secondary", command: cancelExit, exit: true}
var playingSignal = screen{listening: true}

// One owner for rendering, screen power and confirmation. The network
// session never sees a power key. The last QR remains valid when waking up.
type controller struct {
	latest                screen
	finger                finger
	idleAt                time.Time
	dark, asking, playing bool
	sleepAt, exitAt       time.Time
	lastStep              int
	power                 screenPower
	draw                  func(screen) error
}

// Keep the backlight off until the driver has presented the requested
// image. The sleep timer and the Power key share this sequence.
type screenPower struct {
	blank   func(bool) error
	light   func(bool) error
	present func() error
}

func (p screenPower) restore() {
	_ = p.blank(false)
	_ = p.light(true)
}

func (c *controller) sleep() bool {
	if c.power.blank == nil || c.power.light(false) != nil {
		return false
	}
	if c.power.blank(true) != nil {
		c.power.restore()
		return false
	}
	c.finger.target = button{}
	c.dark = true
	c.sleepAt = time.Time{}
	c.lastStep = 0
	return true
}

func (c *controller) present(wake bool) error {
	s := c.frame()
	if !c.dark {
		return c.draw(s)
	}
	if !wake {
		return nil
	}

	// A panel failure must not stop the iPhone stream or arm an invisible
	// confirmation. Leave Power available to retry if the driver is busy.
	if c.power.blank(false) == nil && c.draw(s) == nil &&
		c.power.present() == nil && c.power.light(true) == nil {
		c.dark = false
	} else {
		c.asking = false
		_ = c.power.light(false)
		_ = c.power.blank(true)
	}
	return nil
}
func (c *controller) receive(s screen, now time.Time) error {
	if s.listening {
		if c.playing {
			return nil
		}
		c.finger.target = button{}
		c.playing = true
		if !c.dark && !c.asking {
			c.sleepAt = now.Add(5 * time.Second)
			c.lastStep = steps
			return c.draw(countdown(steps))
		}
		return nil
	}
	c.finger.target = button{}
	c.latest = s
	c.lastStep = 0
	c.playing = false
	c.sleepAt = time.Time{}
	c.idleAt = time.Time{}
	if s.kind == pickPhone || s.problem || s.kind == updateOffer || s.kind == updated {
		c.idleAt = now.Add(time.Minute)
	}
	if c.asking {
		return nil
	}
	return c.present(s.problem)
}
func (c *controller) reset(now time.Time) error {
	c.asking = false
	c.finger.target = button{}
	if !c.idleAt.IsZero() {
		c.idleAt = now.Add(time.Minute)
	}
	c.lastStep = 0
	if c.playing {
		c.sleepAt = now.Add(35 * time.Second)
	}
	return c.present(true)
}
func (c *controller) input(k key, now time.Time) (key, error) {
	c.finger.target = button{}
	if k == quit {
		return quit, nil
	}
	if c.asking {
		if k == powerKey && now.Before(c.exitAt) {
			return quit, nil
		}
		return 0, c.reset(now)
	}
	if c.latest.kind == applying {
		return 0, nil
	}
	if k == askExit {
		c.asking = true
		c.exitAt = now.Add(10 * time.Second)
		return 0, c.present(true)
	}
	if k == sleepNow && !c.dark && c.latest.url != "" {
		if !c.sleep() {
			return 0, c.present(false)
		}
		return 0, nil
	}
	if k == powerKey {
		if c.dark {
			return 0, c.reset(now)
		}
		c.sleep()
		return 0, nil
	}
	if c.dark {
		return 0, nil
	}
	if c.playing && k == confirm {
		return 0, c.reset(now)
	}
	if k == openUpdates && c.latest.updates {
		return k, nil
	}
	switch c.latest.kind {
	case updateOffer:
		if k == endUpdate || k == installUpdate {
			return k, nil
		}
		return 0, nil
	case updating, updated:
		if k == endUpdate || k == confirm {
			return endUpdate, nil
		}
		return 0, nil
	case pickPhone:
		switch k {
		case confirm, next, previous, pickTop, pickBottom, nextPage, prevPage:
			return k, nil
		}
	case dialing:
		if k == backToPhones {
			return k, nil
		}
	case reconnect:
		if k == backToPhones || k == previous || k == next {
			return backToPhones, nil
		}
	}
	if c.latest.problem && k == confirm {
		return confirm, nil
	}
	return 0, nil
}
func (c *controller) tick(now time.Time) error {
	if c.asking {
		if !now.Before(c.exitAt) {
			return c.reset(now)
		}
		return nil
	}
	if !c.dark && !c.idleAt.IsZero() && !now.Before(c.idleAt) {
		c.idleAt = now.Add(time.Minute)
		c.sleep()
	}
	if !c.dark && c.latest.waiting() && c.finger.target.action == 0 {
		c.latest.beat = (c.latest.beat + 1) % 12
		return c.draw(c.latest)
	}
	if c.dark || c.sleepAt.IsZero() {
		return nil
	}
	d := c.sleepAt.Sub(now)
	if d <= 0 {
		c.sleepAt = time.Time{}
		c.lastStep = 0
		if !c.sleep() {
			return c.present(false)
		}
	} else if d <= 5*time.Second {
		n := int((d + 125*time.Millisecond - 1) / (125 * time.Millisecond))
		if n != c.lastStep {
			if c.lastStep == 0 {
				c.finger.target = button{}
			}
			c.lastStep = n
			s := countdown(n)
			s.pressed = c.finger.target.action
			return c.draw(s)
		}
	}
	return nil
}

func (p panel) run(parent context.Context) error {
	ctx, cancel := context.WithCancel(parent)
	commands := make(chan key, 4)
	frames := make(chan screen)
	done := make(chan error, 1)
	ui := controller{power: p.power, draw: p.display}
	inner := p
	inner.input = commands
	inner.display = func(s screen) error {
		select {
		case frames <- s:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	go func() { done <- inner.session(ctx) }()
	defer func() {
		cancel()
		if ui.dark {
			ui.power.restore()
		}
		if done != nil {
			<-done
		}
	}()
	ticker := time.NewTicker(125 * time.Millisecond)
	defer ticker.Stop()
	var button playButton
	for {
		var action key
		select {
		case <-ctx.Done():
			return nil
		case e := <-done:
			done = nil
			return e
		case s := <-frames:
			if e := ui.receive(s, time.Now()); e != nil {
				return e
			}
		case k, ok := <-p.input:
			if !ok {
				return nil
			}
			action = button.update(k, time.Now())
		case e, ok := <-p.touches:
			if !ok {
				p.touches = nil
				continue
			}
			var err error
			action, err = ui.touch(e, time.Now())
			if err != nil {
				return err
			}
		case now := <-ticker.C:
			if k := button.update(0, now); k != 0 {
				if _, e := ui.input(k, now); e != nil {
					return e
				}
			}
			if e := ui.tick(now); e != nil {
				return e
			}
		}
		if action == 0 {
			continue
		}
		event, e := ui.input(action, time.Now())
		if e != nil {
			return e
		}
		if event == quit {
			return nil
		}
		if event != 0 {
			select {
			case commands <- event:
			default:
			}
		}
	}
}
