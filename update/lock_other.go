//go:build !linux && !darwin && !windows

package update

import "os"

// lockFile does nothing: only Windows has installs that are a folder.
func lockFile(*os.File) error { return nil }
