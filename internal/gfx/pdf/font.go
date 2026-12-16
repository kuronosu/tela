package pdf

import (
	"encoding/binary"
	"fmt"
	"hash/fnv"
	"math"
	"strings"
	"unicode/utf16"

	"github.com/kuronosu/tela/internal/gfx"
)

// font is a PDF font of a gfx.Font: a Type0 font with Identity-H encoding
// over a CIDFontType2 whose TrueType program the Writer builds, at Close,
// from the outlines of the glyphs the pages used. A CID is a glyph that
// shows certain characters (none: a mark, or a glyph after the first of a
// cluster) at a certain width. CIDs are given in the order of first use
// (CID 0 is .notdef) and are the glyph indices of the program (CIDToGIDMap
// /Identity). Color glyphs and glyphs without an
// outline are empty in the program: their text is shown invisibly. A font
// that runs out of CIDs continues in next.
type font struct {
	src        gfx.Font
	num        int // the Type0 object; 0 until a stream refers to it
	gids       []gfx.GlyphID
	empty      []bool
	widths     []int32 // in 1/1000 em
	cids       map[cidKey]uint16
	byGlyph    map[gfx.GlyphID]uint16 // the first CID of each glyph
	uni        []string               // the characters of the CIDs, from 1
	restricted bool                   // the font does not allow embedding
	info       sfntInfo
	next       *font
}

// cidKey is what a CID stands for; width is in 1/1000 em.
type cidKey struct {
	glyph gfx.GlyphID
	text  string
	width int32
}

func newFont(src gfx.Font) *font {
	return &font{src: src, cids: map[cidKey]uint16{}, byGlyph: map[gfx.GlyphID]uint16{}}
}

// fontFor returns the PDF font of src.
func (w *Writer) fontFor(src gfx.Font) *font {
	if f, ok := w.fontOf[src.FontKey()]; ok {
		return f
	}
	f := newFont(src)
	if fs, ok := src.(gfx.FontSource); ok {
		if data, index, _ := fs.FontSource(); data != nil {
			f.info = parseSfnt(data, index)
		}
	}
	// OS/2 fsType: restricted license embedding (bit 1 without the
	// editable or preview bits), or bitmap embedding only (bit 9).
	t := f.info.fsType
	f.restricted = (t&0x0002 != 0 && t&0x000C == 0) || t&0x0200 != 0
	w.fontOf[src.FontKey()] = f
	return f
}

// maxCIDs is the number of glyphs one PDF font holds (CID 0 is .notdef).
const maxCIDs = 0xFFFE

// cidFor returns the font of the chain and the CID of glyph g showing the
// characters s, as wide as width (em), assigning one at its first use. With
// anyText the characters do not matter.
func (f *font) cidFor(src gfx.Font, g gfx.GlyphID, s string, width float32, color, anyText bool) (*font, uint16) {
	key := cidKey{g, s, int32(math.Round(float64(width) * 1000))}
	last := f
	for h := f; h != nil; h = h.next {
		if c, ok := h.cids[key]; ok {
			return h, c
		}
		if c, ok := h.byGlyph[g]; ok && anyText {
			return h, c
		}
		last = h
	}
	if len(last.gids) >= maxCIDs {
		last.next = newFont(src)
		last = last.next
		last.restricted, last.info = f.restricted, f.info
	}
	c := uint16(len(last.gids) + 1)
	last.gids = append(last.gids, g)
	last.empty = append(last.empty, color)
	last.widths = append(last.widths, key.width)
	last.uni = append(last.uni, s)
	last.cids[key] = c
	if _, ok := last.byGlyph[g]; !ok {
		last.byGlyph[g] = c
	}
	return last, c
}

// advanceOf returns the advance of glyph g in em: the font's own, or the
// right edge of the glyph's bounds for a font that does not say.
func advanceOf(src gfx.Font, g gfx.GlyphID) float32 {
	adv := float32(0)
	if fs, ok := src.(gfx.FontSource); ok {
		adv = fs.Advance(g)
	} else if b := src.GlyphBounds(g); !b.Empty() {
		adv = b.X1
	}
	if !(adv >= 0) || adv > 30 {
		adv = 0
	}
	return adv
}

func (f *font) width(cid uint16) int32 {
	if cid == 0 || int(cid) > len(f.widths) {
		return 0
	}
	return f.widths[cid-1]
}

// ref returns the object number of the Type0 font, reserving it and
// putting the font in the document at its first use.
func (f *font) ref(w *Writer) int {
	if f.num == 0 {
		f.num = w.o.alloc()
		w.fonts = append(w.fonts, f)
	}
	return f.num
}

