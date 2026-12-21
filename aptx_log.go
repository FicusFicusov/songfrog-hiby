package main

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
)

// CompasOS redirects stderr into the current app session log. Bound it and
// never include URLs, error strings, track IDs, file names or pairing data.
var aptxEvents atomic.Uint32

func traceAptx(event string, values ...int) {
	if aptxEvents.Add(1) <= 128 {
		fmt.Fprintln(os.Stderr, "aptx", event, values)
	}
}

func aptxEvent(w http.ResponseWriter, r *http.Request) {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 48))
	fields := strings.Fields(string(data))
	if err != nil || len(fields) != 4 {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	switch fields[0] {
	case "playing", "waiting", "resumed", "slow", "hidden", "visible", "quota", "recovered", "network", "timeout", "short", "header", "http", "sync", "decoder", "append", "remove", "closed", "open", "media", "stalled", "early", "retry", "stopped", "play":
	default:
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	// Whole seconds since this stream began, buffered tenths and hidden flag.
	var numbers [3]int
	for i, max := range [3]int{864000, 3600, 1} {
		v, e := strconv.Atoi(fields[i+1])
		if e != nil || v < 0 || v > max {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		numbers[i] = v
	}
	traceAptx(fields[0], numbers[:]...)
	w.WriteHeader(http.StatusNoContent)
}
