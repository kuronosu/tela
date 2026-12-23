//go:build !js

package text

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/go-text/typesetting/fontscan"
)

func TestSystemCacheDirectory(t *testing.T) {
	dir := t.TempDir()
	got, err := cacheDirectory(filepath.Join(dir, "a", "b"))
	if err != nil || got != filepath.Join(dir, "a", "b") {
		t.Fatalf("new directory: %q, %v", got, err)
	}
	if st, err := os.Stat(got); err != nil || !st.IsDir() {
		t.Fatalf("directory not created: %v", err)
	}
	if entries, _ := os.ReadDir(got); len(entries) != 0 {
		t.Fatalf("the writability probe left %d files", len(entries))
	}

	// A path below a regular file cannot be a directory: the caller falls
	// back to scanning without a cache.
	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := cacheDirectory(filepath.Join(file, "sub")); err == nil {
		t.Fatal("a directory below a file was accepted")
	}

	if runtime.GOOS == "linux" {
		t.Setenv("XDG_CACHE_HOME", dir)
		got, err := cacheDirectory("")
		if want := filepath.Join(dir, "tela", "fonts"); err != nil || got != want {
			t.Fatalf("default directory %q, %v, want %q", got, err, want)
		}
	}
}

func TestSystemUnusableCacheScansWithoutIt(t *testing.T) {
	// With a cache directory below a file, systemFootprints must not call
	// fontscan (whose process-wide state it would poison) but scan the
	// default directories itself.
	dir := fontDir(t, map[string][]byte{"cjk.otf": cjkFontData(t)})
	defer func(f func(fontscan.Logger) ([]string, error)) { defaultFontDirectories = f }(defaultFontDirectories)
	defaultFontDirectories = func(fontscan.Logger) ([]string, error) { return []string{dir}, nil }

	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, opts := range []SystemFontOptions{{CacheDir: filepath.Join(file, "sub")}, {NoCache: true}} {
		s := newSystemFonts(opts)
		fps, err := s.systemFootprints()
		if err != nil {
			t.Fatal(err)
		}
		if len(fps) != 1 || fps[0].Family != "notosanscjkjp" {
			t.Fatalf("options %+v: footprints %v", opts, fps)
		}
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
	fps := scanDirectory(dir, nopLogger{})
	byFamily := map[string]fontscan.Footprint{}
	for _, fp := range fps {
		byFamily[fp.Family] = fp
	}
	cjk, mono := byFamily["notosanscjkjp"], byFamily["jetbrainsmono"]
	if len(fps) != 2 || cjk.Family == "" || mono.Family == "" {
		t.Fatalf("footprints %v", byFamily)
	}
	if !cjk.Runes.Contains('日') || !cjk.Runes.Contains('a') || cjk.Runes.Contains('א') {
		t.Error("CJK coverage wrong")
	}
	if !mono.Runes.Contains('a') || mono.Runes.Contains('日') {
		t.Error("mono coverage wrong")
	}
	if cjk.Aspect.Weight != 400 || mono.Location.File != filepath.Join(sub, "mono.TTF") {
		t.Errorf("aspect %+v location %+v", cjk.Aspect, mono.Location)
	}
}

// A malformed cmap can declare ranges far outside Unicode; the scan must
// clamp them instead of looping until the rune overflows.
func TestSystemMalformedRuneRanges(t *testing.T) {
	var rs fontscan.RuneSet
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
