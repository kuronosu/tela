package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/kuronosu/tela/internal/platform/android/shim"
)

const testPatch = `A comment.
--- a/x.go
+++ b/x.go
@@ -1,3 +1,4 @@
 one
+one and a half
 two

@@ -6,2 +7,2 @@
-six
+6
 seven
--- /dev/null
+++ b/new.go
@@ -0,0 +1,2 @@
+a
+b
`

func TestApplyPatch(t *testing.T) {
	const old = "one\ntwo\n\nfour\nfive\nsix\nseven\neight\n"
	for _, patch := range []string{testPatch, strings.ReplaceAll(testPatch, "\n", "\r\n")} {
		dir := t.TempDir()
		write(t, filepath.Join(dir, "x.go"), old)
		if err := applyPatch(dir, []byte(patch)); err != nil {
			t.Fatal(err)
		}
		for name, want := range map[string]string{
			"x.go":   "one\none and a half\ntwo\n\nfour\nfive\n6\nseven\neight\n",
			"new.go": "a\nb\n",
		} {
			if got, _ := os.ReadFile(filepath.Join(dir, name)); string(got) != want {
				t.Errorf("%s: %q", name, got)
			}
		}
		// Applied already: nothing fits any more.
		if err := applyPatch(dir, []byte(patch)); err == nil || !strings.Contains(err.Error(), "does not fit") {
			t.Errorf("the second time: %v", err)
		}
	}
	for what, patch := range map[string]string{
		"a line that differs": "--- a/x.go\n+++ b/x.go\n@@ -1 +1 @@\n-uno\n+one\n",
		"a hunk cut short":    "--- a/x.go\n+++ b/x.go\n@@ -1,3 +1,3 @@\n one",
		"no file":             "nothing",
		"a path outside":      "--- a/../x\n+++ b/../x\n@@ -0,0 +1 @@\n+a\n",
	} {
		dir := t.TempDir()
		write(t, filepath.Join(dir, "x.go"), old)
		if err := applyPatch(dir, []byte(patch)); err == nil {
			t.Errorf("%s was applied", what)
		}
	}
}

// TestPuregoPatch applies the shipped patch to files made of what its hunks
// expect, which checks that tela reads it whole: its headers count its lines.
// That it fits purego is what an Android build tries.
func TestPuregoPatch(t *testing.T) {
	dir := t.TempDir()
	var name string
	var lines []string
	save := func() {
		if name != "" {
			write(t, filepath.Join(dir, name), strings.Join(lines, "\n")+"\n")
		}
		name, lines = "", nil
	}
	created := false
	for _, l := range strings.Split(string(shim.PuregoPatch()), "\n") {
		switch {
		case strings.HasPrefix(l, "--- "):
			save()
			created = l == "--- /dev/null"
		case strings.HasPrefix(l, "+++ b/"):
			if !created {
				name = strings.TrimPrefix(l, "+++ b/")
			}
		case name == "":
		case strings.HasPrefix(l, "@@"):
			start, err := strconv.Atoi(strings.Split(strings.TrimPrefix(strings.Fields(l)[1], "-"), ",")[0])
			if err != nil {
				t.Fatal(err)
			}
			for len(lines) < start-1 {
				lines = append(lines, "// other")
			}
		case strings.HasPrefix(l, " ") || strings.HasPrefix(l, "-"):
			lines = append(lines, l[1:])
		}
	}
	save()
	if err := applyPatch(dir, shim.PuregoPatch()); err != nil {
		t.Fatal(err)
	}
	added, err := os.ReadFile(filepath.Join(dir, "dlfcn_nocgo_android.go"))
	if err != nil || !strings.Contains(string(added), `//go:cgo_import_dynamic purego_dlopen dlopen "libdl.so"`) {
		t.Errorf("the file of the patch: %v\n%s", err, added)
	}
}

func TestCopyPatched(t *testing.T) {
	src := t.TempDir()
	write(t, filepath.Join(src, "go.mod"), "module m\n")
	write(t, filepath.Join(src, "x.go"), "old\n")
	// As in the module cache.
	if err := os.Chmod(filepath.Join(src, "x.go"), 0o444); err != nil {
		t.Fatal(err)
	}
	patch := []byte("--- a/x.go\n+++ b/x.go\n@@ -1 +1 @@\n-old\n+new\n")
	parent := filepath.Join(t.TempDir(), "mod")
	dst := filepath.Join(parent, "m-v1")
	for range 2 { // the second time, another build's copy is there
		if err := copyPatched(src, dst, patch); err != nil {
			t.Fatal(err)
		}
	}
	if got, _ := os.ReadFile(filepath.Join(dst, "x.go")); string(got) != "new\n" {
		t.Errorf("x.go: %q", got)
	}
	bad := filepath.Join(parent, "bad")
	if err := copyPatched(src, bad, []byte("--- a/x.go\n+++ b/x.go\n@@ -1 +1 @@\n-other\n+new\n")); err == nil {
		t.Errorf("a patch that does not fit was applied")
	}
	if left, _ := filepath.Glob(filepath.Join(parent, "*")); len(left) != 1 {
		t.Errorf("left behind: %q", left)
	}
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
