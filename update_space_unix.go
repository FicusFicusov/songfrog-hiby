//go:build linux || darwin

package main

import "golang.org/x/sys/unix"

func checkUpdateSpace(dir string, bytes int64, files int) error {
	var st unix.Statfs_t
	if err := unix.Statfs(dir, &st); err != nil {
		return cardErrorForUpdate(err)
	}
	block := int64(st.Bsize)
	return needsUpdateSpace(int64(st.Bavail)*block, block, bytes, files)
}
