package android

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"unicode/utf16"

	"github.com/kuronosu/tela/internal/platform"
)

func TestShareRequest(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "a b.txt")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		s    platform.Share
		want string
	}{
		{platform.Share{Title: "T"}, "share\x007\x00T\x00T"},
		{platform.Share{Title: "T", Text: "ñ 🎉\x00!"}, "share\x007\x00T\x00ñ 🎉!"},
		{platform.Share{URL: "https://x.example"}, "share\x007\x00\x00https://x.example"},
		{platform.Share{Text: "Look", URL: "https://x.example"}, "share\x007\x00\x00Look\nhttps://x.example"},
		{platform.Share{Title: "T", Files: []string{file}}, "share\x007\x00T\x00\x00" + file},
	} {
		got, err := shareRequest(7, c.s)
		if s := string(utf16.Decode(got)); err != nil || s != c.want {
			t.Errorf("%+v: %q, %v; want %q", c.s, s, err, c.want)
		}
	}
	if _, err := shareRequest(7, platform.Share{Files: []string{file + "x"}}); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a file that is not there: %v", err)
	}
	if _, err := shareRequest(7, platform.Share{Files: []string{dir}}); !errors.Is(err, platform.ErrUnsupported) {
		t.Errorf("a folder: %v", err)
	}
}
