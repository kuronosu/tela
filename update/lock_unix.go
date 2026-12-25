//go:build linux || darwin

package update

import (
	"os"

	"golang.org/x/sys/unix"
)

// lockFile takes an exclusive lock on f until it is closed, or the process
// ends: errSwapping when another process has it.
func lockFile(f *os.File) error {
	err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB)
	if err == unix.EWOULDBLOCK {
		return errSwapping
	}
	return err
}
