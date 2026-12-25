package main

import (
	"context"
	"errors"
	"io/fs"
	"net"
	"net/http"
	"os"
	"time"
)

type key byte

const (
	confirm key = iota + 1
	previous
	next
	powerKey
	askExit
	playDown
	playUp
	quit
	backToPhones
	pickTop
	pickBottom
	prevPage
	nextPage
	sleepNow
	cancelExit
	openUpdates
	installUpdate
	endUpdate
	powerDown
	powerUp
	lostKeys
	askPower
	confirmOff
	returnNow
	macHelp
	closeSetup
	returnToCompas
	openPhoneHelp
)

func inputAction(kind, code uint16, value int32) key {
	if kind == 0 && code == 3 {
		return lostKeys
	}
	if kind == 1 && code == 116 {
		switch value {
		case 1:
			return powerDown
		case 0:
			return powerUp
		}
		return 0
	}
	if kind == 1 && (code == 164 || code == 200 || code == 201 || code == 207) {
		if value == 1 {
			return playDown
		}
		if value == 0 {
			return playUp
		}
		return 0
	}
	if kind != 1 || value != 1 {
		return 0
	}
	switch code {
	case 163, 208:
		return next
	case 165, 168:
		return previous

	}
	return 0
}

type panel struct {
	listenMac func() (net.Listener, error)
	onLaunch  func(context.Context, pairedDevice) (*panLink, error)
	automatic bool // accept a returning phone without waiting for touch input
	update    *updater
	power     screenPower
	settings  powerSettings
	battery   func() supply
	powerOff  func(context.Context) error
	activity  *userActivity
	input     <-chan key
	touches   <-chan contact
	display   func(screen) error
	phones    func(context.Context) ([]pairedDevice, error)
	dial      func(context.Context, mac) (*panLink, error)
	library   func() (*album, error)
}

// A failure belongs to its step. Retrying a dial never rescans the card,
// and a failed lookup never discards an already loaded library.
func (p panel) wait(ctx context.Context, s screen) (key, error) {
	s.updates = p.update != nil && (s.kind == pickPhone || s.kind == chooseOutput || s.kind == normal && s.problem)
	for {
		if err := p.display(s); err != nil {
			return 0, err
		}
		select {
		case <-ctx.Done():
			return quit, nil
		case k := <-p.input:
			if k != openUpdates || !s.updates {
				return k, nil
			}
			exit, err := p.updates(ctx)
			if exit || err != nil {
				return quit, err
			}
		}
	}
}

func (p panel) readMusic(ctx context.Context, onError func()) (*album, error) {
	type result struct {
		a     *album
		state screen
	}
	var loaded chan result
	for ctx.Err() == nil {
		if err := p.display(reading); err != nil {
			return nil, err
		}
		if loaded == nil {
			loaded = make(chan result)
			if !p.activity.enter() {
				return nil, nil
			}
			go func(out chan result) {
				defer p.activity.leave()
				a, err := p.library()
				var r result
				switch {
				case errors.Is(err, errFolderList):
					r.state = badFolders
				case errors.Is(err, fs.ErrNotExist):
					r.state = noMusic
				case errors.Is(err, errCatalogLimit):
					r.state = tooMany
				case err != nil:
					r.state = cardError
				case len(a.files) == 0:
					a.root.Close()
					r.state = noMusic
				default:
					r.a = a
				}
				select {
				case out <- r:
				case <-ctx.Done():
					if r.a != nil {
						r.a.root.Close()
					}
				}
			}(loaded)
		}
		var issue screen
		select {
		case <-ctx.Done():
			return nil, nil
		case <-time.After(110 * time.Second):
			issue = cardError // wait on the same reader if it is still busy
		case r := <-loaded:
			if r.a != nil {
				return r.a, nil
			}
			issue = r.state
			loaded = nil
		}
		onError()
		k, e := p.wait(ctx, issue)
		if e != nil || k == quit {
			return nil, e
		}
	}
	return nil, nil
}
func (p panel) findPhones(ctx context.Context) ([]pairedDevice, error) {
	for ctx.Err() == nil {
		if err := p.display(finding); err != nil {
			return nil, err
		}
		lookup, cancel := context.WithTimeout(ctx, 8*time.Second)
		found := make(chan []pairedDevice, 1)
		go func() {
			devices, err := p.phones(lookup)
			if err != nil {
				devices = nil
			} else if devices == nil {
				devices = []pairedDevice{}
			}
			found <- devices
		}()
		var phones []pairedDevice
		select {
		case <-lookup.Done():
		case phones = <-found:
		}
		cancel()
		if len(phones) > 0 {
			return phones, nil
		}
		if ctx.Err() != nil {
			break
		}
		issue := noBT
		if phones != nil {
			issue = noPhone
		}
		k, e := p.wait(ctx, issue)
		if e != nil || k == quit {
			return nil, e
		}
	}
	return nil, nil
}

func selectPhone(idx, total int, k key) int {
	switch k {
	case previous:
		return (idx + total - 1) % total
	case next:
		return (idx + 1) % total
	case pickTop, pickBottom:
		if i := idx/2*2 + int(k-pickTop); i < total {
			return i
		}
	case nextPage, prevPage:
		pages := (total + 1) / 2
		delta := 1
		if k == prevPage {
			delta = -1
		}
		return ((idx/2 + pages + delta) % pages) * 2
	}
	return idx
}

