package main

import (
	"context"
	"errors"
	"io/fs"
	"net/http"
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
)

func inputAction(kind, code uint16, value int32) key {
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
	case 116:
		return powerKey // KEY_POWER
	case 163, 208:
		return next
	case 165, 168:
		return previous

	}
	return 0
}

type panel struct {
	update  *updater
	power   screenPower
	input   <-chan key
	touches <-chan contact
	display func(screen) error
	phones  func(context.Context) ([]pairedDevice, error)
	dial    func(context.Context, mac) (*panLink, error)
	library func() (*album, error)
}

// A failure belongs to its step. Retrying a dial never rescans the card,
// and a failed lookup never discards an already loaded library.
func (p panel) wait(ctx context.Context, s screen) (key, error) {
	s.updates = p.update != nil && (s.kind == pickPhone || s.kind == normal && s.problem)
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

func (p panel) readMusic(ctx context.Context) (*album, error) {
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
			go func(out chan result) {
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

func (p panel) session(ctx context.Context) error {
	a, err := p.readMusic(ctx)
	if err != nil || a == nil {
		return err
	}
	defer a.root.Close()
	defer a.stopCodec()
	phones, err := p.findPhones(ctx)
	if err != nil || len(phones) == 0 {
		return err
	}
	idx := 0
	s := chooseScreen(phones, idx)
	for ctx.Err() == nil {
		k, e := p.wait(ctx, s)
		if e != nil || k == quit {
			return e
		}
		if k == confirm {
			outcome, err := p.attempt(ctx, a, phones[idx])
			if err != nil {
				return err
			}
			if outcome.problem {
				s = outcome.forPhone(phones[idx].name)
				continue
			}
		} else {
			idx = selectPhone(idx, len(phones), k)
		}
		s = chooseScreen(phones, idx)
	}
	return nil
}

// Return only when the old session has stopped. This also prevents a
// late address or playback event from changing the next phone's screen.
func (p panel) attempt(parent context.Context, a *album, d pairedDevice) (screen, error) {
	if e := p.display(connecting.forPhone(d.name)); e != nil {
		return screen{}, e
	}
	select {
	case <-a.listening:
	default:
	}
	ctx, stop := context.WithCancel(parent)
	ready := make(chan string)
	end := make(chan error, 1)
	defer func() {
		stop()
		if end != nil {
			<-end
		}
		a.stopCodec()
	}()
	go func(done chan error) {
		done <- playSession(ctx, a, d.peer, p.dial, func(url string) error {
			select {
			case ready <- url:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		})
	}(end)
	deadline := time.After(60 * time.Second)
	live := false
	for {
		select {
		case <-ctx.Done():
			return screen{}, nil
		case k := <-p.input:
			if k == backToPhones || k == quit {
				return screen{}, nil
			}
		case <-deadline:
			return radioError, nil
		case <-a.listening:
			if live {
				if e := p.display(playingSignal); e != nil {
					return screen{}, e
				}
			}
		case url := <-ready:
			deadline = nil
			live = true
			if e := p.display(codeScreen(url)); e != nil {
				return screen{}, e
			}
		case err := <-end:
			end = nil
			switch {
			case ctx.Err() != nil:
				return screen{}, nil
			case errors.Is(err, http.ErrServerClosed):
				return expired, nil
			case live:
				return disconnected, nil
			case errors.Is(err, errDial):
				return radioError, nil
			default:
				return panError, nil
			}
		}
	}
}
