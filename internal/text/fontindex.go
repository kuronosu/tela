//go:build !js

package text

import (
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io/fs"
	"math"
	"math/bits"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// The index of the installed fonts is this package's own. fontscan's writes
// its file compressed, on every start, so every app would link a compressor
// for it (0.2 MB).

// fontIndexName is the file of the index in the cache directory. The number
// changes with the format and with what the scan finds in a font: apps with
// another version of Tela use the same directory.
const fontIndexName = "index_1.fonts"

// indexedFile is a file of the font directories and the fonts in it. A file
// that is not a font stays in the index with none, to be read only once.
type indexedFile struct {
	path  string
	mod   int64 // modification time, in Unix nanoseconds
	fonts []sysEntry
}

// scanFonts lists the files under dirs (recursively) with their fonts,
// reading only those that are not in old with the same modification time.
// changed reports that the result is not old.
func scanFonts(dirs []string, old []indexedFile, logger Logger) (files []indexedFile, changed bool) {
	known := make(map[string]indexedFile, len(old))
	for _, f := range old {
		known[f.path] = f
	}
	seen := map[string]bool{} // directories may overlap
	for _, dir := range dirs {
		// The function returns no error but SkipDir, so WalkDir neither.
		_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				logger.Printf("error walking font directory %q: %v", path, err)
				if d != nil && d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if d.IsDir() || seen[path] || notFont(d.Name()) {
				return nil
			}
			seen[path] = true
			info, err := os.Stat(path) // of the file a link points to
			if err != nil || !info.Mode().IsRegular() {
				return nil
			}
			f, ok := known[path]
			if mod := info.ModTime().UnixNano(); !ok || f.mod != mod {
				f = indexedFile{path: path, mod: mod}
				if f.fonts, err = fileFonts(path); err != nil {
					logger.Printf("skipping font file %q: %v", path, err)
					if pe := (*fs.PathError)(nil); errors.As(err, &pe) {
						return nil // it could not be read: the next start tries again
					}
				}
				changed = true
			}
			files = append(files, f)
			return nil
		})
	}
	return files, changed || len(files) != len(old)
}

// notFont reports a file of a font directory that is known by its name not
// to be an OpenType font (as fontscan does).
func notFont(name string) bool {
	if name[0] == '.' {
		return true
	}
	for _, suffix := range []string{".enc.gz", ".afm", ".pfm", ".dir", ".scale", ".alias", ".pcf", ".pcf.gz", ".pfb"} {
		if strings.HasSuffix(name, suffix) {
			return true
		}
	}
	return false
}

// readFontIndex returns the files of the index at path.
func readFontIndex(path string) ([]indexedFile, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	n := len(b) - 4
	if n < 0 || crc32.ChecksumIEEE(b[:n]) != binary.LittleEndian.Uint32(b[n:]) {
		return nil, errors.New("damaged")
	}
	r := indexReader{b: b[:n]}
	var files []indexedFile
	for n := r.uint(); n > 0 && !r.bad; n-- {
		f := indexedFile{path: r.string(), mod: int64(r.uint())}
		for n := r.uint(); n > 0 && !r.bad; n-- {
			f.fonts = append(f.fonts, r.entry(f.path))
		}
		files = append(files, f)
	}
	if r.bad {
		return nil, errors.New("malformed")
	}
	return files, nil
}

// writeFontIndex writes files to path, which other processes read only whole.
func writeFontIndex(path string, files []indexedFile) error {
	b := binary.AppendUvarint(nil, uint64(len(files)))
	for _, f := range files {
		b = appendString(b, f.path)
		b = binary.AppendUvarint(b, uint64(f.mod))
		b = binary.AppendUvarint(b, uint64(len(f.fonts)))
		for i := range f.fonts {
			b = appendEntry(b, &f.fonts[i])
		}
	}
	b = binary.LittleEndian.AppendUint32(b, crc32.ChecksumIEEE(b))

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".index-*")
	if err != nil {
		return err
	}
	_, err = tmp.Write(b)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}

func appendString(b []byte, s string) []byte {
	return append(binary.AppendUvarint(b, uint64(len(s))), s...)
}

