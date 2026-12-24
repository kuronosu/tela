package text

import (
	"unicode"

	"github.com/go-text/typesetting/language"
	"github.com/go-text/typesetting/segmenter"
)

// Run is a range of text that one face draws.
type Run struct {
	Start, End int // rune indices, End exclusive
	Face       *Face

	waiting bool // no face, but one that is still to come may draw it (remote.go)
}

// Itemize splits text[start:end] into runs that each use one face, for
// shaping. Font selection works per grapheme cluster (UAX #29, so emoji ZWJ
// sequences, flags, keycaps and skin tones are single clusters): a cluster
// takes the first face, in the Collection's fallback order, whose cmap has
// every character of the cluster other than variation selectors, joiners
// and emoji tags. When no face covers the whole cluster, the first face
// that has its first character is used, and failing that the first
// requested face (which then shows .notdef). Families are parsed as the
// walk reaches them: text that the first requested family draws never
// parses the others.
//
// Emoji presentation: a cluster with VS16 (U+FE0F), a character with
// Emoji_Presentation, a ZWJ sequence or a skin tone modifier tries the
// emoji families first; a cluster with VS15 (U+FE0E) tries every other
// family before the color ones. So "❤" (U+2764, text by default) uses a
// text font when one has the character and "❤️" uses the emoji font.
//
// With system fonts enabled (Collection.EnableSystemFonts), a cluster that
// none of those families covers is looked up among the installed fonts,
// after every other family, so the registered fonts still draw everything
// they can.
//
// Clusters of one control, line or paragraph separator or default
// ignorable character keep the face of the preceding cluster. Spaces
// resolve like any other character, so a space between two Arabic words
// takes the first requested family that has it (Inter, say), as in
// browsers: Blink shapes with the first available font and falls back only
// for the characters it lacks.
//
// script is the script of the text (from itemization); it chooses the
// per-script fallback for clusters whose characters are all Common or
// Inherited. Runs are appended to out. size is the font size in CSS pixels
// (optical size). The text slice is not retained. A run's Face is nil only
// when the collection has no font at all (see SetNoFontHandler): the whole
// range is then one run.
//
// The API takes runes rather than a go-text shaping.Fontmap because
// Fontmap resolves one rune at a time and cannot see variation selectors
// or emoji sequences; T4 can feed the runs to go-text's shaper with
// Face.ShapingFace.
func (c *Collection) Itemize(text []rune, start, end int, q Query, size float32, script language.Script, out []Run) []Run {
	if start < 0 {
		start = 0
	}
	if end > len(text) {
		end = len(text)
	}
	if start >= end {
		return out
	}
	return c.candidates(q, size).itemize(text, start, end, nil, script, nil, out)
}

// itemize is Itemize for 0 <= start < end <= len(text) with the query's
// candidates already resolved. segs, when not nil, holds the seg* flags of
// the whole text (segmentText), whose grapheme boundaries are reused
// instead of segmenting text[start:end] again: Layout.shape itemizes every
// item of one text, and a forced break ends an item, so a text of many
// lines has at least one item per line.
//
// The clusters are the same either way when start is a grapheme boundary
// of the whole text: UAX #29 then decides each boundary inside the item
// from the characters from start up to the one after the boundary (the
// context that GB9c, GB11 and GB12/13 carry never runs through a
// boundary). An item that starts inside a cluster of the whole text (a
// style change between a character and its mark, say) is segmented on its
// own, as Itemize does.
func (cs *candidates) itemize(text []rune, start, end int, segs []uint8, script language.Script, scope *paraScope, out []Run) []Run {
	var cur *Face
	started, waits := false, false
	runStart := start
	// The face of the first requested family, once an ASCII character has
	// taken it: the next ones it covers take it too, without the rest of
	// resolve (their presentation is always the default one).
	var first *Face
	add := func(c0, c1 int) {
		cluster := text[c0:c1]
		f, w := cur, waits
		if cur == nil || !keepsFace(cluster) {
			ascii := len(cluster) == 1 && cluster[0] <= '~' && len(cs.primary) > 0 && !cs.primary[0].lacks(cluster)
			if ascii && first != nil && covers(first, cluster) {
				f, w = first, false
			} else if f, w = cs.resolve(cluster, script, scope); ascii && f != nil && cs.primary[0].get(cs) == f {
				first = f
			}
		}
		if !started || f != cur || w != waits {
			if started {
				out = append(out, Run{runStart, c0, cur, waits})
			}
			cur, waits, runStart, started = f, w, c0, true
		}
	}
	if segs != nil && segs[start]&segGrapheme != 0 {
		c0 := start
		for c1 := start + 1; c1 <= end; c1++ {
			if c1 == end || segs[c1]&segGrapheme != 0 {
				add(c0, c1)
				c0 = c1
			}
		}
	} else {
		var seg segmenter.Segmenter
		seg.Init(text[start:end])
		it := seg.GraphemeIterator()
		for it.Next() {
			g := it.Grapheme()
			c0 := start + g.Offset
			add(c0, c0+len(g.Text))
		}
	}
	if started {
		out = append(out, Run{runStart, end, cur, waits})
	}
	return out
}

