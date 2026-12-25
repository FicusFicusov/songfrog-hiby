package main

import (
	"context"
	"errors"
	"image"
	"strings"
	"testing"
	"time"
)

func TestDigitizer(t *testing.T) {
	for _, tc := range []struct {
		name    string
		packets [][3]int
		want    []phase
	}{
		{"goodix type A", [][3]int{{1, 330, 1}, {3, 53, 141}, {3, 54, 431}, {3, 48, 38}, {3, 50, 38}, {3, 57, 0}, {0, 2, 0}, {0, 0, 0}, {3, 53, 141}, {3, 54, 430}, {3, 57, 0}, {0, 2, 0}, {0, 0, 0}, {1, 330, 0}, {0, 0, 0}}, []phase{down, move, up}},
		{"mt and button", [][3]int{{3, 57, 0}, {3, 53, 166}, {3, 54, 426}, {1, 330, 1}, {0, 0, 0}, {3, 53, 168}, {0, 0, 0}, {3, 57, -1}, {1, 330, 0}, {0, 0, 0}, {0, 0, 0}}, []phase{down, move, up}},
		{"slot", [][3]int{{3, 47, 0}, {3, 57, 4}, {3, 54, 425}, {3, 53, 145}, {0, 0, 0}, {3, 57, -1}, {0, 0, 0}}, []phase{down, up}},
		{"legacy same spot", [][3]int{{1, 330, 1}, {3, 0, 145}, {3, 1, 425}, {0, 0, 0}, {1, 330, 0}, {0, 0, 0}, {1, 330, 1}, {0, 0, 0}, {1, 330, 0}, {0, 0, 0}}, []phase{down, up, down, up}},
		{"no axes", [][3]int{{1, 330, 1}, {0, 0, 0}, {1, 330, 0}, {0, 0, 0}}, nil},
		{"dropped", [][3]int{{3, 53, 140}, {3, 54, 430}, {1, 330, 1}, {0, 0, 0}, {0, 3, 0}, {1, 330, 0}, {0, 0, 0}, {0, 0, 0}}, []phase{down, lost}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var d digitizer
			var n int
			for _, raw := range tc.packets {
				kind, code, v := uint16(raw[0]), uint16(raw[1]), int32(raw[2])
				if k := inputAction(kind, code, v); k != 0 && k != lostKeys {
					t.Fatal("touch also delivered a key")
				}
				event, ok := d.read(kind, code, v)
				if !ok {
					continue
				}
				if n >= len(tc.want) || event.phase != tc.want[n] || (event.phase != lost && radioError.hit(event.Point).action != confirm) {
					t.Fatalf("event %d: %+v", n, event)
				}
				n++
			}
			if n != len(tc.want) {
				t.Fatal(n, "events")
			}
		})
	}
}

func TestTouchBoundaries(t *testing.T) {
	phones := []pairedDevice{{name: "First"}, {name: "Second"}, {name: "Third"}}
	picker := chooseScreen(phones, 0)
	qr := codeScreen("http://example.test/")
	states := []screen{picker, chooseScreen(phones, 2), reading, finding, connecting, macGuide, phoneGuide, noBT, noPhone, radioError, panError, disconnected, expired, noMusic, badFolders, tooMany, cardError, qr, countdown(24), exitPrompt}
	for _, s := range states {
		buttons := s.buttons()
		for i, b := range buttons {
			if b.action == 0 || b.box.Dx() < 44 || b.box.Dy() < 44 || !b.box.In(image.Rect(0, 0, width, height)) {
				t.Fatal("bad target", s.title, b)
			}
			for _, other := range buttons[:i] {
				if b.box.Overlaps(other.box) {
					t.Fatal("overlap", b, other)
				}
			}
			if s.hit(b.box.Min) != b || s.hit(b.box.Max.Sub(image.Pt(1, 1))) != b || s.hit(b.box.Max) == b {
				t.Fatal("edges", b)
			}
			if b.action == quit || b.action == powerKey {
				t.Fatal("touch must not confirm exit")
			}
		}
		for _, at := range []image.Point{{160, 104}, {160, 262}, {159, 399}, {-1, 440}, {319, 479}, {310, 436}} {
			if s.hit(at).action != 0 {
				t.Fatal("empty space activated", s.title, at)
			}
		}
	}
	if selectPhone(0, 3, prevPage) != 2 || selectPhone(2, 3, nextPage) != 0 || selectPhone(2, 3, pickBottom) != 2 || selectPhone(0, 3, previous) != 2 || selectPhone(2, 3, next) != 0 {
		t.Fatal("page edges")
	}
	now := time.Unix(1, 0)
	var shown screen
	c := controller{draw: func(s screen) error { shown = s; return nil }, power: screenPower{
		blank: func(bool) error { return nil }, light: func(bool) error { return nil }, present: func() error { return nil }}}
	c.receive(radioError, now)
	touch := func(phase phase, at image.Point, want key) {
		t.Helper()
		event, e := c.touch(contact{at, phase}, now)
		if e != nil || event != want {
			t.Fatal("expected", want, "got", event, e)
		}
	}
	play, row, art, close := image.Pt(166, 439), image.Pt(64, 352), image.Pt(125, 92), image.Pt(287, 28)
	touch(down, play, 0)
	if shown.pressed != confirm {
		t.Fatal("no feedback")
	}
	touch(move, art, 0)
	touch(move, play, 0)
	touch(up, play, 0)
	if shown != radioError {
		t.Fatal("drag did not cancel")
	}
	c.receive(picker, now)
	touch(down, art, 0)
	touch(up, row, 0)
	touch(down, row, 0)
	touch(lost, row, 0)
	touch(up, row, 0)
	touch(down, row, 0)
	touch(up, row, pickBottom)
	c.receive(radioError, now)
	touch(down, play, 0)
	touch(up, play, confirm)
	c.receive(connecting, now)
	touch(down, play, 0)
	touch(up, play, 0) // double tap
	now = now.Add(time.Second)
	touch(down, play, 0)
	c.receive(qr, now)
	touch(up, play, 0)
	if shown != qr {
		t.Fatal("stale cancel reached the next screen")
	}
	touch(down, play, 0)
	touch(up, play, sleepNow)
	c.input(sleepNow, now)
	if !c.dark {
		t.Fatal("screen off")
	}
	touch(down, close, 0)
	touch(up, close, 0)
	c.input(powerKey, now)
	touch(down, close, 0)
	touch(up, close, askExit)
	c.input(askExit, now)
	if !c.asking || shown != exitPrompt {
		t.Fatal("no confirmation")
	}
	c.receive(disconnected, now)
	if shown != exitPrompt {
		t.Fatal("error covered the exit prompt")
	}
	touch(down, art, 0)
	touch(up, art, 0)
	now = now.Add(time.Second)
	touch(down, play, 0)
	touch(up, play, cancelExit)
	if k, _ := c.input(cancelExit, now); k != 0 || shown != disconnected {
		t.Fatal("cancel after disconnection")
	}
	c.tick(now.Add(61 * time.Second))
	if !c.dark {
		t.Fatal("idle error wastes power")
	}
	c.input(powerKey, now.Add(62*time.Second))
	if c.dark || shown != disconnected {
		t.Fatal("idle wake must restore retry")
	}
}

