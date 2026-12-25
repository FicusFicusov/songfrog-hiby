//go:build (windows || (linux && songfrogdesktop)) && !songfrogusb

package main

import (
	"testing"
	"time"
)

func TestUSBOpenOnlyOnce(t *testing.T) {
	var gate launchGate
	now := time.Now()
	for _, e := range []struct {
		state         string
		openTab, want bool
	}{
		{"waiting", false, false}, {"other", false, false}, {"debug", false, false},
		{"scanning", false, true}, {"ready", false, false}, {"lost", true, false},
		{"busy", true, false}, {"scanning", false, false}, {"ready", false, false},
		{"closed", true, false}, {"handoff", false, true}, {"ready", true, false},
	} {
		now = now.Add(3 * time.Second)
		if gate.shouldOpen(e.state, e.openTab, now) != e.want {
			t.Fatal(e.state)
		}
	}
}
