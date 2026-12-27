package android

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/kuronosu/tela/internal/platform"
)

func TestVault(t *testing.T) {
	v := &vault{dir: filepath.Join(t.TempDir(), "secrets")}
	v.seal = func(data, about []byte) ([]byte, error) { return append(append([]byte{}, about...), data...), nil }
	v.unseal = func(data, about []byte) ([]byte, error) {
		if b, ok := bytes.CutPrefix(data, about); ok {
			return b, nil
		}
		return nil, errLost
	}
	get := func(app, name, want string) {
		t.Helper()
		if b, err := v.get(app, name); err != nil || string(b) != want {
			t.Errorf("%s %s: %q, %v; want %q", app, name, b, err, want)
		}
	}
	missing := func(app, name string) {
		t.Helper()
		if b, err := v.get(app, name); !errors.Is(err, platform.ErrSecretNotFound) {
			t.Errorf("%s %s: %q, %v; want ErrSecretNotFound", app, name, b, err)
		}
	}
	missing("a", "x")
	for _, s := range [][3]string{{"a", "x", "1"}, {"a", "../ñ/y", "2"}, {"b", "x", ""}, {"a", "x", "3"}} {
		if err := v.set(s[0], s[1], []byte(s[2])); err != nil {
			t.Fatal(err)
		}
	}
	get("a", "x", "3")
	get("a", "../ñ/y", "2")
	get("b", "x", "")
	if files, _ := os.ReadDir(v.dir); len(files) != 3 {
		t.Errorf("%d files, want one for each secret: %v", len(files), files)
	}

	// A file in the place of another is not its secret.
	one, _ := v.file("a", "x")
	other, _ := v.file("b", "x")
	if err := os.Rename(one, other); err != nil {
		t.Fatal(err)
	}
	missing("b", "x")
	missing("a", "x")
	for range 2 {
		if err := v.remove("b", "x"); err != nil {
			t.Error(err)
		}
	}
	missing("b", "x")

	// A value that cannot be enciphered leaves the one before.
	v.seal = func(_, _ []byte) ([]byte, error) { return nil, errors.New("no") }
	if err := v.set("a", "../ñ/y", []byte("4")); err == nil {
		t.Error("no error")
	}
	get("a", "../ñ/y", "2")
}
