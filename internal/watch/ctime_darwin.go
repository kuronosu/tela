package watch

import (
	"io/fs"
	"syscall"
)

// changeTime returns when the inode of fi last changed, 0 when unknown
// (see ctime_linux.go).
func changeTime(fi fs.FileInfo) int64 {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return st.Ctimespec.Nano()
	}
	return 0
}
