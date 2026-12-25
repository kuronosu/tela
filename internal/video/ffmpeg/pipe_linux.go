//go:build !android

package ffmpeg

import (
	"io"
	"os"

	"golang.org/x/sys/unix"
)

// widen makes a pipe hold 1 MB, the most that a user may have, instead of 64 KB: a
// picture of 1080p has 3. Without it both programs wake up for every piece.
func widen(r io.Reader) {
	control(r, func(fd uintptr) { _, _ = unix.FcntlInt(fd, unix.F_SETPIPE_SZ, 1<<20) })
}

// unread is how many bytes the other end of a pipe did not read yet.
func unread(w io.Writer) (n int) {
	control(w, func(fd uintptr) { n, _ = unix.IoctlGetInt(int(fd), unix.TIOCINQ) })
	return n
}

func control(pipe any, f func(fd uintptr)) {
	if p, ok := pipe.(*os.File); ok {
		if c, err := p.SyscallConn(); err == nil {
			_ = c.Control(f)
		}
	}
}