// keepsFace reports whether a one-character cluster that does not need a
// glyph of its own stays with the current face.
func keepsFace(cluster []rune) bool {
	if len(cluster) != 1 {
		return false
	}
	r := cluster[0]
	return unicode.IsControl(r) || r == '\u2028' || r == '\u2029' || isIgnorable(r)
}

// isIgnorable reports the characters that never need a glyph of their own:
// variation selectors, joiners, emoji tags and other format characters
// that fonts commonly lack.
func isIgnorable(r rune) bool {
	switch {
	case r >= 0xFE00 && r <= 0xFE0F, r >= 0xE0100 && r <= 0xE01EF: // variation selectors
		return true
	case r == 0x200C, r == 0x200D, r == 0x200B, r == 0x2060, r == 0xFEFF, r == 0x034F: // ZWNJ, ZWJ, ZWSP, WJ, BOM, CGJ
		return true
	case r == softHyphen: // HarfBuzz hides it; the hyphen at a break is shaped apart (hyphenFor)
		return true
	case r >= 0x200E && r <= 0x200F, r >= 0x202A && r <= 0x202E, r >= 0x2066 && r <= 0x2069: // bidi controls
		return true
	case r >= 0xE0000 && r <= 0xE007F: // tags
		return true
	}
	return false
}

// presentation is the emoji presentation of a cluster.
type presentation uint8

const (
	presDefault presentation = iota // text
	presEmoji
	presText // explicit VS15
)

func clusterPresentation(cluster []rune) presentation {
	hasZWJ := false
	for _, r := range cluster {
		switch r {
		case 0xFE0F:
			return presEmoji
		case 0xFE0E:
			return presText
		case 0x200D:
			hasZWJ = true
		}
	}
	first := cluster[0]
	switch {
	case unicode.Is(emojiPresentation, first):
		return presEmoji
	case hasZWJ && unicode.Is(emojiProperty, first):
		return presEmoji
	case len(cluster) > 1 && unicode.Is(emojiModifierBase, first) && cluster[1] >= 0x1F3FB && cluster[1] <= 0x1F3FF:
		return presEmoji
	}
	return presDefault
}

// clusterScript returns the script of the first character of the cluster
// that is not Common or Inherited, or def.
func clusterScript(cluster []rune, def language.Script) language.Script {
	for _, r := range cluster {
		if s := language.LookupScript(r); s != language.Common && s != language.Inherited && s != language.Unknown {
			return s
		}
	}
	return def
}

// covers reports whether f has every character of the cluster that needs
// a glyph. A last resort font covers nothing: its boxes only come after
// every other font (the last tries of resolve).
func covers(f *Face, cluster []rune) bool {
	if f.tf.lastResort {
		return false
	}
	any := false
	for _, r := range cluster {
		if isIgnorable(r) {
			continue
		}
		if !f.HasRune(r) {
			return false
		}
		any = true
	}
	return any
}

// resolve picks the face of one cluster, or nil when the collection has no
// font at all, or none yet: waiting then says that a font that may draw the
// cluster is still to come.
func (cs *candidates) resolve(cluster []rune, script language.Script, scope *paraScope) (face *Face, waiting bool) {
	pres := clusterPresentation(cluster)
	sc := clusterScript(cluster, script)

	// try walks the fallback order: the emoji families for emoji
	// presentation, the requested families, the script's, then every other
	// registered family. Each list is resolved, and each family parsed,
	// only when the walk reaches it.
	try := func(ok func(*Face) bool) *Face {
		accept := ok
		if pres == presText {
			accept = func(f *Face) bool { return !f.tf.IsColor() && ok(f) }
		}
		if pres == presEmoji {
			if f := cs.first(cs.emojiSlots(), cluster, &waiting, accept); f != nil {
				return f
			}
		}
		if f := cs.first(cs.primary, cluster, &waiting, accept); f != nil {
			return f
		}
		if f := cs.first(cs.scriptSlots(sc), cluster, &waiting, accept); f != nil {
			return f
		}
		return cs.first(cs.rest, cluster, &waiting, accept)
	}
	if f := try(func(f *Face) bool { return covers(f, cluster) }); f != nil {
		return f, false
	}
	// The registered fonts cannot draw the cluster: the system fonts, when
	// enabled, come last (sysfonts.go).
	if f := cs.system(cluster, sc, pres == presText, scope); f != nil {
		return f, false
	}
	if pres == presText {
		// No text font has it: a color font is better than nothing.
		pres = presDefault
		if f := try(func(f *Face) bool { return covers(f, cluster) }); f != nil {
			return f, false
		}
	}
	if waiting {
		return nil, true
	}
	first := cluster[0]
	if f := try(func(f *Face) bool { return f.HasRune(first) }); f != nil {
		return f, false
	}
	if f := try(func(*Face) bool { return true }); f != nil {
		return f, false
	}
	face = cs.defaultFace()
	return face, face == nil && cs.defWait
}
