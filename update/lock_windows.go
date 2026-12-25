package update

import (
	"os"

	"golang.org/x/sys/windows"
)

// lockFile takes an exclusive lock on f until it is closed, or the process
// ends: errSwapping when another process has it.
func lockFile(f *os.File) error {
	err := windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, new(windows.Overlapped))
	if err == windows.ERROR_LOCK_VIOLATION || err == windows.ERROR_IO_PENDING {
		return errSwapping
	}
	return err
}
