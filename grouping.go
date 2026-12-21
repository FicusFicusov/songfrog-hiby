package main

import (
	"crypto/sha256"
	"fmt"
	"path"
	"strconv"
	"strings"
)

type albumPart struct {
	record
	key, original, rel string
}

// Album artist can be missing or mirror each guest credit. Only infer a
// lead *within* one folder and album title. Require a coherent track list,
// a real credit for the lead and a guest separator in every other credit.
// Never split an artist name like "AC/DC" or "Earth, Wind & Fire" by itself.
func guestCredit(credit, lead string) bool {
	credit, lead = strings.ToLower(credit), strings.ToLower(lead)
	rest, ok := strings.CutPrefix(credit, lead)
	if !ok || lead == "" {
		return false
	}
	for _, sep := range []string{" feat. ", " feat ", " ft. ", " ft ", " featuring ", " with ", " & ", ", ", "/", " / ", " + ", " x ", "; ", " (feat. ", " (ft. "} {
		if strings.HasPrefix(rest, sep) && len(strings.TrimSpace(rest[len(sep):])) > 0 {
			return true
		}
	}
	return false
}

func joinCredits(parts []albumPart, tracks []track, ids []int) {
	if len(ids) < 2 {
		return
	}
	lead := ids[0]
	year := ""
	for _, i := range ids {
		p := parts[i]
		if p.Artist == "" {
			return
		}
		if len(p.Artist) < len(parts[lead].Artist) {
			lead = i
		}
		if p.Year != "" {
			if year != "" && p.Year != year {
				return
			}
			year = p.Year
		}
	}
	base := parts[lead]
	seen := make(map[[2]int]bool)
	changed := false
	for _, i := range ids {
		p, t := parts[i], tracks[i]
		if t.Number > 0 {
			pos := [2]int{max(1, t.Disc), t.Number}
			if seen[pos] {
				return
			}
			seen[pos] = true
		}
		if strings.EqualFold(p.Artist, base.Artist) {
			continue
		}
		if !guestCredit(p.Artist, base.Artist) {
			return
		}
		changed = true
	}
	if !changed {
		return
	}
	for _, i := range ids {
		p := &parts[i]
		// Some files only list the guest in ALBUMARTIST.
		if strings.EqualFold(tracks[i].Artist, base.Artist) && p.key != base.key {
			tracks[i].Artist = p.Artist
		}
		p.key, p.Artist = base.key, base.Artist
		if p.Year == "" {
			p.Year = year
		}
	}
}

func (a *album) groupAlbums(parts []albumPart, tracks []track) []record {
	type folderTitle struct{ dir, title string }
	buckets := make(map[folderTitle][]int)
	for i, p := range parts {
		if strings.HasPrefix(p.key, "tags/") {
			b := folderTitle{path.Dir(p.rel), strings.ToLower(p.Title)}
			buckets[b] = append(buckets[b], i)
		}
	}
	for _, ids := range buckets {
		joinCredits(parts, tracks, ids)
	}

	var records []record
	groups := make(map[string]int)
	for i, p := range parts {
		idx, ok := groups[p.key]
		if !ok {
			idx = len(records)
			groups[p.key] = idx
			r := p.record
			sum := sha256.Sum256([]byte(p.key))
			r.ID = fmt.Sprintf("%x", sum[:10])
			r.Art = "art/" + strconv.Itoa(idx) + ".jpg"
			records = append(records, r)
			key := p.original
			if key != "" {
				key = artID(flacInfo{Album: r.Title, GroupArtist: r.Artist})
			}
			a.art[r.Art] = coverRef{rel: p.rel, key: key, writable: a.cacheDir != ""}
		}
		tracks[i].Group = idx
		id := records[idx].Art
		ref := a.art[id]
		ref.writable = ref.writable && p.original != "" && strings.EqualFold(path.Ext(p.rel), ".flac") && len(ref.other) < 127
		if len(ref.other) < 127 {
			if ok {
				ref.other = append(ref.other, p.rel)
			}
			if p.original != ref.key {
				if ref.trackKeys == nil {
					ref.trackKeys = map[string]string{}
				}
				ref.trackKeys[p.rel] = p.original
			}
		}
		a.art[id] = ref
	}
	return records
}

// Playback grouping does not change the original tags. Validate every
// file against its own scanned credit if the listener later saves artwork.
func (ref coverRef) fileKey(rel string) string {
	if key, ok := ref.trackKeys[rel]; ok {
		return key
	}
	return ref.key
}
