//go:build (linux && songfrogdesktop) || darwin || windows

package main

import "strings"

// Linux desktop mounts only. Neither walk the system disk nor probe
// network drives. Linux mountinfo escapes whitespace in mount paths.
func mountedCards(mounts string) []string {
	unescape := strings.NewReplacer("\\040", " ", "\\011", "\t", "\\012", "\n", "\\134", "\\")
	var paths []string
	for line := range strings.SplitSeq(mounts, "\n") {
		left, right, ok := strings.Cut(line, " - ")
		header, fs := strings.Fields(left), strings.Fields(right)
		if !ok || len(header) < 5 || len(fs) < 2 || header[3] != "/" || !strings.HasPrefix(fs[1], "/dev/") {
			continue
		}
		path := unescape.Replace(header[4])
		if !strings.HasPrefix(path, "/media/") && !strings.HasPrefix(path, "/run/media/") && !strings.HasPrefix(path, "/mnt/") {
			continue
		}
		switch fs[0] {
		case "exfat", "vfat", "msdos", "ext4", "fuseblk":
			paths = append(paths, path)
		}
	}
	return paths
}
