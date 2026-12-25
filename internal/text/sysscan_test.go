//go:build !js

package text

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/go-text/typesetting/fontscan"
)

// installDir makes dir the operating system's only font directory.
func installDir(t *testing.T, dir string) {
	t.Helper()
	old := defaultFontDirectories
	t.Cleanup(func() { defaultFontDirectories = old })
	defaultFontDirectories = func(fontscan.Logger) ([]string, error) { return []string{dir}, nil }
}

func TestSystemFontIndexPath(t *testing.T) {
	dir := t.TempDir()
	if got, err := fontIndexPath(dir); err != nil || got != filepath.Join(dir, fontIndexName) {
		t.Fatalf("path %q, %v", got, err)
	}
	if runtime.GOOS == "linux" {
		t.Setenv("XDG_CACHE_HOME", dir)
		got, err := fontIndexPath("")
		if want := filepath.Join(dir, "tela", "fonts", fontIndexName); err != nil || got != want {
			t.Fatalf("default path %q, %v, want %q", got, err, want)
		}
	}
}

// TestSystemFontIndex checks that the index gives back what the scan found,
// and that a start reads again only the files that changed.
func TestSystemFontIndex(t *testing.T) {
	dir := fontDir(t, map[string][]byte{"cjk.otf": cjkFontData(t), "mono.ttf": fontJetBrainsMono.data(), "fonts.dir": nil, "readme": []byte("no font")})
	installDir(t, dir)
	cache := filepath.Join(t.TempDir(), "a", "b")
	load := func() []indexedFile {
		t.Helper()
		files, err := newSystemFonts(SystemFontOptions{CacheDir: cache}).installedFonts()
		if err != nil {
			t.Fatal(err)
		}
		return files
	}
	first := load()
	if len(first) != 3 || len(first[0].fonts) != 1 || len(first[1].fonts) != 1 || len(first[2].fonts) != 0 {
		t.Fatalf("scan: %d files", len(first))
	}
	if e := first[0].fonts[0]; e.family != "notosanscjkjp" || e.weight != 400 || e.stretch != 100 || e.nRunes == 0 {
		t.Errorf("entry %q %g %g, %d characters", e.family, e.weight, e.stretch, e.nRunes)
	}
	index := filepath.Join(cache, fontIndexName)
	stored, err := readFontIndex(index)
	if err != nil || !reflect.DeepEqual(stored, first) {
		t.Fatalf("the index differs from the scan (%v)", err)
	}
	if left, _ := os.ReadDir(cache); len(left) != 1 {
		t.Errorf("%d files in the cache directory, want the index", len(left))
	}

	// Nothing changed: the index is used, and not written.
	stored[0].fonts[0].family = "from the index"
	if err := writeFontIndex(index, stored); err != nil {
		t.Fatal(err)
	}
	before, _ := os.Stat(index)
	if got := load(); got[0].fonts[0].family != "from the index" {
		t.Error("a file that did not change was read again")
	}
	if after, _ := os.Stat(index); !os.SameFile(before, after) {
		t.Error("the index was written with nothing to change")
	}

	// A changed file is read again, and a removed one leaves.
	when := time.Now().Add(time.Hour)
	if err := os.Chtimes(filepath.Join(dir, "cjk.otf"), when, when); err != nil {
		t.Fatal(err)
	}
	if got := load(); got[0].fonts[0].family != "notosanscjkjp" {
		t.Error("a changed file was not read again")
	}
	if err := os.Remove(filepath.Join(dir, "mono.ttf")); err != nil {
		t.Fatal(err)
	}
	load()
	if stored, err := readFontIndex(index); err != nil || len(stored) != 2 {
		t.Errorf("%d files in the index after one was removed (%v), want 2", len(stored), err)
	}

	// An index that cannot be used is made again.
	b, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][]byte{nil, b[:len(b)/2], append([]byte{b[0] ^ 1}, b[1:]...)} {
		if err := os.WriteFile(index, bad, 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := readFontIndex(index); err == nil {
			t.Error("a damaged index was read")
		}
		if got := load(); len(got) != 2 {
			t.Errorf("%d files with a damaged index, want 2", len(got))
		}
		if _, err := readFontIndex(index); err != nil {
			t.Errorf("the index was not made again: %v", err)
		}
	}
}

