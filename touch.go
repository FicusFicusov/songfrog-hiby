package main

import (
	"image"
	"time"
)

type phase byte

const (
	down phase = iota + 1
	move
	up
	lost
)

type contact struct {
	image.Point
	phase phase
}

// One decoder per evdev node. On the R3 II a single finger can be
// reported both as BTN_TOUCH and an MT contact in the same SYN frame.
type digitizer struct {
	position                                      image.Point
	haveX, haveY, active, held, mt, dirty, ignore bool
}

func (d *digitizer) read(kind, code uint16, v int32) (contact, bool) {
	switch {
	case kind == 0 && code == 3: // SYN_DROPPED
		was := d.held
		*d = digitizer{ignore: true}
		return contact{phase: lost}, was
	case d.ignore:
		if kind == 0 && code == 0 {
			d.ignore = false
		}
	case kind == 1 && code == 330:
		d.active = v != 0
	case kind == 3:
		switch code {
		case 57:
			d.active = v >= 0
		case 53, 54, 0, 1:
			if code <= 1 && d.mt {
				return contact{}, false
			}
			if code >= 53 {
				d.mt = true
			}
			if code == 53 || code == 0 {
				d.position.X = int(v)
				d.haveX = true
			} else {
				d.position.Y = int(v)
				d.haveY = true
			}
			d.dirty = true
		}
	case kind == 0 && code == 0: // wait for both axes, including axes delivered before BTN_TOUCH
		event := contact{Point: d.position}
		if !d.active {
			was := d.held
			// evdev does not repeat an unchanged axis between contacts.
			d.held = false
			d.dirty = false
			event.phase = up
			return event, was
		}
		if d.haveX && d.haveY && (!d.held || d.dirty) {
			event.phase = move
			if !d.held {
				event.phase = down
			}
			d.held = true
			d.dirty = false
			return event, true
		}
	}
	return contact{}, false
}

type button struct {
	box         image.Rectangle
	action      key
	label       string
	icon, style string
}

func (s screen) buttons() []button {
	var items []button
	add := func(x, y, w, h int, k key, label, icon, style string) {
		items = append(items, button{image.Rect(x, y, x+w, y+h), k, label, icon, style})
	}
	if s.kind == manualOff {
		add(16, 344, 288, 52, confirmOff, "Power off", "power", "")
	}
	if !s.exit && s.kind != applying && s.kind < manualOff {
		add(260, 4, 52, 48, askExit, "", "close", "tool")
	}
	if s.updates {
		add(174, 4, 84, 48, openUpdates, "Updates", "", "updates")
	}
	if s.kind == macSetup || s.kind == phoneSetup {
		add(4, 4, 146, 48, closeSetup, "Back", "back", "back")
	}
	if s.kind == phoneSetup || s.showReturn {
		add(16, 344, 288, 52, returnToCompas, "Return to CompásOS", "", "")
	}
	if s.hasMac() {
		y, style := 344, "secondary"
		if s.kind == pickPhone || (s.kind == dialing && s.action == "") {
			y = 408
		}
		if s.kind == chooseOutput {
			style = ""
		}
		add(16, y, 288, 52, macHelp, usbLabel, "usb", style)
	}
	if s.kind == updateOffer {
		add(4, 4, 146, 48, endUpdate, "Back", "back", "back")
	}
	if s.kind == reconnect {
		add(4, 4, 146, 48, backToPhones, "Devices", "back", "back")
	}
	if s.kind == pickPhone {
		if s.total > 2 {
			add(208, 188, 44, 44, prevPage, "", "back", "tool")
			add(260, 188, 44, 44, nextPage, "", "forward", "tool")
		}
		for i, name := range s.names {
			if name == "" {
				continue
			}
			style := "choice"
			if i == s.index%2 {
				style = "selected"
			}
			add(16, 272+60*i, 288, 52, pickTop+key(i), name, "bluetooth", style)
		}
	}
	if s.action != "" {
		add(16, 408, 288, 52, s.command, s.action, s.icon, s.style)
	}
	return items
}
func (s screen) hit(at image.Point) button {
	for _, b := range s.buttons() {
		if at.In(b.box) {
			return b
		}
	}
	return button{}
}

type finger struct {
	target button
	again  time.Time
	last   image.Rectangle
}

func (c *controller) frame() screen {
	if c.notice != noNotice {
		return c.noticeScreen()
	}
	if c.asking {
		return exitPrompt
	}
	if c.phoneHelp {
		return phoneGuide
	}
	if c.macHelp {
		return macGuide
	}
	if c.lastStep > 0 {
		return countdown(c.lastStep)
	}
	return c.latest
}

// Commit on release over the original control. A drag out, a hardware
// key, a screen change or a lost sample cancels the gesture.
func (c *controller) touch(e contact, now time.Time) (key, error) {
	f := &c.finger
	if c.dark {
		f.target = button{}
		return 0, nil
	}
	s := c.frame()
	if e.phase == down {
		if now.Before(f.again) && e.In(f.last) {
			return 0, nil
		}
		if !c.idleAt.IsZero() {
			c.idleAt = now.Add(c.settings.timeout())
		}
		f.target = s.hit(e.Point)
		if f.target.action == 0 {
			return 0, nil
		}
		s.pressed = f.target.action
		return 0, c.draw(s)
	}
	b := f.target
	if b.action == 0 {
		return 0, nil
	}
	keep := e.phase != lost && b == s.hit(e.Point)
	if keep && e.phase == move {
		return 0, nil
	}
	f.target = button{}
	if !keep {
		return 0, c.draw(s)
	}
	// A double tap must never activate the next screen’s action.
	if b.action != pickTop && b.action != pickBottom && b.action != prevPage && b.action != nextPage {
		f.last = b.box
		f.again = now.Add(320 * time.Millisecond)
	}
	return b.action, nil
}
