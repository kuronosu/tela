package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// linked builds the program in dir and returns the linker's dump of what it
// keeps: a line "from -> to" for each function and variable to.
func linked(t *testing.T, dir string) []byte {
	t.Helper()
	cmd := exec.Command("go", "build", "-ldflags=-s -w -dumpdep", "-o", filepath.Join(t.TempDir(), "app"), ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go build: %v\n%s", err, out[:min(len(out), 4096)])
	}
	if !bytes.Contains(out, []byte(" -> github.com/kuronosu/tela/internal/core.NewTree\n")) {
		t.Fatal("the linker's dump (-dumpdep) has no core.NewTree: has its format changed?")
	}
	return out
}

// TestNoReflectMethod checks that nothing an app links looks methods up by a
// name or an index that the linker cannot see (reflect.Type.Method,
// reflect.Value.MethodByName): one such function that a program can reach,
// and the linker keeps every exported method of every type in it. godbus'
// conn.Export did it, and each app that imported package desktop or kit was
// 5.5 MB larger. The gallery is the program here because it imports
// everything of Tela.
func TestNoReflectMethod(t *testing.T) {
	// "<ReflectMethod>" comes after the name of such a function. Only the
	// first is the cause: the rest are methods it keeps.
	for line := range strings.Lines(string(linked(t, "."))) {
		from, to, _ := strings.Cut(line, " -> ")
		if name, _, found := strings.Cut(to, " <ReflectMethod>"); found {
			t.Fatalf("%s finds methods by reflection, and %s calls it (with godbus, use ExportMethodTable and not Export)", name, from)
		}
	}
}

// notLinked checks that the program in dir links none of names.
func notLinked(t *testing.T, dir string, names ...string) {
	t.Helper()
	out := linked(t, dir)
	for _, name := range names {
		if to := []byte(" -> " + name + "\n"); bytes.Contains(out, to) {
			from, _, _ := bytes.Cut(out, to)
			t.Errorf("%s links %s, called by %s", dir, name, from[bytes.LastIndexByte(from, '\n')+1:])
		}
	}
}

// TestUnusedNotLinked checks that an app with kit's components that keeps no
// settings and no log, loads no catalog and formats no number links nothing
// of them: 2.5 MB. What an app does not call must not be named by an init
// function, a hook or an option it does call.
func TestUnusedNotLinked(t *testing.T) {
	notLinked(t, filepath.Join("..", "login"),
		"encoding/json.Marshal", "encoding/json.Unmarshal", "encoding/json.(*Encoder).Encode",
		"log/slog.NewJSONHandler", "log/slog.(*commonHandler).handle",
		"github.com/kuronosu/tela/i18n.evaluate", "github.com/kuronosu/tela/i18n.numberTable",
		"github.com/kuronosu/tela/i18n.compactPatterns", "github.com/kuronosu/tela/i18n.currencyNames")
}

// TestCoreNotLinked checks what an app without kit and desktop does not link:
// a compressor (0.2 MB, for the index of the installed fonts) and
// encoding/json and log/slog (0.1 MB), which cost an app their init
// functions when a package only imports them.
func TestCoreNotLinked(t *testing.T) {
	notLinked(t, filepath.Join("..", "hello"),
		"compress/flate.(*compressor).init", "encoding/json..inittask", "log/slog..inittask")
}