// The session owns its listener until all requests are drained. It can
// negotiate a link while the card is being read. A canceled handshake
// never waits on the scanner, even if the link drops during the scan.
type phoneSession struct {
	stop    context.CancelFunc
	library chan *album
	ready   chan string
	done    chan struct{}
	err     error
}

func (c *phoneSession) close() {
	if c != nil {
		c.stop()
		<-c.done
	}
}

func (p panel) prepare(parent context.Context, dir string, peer mac) *phoneSession {
	ctx, stop := context.WithCancel(parent)
	c := &phoneSession{stop: stop, library: make(chan *album, 1), ready: make(chan string), done: make(chan struct{})}
	go func() {
		defer close(c.done)
		var music *album
		load := func(session context.Context) *album {
			if music == nil {
				select {
				case music = <-c.library:
				case <-session.Done():
					return nil
				}
			}
			return music
		}
		shown := false
		show := func(url string) error {
			select {
			case c.ready <- url:
				shown = true
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		for {
			c.err = playWhenReady(ctx, dir, peer, p.dial, load, show)
			if !p.automatic || shown || ctx.Err() != nil || errors.Is(c.err, errDial) || errors.Is(c.err, errBookmark) {
				return
			}
			// A transient connection can close before DHCP. Continue accepting
			// the same phone instead of leaving the picker on an error screen.
			select {
			case <-ctx.Done():
				return
			case <-time.After(350 * time.Millisecond):
			}
		}
	}()
	return c
}

func (p panel) session(ctx context.Context) error {
	var phones []pairedDevice
	var err error
	var pending *phoneSession
	cancelPending := func() { pending.close(); pending = nil }
	defer cancelPending()
	idx := 0
	use, lost := false, false
	if p.automatic {
		phones, err = p.findPhones(ctx)
		if err != nil || len(phones) == 0 {
			return err
		}
		dir := os.Getenv("COMPAS_APP_DATA")
		if saved := previousPhone(dir, phones); saved >= 0 {
			idx, use = saved, true
			startup := p
			if p.onLaunch != nil {
				first := true
				selected := phones[idx]
				startup.dial = func(ctx context.Context, peer mac) (*panLink, error) {
					if first && selected.peer == peer {
						first = false
						return p.onLaunch(ctx, selected)
					}
					return p.dial(ctx, peer)
				}
			}
			pending = startup.prepare(ctx, dir, phones[idx].peer)
		}
	}
	a, err := p.readMusic(ctx, cancelPending)
	if err != nil || a == nil {
		return err
	}
	a.activity = p.activity
	defer a.root.Close()
	defer a.stopCodec()
	if len(phones) == 0 {
		phones, err = p.findPhones(ctx)
		if err != nil || len(phones) == 0 {
			return err
		}
	}
	for ctx.Err() == nil {
		if !use {
			k, e := p.wait(ctx, chooseScreen(phones, idx))
			if e != nil || k == quit {
				return e
			}
			if k == openUpdates {
				exit, e := p.updates(ctx)
				if exit || e != nil {
					return e
				}
				continue
			}
			idx = selectPhone(idx, len(phones), k)
			use = k == confirm || k == pickTop || k == pickBottom
			if !use {
				continue
			}
		}
		waiting := phoneStandby(phones[idx], len(phones) > 1, p.update != nil, lost)
		outcome, k, e := p.attempt(ctx, a, phones[idx], waiting, pending)
		pending = nil
		if e != nil || k == quit {
			return e
		}
		lost = p.automatic && outcome == disconnected
		if lost {
			continue
		}
		if outcome.problem {
			k, e = p.wait(ctx, outcome.forPhone(phones[idx].name))
			if e != nil || k == quit {
				return e
			}
		}
		if k == openUpdates && p.update != nil {
			exit, e := p.updates(ctx)
			if exit || e != nil {
				return e
			}
			continue
		}
		use = k == confirm
	}
	return nil
}

func (p panel) attempt(parent context.Context, a *album, d pairedDevice, waiting screen, c *phoneSession) (screen, key, error) {
	if c == nil {
		c = p.prepare(parent, a.likes.dir, d.peer)
	}
	defer func() { c.close(); a.stopCodec(); p.activity.playback("", "disconnect") }()
	if err := p.display(waiting); err != nil {
		return screen{}, 0, err
	}
	select {
	case <-a.listening:
	default:
	}
	c.library <- a
	live := false
	for {
		select {
		case <-parent.Done():
			return screen{}, quit, nil
		case k := <-p.input:
			if k == quit || !live && (k == backToPhones || k == openUpdates && waiting.updates) {
				return screen{}, k, nil
			}
		case <-a.listening:
			if live {
				signal := playingSignal
				if !a.activity.playing() {
					signal = screen{paused: true}
				}
				if err := p.display(signal); err != nil {
					return screen{}, 0, err
				}
			}
		case url := <-c.ready:
			live = true
			if err := p.display(codeScreen(url)); err != nil {
				return screen{}, 0, err
			}
			if p.automatic && a.home != nil {
				a.home.saveSelection(a.likes.dir)
			}
		case <-c.done:
			switch {
			case parent.Err() != nil:
				return screen{}, quit, nil
			case live && p.automatic:
				return disconnected, 0, nil
			case errors.Is(c.err, http.ErrServerClosed):
				return expired, 0, nil
			case live:
				return disconnected, 0, nil
			case errors.Is(c.err, errBookmark):
				return bookmarkError, 0, nil
			default:
				return radioError, 0, nil
			}
		}
	}
}
