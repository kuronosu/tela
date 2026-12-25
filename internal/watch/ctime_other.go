//go:build !linux && !darwin && !windows

package watch

import "io/fs"

// changeTime returns 0: these systems do not tell it.
func changeTime(fs.FileInfo) int64 { return 0 }
