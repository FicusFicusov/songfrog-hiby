package main

import (
	"context"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"time"
)

// The phone gets raw stereo aptX. The decoder consumes the first 90 samples
// of filter latency. Drop a short real preroll on seeks and any tail packing.
type aptxSpan struct{ offset, count, preroll, bytes uint64 }

// One stereo frame per byte. A browser may read ahead into HTTP buffers
// while the media element only holds seconds. Pace at the
// producer, so a full pipe also puts the FLAC encoder to sleep.
type aptxPacer struct {
	start, refill time.Time
}

func (p *aptxPacer) deadline(now time.Time, sent uint64, size int) time.Time {
	const rate = 48000
	if p.start.IsZero() {
		p.start = now
	}
	// Get the first audible fragment out without a timer. Then refill at
	// up to 1.5x until roughly nine seconds ahead. After a slow write, do
	// not spend the accumulated time credit in a single burst.
	if sent < 4*rate {
		return now
	}
	elapsed := time.Duration(sent/rate)*time.Second + time.Duration(sent%rate)*time.Second/rate
	due := p.start.Add(elapsed - 9*time.Second)
	if due.Before(p.refill) {
		due = p.refill
	}
	if due.Before(now) {
		due = now
	}
	p.refill = due.Add(time.Duration(size) * time.Second / (rate * 3 / 2))
	return due
}

func (p *aptxPacer) wait(ctx context.Context, sent uint64, size int) error {
	delay := time.Until(p.deadline(time.Now(), sent, size))
	if delay <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return ctx.Err()
	}
}

func aptxRange(p program) (aptxSpan, bool) {
	return aptxResume(p, 0)
}

// resume is measured in decoded 48 kHz frames after the original seek.
// Restart on a whole 10 ms boundary to preserve the resampler phase even
// at 44.1 kHz. The phone drops both filter history and the sub-block offset.
func aptxResume(p program, resume uint64) (aptxSpan, bool) {
	if p.channels != 2 || p.rate <= 0 || p.input < 100 || p.jump < 0 || p.input%p.rate != 0 {
		return aptxSpan{}, false
	}
	skip := uint64(p.jump) * 1024 * uint64(p.input/p.rate)
	if skip >= p.samples {
		return aptxSpan{}, false
	}
	samples := ((p.samples-skip)*48000 + uint64(p.input) - 1) / uint64(p.input)
	if resume >= samples {
		return aptxSpan{}, false
	}
	skip += (resume / 480) * uint64(p.input/100)
	warm := min(skip/uint64(p.input/100), uint64(6))
	before := warm*480 + resume%480
	samples -= resume
	return aptxSpan{skip - warm*uint64(p.input/100), samples + before, before, ((samples + before + 3) &^ 3) + 92}, true
}

func (a *album) serveAptx(w http.ResponseWriter, r *http.Request, p program, span aptxSpan) {
	c := a.aac
	h := w.Header()
	h.Set("Content-Type", "application/octet-stream")
	h.Set("Content-Length", strconv.FormatUint(span.bytes, 10))
	h.Set("X-SongFrog-Frames", strconv.FormatUint(span.count-span.preroll, 10))
	h.Set("X-SongFrog-Skip", strconv.FormatUint(span.preroll, 10))
	if r.Method == http.MethodHead {
		return
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	select {
	case c.aptxSlot <- struct{}{}:
		defer func() { <-c.aptxSlot }()
	case <-ctx.Done():
		return
	}
	if ctx.Err() != nil {
		return
	}
	// Release the previous idle AAC process. Do not hold the AAC lock across
	// network writes. Selection changes cancel the process and any blocked write.
	select {
	case c.slot <- struct{}{}:
		if c.timer != nil {
			c.timer.Stop()
		}
		c.generation++
		c.active.stop()
		<-c.slot
	case <-ctx.Done():
		return
	}
	var files []*os.File
	defer func() {
		for _, f := range files {
			f.Close()
		}
	}()
	offset := span.offset
	for _, name := range p.parts {
		n := a.streams[name].samples
		if len(files) == 0 && offset >= n {
			offset -= n
			continue
		}
		f, _ := regular(a.root, a.files[name])
		if f == nil {
			traceAptx("file")
			http.Error(w, "Track unavailable", 503)
			return
		}
		files = append(files, f)
	}
	if len(files) == 0 {
		http.NotFound(w, r)
		return
	}
	cmd := exec.CommandContext(ctx, c.aptx, strconv.FormatUint(offset, 10), strconv.FormatUint(span.count, 10), strconv.Itoa(len(files)))
	cmd.Env = []string{"LANG=C"}
	cmd.ExtraFiles = files
	reader, err := cmd.StdoutPipe()
	if err != nil {
		http.Error(w, "Audio unavailable", 503)
		return
	}
	prepareStreamPipe(reader)
	if err = cmd.Start(); err != nil {
		traceAptx("launch")
		http.Error(w, "Audio unavailable", 503)
		return
	}
	defer func() {
		cancel()
		if err := cmd.Wait(); err != nil && cmd.ProcessState != nil && cmd.ProcessState.ExitCode() > 0 {
			traceAptx("encoder", cmd.ProcessState.ExitCode())
		}
	}()
	rc := http.NewResponseController(w)
	// A cancelled seek may still have data in the kernel's TCP queue. Close
	// the old HTTP/1 connection on cancellation instead of waiting behind it.
	stopped := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(stopped)
		_ = rc.SetWriteDeadline(time.Now())
	})
	defer func() {
		if !stop() {
			<-stopped
		}
	}()
	if err = rc.Flush(); err != nil {
		return
	}
	var pace aptxPacer
	block := make([]byte, 4096)
	left := span.bytes
	for left > 0 {
		if pace.wait(ctx, span.bytes-left, len(block)) != nil {
			return
		}
		timer := time.AfterFunc(10*time.Second, func() {
			if ctx.Err() == nil {
				traceAptx("encoder-timeout")
				cancel()
			}
		})
		n, e := io.ReadFull(reader, block[:min(uint64(len(block)), left)])
		timer.Stop()
		if ctx.Err() != nil || e != nil {
			if ctx.Err() == nil {
				traceAptx("short-read")
			}
			panic(http.ErrAbortHandler)
		}
		if written, e := w.Write(block[:n]); e != nil || written != n {
			return
		}
		left -= uint64(n)
		if err = rc.Flush(); err != nil {
			return
		}
	}
}