// Data that is not an index, with a right checksum, ends the reading.
func TestSystemFontIndexMalformed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "index")
	for _, body := range [][]byte{{5}, {1, 200}, {1, 1, 'a', 0, 9, 0}, bytes.Repeat([]byte{0xff}, 40), {1, 1, 'a', 0, 1, 0, 1, 'f', 0, 0, 0, 0, 0, 0, 0, 0, 0, 200, 1}} {
		b := binary.LittleEndian.AppendUint32(slices.Clone(body), crc32.ChecksumIEEE(body))
		if err := os.WriteFile(path, b, 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := readFontIndex(path); err == nil {
			t.Errorf("% x was read as an index", body)
		}
	}
}

func TestSystemUnusableCacheScansWithoutIt(t *testing.T) {
	installDir(t, fontDir(t, map[string][]byte{"cjk.otf": cjkFontData(t)}))
	file := filepath.Join(t.TempDir(), "file") // no directory can be below it
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, opts := range []SystemFontOptions{{CacheDir: filepath.Join(file, "sub")}, {NoCache: true}} {
		s := newSystemFonts(opts)
		s.ensureIndex()
		if s.err != nil || len(s.entries) != 1 || s.entries[0].family != "notosanscjkjp" {
			t.Fatalf("options %+v: %d fonts, %v", opts, len(s.entries), s.err)
		}
	}
}

func TestSystemNoFont(t *testing.T) {
	installDir(t, t.TempDir())
	s := newSystemFonts(SystemFontOptions{NoCache: true})
	if s.ensureIndex(); s.err == nil {
		t.Error("no error with no font installed")
	}
}

func TestSystemDirectoryScan(t *testing.T) {
	dir := fontDir(t, map[string][]byte{"cjk.otf": cjkFontData(t)})
	sub := filepath.Join(dir, "nested")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "mono.TTF"), fontJetBrainsMono.data(), 0o644); err != nil {
		t.Fatal(err)
	}
	files, _ := scanFonts([]string{dir, sub}, nil, nopLogger{}) // sub only once
	if len(files) != 2 || len(files[0].fonts) != 1 || len(files[1].fonts) != 1 {
		t.Fatalf("files %v", files)
	}
	cjk, mono := files[0].fonts[0], files[1].fonts[0]
	if cjk.family != "notosanscjkjp" || mono.family != "jetbrainsmono" {
		t.Fatalf("families %q, %q", cjk.family, mono.family)
	}
	if !cjk.runes.Contains('日') || !cjk.runes.Contains('a') || cjk.runes.Contains('א') {
		t.Error("CJK coverage wrong")
	}
	if !mono.runes.Contains('a') || mono.runes.Contains('日') {
		t.Error("mono coverage wrong")
	}
	if cjk.weight != 400 || mono.file != filepath.Join(sub, "mono.TTF") {
		t.Errorf("weight %g, file %q", cjk.weight, mono.file)
	}
}

// TestRuneSet compares the set with a map.
func TestRuneSet(t *testing.T) {
	rnd := rand.New(rand.NewPCG(1, 2))
	for range 50 {
		var rs runeSet
		want := map[rune]bool{}
		for range 20 {
			lo := rnd.Int32N(3000)
			hi := lo + rnd.Int32N(600) - 5
			rs.addRange(lo, hi)
			for r := lo; r <= hi; r++ {
				want[r] = true
			}
		}
		for r := range rune(4000) {
			if rs.Contains(r) != want[r] {
				t.Fatalf("Contains(%d) = %v", r, !want[r])
			}
		}
		if rs.Len() != len(want) {
			t.Fatalf("%d characters, want %d", rs.Len(), len(want))
		}
	}
}

// A malformed cmap can declare ranges far outside Unicode; the scan must
// clamp them.
func TestSystemMalformedRuneRanges(t *testing.T) {
	var rs runeSet
	addRuneRanges(&rs, [][2]rune{{-5, 1}, {0x10FFFE, 0x7FFFFFFF}, {0x7FFFFFF0, 0x7FFFFFFF}, {9, 3}})
	for _, r := range []rune{0, 1, 0x10FFFE, 0x10FFFF} {
		if !rs.Contains(r) {
			t.Errorf("rune %#x missing", r)
		}
	}
	for _, r := range []rune{2, 5, 0x110000, 0x7FFFFFFF} {
		if rs.Contains(r) {
			t.Errorf("rune %#x present", r)
		}
	}
}
