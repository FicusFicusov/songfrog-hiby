package main

import (
	"context"
	"io"
	"net"
	"time"
)

// The player advertises this socket only while the initial phone lookup
// is blocked. A connected computer can ask the panel to leave via its own event loop.
// No file on the card, network listener, PID signalling or radio changes.
const macLinkName = "songfrog.usb.waiting.v1"
const macRequest = "SongFrog USB\n"

type macOffer struct {
	accept chan bool
	ack    chan struct{}
}

func watchMac(parent context.Context, listener net.Listener) (chan macOffer, context.CancelFunc) {
	ctx, cancel := context.WithCancel(parent)
	events := make(chan macOffer)
	go acceptMac(ctx, listener, events)
	return events, func() { cancel(); listener.Close() }
}

func acceptMac(ctx context.Context, l net.Listener, events chan<- macOffer) {
	defer l.Close()
	stop := context.AfterFunc(ctx, func() { l.Close() })
	defer stop()
	for {
		conn, err := l.Accept()
		if err != nil {
			return
		}
		conn.SetDeadline(time.Now().Add(time.Second))
		var greeting [len(macRequest)]byte
		_, e := io.ReadFull(conn, greeting[:])
		if e == nil && string(greeting[:]) == macRequest {
			req := macOffer{make(chan bool, 1), make(chan struct{})}
			select {
			case events <- req:
				select {
				case ok := <-req.accept:
					if ok {
						io.WriteString(conn, "OK\n")
						close(req.ack)
						conn.Close()
						return
					}
				case <-ctx.Done():
				}
			case <-ctx.Done():
			}
		}
		conn.Close()
	}
}

func (s screen) hasMac() bool {
	return s.kind == chooseOutput || s.kind == pickPhone || s.kind == dialing || s.kind == reconnect
}

func (c *controller) canHandoff() bool {
	return c.latest.kind == chooseOutput && !c.phoneHelp && !c.playing && !c.asking && c.notice == noNotice && c.finger.target.action == 0
}

const bluetoothLabel = "Bluetooth"
const usbLabel = "USB"

var phoneGuide = screen{kind: phoneSetup, title: bluetoothLabel, first: "Turn on Bluetooth in CompásOS.", second: "Pair your device if needed.", action: "Try again", style: "secondary", command: confirm, icon: "retry", problem: true}

var macGuide = screen{kind: macSetup, title: usbLabel, first: "Open SongFrog USB on your", second: "computer. In CompásOS, choose", third: "USB Storage or leave ADB on.", action: "Return to CompásOS", command: returnToCompas}
