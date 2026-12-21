package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

type likeStore struct {
	mu      sync.Mutex
	dir     string
	allowed map[string]bool
}

// Imported is also a receipt. Removing a heart must survive future scans,
// even if the player still lists the track or gains a second source.
type likeState struct {
	Liked    []string         `json:"liked"`
	Imported map[string]uint8 `json:"imported"`
}

const stateFile = "songfrog-likes-v2.json"

func (s *likeStore) read() (*likeState, error) {
	if !filepath.IsAbs(s.dir) {
		return nil, os.ErrNotExist
	}
	state := &likeState{Liked: []string{}, Imported: map[string]uint8{}}
	for _, name := range []string{stateFile, "songfrog-likes-v1.json"} {
		file := filepath.Join(s.dir, name)
		st, err := os.Lstat(file)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if !st.Mode().IsRegular() || st.Size() > 1<<20 {
			return nil, os.ErrInvalid
		}
		raw, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		if name == stateFile {
			var parsed likeState
			if json.Unmarshal(raw, &parsed) != nil || parsed.Imported == nil || parsed.Liked == nil {
				return nil, os.ErrInvalid
			}
			state = &parsed
		} else if json.Unmarshal(raw, &state.Liked) != nil || state.Liked == nil {
			return nil, os.ErrInvalid
		}
		if len(state.Liked) > 20000 || len(state.Imported) > 20000 {
			return nil, os.ErrInvalid
		}
		break
	}
	return state, nil
}

func (s *likeStore) write(state *likeState) error {
	data, err := json.Marshal(state)
	if err != nil || len(state.Liked) > 20000 || len(state.Imported) > 20000 || len(data) > 1<<20 {
		return os.ErrInvalid
	}
	tmp, err := os.CreateTemp(s.dir, ".liked-")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	if err == nil {
		err = tmp.Sync()
	}
	if e := tmp.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(s.dir, stateFile))
}

func (s *likeStore) merge(tracks []track, sources map[string]uint8) {
	state, err := s.read()
	if err != nil {
		return
	}
	current := make(map[string]bool, len(state.Liked))
	for _, id := range state.Liked {
		current[id] = true
	}
	var add []string
	changed := false
	for i, t := range tracks {
		old := state.Imported[t.ID]
		tracks[i].From = old
		bits := sources[t.ID]
		if bits == 0 || bits|old == old || !s.allowed[t.ID] {
			continue
		}
		if old == 0 && !current[t.ID] {
			add = append(add, t.ID)
			current[t.ID] = true
		}
		state.Imported[t.ID] = old | bits
		changed = true
	}
	if !changed {
		return
	}
	state.Liked = append(add, state.Liked...)
	if state.Liked == nil {
		state.Liked = []string{}
	}
	if s.write(state) != nil {
		return
	}
	for i, t := range tracks {
		tracks[i].From = state.Imported[t.ID]
	}
}

func appWrite(r *http.Request) bool {
	return r.Header.Get("X-SongFrog") == "1" && (r.Header.Get("Origin") == "" || strings.EqualFold(r.Header.Get("Origin"), "http://"+r.Host))
}

func (s *likeStore) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	state, err := s.read()
	if err != nil {
		if errors.Is(err, os.ErrInvalid) {
			http.Error(w, "Invalid list", 409)
		} else {
			http.Error(w, "Unavailable", 503)
		}
		return
	}
	if r.Method == "POST" {
		id := r.URL.Query().Get("id")
		cmd := r.URL.Query().Get("value")
		if !s.allowed[id] || !appWrite(r) || (cmd != "0" && cmd != "1") {
			http.NotFound(w, r)
			return
		}
		next := []string{}
		if cmd == "1" {
			next = append(next, id)
		}
		for _, v := range state.Liked {
			if v != id {
				next = append(next, v)
			}
		}
		state.Liked = next
		if err := s.write(state); err != nil {
			http.Error(w, "Unavailable", 503)
			return
		}
	}
	shown := []string{}
	for _, id := range state.Liked {
		if s.allowed[id] {
			shown = append(shown, id)
		}
	}
	json.NewEncoder(w).Encode(shown)
}
