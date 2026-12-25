//go:build linux

package freedesktop

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

// The lock an AppImage's runtime leaves to the app (cmd/tela's
// internal/appimage/runtime) is not a child's: once the app lets go of it, it
// is free, though the child runs.
func TestAppImageLock(t *testing.T) {
	dir := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	held := func(appdir string) bool {
		t.Helper()
		// As the runtime takes it.
		fd, err := unix.Open(dir, unix.O_RDONLY|unix.O_DIRECTORY, 0)
		if err != nil {
			t.Fatal(err)
		}
		if err := unix.Flock(fd, unix.LOCK_SH); err != nil {
			t.Fatal(err)
		}
		if appdir != "" {
			keepAppImageLock(appdir)
		}
		cat := exec.Command("cat")
		in, err := cat.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cat.Start(); err != nil {
			t.Fatal(err)
		}
		defer cat.Wait()
		defer in.Close()
		unix.Close(fd)
		other, err := unix.Open(dir, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer unix.Close(other)
		return unix.Flock(other, unix.LOCK_EX|unix.LOCK_NB) != nil
	}
	if !held("") {
		t.Error("a child does not hold the lock as it came; the premise is wrong")
	}
	if held(dir) {
		t.Error("a child holds the lock")
	}
	if held(link) {
		t.Error("a child holds the lock of an APPDIR reached through a link")
	}
}
