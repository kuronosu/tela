package userfiles

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/kuronosu/tela/internal/platform"
)

func filter(patterns ...string) platform.FileFilter {
	return platform.FileFilter{Name: "x", Patterns: patterns}
}

func TestOptions(t *testing.T) {
	for _, tc := range []struct {
		filters []platform.FileFilter
		name    string
		types   []string
		save    string
	}{
		{nil, "", nil, "untitled"},
		{[]platform.FileFilter{filter("*.png", "*.jpg"), filter("*.webp")}, "", []string{".png", ".jpg", ".webp"}, "untitled.png"},
		{[]platform.FileFilter{filter("*.png"), filter("*")}, "a.png", nil, "a.png"},
		{[]platform.FileFilter{filter("*.tar.gz")}, "/tmp/x/a.tar.gz", []string{".gz"}, "a.tar.gz"},
		{[]platform.FileFilter{filter("Make*")}, `C:\a\b.txt`, nil, "b.txt"},
		{[]platform.FileFilter{filter("*.[ch]")}, "..", nil, "untitled"},
	} {
		if got := Types(tc.filters); !slices.Equal(got, tc.types) {
			t.Errorf("%v: types %q, want %q", tc.filters, got, tc.types)
		}
		if got := SaveName(platform.FileDialogOptions{Name: tc.name, Filters: tc.filters}); got != tc.save {
			t.Errorf("%v, %q: the name %q, want %q", tc.filters, tc.name, got, tc.save)
		}
	}
}

func TestPhotos(t *testing.T) {
	for s, want := range map[string]bool{
		"": false, ".png": true, ".JPG .webp": true, ".gif": false, ".png .svg": false, ".pdf": false,
	} {
		if got := Photos(strings.Fields(s)); got != want {
			t.Errorf("%q: %v", s, got)
		}
	}
}

func TestDistinct(t *testing.T) {
	got := Distinct([]string{"a.txt", "b", "a.txt", "a-2.txt", "a.txt", "b"})
	if want := []string{"a.txt", "b", "a-2.txt", "a-2-2.txt", "a-3.txt", "b-2"}; !slices.Equal(got, want) {
		t.Errorf("names %q, want %q", got, want)
	}
}

func TestName(t *testing.T) {
	for name, want := range map[string]string{
		"a b.txt": "a b.txt", "": "document", "..": "document", "a/../b": "a_.._b", "ñ\x00\n🎉.md": "ñ__🎉.md",
	} {
		if got := Name(name); got != want {
			t.Errorf("%q: %q, want %q", name, got, want)
		}
	}
	long := Name(strings.Repeat("ñ", 200) + ".txt")
	if len(long) > 240 || !utf8.ValidString(long) || !strings.HasSuffix(long, "ñ.txt") {
		t.Errorf("a long name: %d bytes, %q", len(long), long)
	}
}

func TestPlace(t *testing.T) {
	parent := t.TempDir()
	first, err := NewPlace(parent).Folder()
	if err != nil {
		t.Fatal(err)
	}
	for i, text := range []string{"one", "two", "three"} {
		if err := os.WriteFile(filepath.Join(first, strconv.Itoa(i)), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	paths, err := Rename(first, []string{"1", "a/b", "1"})
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []struct{ name, text string }{{"1", "one"}, {"a_b", "two"}, {"1-2", "three"}} {
		if b, err := os.ReadFile(paths[i]); filepath.Base(paths[i]) != want.name || string(b) != want.text {
			t.Errorf("%s: %q, %v; want %v", paths[i], b, err, want)
		}
	}

	// The next run removes them, and keeps its own.
	second, err := NewPlace(parent).Folder()
	if err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(time.Millisecond) {
		if _, err := os.Stat(filepath.Dir(first)); os.IsNotExist(err) {
			break
		}
		if time.Now().After(end) {
			t.Fatal("the files of the run before are still there")
		}
	}
	if _, err := os.Stat(second); err != nil {
		t.Error(err)
	}
}