func TestPanelRecovery(t *testing.T) {
	ctx, stop := context.WithTimeout(t.Context(), 5*time.Second)
	defer stop()
	keys := make(chan key, 4)
	taps := make(chan contact, 8)
	frames := make(chan screen, 32)
	attempts := make(chan mac, 4)
	ended := make(chan error, 1)
	library := cardLibrary(sampleCard(t))
	var reads, lookups, tries int
	var canceled bool
	p := panel{input: keys, touches: taps,
		display: func(s screen) error {
			if s.pressed == 0 && s.beat == 0 {
				frames <- s
			}
			return nil
		},
		library: func() (*album, error) {
			reads++
			if reads == 1 {
				return nil, errFolderList
			}
			return library()
		},
		phones: func(context.Context) ([]pairedDevice, error) {
			lookups++
			if lookups == 1 {
				return nil, nil
			}
			return []pairedDevice{{name: "One", peer: mac{4}}, {name: "Two", peer: mac{5}}}, nil
		},
		dial: func(ctx context.Context, m mac) (*panLink, error) {
			tries++
			attempts <- m
			if tries == 2 {
				<-ctx.Done()
				time.Sleep(time.Millisecond)
				canceled = true
				return nil, ctx.Err()
			}
			return nil, errors.New("test failure")
		},
	}
	go func() { ended <- p.run(ctx) }()
	expect := func(title string) {
		t.Helper()
		select {
		case got := <-frames:
			if got.title != title {
				t.Fatalf("got %q want %q", got.title, title)
			}
		case <-ctx.Done():
			t.Fatalf("missing %q", title)
		}
	}
	tap := func(x, y int) {
		for _, ph := range []phase{down, up} {
			taps <- contact{image.Pt(x, y), ph}
		}
	}
	expect(reading.title)
	expect(badFolders.title)
	keys <- confirm
	expect(reading.title)
	expect(finding.title)
	expect(noPhone.title)
	keys <- confirm
	expect(finding.title)
	expect("One")
	tap(85, 352)
	expect(connecting.title)
	expect(radioError.title)
	time.Sleep(350 * time.Millisecond)
	tap(156, 432)
	expect(connecting.title)
	time.Sleep(350 * time.Millisecond)
	tap(140, 426)
	expect("Two")
	if !canceled {
		t.Fatal("old link still alive")
	}
	keys <- previous
	expect("One")
	keys <- confirm
	expect(connecting.title)
	expect(radioError.title)
	tap(36, 28)
	expect("One")
	tap(286, 24)
	expect(exitPrompt.title)
	keys <- powerKey
	if e := <-ended; e != nil || ctx.Err() != nil {
		t.Fatalf("exit failed %v", e)
	}
	if tries != 3 || reads != 2 || lookups != 2 {
		t.Fatal("unexpected retries", tries, reads, lookups)
	}
	for _, peer := range []mac{{5}, {5}, {4}} {
		if <-attempts != peer {
			t.Fatal("dialed wrong phone")
		}
	}
}

func TestDisplayCopy(t *testing.T) {
	p, e := newPainter()
	if e != nil {
		t.Fatal(e)
	}
	for _, s := range []screen{reading, finding, connecting, macGuide, phoneGuide, noBT, noPhone, noMusic, cardError, badFolders, tooMany, radioError, panError, disconnected, expired, exitPrompt, countdown(40), codeScreen("test")} {
		size := 17
		if s.url != "" {
			size = 16
		}
		for _, str := range []string{s.first, s.second, s.third, s.title} {
			n := size
			if str == s.title {
				n = -23
			}
			if fit(p.faces[n], str, 288) != str {
				t.Errorf("truncated %q", str)
			}
		}
	}
	long := strings.Repeat("iPhone ", 12) + "16 Pro"
	if !strings.HasSuffix(fit(p.faces[-17], long, 192), "16 Pro") {
		t.Fatal("lost device suffix")
	}
}
