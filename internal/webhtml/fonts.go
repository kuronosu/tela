package webhtml

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/go-text/typesetting/language"

	"github.com/kuronosu/tela/internal/core"
	"github.com/kuronosu/tela/internal/text"
	"github.com/kuronosu/tela/internal/webfont"
	"github.com/kuronosu/tela/internal/webshell"
)

// face is a font file of the app as the page loads it.
type face struct {
	family string // its name in the stylesheet
	desc   string // the descriptors but the source
	format string
	file   *Asset
	first  bool // it has the letters that most pages begin with
	// ranges are the characters it is for, nil for all.
	ranges [][2]rune
	slant  bool // italic or oblique
	// absent says that the file is not here to copy: a URL of FontURL that
	// the site gets some other way, or one of another host.
	absent bool
}

// loads reports whether a page with the characters of has, those after
// Latin-1 (others), needs the face.
func (f *face) loads(slants bool, others []rune) bool {
	return (slants || !f.slant) && (f.ranges == nil || f.first || slices.ContainsFunc(others, func(r rune) bool { return webfont.InRanges(f.ranges, r) }))
}

// others are the characters of a page after Latin-1, which other files of a
// font have.
func others(parts ...string) (out []rune) {
	seen := map[rune]bool{}
	for _, s := range parts {
		for _, r := range s {
			if r > 0xff && !seen[r] {
				seen[r] = true
				out = append(out, r)
			}
		}
	}
	return out
}

// fontSet are the fonts of the app, and what the names of families become
// with them.
type fontSet struct {
	faces    []face
	generics map[string][]string // the app's families of a generic name
	own      map[string]bool
	// last are the families that some scripts fall back to, before the
	// system's.
	last []string
}

// A page of text in a western language uses a few hundred of the thousands
// of glyphs of a font. As Google Fonts does, the page names each font three
// times: a file with the characters of the languages of western Europe, one
// with the other Latin letters, and the whole font for the rest; a browser
// loads those that the page has characters of. The slices do not depend on
// what the page says, so all the pages of a site share them. A page that a
// program takes over has the files that the program will ask for (webdist's
// Fonts): one slice and the whole.
var (
	pageSlices    = [][][2]rune{webfont.Latin, webfont.LatinExt}
	programSlices = pageSlices[:1]
)

// sliced returns the faces of a font file: one with the characters of each
// slice, and the file itself for the others that it has.
func sliced(f face, slicesOfFonts [][][2]rune) []face {
	var out []face
	var has []rune
	for i, keep := range slicesOfFonts {
		data, all, err := webfont.Subset(f.file.Data, keep)
		if has = all; errors.Is(err, webfont.ErrNoneOf) {
			continue
		} else if err != nil {
			return []face{f} // of another kind: whole
		}
		s := f
		s.file, s.first, s.ranges = newAsset(data, "font/ttf", ".ttf"), i == 0, keep
		out = append(out, s)
	}
	var rest []rune
	for _, r := range has {
		if !slices.ContainsFunc(slicesOfFonts, func(keep [][2]rune) bool { return webfont.InRanges(keep, r) }) {
			rest = append(rest, r)
		}
	}
	if len(out) == 0 || len(rest) > 0 {
		if len(out) > 0 {
			f.ranges = spans(rest, slicesOfFonts)
		}
		out = append(out, f)
	}
	return out
}

// spans joins runes that follow each other, or nearly: what is between them
// is in no font of the page, or in one with a better range.
func spans(rs []rune, slicesOfFonts [][][2]rune) (out [][2]rune) {
	slices.Sort(rs)
	for _, r := range rs {
		if n := len(out); n > 0 && r-out[n-1][1] <= 32 && !slices.ContainsFunc(slicesOfFonts, func(keep [][2]rune) bool {
			return slices.ContainsFunc(keep, func(x [2]rune) bool { return x[0] < r && x[1] > out[n-1][1] })
		}) {
			out[n-1][1] = r
			continue
		}
		out = append(out, [2]rune{r, r})
	}
	return out
}

// rangeText writes characters as a unicode-range.
func rangeText(ranges [][2]rune) string {
	var out []string
	for _, x := range ranges {
		if x[0] == x[1] {
			out = append(out, fmt.Sprintf("U+%x", x[0]))
		} else {
			out = append(out, fmt.Sprintf("U+%x-%x", x[0], x[1]))
		}
	}
	return strings.Join(out, ",")
}