// write writes the font's objects.
func (f *font) write(w *Writer) {
	if f.num == 0 {
		return
	}
	paths := make([]gfx.Path, len(f.gids))
	for k, g := range f.gids {
		if f.empty[k] || f.restricted {
			continue
		}
		if p, ok := f.src.GlyphOutline(g); ok {
			paths[k] = p
		}
	}
	upem := f.info.upem
	if upem < 16 || upem > 16384 {
		upem = 2048
	}
	tt := buildTrueType(paths, f.widths, upem, f.info)

	name := psName(f.src.FontName())
	h := fnv.New64a()
	h.Write([]byte(name))
	for _, g := range f.gids {
		h.Write(binary.BigEndian.AppendUint32(nil, uint32(g)))
	}
	sum := h.Sum64()
	tag := make([]byte, 6)
	for i := range tag {
		tag[i] = 'A' + byte(sum%26)
		sum /= 26
	}
	base := string(tag) + "+" + name

	cid, desc, uni := w.o.alloc(), w.o.alloc(), w.o.alloc()
	var d []byte
	d = append(d, "<</Type/Font/Subtype/Type0/BaseFont"...)
	d = appendName(d, base)
	d = fmt.Appendf(d, "/Encoding/Identity-H/DescendantFonts[%d 0 R]/ToUnicode %d 0 R>>", cid, uni)
	w.o.obj(f.num, d)

	d = append(d[:0], "<</Type/Font/Subtype/CIDFontType2/BaseFont"...)
	d = appendName(d, base)
	d = fmt.Appendf(d, "/CIDSystemInfo<</Registry(Adobe)/Ordering(Identity)/Supplement 0>>/FontDescriptor %d 0 R/DW 0/W[1[", desc)
	for k, wd := range f.widths {
		if k > 0 {
			d = append(d, ' ')
		}
		d = fmt.Appendf(d, "%d", wd)
	}
	d = append(d, "]]/CIDToGIDMap/Identity>>"...)
	w.o.obj(cid, d)

	k := 1000 / float64(upem)
	asc, dsc := float64(tt.yMax)*k, float64(tt.yMin)*k
	capH := asc
	if f.info.ok {
		fu := 1000 / float64(f.info.upem)
		asc, dsc = float64(f.info.ascent)*fu, float64(f.info.descent)*fu
		capH = asc
		if f.info.capHeight > 0 {
			capH = float64(f.info.capHeight) * fu
		}
	}
	d = append(d[:0], "<</Type/FontDescriptor/FontName"...)
	d = appendName(d, base)
	d = append(d, "/Flags 4/FontBBox["...)
	d = appendNums(d, math.Round(float64(tt.xMin)*k), math.Round(float64(tt.yMin)*k), math.Round(float64(tt.xMax)*k), math.Round(float64(tt.yMax)*k))
	d = append(d, "]/ItalicAngle 0/Ascent "...)
	d = appendNum(d, math.Round(asc))
	d = append(d, "/Descent "...)
	d = appendNum(d, math.Round(dsc))
	d = append(d, "/CapHeight "...)
	d = appendNum(d, math.Round(capH))
	d = append(d, "/StemV 80"...)
	if !f.restricted {
		file := w.o.alloc()
		w.o.stream(file, fmt.Appendf(nil, "/Length1 %d", len(tt.data)), tt.data, false)
		d = fmt.Appendf(d, "/FontFile2 %d 0 R", file)
	}
	d = append(d, ">>"...)
	w.o.obj(desc, d)

	w.o.stream(uni, nil, toUnicode(f.uni), false)
}

// psName makes a PostScript name of a font name: letters, digits and
// hyphens, at most 63 bytes.
func psName(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-':
			b.WriteRune(r)
		case r == ' ' || r == '_':
			b.WriteByte('-')
		}
	}
	n := strings.Trim(b.String(), "-")
	for strings.Contains(n, "--") {
		n = strings.ReplaceAll(n, "--", "-")
	}
	if n == "" {
		n = "Font"
	}
	if len(n) > 63 {
		n = n[:63]
	}
	return n
}