func appendEntry(b []byte, e *sysEntry) []byte {
	b = binary.AppendUvarint(b, uint64(e.index))
	b = appendString(b, e.family)
	b = append(b, byte(e.style))
	b = binary.LittleEndian.AppendUint32(b, math.Float32bits(e.weight))
	b = binary.LittleEndian.AppendUint32(b, math.Float32bits(e.stretch))
	b = binary.AppendUvarint(b, uint64(len(e.runes)))
	for _, p := range e.runes {
		b = binary.LittleEndian.AppendUint32(b, p.ref)
		for _, w := range p.set {
			b = binary.LittleEndian.AppendUint32(b, w)
		}
	}
	return b
}

// indexReader reads what the functions above append. Past the end of the
// data it returns zeros and sets bad.
type indexReader struct {
	b   []byte
	bad bool
}

func (r *indexReader) take(n uint64) []byte {
	if n > uint64(len(r.b)) {
		r.bad, r.b = true, nil
		return nil
	}
	b := r.b[:n]
	r.b = r.b[n:]
	return b
}

func (r *indexReader) uint() uint64 {
	v, n := binary.Uvarint(r.b)
	if n <= 0 {
		r.bad, r.b = true, nil
		return 0
	}
	r.b = r.b[n:]
	return v
}

func (r *indexReader) uint32() uint32 {
	if b := r.take(4); b != nil {
		return binary.LittleEndian.Uint32(b)
	}
	return 0
}

func (r *indexReader) string() string { return string(r.take(r.uint())) }

func (r *indexReader) entry(file string) sysEntry {
	e := sysEntry{file: file, index: int(r.uint()), family: r.string()}
	if b := r.take(1); b != nil {
		e.style = Style(b[0])
	}
	e.weight = math.Float32frombits(r.uint32())
	e.stretch = math.Float32frombits(r.uint32())
	if n := r.uint(); n <= uint64(len(r.b)/runePageSize) {
		e.runes = make(runeSet, n)
	} else {
		r.bad = true
	}
	for i := range e.runes {
		p := &e.runes[i]
		p.ref = r.uint32()
		for j := range p.set {
			p.set[j] = r.uint32()
		}
	}
	e.nRunes = e.runes.Len()
	return e
}

// runeSet is a set of characters: the pages of 256 that have any, in order.
type runeSet []runePage

type runePage struct {
	ref uint32    // the characters >> 8
	set [8]uint32 // a bit for each
}

const runePageSize = 4 + 8*4 // in the index

func (s runeSet) find(ref uint32) (int, bool) {
	return slices.BinarySearchFunc(s, ref, func(p runePage, ref uint32) int { return int(p.ref) - int(ref) })
}

// Contains reports whether r is in the set.
func (s runeSet) Contains(r rune) bool {
	i, ok := s.find(uint32(r) >> 8)
	return ok && s[i].set[r>>5&7]&(1<<(r&31)) != 0
}

// Len returns the number of characters.
func (s runeSet) Len() int {
	n := 0
	for i := range s {
		for _, w := range s[i].set {
			n += bits.OnesCount32(w)
		}
	}
	return n
}

// common returns the number of characters that are in both sets.
func (s runeSet) common(o runeSet) int {
	n := 0
	for i, j := 0, 0; i < len(s) && j < len(o); {
		a, b := &s[i], &o[j]
		if a.ref == b.ref {
			for k, w := range a.set {
				n += bits.OnesCount32(w & b.set[k])
			}
		}
		if a.ref <= b.ref {
			i++
		}
		if b.ref <= a.ref {
			j++
		}
	}
	return n
}

// Add adds r.
func (s *runeSet) Add(r rune) { s.addRange(r, r) }

// addRange adds the characters from lo to hi.
func (s *runeSet) addRange(lo, hi rune) {
	for lo <= hi {
		ref := uint32(lo) >> 8
		i := len(*s) - 1 // fonts list their characters in order
		if i < 0 || (*s)[i].ref != ref {
			var ok bool
			if i, ok = s.find(ref); !ok {
				*s = slices.Insert(*s, i, runePage{ref: ref})
			}
		}
		end := min(hi, lo|31) // the last one in the word of lo
		(*s)[i].set[lo>>5&7] |= ^uint32(0) >> (31 - (end - lo)) << (lo & 31)
		lo = end + 1
	}
}

// fontIndexPath returns the path of the index in dir (default:
// os.UserCacheDir()/tela/fonts).
func fontIndexPath(dir string) (string, error) {
	if dir == "" {
		base, err := os.UserCacheDir()
		if err != nil {
			return "", fmt.Errorf("no cache directory: %w", err)
		}
		dir = filepath.Join(base, "tela", "fonts")
	}
	return filepath.Join(dir, fontIndexName), nil
}