// fetched returns the faces of the files that a page fetches by URL
// (tela.FontURL). One beside the app, which files has, is read for its weights
// and copied to the site; of another, its name says whether it is italic.
func fetched(family string, urls []string, files fs.FS) (out []face) {
	for _, url := range urls {
		f := face{family: family, file: &Asset{Name: url}, absent: true}
		var data []byte
		if fs.ValidPath(url) && files != nil {
			data, _ = fs.ReadFile(files, url)
		}
		ext := strings.ToLower(path.Ext(url))
		f.file.Type, f.format = "font/ttf", "truetype"
		switch ext {
		case ".otf":
			f.file.Type, f.format = "font/otf", "opentype"
		case ".woff":
			f.file.Type, f.format = "font/woff", "woff"
		}
		if tfs, err := text.ParseTypefaces(data, family); data != nil && err == nil {
			f.file.Data, f.absent = data, false
			f.desc, f.slant = descriptors(tfs[0]), tfs[0].Style() != text.StyleNormal
		} else if name := strings.ToLower(path.Base(url)); strings.Contains(name, "italic") || strings.Contains(name, "oblique") {
			f.desc, f.slant = "font-style:italic", true
		} else {
			f.desc = "font-style:normal"
		}
		f.first = !f.slant
		out = append(out, f)
	}
	return out
}

// readFonts reads the fonts of the app and, after them, defaults. program is
// for pages that a program takes over, and files is where those of FontURL
// are.
func readFonts(fonts []core.Font, defaults []*text.FontSource, program bool, files fs.FS) (*fontSet, []error) {
	set := &fontSet{generics: map[string][]string{}, own: map[string]bool{}}
	var errs []error
	var srcs []*text.FontSource
	remote := map[*text.FontSource][]string{}
	for _, f := range fonts {
		if src, urls, ok := f.Fetched(); ok {
			srcs, remote[src] = append(srcs, src), urls
			continue
		}
		src, err := f.Source()
		if err != nil {
			errs = append(errs, err)
			continue
		}
		srcs = append(srcs, src)
	}
	cuts := pageSlices
	if program {
		cuts = programSlices
	}
	for i, src := range append(srcs, defaults...) {
		if i >= len(srcs) && set.own[strings.ToLower(src.Family)] {
			continue // the app brings it
		}
		var err error
		data := src.Data
		if data == nil && remote[src] == nil {
			data, err = src.Load()
		}
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if slices.Contains(src.Generics, "emoji") {
			continue // some MB of pictures that every system has its own of
		}
		ranges := scriptRanges(src.Scripts)
		for _, one := range fetched(src.Family, remote[src], files) {
			set.faces = append(set.faces, one)
			if ranges != nil {
				one.family, one.ranges = one.family+scriptFace, ranges
				set.faces = append(set.faces, one)
			}
		}
		for _, data := range data {
			tfs, err := text.ParseTypefaces(data, src.Family)
			if err != nil {
				errs = append(errs, fmt.Errorf("the font %q: %w", src.Family, err))
				continue
			}
			mime, ext, format := fontType(data)
			desc, slant := descriptors(tfs[0]), tfs[0].Style() != text.StyleNormal
			file := newAsset(data, mime, ext)
			set.faces = append(set.faces, sliced(face{family: src.Family, desc: desc, format: format, file: file, slant: slant}, cuts)...)
			if ranges != nil {
				set.faces = append(set.faces, face{family: src.Family + scriptFace, desc: desc, format: format, file: file, slant: slant, ranges: ranges})
			}
		}
		set.own[strings.ToLower(src.Family)] = true
		if ranges != nil {
			set.last = append(set.last, src.Family+scriptFace)
		}
		for _, g := range src.Generics {
			if g = strings.ToLower(g); !slices.Contains(set.generics[g], src.Family) {
				set.generics[g] = append(set.generics[g], src.Family)
			}
		}
	}
	return set, errs
}

// scriptFace is the end of the name of a second face of a font for a script,
// which comes after the other fonts.
const scriptFace = " fallback"

