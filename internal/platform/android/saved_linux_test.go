package android

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSaved(t *testing.T) {
	var s saved
	t.Cleanup(func() {
		if s.f != nil {
			s.f.Close()
		}
	})
	type write struct{ file, text string }
	got := make(chan write, 8)
	follow := func(name string) string {
		path := filepath.Join(t.TempDir(), name)
		if err := s.follow(path, func() {
			b, _ := os.ReadFile(path)
			got <- write{name, string(b)}
		}); err != nil {
			t.Fatal(err)
		}
		return path
	}
	want := func(w write) {
		t.Helper()
		select {
		case g := <-got:
			if g != w {
				t.Errorf("%v, want %v", g, w)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("nothing, want %v", w)
		}
	}
	put := func(path, text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	a, b := follow("a ñ.txt"), follow("b")
	put(a, "one")
	want(write{"a ñ.txt", "one"})
	put(b, "two")
	want(write{"b", "two"})
	// As a program that saves without ever leaving half a file.
	put(a+".tmp", "three")
	if err := os.Rename(a+".tmp", a); err != nil {
		t.Fatal(err)
	}
	want(write{"a ñ.txt", "three"})
	if len(got) > 0 {
		t.Errorf("more: %v", <-got)
	}
}
