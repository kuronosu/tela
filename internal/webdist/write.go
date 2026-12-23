package webdist

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
)

// programFile matches the programs of a site and their copies, of this
// build or an older one.
var programFile = regexp.MustCompile(`^app\.[0-9a-f]{12}\.wasm(\.br|\.gz)?(\.tmp)?$`)

// ProgramName is the file name of a program: it has the hash of the
// content, so a host or a browser may keep the file forever.
func ProgramName(wasm []byte) string {
	h := sha256.Sum256(wasm)
	return "app." + hex.EncodeToString(h[:6]) + ".wasm"
}

// Report is what Write wrote: the bytes of the program and of its copies,
// and of the page, each compressed too.
type Report struct {
	Program           string // the file's name
	Raw, Gzip, Brotli int64  // Brotli is 0 without a brotli command
	PageRaw, PageGzip int64
	Reused            bool // the program and its copies were there already

	// Font is the site's FirstFont, empty without one.
	Font                          string
	FontRaw, FontGzip, FontBrotli int64
}

// Write writes the site of the program wasm into the folder dir. It creates
// dir if needed, replaces the files of a former build and leaves any other
// file alone. brotli is the path of the brotli command, or empty: the
// standard library has no encoder.
func (s Site) Write(dir string, wasm []byte, brotli string) (Report, error) {
	var r Report
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return r, err
	}
	name := ProgramName(wasm)
	path := filepath.Join(dir, name)
	r.Program, r.Raw = name, int64(len(wasm))
	p := Program{Name: name, Size: r.Raw, Copies: []string{".gz"}}
	if brotli != "" {
		p.Copies = []string{".br", ".gz"}
	}

	var wg sync.WaitGroup
	errs := make([]error, 1+len(s.Fonts))
	wg.Go(func() { r.Gzip, r.Brotli, r.Reused, errs[0] = writeCopies(path, wasm, brotli) })
	defer wg.Wait() // after an error below
	keep := []string{name}
	for i, f := range s.Fonts {
		local, err := filepath.Localize(f.Name)
		if err != nil {
			return r, fmt.Errorf("font file %q: %v", f.Name, err)
		}
		full := filepath.Join(dir, local)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return r, err
		}
		wg.Go(func() {
			gz, br, _, err := writeCopies(full, f.Data, brotli)
			if errs[1+i] = err; err == nil && f.Name == s.FirstFont {
				r.Font, r.FontRaw, r.FontGzip, r.FontBrotli = f.Name, int64(len(f.Data)), gz, br
			}
		})
		keep = append(keep, filepath.Base(full))
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		return r, err
	}

	page, err := s.Page(p)
	if err != nil {
		return r, err
	}
	r.PageRaw, r.PageGzip = int64(len(page)), int64(len(Gzip(page)))
	files := map[string][]byte{PageName: page, NotFoundName: page, ManifestName: s.Manifest()}
	for _, i := range s.Icons {
		files[i.Name] = i.Data
	}
	for name, data := range files {
		if err := writeFile(filepath.Join(dir, name), data); err != nil {
			return r, err
		}
	}
	// The former programs go last: until here the old page still worked.
	if err := removeOld(dir, programFile, keep); err != nil {
		return r, err
	}
	return r, removeOld(filepath.Join(dir, fontDir), fontFile, keep)
}

// removeOld removes the files of dir whose names match pattern and that are
// neither those of keep nor their copies.
func removeOld(dir string, pattern *regexp.Regexp, keep []string) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, e := range entries {
		name := strings.TrimSuffix(strings.TrimSuffix(e.Name(), ".br"), ".gz")
		if pattern.MatchString(e.Name()) && !slices.Contains(keep, name) {
			if err := os.Remove(filepath.Join(dir, e.Name())); err != nil {
				return err
			}
		}
	}
	return nil
}

// writeCopies writes a file and its compressed copies and returns their
// sizes. Compressing takes most of the time of a build: the copies of a file
// that did not change are kept (reused, when nothing was written).
func writeCopies(path string, data []byte, brotli string) (gz, br int64, reused bool, err error) {
	reused = true
	old, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(old, data) {
		reused = false
		if err := writeFile(path, data); err != nil {
			return 0, 0, false, err
		}
	}
	var wg sync.WaitGroup
	var errs [2]error
	copies := [2]string{".gz", ".br"}
	kept := reused
	for i, ext := range copies {
		if ext == ".br" && brotli == "" {
			continue
		}
		if kept && fileSize(path+ext) > 0 {
			continue
		}
		reused = false
		wg.Go(func() {
			if ext == ".gz" {
				errs[i] = writeFile(path+ext, Gzip(data))
			} else {
				errs[i] = compressBrotli(brotli, path)
			}
		})
	}
	wg.Wait()
	if err := errors.Join(errs[:]...); err != nil {
		return 0, 0, false, err
	}
	if brotli == "" {
		// A copy of an earlier build may be of other bytes.
		if err := os.Remove(path + ".br"); err != nil && !errors.Is(err, os.ErrNotExist) {
			return 0, 0, false, err
		}
		return fileSize(path + ".gz"), 0, reused, nil
	}
	return fileSize(path + ".gz"), fileSize(path + ".br"), reused, nil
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
