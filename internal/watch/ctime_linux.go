package watch

import (
	"io/fs"
	"syscall"
)

// changeTime returns when the inode of fi last changed, 0 when unknown.
// Every write moves it and no program can set it, so it tells a write that
// keeps the size and puts back the modification time. It costs nothing:
// the walk already has it.
func changeTime(fi fs.FileInfo) int64 {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return st.Ctim.Nano()
	}
	return 0
}
