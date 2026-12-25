package webdist

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/kuronosu/tela/internal/webshell"
)

// builtFile matches the files of a site whose name has the hash of their
// content, of this build or an older one: the program, what the screens
// refer to (internal/webhtml), and their copies.
var builtFile = regexp.MustCompile(`^(app\.[0-9a-f]{12}\.wasm|tela\.[0-9a-f]{16}\.[a-z0-9]+)(\.br|\.gz)?(\.tmp)?$`)

// ProgramName is the file name of a program: it has the hash of the
// content, so a host or a browser may keep the file forever.
func ProgramName(wasm []byte) string {
	h := sha256.Sum256(wasm)
	return "app." + hex.EncodeToString(h[:6]) + ".wasm"
}

// Report is what Write wrote: the bytes of the program and of its copies,
// and of the pages and the files that they refer to, with the font that the
// page asks for at once. The fonts that only some text needs are not in it.
type Report struct {
	Program           string // the file's name, "" for a site without one
	Raw, Gzip, Brotli int64  // Brotli is 0 without a brotli command
	Reused            bool   // the program and its copies were there already
	Pages, Files      []FileSize
}

// FileSize is the size of a file, and compressed.
type FileSize struct {
	Name              string
	Raw, Gzip, Brotli int64 // Brotli is 0 for a file without such a copy
}

// Write writes the site of the program wasm into the folder dir, or without
// one the site that the Screens are by themselves. It creates dir if needed,
// replaces the files of a former build and leaves any other file alone.
// brotli is the path of the brotli command, or empty: the standard library
// has no encoder.
func (s Site) Write(dir string, wasm []byte, brotli string) (Report, error) {
	var r Report
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return r, err
	}
	if wasm == nil {
		// The manifest beside a program is a former build's.
		if old, _ := filepath.Glob(filepath.Join(dir, "app.*.wasm")); len(old) > 0 {
			if err := os.Remove(filepath.Join(dir, ManifestName)); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return r, err
			}
		}
	}
	copies := []string{".gz"}
	if brotli != "" {
		copies = []string{".br", ".gz"}
	}
	var p Program
	keep := map[string]bool{} // the files whose name has their hash
	if wasm != nil {
		p = Program{Name: ProgramName(wasm), Size: int64(len(wasm)), Copies: copies}
		r.Program, r.Raw = p.Name, p.Size
		var err error
		keep[p.Name] = true
		for _, ext := range copies {
			keep[p.Name+ext] = true
		}
		if r.Reused, err = writeCompressed(dir, p.Name, wasm, copies, brotli); err != nil {
			return r, err
		}
		size := sizes(dir, p.Name, wasm)
		r.Gzip, r.Brotli = size.Gzip, size.Brotli
	}
	files := s.Files
	if wasm != nil {
		// A page rendered ahead and the program name the same fonts.
		files = slices.Concat(files, s.ProgramFiles())
	}
	type written struct {
		size FileSize
		err  error
	}
	done := make([]written, len(files))
	assets := map[string]bool{} // the files that a worker keeps, and whether with copies
	if wasm != nil {
		assets[p.Name] = true
	}
	var wg sync.WaitGroup
	for i, f := range files {
		if keep[f.Name] {
			continue
		}
		var zs []string
		if compressible[f.Type] && len(f.Data) > 1<<10 {
			zs = copies
		}
		keep[f.Name], assets[f.Name] = true, len(zs) > 0
		for _, ext := range zs {
			keep[f.Name+ext] = true
		}
		wg.Go(func() {
			_, err := writeCompressed(dir, f.Name, f.Data, zs, brotli)
			done[i] = written{sizes(dir, f.Name, f.Data), err}
		})
	}
	wg.Wait()
	for i, d := range done {
		if d.err != nil {
			return r, d.err
		}
		if d.size.Name != "" && (i < len(s.Files) || d.size.Name == s.FirstFont) {
			r.Files = append(r.Files, d.size)
		}
	}

	pages := map[string][]byte{} // and the files whose name stays
	page := func(name string, sc *Screen) error {
		b, err := s.page(p, sc)
		if err != nil {
			return err
		}
		pages[name] = b
		r.Pages = append(r.Pages, FileSize{Name: name})
		return nil
	}
	home := false
	for i := range s.Screens {
		sc := &s.Screens[i]
		name, err := screenFile(sc.Path)
		if err != nil {
			return r, err
		}
		if name == NotFoundName && wasm != nil {
			continue // the page of any address, below: the program has the address
		}
		home = home || name == PageName
		if err := page(name, sc); err != nil {
			return r, err
		}
	}
	if wasm != nil {
		if !home {
			if err := page(PageName, nil); err != nil {
				return r, err
			}
		}
		b, err := s.page(p, nil)
		if err != nil {
			return r, err
		}
		pages[NotFoundName], pages[ManifestName] = b, s.Manifest()
	}
	if s.Served {
		b, err := s.Shell(p)
		if err != nil {
			return r, err
		}
		pages[webshell.Name] = b
	}
	for _, i := range s.Icons {
		pages[i.Name] = i.Data
	}
	if err := s.addWorker(dir, p, assets, copies, pages); err != nil {
		return r, err
	}
	for i := range r.Pages {
		f := &r.Pages[i]
		f.Raw, f.Gzip = int64(len(pages[f.Name])), int64(len(Gzip(pages[f.Name])))
	}
	for name, data := range pages {
		full := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return r, err
		}
		if err := writeFile(full, data); err != nil {
			return r, err
		}
	}
	// The former files go last: until here the old page still worked.
	return r, sweep(dir, func(name string) bool { _, ok := pages[name]; return ok || keep[name] })
}

