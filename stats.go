package main

import (
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"time"
)

// One sparse set of song counters per local day. No listening log, song
// names or device identifiers. Months stay independent for a future recap.
type listeningMonth struct {
	Days   map[int]map[string]int64 `json:"days"`
	Recent []string                 `json:"recent"`
}
type listeningDelta struct {
	Day    string           `json:"day"`
	Batch  string           `json:"batch"`
	Millis map[string]int64 `json:"ms"`
}

const monthLimit = 1 << 20
const millisInDay = 26 * 60 * 60 * 1000

func statsDate(day string) (time.Time, bool) {
	d, err := time.Parse("2006-01-02", day)
	return d, err == nil && d.Year() >= 2000 && d.Year() < 2200
}

func monthFile(date time.Time) string {
	return "songfrog-time-v1-" + date.Format("2006-01") + ".json"
}

func readMonth(dir string, date time.Time) (listeningMonth, error) {
	var data listeningMonth
	path := filepath.Join(dir, monthFile(date))
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		data.Days = make(map[int]map[string]int64)
		return data, nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() > monthLimit {
		return data, os.ErrInvalid
	}
	raw, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(raw, &data) != nil || data.Days == nil || len(data.Recent) > 128 {
		return data, os.ErrInvalid
	}
	for day, counts := range data.Days {
		if day < 1 || day > 31 || counts == nil {
			return data, os.ErrInvalid
		}
		for _, n := range counts {
			if n <= 0 || n > millisInDay {
				return data, os.ErrInvalid
			}
		}
	}
	return data, nil
}

func (m listeningMonth) write(dir string, date time.Time) error {
	raw, err := json.Marshal(m)
	if err != nil || len(raw) > monthLimit {
		return os.ErrInvalid
	}
	f, err := os.CreateTemp(dir, ".listening-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(raw); err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(dir, monthFile(date)))
}

// A request is retried with the same batch ID if the Bluetooth response
// never arrived. Store the receipt and the counters in one atomic rename.
func storeDelta(dir string, date time.Time, delta listeningDelta) error {
	month, err := readMonth(dir, date)
	if err != nil {
		return err
	}
	if slices.Contains(month.Recent, delta.Batch) {
		return nil
	}
	counts := month.Days[date.Day()]
	if counts == nil {
		counts = map[string]int64{}
		month.Days[date.Day()] = counts
	}
	for id, n := range delta.Millis {
		counts[id] += n
		if counts[id] > millisInDay {
			return os.ErrInvalid
		}
	}
	month.Recent = append(month.Recent, delta.Batch)
	if len(month.Recent) > 128 {
		month.Recent = month.Recent[1:]
	}
	return month.write(dir, date)
}

// Include today and exclude the corresponding date three months ago.
// Clamp the anniversary at month end (May 31 -> Feb 28 or 29).
func (a *album) recentTime(date time.Time) (map[string]int64, error) {
	last := date.AddDate(0, 0, 1-date.Day())
	first := last.AddDate(0, -3, 0)
	cutoff := min(date.Day(), first.AddDate(0, 1, -1).Day())
	totals := map[string]int64{}
	for m := first; !m.After(last); m = m.AddDate(0, 1, 0) {
		month, err := readMonth(a.likes.dir, m)
		if err != nil {
			return nil, err
		}
		for day, counts := range month.Days {
			if m == first && day <= cutoff || m == last && day > date.Day() {
				continue
			}
			for id, n := range counts {
				if a.likes.allowed[id] {
					totals[id] += n
				}
			}
		}
	}
	return totals, nil
}

func (a *album) serveStats(w http.ResponseWriter, r *http.Request) {
	dir := a.likes.dir
	if !filepath.IsAbs(dir) {
		http.Error(w, "Unavailable", 503)
		return
	}
	if info, e := os.Lstat(dir); e != nil || !info.IsDir() {
		http.Error(w, "Unavailable", 503)
		return
	}
	if r.Method == "GET" {
		date, ok := statsDate(r.URL.Query().Get("day"))
		if !ok {
			http.Error(w, "Invalid day", 400)
			return
		}
		a.statsMu.Lock()
		totals, err := a.recentTime(date)
		a.statsMu.Unlock()
		if err != nil {
			http.Error(w, "Unavailable", 503)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(totals)
		return
	}
	if !appWrite(r) {
		http.NotFound(w, r)
		return
	}
	var delta listeningDelta
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 8192))
	if err != nil || json.Unmarshal(raw, &delta) != nil {
		http.Error(w, "Invalid batch", 400)
		return
	}
	date, ok := statsDate(delta.Day)
	_, err = hex.DecodeString(delta.Batch)
	if !ok || err != nil || len(delta.Batch) != 24 || len(delta.Millis) < 1 || len(delta.Millis) > 128 {
		http.Error(w, "Invalid batch", 400)
		return
	}
	for id, n := range delta.Millis {
		if !a.likes.allowed[id] || n <= 0 || n > millisInDay {
			http.Error(w, "Invalid counter", 400)
			return
		}
	}
	a.statsMu.Lock()
	err = storeDelta(dir, date, delta)
	a.statsMu.Unlock()
	if err != nil {
		http.Error(w, "Unavailable", 503)
		return
	}
	w.WriteHeader(204)
}
