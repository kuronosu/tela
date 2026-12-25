// Package userfiles has what the backends whose system gives documents and
// not paths, browsers and phones, share for the file dialogs: the types of a
// filter, names, and a private place for the copies an app gets.
package userfiles

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/kuronosu/tela/internal/platform"
)

// Extensions returns the file name extensions of the patterns (".png" of
// "*.png", ".gz" of "*.tar.gz"), and nil when one of them is not of that
// kind: these systems filter by type only.
func Extensions(patterns []string) []string {
	var out []string
	for _, p := range patterns {
		ext := ""
		if i := strings.LastIndexByte(p, '.'); i > 0 && p[0] == '*' {
			ext = p[i:]
		}
		if len(ext) < 2 || len(ext) > 16 || strings.ContainsAny(ext, "*?[]{}, ") {
			return nil
		}
		out = append(out, ext)
	}
	return out
}

// Types returns the extensions of all the filters together, since these
// systems show no list to choose from; nil for every file.
func Types(filters []platform.FileFilter) []string {
	var all []string
	for _, f := range filters {
		exts := Extensions(f.Patterns)
		if exts == nil {
			return nil
		}
		all = append(all, exts...)
	}
	return all
}

// Photos reports whether files of these types are what a phone keeps with its
// photos, and not with its files.
func Photos(exts []string) bool {
	camera := false
	for _, e := range exts {
		switch strings.ToLower(e) {
		case ".jpg", ".jpeg", ".png", ".heic", ".heif":
			camera = true
		case ".gif", ".webp", ".bmp", ".tif", ".tiff":
		default:
			return false
		}
	}
	return camera
}

// SaveName is the suggested name of a file to save, one element of a path.
func SaveName(opts platform.FileDialogOptions) string {
	name := opts.Name
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	if name != "" && name != "." && name != ".." {
		return name
	}
	for _, f := range opts.Filters {
		if exts := Extensions(f.Patterns); exts != nil {
			return "untitled" + exts[0]
		}
	}
	return "untitled"
}

// Distinct gives files of which several may have one name, names of their own:
// the second a.txt is a-2.txt.
func Distinct(names []string) []string {
	out := make([]string, len(names))
	used := map[string]bool{}
	for i, name := range names {
		ext := filepath.Ext(name)
		for n := 2; used[name]; n++ {
			name = fmt.Sprintf("%s-%d%s", strings.TrimSuffix(names[i], ext), n, ext)
		}
		used[name], out[i] = true, name
	}
	return out
}

// Name makes the name of a document, any text, one element of a path. It
// leaves room for what Distinct adds.
func Name(name string) string {
	name = strings.Map(func(r rune) rune {
		if r == '/' || r == utf8.RuneError || unicode.IsControl(r) {
			return '_'
		}
		return r
	}, name)
	if name == "" || name == "." || name == ".." {
		return "document"
	}
	const most = 240 // bytes, of the 255 that file systems take
	if len(name) > most {
		ext := filepath.Ext(name)
		if len(ext) > 16 {
			ext = ""
		}
		stem := name[:most-len(ext)]
		for !utf8.ValidString(stem) {
			stem = stem[:len(stem)-1]
		}
		name = stem + ext
	}
	return name
}

// Place is a private folder for the copies of one run of the app. Safe from
// any goroutine.
type Place struct {
	dir  string
	mu   sync.Mutex
	last int
}

// NewPlace returns the place of this run in parent, such as os.TempDir(), and
// removes those of earlier runs, in a goroutine.
func NewPlace(parent string) *Place {
	parent = filepath.Join(parent, "tela-files")
	old, _ := os.ReadDir(parent)
	go func() {
		for _, e := range old {
			_ = os.RemoveAll(filepath.Join(parent, e.Name()))
		}
	}()
	return &Place{dir: filepath.Join(parent, strconv.FormatInt(time.Now().UnixNano(), 36))}
}

// Folder makes an empty folder.
func (p *Place) Folder() (string, error) {
	p.mu.Lock()
	p.last++
	dir := filepath.Join(p.dir, strconv.Itoa(p.last))
	p.mu.Unlock()
	return dir, os.MkdirAll(dir, 0o700)
}

// Rename gives the files 0, 1, 2... of folder dir the names of their documents
// and returns their paths.
func Rename(dir string, names []string) ([]string, error) {
	names = slices.Clone(names)
	for i, n := range names {
		names[i] = Name(n)
	}
	names = Distinct(names)
	paths := make([]string, len(names))
	// Through a folder: a document may be called "1".
	to := filepath.Join(dir, "d")
	if err := os.Mkdir(to, 0o700); err != nil {
		return nil, err
	}
	for i, n := range names {
		paths[i] = filepath.Join(to, n)
		if err := os.Rename(filepath.Join(dir, strconv.Itoa(i)), paths[i]); err != nil {
			return nil, err
		}
	}
	return paths, nil
}
