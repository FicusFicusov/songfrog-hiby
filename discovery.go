package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// Keep one date per current record for sorting even after the seven-day
// shelf expires. The original library has no known arrival dates.
func arrivals(dir string, records []record, now time.Time) {
	loadArrivals(dir, records, now, true)
}

func loadArrivals(dir string, records []record, now time.Time, update bool) {
	if !filepath.IsAbs(dir) || len(records) == 0 {
		return
	}
	target := filepath.Join(dir, "songfrog-albums-v1.json")
	old := map[string]int64{}
	first := false
	if info, e := os.Lstat(target); os.IsNotExist(e) {
		first = true
	} else if e == nil && info.Mode().IsRegular() && info.Size() < 256<<10 {
		b, e := os.ReadFile(target)
		if e != nil || json.Unmarshal(b, &old) != nil || old == nil {
			return
		}
	} else {
		return
	}
	next := make(map[string]int64, len(records))
	changed := len(records) != len(old)
	for i, r := range records {
		t, found := old[r.ID]
		if !found && !first {
			t = now.Unix()
			changed = true
		}
		next[r.ID] = t
		records[i].Added, records[i].FirstSeen = 0, 0
		if t > 0 && now.Unix()-t >= 7*86400 {
			records[i].FirstSeen = t
		} else {
			records[i].Added = t
		}
	}
	if !update || (!changed && !first) {
		return
	}
	buf, e := json.Marshal(next)
	if e != nil {
		return
	}
	tmp, e := os.CreateTemp(dir, ".albums-")
	if e != nil {
		return
	}
	defer os.Remove(tmp.Name())
	_, e = tmp.Write(buf)
	if e == nil {
		e = tmp.Sync()
	}
	if tmp.Close() == nil && e == nil {
		_ = os.Rename(tmp.Name(), target)
	}
}
