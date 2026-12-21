package main

import (
	"io"
	"os"

	"golang.org/x/sys/unix"
)

// Keep two complete stereo segments ready while the phone downloads one.
// On the R3 II a default pipe holds only about half a segment. If the
// kernel cannot enlarge it, streaming still works at its original size.
func prepareStreamPipe(r io.Reader) {
	if f, ok := r.(*os.File); ok {
		if raw, err := f.SyscallConn(); err == nil {
			_ = raw.Control(func(fd uintptr) {
				_, _ = unix.FcntlInt(fd, unix.F_SETPIPE_SZ, 256<<10)
			})
		}
	}
}
