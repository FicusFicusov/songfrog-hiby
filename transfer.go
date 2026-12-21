package main

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
)

// A page chooses a random ID and increments the selection number on each
// source change. Compare within a page so reloads don't inherit a counter.
// There is one encoder and one paired phone, with no on-card session state.
type playback struct {
	mu      sync.Mutex
	current *transfer
}
type transfer struct {
	written  atomic.Int64
	id, page string
	serial   uint64
	ctx      context.Context
	stop     context.CancelFunc
}

func (p *playback) stop() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.current != nil {
		p.current.stop()
		p.current = nil
	}
}

func parseSelection(id string) (string, uint64, bool) {
	page, index, ok := strings.Cut(id, ".")
	if !ok || len(page) != 16 || len(index) > 12 {
		return "", 0, false
	}
	if _, err := strconv.ParseUint(page, 16, 64); err != nil {
		return "", 0, false
	}
	seq, err := strconv.ParseUint(index, 10, 64)
	if err != nil || seq == 0 || strconv.FormatUint(seq, 10) != index {
		return "", 0, false
	}
	return page, seq, true
}

// Only a playlist or the start of an AAC or aptX stream may begin a new
// selection. A queued segment from the old playlist cannot take it back.
func (p *playback) selectStream(id string, start bool) *transfer {
	page, seq, ok := parseSelection(id)
	if !ok {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	prev := p.current
	if prev != nil && prev.id == id {
		return prev
	}
	if !start || (prev != nil && prev.page == page && seq <= prev.serial) {
		return nil
	}
	if prev != nil {
		prev.stop()
	}
	ctx, cancel := context.WithCancel(context.Background())
	p.current = &transfer{id: id, page: page, serial: seq, ctx: ctx, stop: cancel}
	return p.current
}

// Count completed writes, not produced frames or TCP acknowledgements.
// Bound the amount of work between cancellation checks on a slow link.
type audioWriter struct {
	http.ResponseWriter
	task *transfer
}

func (w *audioWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func (w *audioWriter) Write(b []byte) (int, error) {
	total := 0
	for len(b) > 0 {
		if err := w.task.ctx.Err(); err != nil {
			return total, err
		}
		n, err := w.ResponseWriter.Write(b[:min(len(b), 8192)])
		total += n
		w.task.written.Add(int64(n))
		if err != nil {
			return total, err
		}
		if n == 0 {
			return total, http.ErrAbortHandler
		}
		b = b[n:]
	}
	return total, nil
}

func (p *playback) progress(w http.ResponseWriter, id string) {
	t := p.selectStream(id, false)
	if t == nil {
		w.WriteHeader(http.StatusGone)
		return
	}
	w.Header().Set("Content-Type", "text/plain")
	fmt.Fprint(w, t.written.Load())
}
