// Package webfont cuts font files into slices for the web and names them: the
// pages (internal/webhtml) and the program of a site (internal/webdist) ask
// for the same files, so a visitor downloads each once (ADR-352, ADR-353).
package webfont

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"

	"github.com/go-text/typesetting/font"
	ot "github.com/go-text/typesetting/font/opentype"
	"github.com/go-text/typesetting/font/opentype/tables"
)

// FileName returns the name of a file of a site, which has the hash of its
// content: a host or a browser may keep it forever. ext has its dot.
func FileName(data []byte, ext string) string {
	sum := sha256.Sum256(data)
	return "tela." + hex.EncodeToString(sum[:8]) + ext
}

// Latin is Google Fonts' "latin", with the arrows and some symbols of
// interfaces. internal/core has the same table, for the program.
var Latin = [][2]rune{
	{0x20, 0xff}, {0x131, 0x131}, {0x152, 0x153}, {0x2bb, 0x2bc}, {0x2c6, 0x2c6}, {0x2da, 0x2da}, {0x2dc, 0x2dc}, {0x300, 0x304}, {0x308, 0x308}, {0x329, 0x329},
	{0x2000, 0x206f}, {0x20ac, 0x20ac}, {0x2122, 0x2122}, {0x2190, 0x2193}, {0x2212, 0x2212}, {0x2215, 0x2215}, {0x2318, 0x2318}, {0x2713, 0x2713}, {0xfeff, 0xfeff}, {0xfffd, 0xfffd},
}

// LatinExt is Google Fonts' "latin-ext", without what Latin has.
var LatinExt = [][2]rune{
	{0x100, 0x130}, {0x132, 0x151}, {0x154, 0x24f}, {0x259, 0x259}, {0x2bd, 0x2c5}, {0x2c7, 0x2cc}, {0x2ce, 0x2d7}, {0x2dd, 0x2ff},
	{0x1e00, 0x1eff}, {0x20a0, 0x20ab}, {0x20ad, 0x20c0}, {0x2113, 0x2113}, {0x2c60, 0x2c7f}, {0xa720, 0xa7ff},
}

// InRanges reports whether r is in ranges, pairs of a first and a last
// character.
func InRanges(ranges [][2]rune, r rune) bool {
	return slices.ContainsFunc(ranges, func(x [2]rune) bool { return x[0] <= r && r <= x[1] })
}

// optional are the features that nothing turns on unless a class does
// (font-variant-numeric has its own, which stay).
func optional(tag ot.Tag) bool {
	s := tag.String()
	switch s {
	case "aalt", "salt", "swsh", "cswh", "titl", "smcp", "c2sc", "pcap", "c2pc", "unic", "sups", "subs", "sinf", "hist", "hlig", "dlig", "case", "cpsp", "dnom", "numr", "nalt", "ornm", "rand":
		return true
	}
	return (s[:2] == "ss" || s[:2] == "cv") && s[2] >= '0' && s[2] <= '9'
}

// Subset returns a TrueType font with the outlines of the characters in
// keep, whatever the shaping of text makes of them, and which characters
// the font has in all. Glyphs keep their numbers, so the layout tables stay
// as they are. A font with other outlines (CFF, color) is an error, and so
// is one without any of the characters (ErrNoneOf).
func Subset(data []byte, keep [][2]rune) (out []byte, has []rune, err error) {
	defer func() {
		if v := recover(); v != nil { // a table shorter than it says
			out, err = nil, fmt.Errorf("a damaged font: %v", v)
		}
	}()
	ld, err := ot.NewLoader(bytes.NewReader(data))
	if err != nil {
		return nil, nil, err
	}
	f, err := font.NewFont(ld)
	if err != nil {
		return nil, nil, err
	}
	raw := map[string][]byte{}
	for _, tag := range ld.Tables() {
		if raw[tag.String()], err = ld.RawTable(tag); err != nil {
			return nil, nil, err
		}
	}
	for _, t := range []string{"glyf", "loca", "head", "maxp", "hhea", "hmtx"} {
		if raw[t] == nil {
			return nil, nil, errors.New("the font has no TrueType outlines")
		}
	}
	for _, t := range []string{"COLR", "SVG ", "CBDT", "sbix"} {
		if raw[t] != nil {
			return nil, nil, errors.New("the glyphs have colors")
		}
	}

	n := int(binary.BigEndian.Uint16(raw["maxp"][4:]))
	used := make([]bool, n)
	used[0] = true
	var chars []char
	for it := f.Cmap.Iter(); it.Next(); {
		r, g := it.Char()
		has = append(has, r)
		if InRanges(keep, r) && int(g) < n {
			chars = append(chars, char{r, uint32(g)})
			used[g] = true
		}
	}
	if len(chars) == 0 {
		return nil, has, ErrNoneOf
	}
	slices.SortFunc(chars, func(a, b char) int { return int(a.r - b.r) })
	closeOver(&f.GSUB, used)

	glyf, err := newOffsets(raw["loca"], n, binary.BigEndian.Uint16(raw["head"][50:]) != 0, raw["glyf"])
	if err != nil {
		return nil, nil, err
	}
	for again := true; again; {
		again = false
		for g := range used {
			if used[g] {
				components(glyf.at(g), func(part int) {
					if part < n && !used[part] {
						used[part], again = true, true
					}
				})
			}
		}
	}

	raw["glyf"], raw["loca"] = glyf.only(used)
	head := bytes.Clone(raw["head"])
	binary.BigEndian.PutUint32(head[8:], 0)  // the checksum, which browsers do not check
	binary.BigEndian.PutUint16(head[50:], 1) // long offsets in loca
	raw["head"] = head
	if gvar := raw["gvar"]; gvar != nil {
		if raw["gvar"], err = gvarOnly(gvar, used); err != nil {
			return nil, nil, err
		}
	}
	raw["hmtx"] = metricsOnly(raw["hmtx"], int(binary.BigEndian.Uint16(raw["hhea"][34:])), used)
	raw["cmap"] = cmap(chars)
	raw["post"] = append([]byte{0, 3, 0, 0}, raw["post"][4:32]...) // without the names of glyphs
	for _, t := range []string{"DSIG", "FFTM", "meta", "VORG", "hdmx", "LTSH", "VDMX", "kern"} {
		if t != "kern" || raw["GPOS"] != nil {
			delete(raw, t)
		}
	}
	return sfnt(raw), has, nil
}

