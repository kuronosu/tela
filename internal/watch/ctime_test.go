package watch

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// rewriteUnseen writes data over path, of the same size, and puts its
// modification time back, as a tool that restores times does. It returns
// once the change time moved: within one tick of the kernel's clock it may
// not have.
func rewriteUnseen(t *testing.T, path, data string) {
	t.Helper()
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	was := new(listings).changeTime(path, before)
	if int64(len(data)) != before.Size() {
		t.Fatalf("%d bytes over %d", len(data), before.Size())
	}
	for deadline := time.Now().Add(timeout); ; time.Sleep(time.Millisecond) {
		if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, before.ModTime(), before.ModTime()); err != nil {
			t.Fatal(err)
		}
		after, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if !after.ModTime().Equal(before.ModTime()) {
			t.Fatalf("the modification time is %v, want %v", after.ModTime(), before.ModTime())
		}
		if new(listings).changeTime(path, after) != was {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the change time never moved")
		}
	}
}

// The poller and Fingerprint see a write that keeps the size and the
// modification time.
func TestSameSizeAndTime(t *testing.T) {
	h := newHarness(t, true, Options{Filter: goFilter})
	h.write("a.go", "package a")
	h.expect("a new file", []string{"a.go"})
	h.absent("settle", 150*time.Millisecond)
	base := Fingerprint(Options{}, h.root)
	rewriteUnseen(t, filepath.Join(h.root, "a.go"), "package b")
	h.expect("a write with the same size and time", []string{"a.go"})
	if Fingerprint(Options{}, h.root) == base {
		t.Error("the fingerprint did not change")
	}
}
