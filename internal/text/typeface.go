package text

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"strings"
	"sync"

	"github.com/go-text/typesetting/font"
	"github.com/go-text/typesetting/font/cff"
	ot "github.com/go-text/typesetting/font/opentype"
	"github.com/go-text/typesetting/font/opentype/tables"
)

// Style is the slant of a typeface or of a request (CSS font-style).
type Style uint8

const (
	// StyleNormal is an upright face. It is the zero value.
	StyleNormal Style = iota
	// StyleItalic is a cursive or slanted face designed as italic.
	StyleItalic
	// StyleOblique is a slanted version of the upright design.
	StyleOblique
)

// String returns the CSS keyword.
func (s Style) String() string {
	switch s {
	case StyleNormal:
		return "normal"
	case StyleItalic:
		return "italic"
	case StyleOblique:
		return "oblique"
	}
	return fmt.Sprintf("Style(%d)", s)
}

// Axis is a variation axis of a typeface, in design units.
type Axis struct {
	Tag               ot.Tag
	Min, Default, Max float32
}

// Typeface is one parsed font file (or one font of a collection): the
// immutable data shared by every Face instance made from it. It is safe for
// concurrent use.
type Typeface struct {
	family  string // the name it is registered under, as given
	name    string // human-readable name, such as "Inter Italic"
	ft      *font.Font
	upem    int
	nGlyphs int

	style   Style
	weight  [3]float32 // min, default, max (CSS weight, 1-1000)
	stretch [3]float32 // min, default, max (CSS percentage)
	axes    []Axis

	glyf   *glyfTables // nil when the outlines are CFF or CFF2
	hmtx   hmtx
	hvar   *tables.HVAR
	mvar   *tables.MVAR
	os2    tables.Os2
	hasOS2 bool
	hhea   tables.Hhea
	head   tables.Head
	base   []byte // the raw BASE table
	// lastResort is head flags bit 14: a last resort font (macOS's
	// LastResort), whose glyphs show only which characters are missing.
	lastResort bool

	// file and fileIndex are the font file (nil when read through
	// go-text's copies: WOFF, dfont) and the index of the font in it, for
	// Face.FontSource.
	file      []byte
	fileIndex int

	// From post: the underline (the glyph names are not kept).
	underlinePosition, underlineThickness int16
	// subOffset and superOffset are OS/2 ySubscriptYOffset and
	// ySuperscriptYOffset (hasScripts: the table has them).
	subOffset, superOffset int16
	hasScripts             bool

	// cff has the CFF outlines, over the bytes of the file (gotextglyf.go).
	// The CFF2 ones, and those of a font without file bytes (WOFF), come from
	// go-text by outlines; a font.Face is not safe for concurrent use, so it is
	// guarded by outlinesMu. CFF2 faces set the instance coordinates before
	// each call.
	cff        *cff.CFF
	outlinesMu sync.Mutex
	outlines   *font.Face

	// Color bitmaps (bitmap.go): the raw CBLC, CBDT and sbix tables,
	// parsed on first use, and the bitmaps of each glyph, found on first
	// use. Bitmaps do not vary, so the faces of the typeface share them.
	cblcRaw, cbdtRaw, sbixRaw []byte
	bitmapOnce                sync.Once
	bitmapID                  uint64 // the key of its images in bitmapImages
	bitmapTabs                *bitmapTables
	bitmapGlyphs              glyphSlots[bitmapGlyph]

	// The path and the index of a font of the system, for the images that
	// Tela does not read (sysglyphs.go).
	systemFile  string
	systemIndex int

	// The SVG table (svgglyph.go): its bytes, the document list parsed
	// once, and the glyphs found in it.
	svgRaw     []byte
	svgOnce    sync.Once
	svgRecs    []svgDocRecord
	svgDocData []svgDocData // of each of svgRecs
	svgGlyphs  glyphSlots[svgGlyph]

	// goTextNoGvar is set when go-text was given the stubs of glyf and
	// loca and no gvar of a variable font (gotextglyf.go); goTextSrc then
	// reads the font again for goTextFullFont, which the Hebrew runs that
	// need the outlines are shaped with (Face.hbFontFor).
	// goTextNoCFF is the same for a font whose CFF table go-text did not get.
	goTextNoGvar   bool
	goTextNoCFF    bool
	goTextSrc      tableSource
	goTextFullOnce sync.Once
	goTextFull     *font.Font

	facesMu sync.Mutex
	faces   map[string]*Face // interned instances, keyed by coordinates
}

