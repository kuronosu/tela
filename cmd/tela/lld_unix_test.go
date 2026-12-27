//go:build !windows

package main

import (
	"os"
	"path/filepath"
	"testing"
)

// TestFindLLDWithAVersion is about the names of Debian's and Ubuntu's packages.
func TestFindLLDWithAVersion(t *testing.T) {
	first, second := t.TempDir(), t.TempDir()
	t.Setenv("PATH", first+string(filepath.ListSeparator)+second)
	want := filepath.Join(second, "ld64.lld-20")
	for path, mode := range map[string]os.FileMode{
		filepath.Join(first, "ld64.lld-9"):    0o755,
		filepath.Join(first, "ld64.lld-18"):   0o755,
		filepath.Join(first, "ld64.lld-21"):   0o644, // not a program
		filepath.Join(first, "ld64.lld-next"): 0o755,
		filepath.Join(first, "ld.lld-22"):     0o755,
		want:                                  0o755,
	} {
		if err := os.WriteFile(path, nil, mode); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := findLLD("ld64.lld", nil); err != nil || got != want {
		t.Errorf("got %q, %v, want %q", got, err, want)
	}
	plain := filepath.Join(second, "ld64.lld")
	if err := os.WriteFile(plain, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	if got, err := findLLD("ld64.lld", nil); err != nil || got != plain {
		t.Errorf("got %q, %v, want the one without a version", got, err)
	}
}
