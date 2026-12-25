//go:build !js

package text

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"time"
	"unicode"

	"github.com/go-text/typesetting/font"
	ot "github.com/go-text/typesetting/font/opentype"
	"github.com/go-text/typesetting/font/opentype/tables"
	"github.com/go-text/typesetting/fontscan"
)

// defaultFontDirectories lists the operating system's font directories; a
// variable so that tests can point the scan at a temporary directory.
var defaultFontDirectories = fontscan.DefaultFontDirectories

// loadIndex fills the index; ensureIndex calls it once.
func (s *systemFonts) loadIndex() {
	start := time.Now()
	var files []indexedFile
	if !s.opts.SkipSystemDirs {
		var err error
		files, err = s.installedFonts()
		if err != nil {
			s.err = fmt.Errorf("text: system fonts: %w", err)
			s.logger.Printf("system fonts unavailable: %v", err)
		}
	}
	extra, _ := scanFonts(s.opts.Dirs, nil, s.logger)
	s.byFamily = map[string][]int{}
	for _, f := range append(files, extra...) {
		for _, e := range f.fonts {
			s.byFamily[e.family] = append(s.byFamily[e.family], len(s.entries))
			s.entries = append(s.entries, e)
		}
	}
	s.scanTime = time.Since(start)
	s.logger.Printf("indexed %d system fonts in %v", len(s.entries), s.scanTime)
	s.indexed.Store(true)
}

// installedFonts lists the fonts of the operating system's directories. The
// index in the cache directory spares it reading the files that did not
// change since the last time; without one (NoCache, a directory that cannot
// be written) it reads them all.
func (s *systemFonts) installedFonts() ([]indexedFile, error) {
	dirs, err := defaultFontDirectories(s.logger)
	if err != nil {
		return nil, err
	}
	var old []indexedFile
	path := ""
	if !s.opts.NoCache {
		if path, err = fontIndexPath(s.opts.CacheDir); err == nil {
			old, err = readFontIndex(path)
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			s.logger.Printf("font index cache not used: %v", err)
		}
	}
	files, changed := scanFonts(dirs, old, s.logger)
	if path != "" && changed {
		if err := writeFontIndex(path, files); err != nil {
			s.logger.Printf("font index cache not written: %v", err)
		}
	}
	if !slices.ContainsFunc(files, func(f indexedFile) bool { return len(f.fonts) > 0 }) {
		return nil, fmt.Errorf("no font in %q", dirs)
	}
	return files, nil
}

// fileFonts returns the fonts of a file.
func fileFonts(path string) ([]sysEntry, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	lds, err := ot.NewLoaders(f)
	if err != nil {
		return nil, err
	}
	var out []sysEntry
	for i, ld := range lds {
		e, err := entryOf(ld)
		if err != nil {
			continue // not a usable font of the file
		}
		e.file, e.index = path, i
		out = append(out, e)
	}
	return out, nil
}

// entryOf summarizes a font like fontscan does: family, aspect and the
// runes its cmap maps to a glyph.
func entryOf(ld *ot.Loader) (sysEntry, error) {
	var e sysEntry
	page := tables.FPNone
	if raw, err := ld.RawTable(ot.MustNewTag("OS/2")); err == nil {
		if os2, _, err := tables.ParseOs2(raw); err == nil {
			page = os2.FontPage()
		}
	}
	raw, err := ld.RawTable(ot.MustNewTag("cmap"))
	if err != nil {
		return e, err
	}
	tb, _, err := tables.ParseCmap(raw)
	if err != nil {
		return e, err
	}
	cmap, _, err := font.ProcessCmap(tb, page)
	if err != nil {
		return e, err
	}
	if ranger, ok := cmap.(font.CmapRuneRanger); ok {
		addRuneRanges(&e.runes, ranger.RuneRanges(nil))
	} else {
		for it := cmap.Iter(); it.Next(); {
			if r, gid := it.Char(); gid != 0 {
				e.runes.Add(r)
			}
		}
	}
	e.nRunes = e.runes.Len()
	desc, _ := font.Describe(ld, nil)
	if e.family = font.NormalizeFamily(desc.Family); e.family == "" {
		return e, errors.New("font without a family name")
	}
	if desc.Aspect.Style == font.StyleItalic {
		e.style = StyleItalic
	}
	e.weight, e.stretch = float32(desc.Aspect.Weight), float32(desc.Aspect.Stretch)*100
	return e, nil
}

// addRuneRanges adds the runes of ranges to rs, clamped to the Unicode code
// space: a malformed cmap can map ranges up to 0xFFFFFFFF, which would mark
// pages outside Unicode.
func addRuneRanges(rs *runeSet, ranges [][2]rune) {
	for _, rg := range ranges {
		rs.addRange(max(rg[0], 0), min(rg[1], unicode.MaxRune))
	}
}