// toUnicode returns the ToUnicode CMap of the CIDs from 1, whose characters
// uni holds.
func toUnicode(uni []string) []byte {
	var b []byte
	b = append(b, "/CIDInit/ProcSet findresource begin\n12 dict begin\nbegincmap\n/CIDSystemInfo<</Registry(Adobe)/Ordering(UCS)/Supplement 0>>def\n/CMapName/Adobe-Identity-UCS def\n/CMapType 2 def\n1 begincodespacerange\n<0000><FFFF>\nendcodespacerange\n"...)
	var entries []uint16
	for i, s := range uni {
		if s != "" {
			entries = append(entries, uint16(i+1))
		}
	}
	for len(entries) > 0 {
		k := min(len(entries), 100)
		b = fmt.Appendf(b, "%d beginbfchar\n", k)
		for _, c := range entries[:k] {
			b = fmt.Appendf(b, "<%04X><", c)
			for _, r := range uni[c-1] {
				if !validRune(r) {
					r = 0xFFFD
				}
				for _, u := range utf16.AppendRune(nil, r) {
					b = fmt.Appendf(b, "%04X", u)
				}
			}
			b = append(b, ">\n"...)
		}
		b = append(b, "endbfchar\n"...)
		entries = entries[k:]
	}
	b = append(b, "endcmap\nCMapName currentdict/CMap defineresource pop\nend\nend\n"...)
	return b
}

// sfntInfo is what the Writer reads from a font file: units per em, the
// PostScript name, the embedding permissions, the ascent, descent and cap
// height.
type sfntInfo struct {
	ok                         bool
	upem                       int
	psName                     string
	fsType                     uint16
	ascent, descent, capHeight int16
}

// parseSfnt reads sfntInfo from the index-th font of a TrueType or
// OpenType file or collection. Anything it cannot read is left zero.
func parseSfnt(data []byte, index int) (info sfntInfo) {
	u16 := func(b []byte, off int) (uint16, bool) {
		if off < 0 || off+2 > len(b) {
			return 0, false
		}
		return binary.BigEndian.Uint16(b[off:]), true
	}
	u32 := func(b []byte, off int) (uint32, bool) {
		if off < 0 || off+4 > len(b) {
			return 0, false
		}
		return binary.BigEndian.Uint32(b[off:]), true
	}
	start := 0
	if tag, _ := u32(data, 0); tag == 0x74746366 { // 'ttcf'
		n, _ := u32(data, 8)
		if index < 0 || uint32(index) >= n {
			return info
		}
		o, ok := u32(data, 12+4*index)
		if !ok {
			return info
		}
		start = int(o)
	}
	nt, ok := u16(data, start+4)
	if !ok {
		return info
	}
	table := func(tag string) []byte {
		want := binary.BigEndian.Uint32([]byte(tag))
		for i := 0; i < int(nt); i++ {
			r := start + 12 + 16*i
			t, ok := u32(data, r)
			if !ok {
				return nil
			}
			if t != want {
				continue
			}
			off, _ := u32(data, r+8)
			n, _ := u32(data, r+12)
			if uint64(off)+uint64(n) > uint64(len(data)) {
				return nil
			}
			return data[off : off+n]
		}
		return nil
	}
	head := table("head")
	upem, ok := u16(head, 18)
	if !ok || upem < 16 || upem > 16384 {
		return info
	}
	info.upem = int(upem)
	hhea := table("hhea")
	a, ok1 := u16(hhea, 4)
	d, ok2 := u16(hhea, 6)
	if !ok1 || !ok2 {
		return info
	}
	info.ascent, info.descent = int16(a), int16(d)
	if os2 := table("OS/2"); os2 != nil {
		info.fsType, _ = u16(os2, 8)
		if v, _ := u16(os2, 0); v >= 2 {
			c, _ := u16(os2, 88)
			info.capHeight = int16(c)
		}
	}
	if name := table("name"); name != nil {
		count, _ := u16(name, 2)
		so, _ := u16(name, 4)
		for i := 0; i < int(count); i++ {
			r := 6 + 12*i
			pid, _ := u16(name, r)
			nid, _ := u16(name, r+6)
			ln, _ := u16(name, r+8)
			off, ok := u16(name, r+10)
			if !ok || nid != 6 {
				continue
			}
			s0 := int(so) + int(off)
			if s0+int(ln) > len(name) {
				continue
			}
			raw := name[s0 : s0+int(ln)]
			switch pid {
			case 3, 0:
				var us []uint16
				for k := 0; k+1 < len(raw); k += 2 {
					us = append(us, binary.BigEndian.Uint16(raw[k:]))
				}
				info.psName = string(utf16.Decode(us))
			case 1:
				info.psName = string(raw)
			}
			if info.psName != "" {
				break
			}
		}
	}
	info.ok = true
	return info
}