// compressible are the types of files that hosts often send as they are.
var compressible = map[string]bool{"font/ttf": true, "font/otf": true, "image/svg+xml": true}

// screenFile is the file of the screen at path, so that a host shows it
// there: "about/index.html".
func screenFile(p string) (string, error) {
	switch p {
	case "/":
		return PageName, nil
	case "*":
		return NotFoundName, nil
	}
	name := path.Join(strings.Trim(p, "/"), PageName)
	if _, err := filepath.Localize(name); err != nil || strings.Trim(p, "/") == "" || builtFile.MatchString(name) {
		return "", fmt.Errorf("the route %q cannot be a folder of the site", p)
	}
	return name, nil
}

// writeCompressed writes a file and its compressed copies, unless they are
// there: at the best quality they take most of the time of a build. It
// reports whether all were.
func writeCompressed(dir, name string, data []byte, copies []string, brotli string) (reused bool, err error) {
	full := filepath.Join(dir, filepath.FromSlash(name))
	reused = true
	if old, err := os.ReadFile(full); err != nil || !bytes.Equal(old, data) {
		reused = false
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return false, err
		}
		// Copies of other bytes, if this build does not make both.
		for _, ext := range []string{".br", ".gz"} {
			if err := os.Remove(full + ext); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return false, err
			}
		}
		if err := writeFile(full, data); err != nil {
			return false, err
		}
	}
	was := reused
	var wg sync.WaitGroup
	errs := make([]error, len(copies))
	for i, ext := range copies {
		if st, err := os.Stat(full + ext); err == nil && st.Size() > 0 && was {
			continue
		}
		reused = false
		wg.Go(func() {
			if ext == ".gz" {
				errs[i] = writeFile(full+ext, Gzip(data))
			} else {
				errs[i] = compressBrotli(brotli, full)
			}
		})
	}
	wg.Wait()
	return reused, errors.Join(errs...)
}

func sizes(dir, name string, data []byte) FileSize {
	full := filepath.Join(dir, filepath.FromSlash(name))
	return FileSize{Name: name, Raw: int64(len(data)), Gzip: fileSize(full + ".gz"), Brotli: fileSize(full + ".br")}
}

// madeHere is what every page of a site has, near its start.
var madeHere = []byte(`<meta name="generator" content="Tela">`)

// sweep removes the files of a former build that this one does not have:
// those whose name has a hash, and the pages of routes that are gone.
func sweep(dir string, keep func(name string) bool) error {
	return filepath.WalkDir(dir, func(full string, e os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, full)
		if err != nil {
			return err
		}
		name := filepath.ToSlash(rel)
		if e.IsDir() {
			if name != "." && strings.HasPrefix(e.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if !e.Type().IsRegular() || keep(name) {
			return nil
		}
		old := builtFile.MatchString(name)
		if e.Name() == PageName || name == NotFoundName {
			old = isOurs(full)
		}
		if name == webshell.OfflinePage {
			old = isOurs(full)
		}
		old = old || name == webshell.Name
		if !old {
			return nil
		}
		if err := os.Remove(full); err != nil {
			return err
		}
		if name != e.Name() {
			os.Remove(filepath.Dir(full)) // the folder of the route, if nothing else is in it
		}
		return nil
	})
}

// isOurs reports whether the page at full is one that Write wrote.
func isOurs(full string) bool {
	f, err := os.Open(full)
	if err != nil {
		return false
	}
	defer f.Close()
	head := make([]byte, 512)
	n, _ := io.ReadFull(f, head)
	return bytes.Contains(head[:n], madeHere)
}

// writeFile writes a file whole or not at all, and not again when it has
// the same bytes (a host that syncs by date sends less).
func writeFile(path string, data []byte) error {
	if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, data) {
		return nil
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func fileSize(path string) int64 {
	st, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return st.Size()
}

// Gzip returns b compressed with gzip at its best level.
func Gzip(b []byte) []byte {
	var buf bytes.Buffer
	w, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression) // the level is valid
	w.Write(b)                                              // a Buffer does not fail
	w.Close()
	return buf.Bytes()
}

// compressBrotli writes path.br with the brotli command, at its best
// quality and with the largest window that browsers take.
func compressBrotli(brotli, path string) error {
	tmp := path + ".br.tmp"
	out, err := exec.Command(brotli, "-q", "11", "--lgwin=24", "-f", "-o", tmp, "--", path).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s: %v\n%s", brotli, err, out)
	}
	return os.Rename(tmp, path+".br")
}
