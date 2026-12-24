package main

import (
	"bufio"
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestNoReflectMethod checks that nothing an app links looks methods up by a
// name or an index that the linker cannot see (reflect.Type.Method,
// reflect.Value.MethodByName): one such function that a program can reach,
// and the linker keeps every exported method of every type in it. godbus'
// conn.Export did it, and each app that imported package desktop or kit was
// 5.5 MB larger. The gallery is the program here because it imports
// everything of Tela.
func TestNoReflectMethod(t *testing.T) {
	cmd := exec.Command("go", "build", "-ldflags=-s -w -dumpdep", "-o", filepath.Join(t.TempDir(), "kit"), ".")
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go build: %v\n%s", err, out[:min(len(out), 4096)])
	}
	if !bytes.Contains(out, []byte("\nmain.main -> ")) {
		t.Fatal("the linker's dump (-dumpdep) does not have main.main: has its format changed?")
	}
	// A line is "from -> to", and a function that finds methods by
	// reflection has "<ReflectMethod>" after its name. Only the first is the
	// cause: the rest are the methods it keeps.
	for sc := bufio.NewScanner(bytes.NewReader(out)); sc.Scan(); {
		from, to, _ := strings.Cut(sc.Text(), " -> ")
		if name, _, found := strings.Cut(to, " <ReflectMethod>"); found {
			t.Fatalf("%s finds methods by reflection, and %s calls it (with godbus, use ExportMethodTable and not Export)", name, from)
		}
	}
}
