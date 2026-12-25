//go:build !linux && !darwin

package watch

import "io/fs"

// changeTime returns 0: on Windows a directory's listing, as package os
// reads it, leaves the change time out, and asking for it opens every file.
func changeTime(fs.FileInfo) int64 { return 0 }