// PageFonts describes srcs for the pages of a server, where a program may take
// each over: as Options.Defaults, without the files.
func PageFonts(srcs []*text.FontSource) (*webshell.Fonts, error) {
	set, errs := readFonts(nil, srcs, true, nil)
	out := &webshell.Fonts{Generics: set.generics, Last: set.last}
	for _, f := range set.faces {
		out.Faces = append(out.Faces, webshell.Face{Of: strings.TrimSuffix(f.family, scriptFace), Family: f.family, Desc: f.desc, Format: f.format,
			Name: f.file.Name, Type: f.file.Type, First: f.first, Slant: f.slant, Ranges: f.ranges})
	}
	return out, errors.Join(errs...)
}

// add puts more fonts after those of f, but for the ones that f has. Their
// files have no data: they are in the site.
func (f *fontSet) add(more *webshell.Fonts) {
	if more == nil {
		return
	}
	own := maps.Clone(f.own)
	has := func(family string) bool { return own[strings.ToLower(strings.TrimSuffix(family, scriptFace))] }
	files := map[string]*Asset{}
	for _, m := range more.Faces {
		if has(m.Of) {
			continue // the app brings it
		}
		file := files[m.Name]
		if file == nil {
			file = &Asset{Name: m.Name, Type: m.Type}
			files[m.Name] = file
		}
		f.faces = append(f.faces, face{family: m.Family, desc: m.Desc, format: m.Format, file: file, first: m.First, slant: m.Slant, ranges: m.Ranges})
		f.own[strings.ToLower(m.Of)] = true
	}
	for g, families := range more.Generics {
		for _, n := range families {
			if !has(n) {
				f.generics[g] = append(f.generics[g], n)
			}
		}
	}
	for _, n := range more.Last {
		if !has(n) {
			f.last = append(f.last, n)
		}
	}
}

func fontType(data []byte) (mime, ext, format string) {
	switch {
	case strings.HasPrefix(string(data[:min(4, len(data))]), "OTTO"):
		return "font/otf", ".otf", "opentype"
	case strings.HasPrefix(string(data[:min(4, len(data))]), "wOFF"):
		return "font/woff", ".woff", "woff"
	}
	return "font/ttf", ".ttf", "truetype"
}

func descriptors(tf *text.Typeface) string {
	span := func(lo, hi float32, unit string) string {
		if lo == hi {
			return num(lo) + unit
		}
		return num(lo) + unit + " " + num(hi) + unit
	}
	lo, hi := tf.WeightRange()
	d := "font-weight:" + span(lo, hi, "")
	switch tf.Style() {
	case text.StyleItalic:
		d += ";font-style:italic"
	case text.StyleOblique:
		d += ";font-style:oblique"
	}
	if lo, hi := tf.StretchRange(); lo != 100 || hi != 100 {
		d += ";font-stretch:" + span(lo, hi, "%")
	}
	return d
}

// scriptRanges are the characters of scripts.
func scriptRanges(scripts []language.Script) (out [][2]rune) {
	for _, r := range language.ScriptRanges {
		if !slices.Contains(scripts, r.Script) {
			continue
		}
		if n := len(out); n > 0 && r.Start == out[n-1][1]+1 {
			out[n-1][1] = r.End
		} else {
			out = append(out, [2]rune{r.Start, r.End})
		}
	}
	return out
}

// expand returns the list of families with the app's fonts where Tela finds
// them: in the place of a generic name they stand for, and before the
// system's.
func (f *fontSet) expand(list []string) []string {
	out := make([]string, 0, len(list)+len(f.last)+1)
	add := func(names ...string) {
		for _, n := range names {
			if !slices.Contains(out, n) {
				out = append(out, n)
			}
		}
	}
	placed := false
	for _, n := range list {
		add(f.generics[strings.ToLower(n)]...)
		if !placed && !f.own[strings.ToLower(n)] {
			placed = true
			// A script's font comes after all of the app's own in the list.
			for _, m := range list {
				if f.own[strings.ToLower(m)] {
					add(m)
				}
				add(f.generics[strings.ToLower(m)]...)
			}
			add(f.last...)
		}
		add(n)
	}
	if !placed {
		add(f.last...)
	}
	return out
}