// ErrNoneOf is of a font without any of the characters asked for.
var ErrNoneOf = errors.New("the font has none of the characters")

type char struct {
	r rune
	g uint32
}

// closeOver marks the glyphs that substitutions make of the used ones,
// whatever is around them.
func closeOver(gsub *font.GSUB, used []bool) {
	on := make([]bool, len(gsub.Lookups))
	mark := func(lookups []uint16) {
		for _, i := range lookups {
			if int(i) < len(on) {
				on[i] = true
			}
		}
	}
	for _, f := range gsub.Features {
		if !optional(f.Tag) {
			mark(f.LookupListIndices)
		}
	}
	for _, v := range gsub.FeatureVariations {
		for _, s := range v.Substitutions.Substitutions {
			if int(s.FeatureIndex) < len(gsub.Features) && !optional(gsub.Features[s.FeatureIndex].Tag) {
				mark(s.AlternateFeature.LookupListIndices)
			}
		}
	}
	// The lookups that a contextual one names belong to no feature.
	named := make([]bool, len(on))
	for _, f := range gsub.Features {
		for _, i := range f.LookupListIndices {
			if int(i) < len(named) {
				named[i] = true
			}
		}
	}
	for i := range on {
		on[i] = on[i] || !named[i]
	}

	has := func(g ot.GID) bool { return int(g) < len(used) && used[g] }
	for again := true; again; {
		again = false
		add := func(gs ...tables.GlyphID) {
			for _, g := range gs {
				if int(g) < len(used) && !used[g] {
					used[g], again = true, true
				}
			}
		}
		for i, l := range gsub.Lookups {
			if !on[i] {
				continue
			}
			for _, sub := range l.Subtables {
				cov := sub.Cov()
				for g := range used {
					if !used[g] {
						continue
					}
					at, ok := cov.Index(tables.GlyphID(g))
					if !ok {
						continue
					}
					switch s := sub.(type) {
					case tables.SingleSubs:
						switch d := s.Data.(type) {
						case tables.SingleSubstData1:
							add(tables.GlyphID(g + int(d.DeltaGlyphID)))
						case tables.SingleSubstData2:
							add(d.SubstituteGlyphIDs[at])
						}
					case tables.MultipleSubs:
						add(s.Sequences[at].SubstituteGlyphIDs...)
					case tables.AlternateSubs:
						add(s.AlternateSets[at].AlternateGlyphIDs...)
					case tables.ReverseChainSingleSubs:
						add(s.SubstituteGlyphIDs[at])
					case tables.LigatureSubs:
						for _, lig := range s.LigatureSets[at].Ligatures {
							if !slices.ContainsFunc(lig.ComponentGlyphIDs, func(g tables.GlyphID) bool { return !has(ot.GID(g)) }) {
								add(lig.LigatureGlyph)
							}
						}
					}
				}
			}
		}
	}
}

// offsets is a table of one piece of data for each glyph.
type offsets struct {
	at_  []uint32
	data []byte
}

func newOffsets(loca []byte, n int, long bool, data []byte) (offsets, error) {
	o := offsets{at_: make([]uint32, n+1), data: data}
	for i := range o.at_ {
		if long {
			o.at_[i] = binary.BigEndian.Uint32(loca[4*i:])
		} else {
			o.at_[i] = 2 * uint32(binary.BigEndian.Uint16(loca[2*i:]))
		}
		if i > 0 && o.at_[i] < o.at_[i-1] || int(o.at_[i]) > len(data) {
			return o, errors.New("a damaged font: the offsets of its glyphs")
		}
	}
	return o, nil
}

func (o offsets) at(g int) []byte { return o.data[o.at_[g]:o.at_[g+1]] }

