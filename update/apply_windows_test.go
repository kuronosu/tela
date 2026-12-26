package update

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/kuronosu/tela/internal/testutil/wine"
)

// Windows lets a running executable be renamed, and not deleted or overwritten
// but when it has another link, which the zip folder's Apply and rollback rely
// on: the test binary renames itself aside and back, and has another file take
// its place and then takes it back.
func TestRenameRunningExecutable(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(exe); err == nil {
		t.Fatal("the running executable was deleted; the premise is wrong")
	}
	aside := filepath.Join(filepath.Dir(exe), ".update-test-aside.exe")
	if err := os.Rename(exe, aside); err != nil {
		t.Fatalf("renaming the running executable: %v", err)
	}
	if err := os.Rename(aside, exe); err != nil {
		t.Fatalf("renaming it back: %v", err)
	}

	data, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	dir, name := filepath.Dir(exe), filepath.Base(exe)
	next := filepath.Join(dir, ".update-test-next.exe")
	if err := os.WriteFile(next, append(data, "next"...), 0o755); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(next)
	if err := renameOver(dir, next, name); err == nil {
		t.Fatal("the running executable was overwritten without another link; the premise is wrong")
	}
	if !wine.Detected() { // Wine puts no file over a program that runs: it takes two renames
		setVar(t, &rename, func(src, dst string) error {
			t.Errorf("it took a rename: %s to %s", src, dst)
			return os.Rename(src, dst)
		})
	}
	defer os.Remove(aside + ".link")
	size := func(p string) int64 {
		st, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		return st.Size()
	}
	if err := replace(dir, next, name, aside); err != nil || size(exe) != int64(len(data)+4) || size(aside) != int64(len(data)) {
		t.Fatalf("replacing it: %v", err)
	}
	if err := replace(dir, aside, name, next); err != nil || size(exe) != int64(len(data)) {
		t.Fatalf("putting it back: %v", err)
	}
}
