//go:build !windows

package watch

import "io/fs"

// listings gives the change times of the files of one walk: here the walk's
// FileInfo has them.
type listings struct{}

func (*listings) changeTime(_ string, fi fs.FileInfo) int64 { return changeTime(fi) }