// only returns the data of the used glyphs and its table of long offsets.
func (o offsets) only(used []bool) (data, table []byte) {
	for g := range used {
		table = binary.BigEndian.AppendUint32(table, uint32(len(data)))
		if used[g] {
			data = append(data, o.at(g)...)
			for len(data)%4 != 0 {
				data = append(data, 0)
			}
		}
	}
	return data, binary.BigEndian.AppendUint32(table, uint32(len(data)))
}

// components calls f with the glyphs that a composite one is made of.
func components(glyph []byte, f func(int)) {
	if len(glyph) < 10 || int16(binary.BigEndian.Uint16(glyph)) >= 0 {
		return
	}
	const words, scale, more, xyScale, matrix = 1, 8, 0x20, 0x40, 0x80
	for p := glyph[10:]; len(p) >= 4; {
		flags := binary.BigEndian.Uint16(p)
		f(int(binary.BigEndian.Uint16(p[2:])))
		size := 6
		if flags&words != 0 {
			size = 8
		}
		switch {
		case flags&scale != 0:
			size += 2
		case flags&xyScale != 0:
			size += 4
		case flags&matrix != 0:
			size += 8
		}
		if flags&more == 0 || len(p) < size {
			return
		}
		p = p[size:]
	}
}

// gvarOnly keeps the variations of the used glyphs.
func gvarOnly(gvar []byte, used []bool) ([]byte, error) {
	be := binary.BigEndian
	if int(be.Uint16(gvar[12:])) != len(used) {
		return nil, errors.New("a damaged font: its variations are of other glyphs")
	}
	o, err := newOffsets(gvar[20:], len(used), be.Uint16(gvar[14:])&1 != 0, gvar[be.Uint32(gvar[16:]):])
	if err != nil {
		return nil, err
	}
	data, table := o.only(used)
	shared := gvar[be.Uint32(gvar[8:]):][:2*int(be.Uint16(gvar[4:]))*int(be.Uint16(gvar[6:]))]
	out := bytes.Clone(gvar[:20])
	be.PutUint16(out[14:], 1)
	be.PutUint32(out[8:], uint32(20+len(table)))
	be.PutUint32(out[16:], uint32(20+len(table)+len(shared)))
	return slices.Concat(out, table, shared, data), nil
}

// metricsOnly clears the metrics of the glyphs that are not used, which
// then compress to nothing.
func metricsOnly(hmtx []byte, long int, used []bool) []byte {
	out := bytes.Clone(hmtx)
	for g, u := range used {
		if u || g == long-1 { // the last one is the advance of those after it
			continue
		}
		if g < long {
			clear(out[4*g : 4*g+4])
		} else if at := 4*long + 2*(g-long); at+2 <= len(out) {
			clear(out[at : at+2])
		}
	}
	return out
}

// cmap maps chars, sorted, in groups of format 12.
func cmap(chars []char) []byte {
	var groups []byte
	be := binary.BigEndian
	for i := 0; i < len(chars); {
		j := i + 1
		for j < len(chars) && chars[j].r == chars[j-1].r+1 && chars[j].g == chars[j-1].g+1 {
			j++
		}
		groups = be.AppendUint32(groups, uint32(chars[i].r))
		groups = be.AppendUint32(groups, uint32(chars[j-1].r))
		groups = be.AppendUint32(groups, chars[i].g)
		i = j
	}
	out := []byte{0, 0, 0, 1, 0, 3, 0, 10, 0, 0, 0, 12, 0, 12, 0, 0} // one table: Windows, UCS-4
	out = be.AppendUint32(out, uint32(16+len(groups)))
	out = be.AppendUint32(out, 0)
	out = be.AppendUint32(out, uint32(len(groups)/12))
	return append(out, groups...)
}

// sfnt writes the file of a TrueType font.
func sfnt(raw map[string][]byte) []byte {
	be := binary.BigEndian
	var tags []string
	for tag, b := range raw {
		if b != nil {
			tags = append(tags, tag)
		}
	}
	slices.Sort(tags)
	n, log := len(tags), 0
	for 2<<log <= n {
		log++
	}
	out := []byte{0, 1, 0, 0}
	for _, v := range []int{n, 16 << log, log, 16*n - 16<<log} {
		out = be.AppendUint16(out, uint16(v))
	}
	var body []byte
	for _, tag := range tags {
		b := raw[tag]
		out = append(out, tag...)
		out = be.AppendUint32(out, checksum(b))
		out = be.AppendUint32(out, uint32(12+16*n+len(body)))
		out = be.AppendUint32(out, uint32(len(b)))
		body = append(body, b...)
		for len(body)%4 != 0 {
			body = append(body, 0)
		}
	}
	return append(out, body...)
}

func checksum(b []byte) (sum uint32) {
	for len(b) >= 4 {
		sum += binary.BigEndian.Uint32(b)
		b = b[4:]
	}
	var last [4]byte
	copy(last[:], b)
	return sum + binary.BigEndian.Uint32(last[:])
}