var (
	tagWght = ot.MustNewTag("wght")
	tagWdth = ot.MustNewTag("wdth")
	tagOpsz = ot.MustNewTag("opsz")
	tagSlnt = ot.MustNewTag("slnt")
	tagItal = ot.MustNewTag("ital")
)

// ParseTypefaces parses a font file (TrueType, OpenType or a collection)
// and returns its typefaces. family overrides the family name stored in the
// font when it is not empty. data must not be modified afterwards: the
// typefaces keep references into it (their outline tables are read from it
// on demand).
func ParseTypefaces(data []byte, family string) ([]*Typeface, error) {
	lds, err := ot.NewLoaders(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("text: parsing font: %w", err)
	}
	out := make([]*Typeface, 0, len(lds))
	for i, ld := range lds {
		tf, err := newTypeface(newTableSource(ld, data, i), family)
		if err != nil {
			return nil, fmt.Errorf("text: parsing font %d of the file: %w", i, err)
		}
		out = append(out, tf)
	}
	return out, nil
}

// newTypeface loads the font that src reads. Tela reads the few tables it
// evaluates itself (metrics, variations, TrueType outlines, color bitmaps)
// from src, parsing the small ones and keeping glyf, loca, gvar, hmtx and
// the bitmap tables raw (see glyfTables and bitmap.go); then go-text parses
// the font (font.NewFont, which keeps its own copy of every table it uses,
// except the bitmap tables and most of the outline tables, which it sees
// as small stubs or not at all: see goTextLoader and goTextFont).
func newTypeface(src tableSource, family string) (*Typeface, error) {
	ld := src.ld
	tf := &Typeface{faces: map[string]*Face{}, file: src.data, fileIndex: src.index}

	raw := func(tag string) []byte { return src.table(ot.MustNewTag(tag)) }
	var err error
	tf.head, _, err = font.LoadHeadTable(ld, nil)
	if err != nil {
		return nil, err
	}
	tf.upem = int(tf.head.Upem()) // font.Font.Upem
	if h := raw("head"); len(h) >= 18 {
		tf.lastResort = binary.BigEndian.Uint16(h[16:])&(1<<14) != 0
	}
	maxp, _, err := tables.ParseMaxp(raw("maxp"))
	if err != nil {
		return nil, err
	}
	tf.nGlyphs = int(maxp.NumGlyphs)

	if hhea, _, err := tables.ParseHhea(raw("hhea")); err == nil {
		tf.hhea = hhea
		n := int(hhea.NumOfLongMetrics)
		if n <= tf.nGlyphs {
			tf.hmtx = newHmtx(raw("hmtx"), n, tf.nGlyphs-n)
		}
	}
	if os2raw := raw("OS/2"); len(os2raw) >= 26 {
		if os2, _, err := tables.ParseOs2(os2raw); err == nil {
			tf.os2, tf.hasOS2 = os2, true
		}
		tf.subOffset = int16(binary.BigEndian.Uint16(os2raw[16:]))
		tf.superOffset = int16(binary.BigEndian.Uint16(os2raw[24:]))
		tf.hasScripts = true
	} else if os2, _, err := tables.ParseOs2(os2raw); err == nil {
		tf.os2, tf.hasOS2 = os2, true
	}
	tf.base = raw("BASE")
	tf.svgRaw = raw("SVG ")
	if post := raw("post"); len(post) >= 32 { // the header of tables.ParsePost
		tf.underlinePosition = int16(binary.BigEndian.Uint16(post[8:]))
		tf.underlineThickness = int16(binary.BigEndian.Uint16(post[10:]))
	}

	if fvar, _, err := tables.ParseFvar(raw("fvar")); err == nil {
		for _, a := range fvar.FvarRecords.Axis {
			tf.axes = append(tf.axes, Axis{Tag: a.Tag, Min: a.Minimum, Default: a.Default, Max: a.Maximum})
		}
	}
	if len(tf.axes) > 0 {
		if hvar, _, err := tables.ParseHVAR(raw("HVAR")); err == nil {
			tf.hvar = &hvar
		}
		if mvar, _, err := tables.ParseMVAR(raw("MVAR")); err == nil && len(mvar.ValueRecords) > 0 {
			tf.mvar = &mvar
		}
	}

	if glyfRaw := raw("glyf"); glyfRaw != nil && !ld.HasTable(ot.MustNewTag("CFF ")) && !ld.HasTable(ot.MustNewTag("CFF2")) {
		tf.glyf = newGlyfTables(glyfRaw, raw("loca"), tf.nGlyphs, tf.head.IndexToLocFormat == 1, tf.hmtx, tf.upem)
		if tf.glyf != nil && len(tf.axes) > 0 {
			if tf.glyf.gvar = newGvarTable(raw("gvar"), tf.nGlyphs); tf.glyf.gvar != nil {
				tf.glyf.variations = newGlyphSlots[tables.GlyphVariationData](tf.nGlyphs)
			}
		}
	}
	if tf.glyf == nil && src.data != nil {
		tf.cff = parseCFF(src, tf.nGlyphs)
	}
	ft, err := goTextFont(src, tf)
	if err != nil {
		return nil, err
	}
	tf.ft = ft
	if tf.glyf == nil && tf.cff == nil {
		tf.outlines = font.NewFace(ft)
	}
	tf.cblcRaw, tf.cbdtRaw, tf.sbixRaw = src.table(tagCBLC), src.table(tagCBDT), src.table(tagSbix)

	names, _, _ := tables.ParseName(raw("name"))
	tf.describe(family, names, ft.Describe())
	return tf, nil
}

