//go:build linux

package freedesktop

import (
	"os"
	"path/filepath"
	"strconv"

	"golang.org/x/sys/unix"
)

// The runtime of Tela's AppImages (ADR-295) gives the app a descriptor of its
// extracted folder, with the lock that keeps a start of another version from
// removing it. It comes through an exec, so it cannot be close-on-exec there,
// and every program the app started would hold the lock as well: a browser
// opened for a link, for days. The lock is for the app's process, so it is
// made close-on-exec before the app can start anything.
func init() {
	if dir := os.Getenv("APPDIR"); dir != "" {
		keepAppImageLock(dir)
	}
}

// keepAppImageLock makes the inherited descriptors of the folder dir
// close-on-exec. A child of an AppImage app that is an app itself can find one
// of an app made with an older Tela: the same is right for it.
func keepAppImageLock(dir string) {
	ents, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		return
	}
	if r, err := filepath.EvalSymlinks(dir); err == nil {
		dir = r // as /proc has it
	}
	for _, e := range ents {
		fd, err := strconv.Atoi(e.Name())
		if err != nil || fd < 3 {
			continue
		}
		if target, err := os.Readlink("/proc/self/fd/" + e.Name()); err == nil && target == dir {
			unix.CloseOnExec(fd)
		}
	}
}