// describe fills the family, name, style, weight and stretch from the
// name table, OS/2, head and the axes (which must be set), and go-text's
// description of the font.
func (tf *Typeface) describe(family string, names tables.Name, desc font.Description) {
	if family == "" {
		family = desc.Family
	}
	tf.family = family
	sub := strings.TrimSpace(names.Name(17))
	if sub == "" {
		sub = strings.TrimSpace(names.Name(2))
	}
	tf.name = family
	if sub != "" && !strings.EqualFold(sub, "regular") {
		tf.name += " " + sub
	}

	// Style: OS/2 fsSelection ITALIC (bit 0) or OBLIQUE (bit 9), else the
	// head macStyle italic bit, else the italic angle.
	switch {
	case tf.hasOS2 && tf.os2.FsSelection&(1<<9) != 0:
		tf.style = StyleOblique
	case tf.hasOS2 && tf.os2.FsSelection&1 != 0, tf.head.MacStyle&2 != 0:
		tf.style = StyleItalic
	case desc.Aspect.Style == font.StyleItalic:
		tf.style = StyleItalic
	}

	w := float32(400)
	if tf.hasOS2 && tf.os2.USWeightClass >= 1 && tf.os2.USWeightClass <= 1000 {
		w = float32(tf.os2.USWeightClass)
	}
	tf.weight = [3]float32{w, w, w}
	s := float32(100)
	if tf.hasOS2 {
		if v := int(tf.os2.USWidthClass); v >= 1 && v <= 9 {
			s = [...]float32{50, 62.5, 75, 87.5, 100, 112.5, 125, 150, 200}[v-1]
		}
	}
	tf.stretch = [3]float32{s, s, s}
	for _, a := range tf.axes {
		switch a.Tag {
		case tagWght:
			tf.weight = [3]float32{a.Min, a.Default, a.Max}
		case tagWdth:
			tf.stretch = [3]float32{a.Min, a.Default, a.Max}
		}
	}
}

// Family returns the family name the typeface is registered under.
func (tf *Typeface) Family() string { return tf.family }

// Name returns a human-readable name, such as "Inter Italic".
func (tf *Typeface) Name() string { return tf.name }

// Style returns the slant of the typeface.
func (tf *Typeface) Style() Style { return tf.style }

// WeightRange returns the CSS weights the typeface covers: its wght axis
// for a variable font, else a single value from OS/2.
func (tf *Typeface) WeightRange() (lo, hi float32) { return tf.weight[0], tf.weight[2] }

// StretchRange returns the CSS font-stretch percentages the typeface
// covers: its wdth axis, else a single value from OS/2.
func (tf *Typeface) StretchRange() (lo, hi float32) { return tf.stretch[0], tf.stretch[2] }

// Axes returns the variation axes. The slice must not be modified.
func (tf *Typeface) Axes() []Axis { return tf.axes }

// UnitsPerEm returns the font's design units per em.
func (tf *Typeface) UnitsPerEm() int { return tf.upem }

// NumGlyphs returns the number of glyphs.
func (tf *Typeface) NumGlyphs() int { return tf.nGlyphs }

// IsColor reports whether the font has color glyphs: COLR, or PNG
// bitmaps (CBDT, sbix). Emoji presentation prefers such fonts and text
// presentation (VS15) avoids them.
func (tf *Typeface) IsColor() bool {
	return tf.ft.COLR != nil || tf.bitmaps() != nil || tf.hasSVG()
}

// HasRune reports whether the cmap maps r to a glyph.
func (tf *Typeface) HasRune(r rune) bool {
	_, ok := tf.ft.NominalGlyph(r)
	return ok
}

// GoTextFont returns the go-text font. It is read-only and safe for
// concurrent use; callers must not modify it.
func (tf *Typeface) GoTextFont() *font.Font { return tf.ft }

func (tf *Typeface) axisIndex(tag ot.Tag) int {
	for i, a := range tf.axes {
		if a.Tag == tag {
			return i
		}
	}
	return -1
}

// os2Higher returns the int16 at offset off of the OS/2 data beyond version
// 0 (sxHeight is at 8, sCapHeight at 10, both from version 2).
func (tf *Typeface) os2Higher(off int) (int16, bool) {
	if !tf.hasOS2 || tf.os2.Version < 2 || len(tf.os2.HigherVersionData) < off+2 {
		return 0, false
	}
	return int16(binary.BigEndian.Uint16(tf.os2.HigherVersionData[off:])), true
}

// mvarDelta returns the MVAR delta of the metric tag at coords.
func (tf *Typeface) mvarDelta(tag string, coords []tables.Coord) float64 {
	if tf.mvar == nil || len(coords) == 0 {
		return 0
	}
	t := ot.MustNewTag(tag)
	recs := tf.mvar.ValueRecords
	for i, j := 0, len(recs); i < j; {
		h := i + (j-i)/2
		switch {
		case t < recs[h].ValueTag:
			j = h
		case recs[h].ValueTag < t:
			i = h + 1
		default:
			return varStoreDelta(&tf.mvar.ItemVariationStore, recs[h].Index, coords)
		}
	}
	return 0
}

// advance returns the advance width of gid in font units at coords, rounded
// to an integer like HarfBuzz does for variable fonts.
func (tf *Typeface) advance(gid tables.GlyphID, coords []tables.Coord) float64 {
	base := float64(tf.upem / 2)
	if !tf.hmtx.IsEmpty() {
		base = float64(tf.hmtx.Advance(gid))
	}
	if len(coords) == 0 {
		return base
	}
	if tf.hvar != nil {
		idx := advanceIndex(&tf.hvar.AdvanceWidthMapping, gid)
		return base + math.Round(varStoreDelta(&tf.hvar.ItemVariationStore, idx, coords))
	}
	if tf.glyf != nil {
		pts := tf.glyf.points(gid, coords)
		ph := pts[len(pts)-phantomCount:]
		return max(0, math.Round(ph[phantomRight].x-ph[phantomLeft].x))
	}
	return base
}

func advanceIndex(m *tables.DeltaSetMapping, gid tables.GlyphID) tables.VariationStoreIndex {
	if len(m.Map) == 0 {
		return tables.VariationStoreIndex{DeltaSetInner: uint16(gid)}
	}
	if int(gid) >= len(m.Map) {
		return m.Map[len(m.Map)-1]
	}
	return m.Map[gid]
}
