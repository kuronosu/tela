package core

import (
	"fmt"
	"image/color"
	"math"
	"slices"
	"unicode/utf8"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/semantics"
	"github.com/kuronosu/tela/internal/style"
	"github.com/kuronosu/tela/internal/text"
)

// Where the lines and the characters of a text are, for the accessibility
// bridges (ADR-376). A node gets it only in the trees of a window whose
// bridge is active (semState.access): a reference to the paragraph's
// geometry (text.Geometry, a snapshot that later layouts leave alone) and
// the matrix that paints it. The bridge computes lines from it when its AT
// asks, on its own goroutine. The matrix goes to where the node's bounds are
// measured from (accessplace.go).

// accessText is a platform.AccessTextSource: the bytes [off, end) of a
// layout's text, painted with m. A node's Text (or Value) is those bytes.
type accessText struct {
	g        *text.Geometry
	off, end int
	m        gfx.Affine
	str      string
	// lines are g's, set by Lines.
	lines []text.TextLine
}

func (a *accessText) Same(o platform.AccessTextSource) bool {
	b, ok := o.(*accessText)
	return ok && a.g == b.g && a.off == b.off && a.end == b.end && a.m == b.m
}

func (a *accessText) Lines() []platform.AccessLine {
	a.lines = a.g.Lines(a.off, a.end)
	out := make([]platform.AccessLine, len(a.lines))
	at := 0
	for i, ln := range a.lines {
		start := at
		at += utf8.RuneCountInString(a.str[ln.Start-a.off : ln.End-a.off])
		out[i] = platform.AccessLine{Start: start, End: at, Continued: ln.Continued, Rect: accessRect(a.m.TransformRect(ln.Rect))}
	}
	return out
}

func (a *accessText) Chars(i int) []platform.AccessChar {
	ln := a.lines[i]
	at := utf8.RuneCountInString(a.str[:ln.Start-a.off])
	chars := a.g.Chars(ln, nil)
	out := make([]platform.AccessChar, len(chars))
	for j, c := range chars {
		start := at
		at += utf8.RuneCountInString(a.str[c.Start-a.off : c.End-a.off])
		out[j] = platform.AccessChar{Start: start, End: at, Rect: accessRect(a.m.TransformRect(c.Rect))}
	}
	return out
}

// semAccess makes the semantics tree one for the accessibility bridge, or no
// longer (semState.access).
func (t *Tree) semAccess(on bool) {
	if s := &t.sem; s.access != on {
		s.access = on
		s.root, s.loose, s.window, s.windowOf = nil, nil, nil, nil // all of it again
	}
}

// semTextLayout returns the layout of text element el measured from the content
// of s, nil when it is not wanted or there is none.
func (t *Tree) semTextLayout(el *Element, s *Box) *platform.AccessTextLayout {
	p := el.paraBox
	if !t.sem.access || !t.semLaidOut(p) {
		return nil
	}
	off, end := int(el.paraOff), int(el.paraOff)+len(el.text)
	if end > len(p.para.text) || p.para.text[off:end] != el.text {
		return nil // as in textBounds
	}
	return platform.NewAccessTextLayout(&accessText{g: p.para.lay.Geometry(), off: off, end: end, m: t.transformMatrixIn(p, s, t.paraOriginIn(p, s)), str: el.text})
}

// semFieldLayout is semTextLayout for the text of field f.
func (t *Tree) semFieldLayout(f *field) *platform.AccessTextLayout {
	if !t.sem.access || !t.ownBox(f.el, false) || !t.inTree(f.bx) {
		return nil
	}
	lay := f.layout()
	if lay == nil || lay.NumLines() == 0 {
		return nil
	}
	s := lay.Text()
	return platform.NewAccessTextLayout(&accessText{g: lay.Geometry(), end: len(s), m: t.fieldTextMatrixIn(f, t.semScroller(f.bx)), str: s})
}

// semTextInherit is what the content of an element has from it that few
// elements change.
type semTextInherit struct {
	// lang is the language of the nearest node around that is not hidden
	// (the bridges get no hidden one).
	lang string
	// style is set with semState.access only.
	style platform.AccessTextStyle
}

// colorOver returns c over below.
func colorOver(c gfx.Color, below color.NRGBA) color.NRGBA {
	if c.A <= 0 {
		return below
	}
	b := gfx.RGBA8(below.R, below.G, below.B, below.A)
	k := float32(b.A * (1 - min(c.A, 1)))
	a := min(c.A, 1) + k
	mix := func(x, y float32) float32 { return (float32(x*min(c.A, 1)) + float32(y*k)) / a }
	return gfx.Color{R: mix(c.R, b.R), G: mix(c.G, b.G), B: mix(c.B, b.B), A: a}.NRGBA8()
}

// noSemText is what surrounds the root. Its address is always the same, as
// that of any value of semInherit.txt must be from one build to the next:
// an element built with another is built again.
var noSemText semTextInherit

// maxSemTexts bounds semState.txts, which keeps the styles that are gone.
const maxSemTexts = 1024

// semText returns what the content of bx inherits, around being that of its
// parent; shown reports that its node is not hidden.
func (t *Tree) semText(around *semTextInherit, bx *Box, shown bool) *semTextInherit {
	v := *around
	cs := semTextStyleOf(bx)
	if shown {
		v.lang = cs.Text.Language
	}
	if t.sem.access {
		ts := cs.TextStyle()
		v.style = platform.AccessTextStyle{
			Size:          cs.Text.FontSize,
			Weight:        int(math.Round(float64(cs.Text.FontWeight))),
			Italic:        cs.Text.FontStyle != text.StyleNormal,
			Underline:     cs.Text.Decoration.Lines&text.DecorationUnderline != 0,
			Strikethrough: cs.Text.Decoration.Lines&text.DecorationLineThrough != 0,
			Color:         cs.Text.Color.NRGBA8(),
			Background:    colorOver(cs.BackgroundColor, v.style.Background),
		}
		if f := t.fonts.StyleFace(&ts); f != nil {
			v.style.Family = f.Typeface().Family()
		}
	}
	if v == *around {
		return around
	}
	s := &t.sem
	if p := s.txts[v]; p != nil {
		return p
	}
	if s.txts == nil || len(s.txts) >= maxSemTexts {
		s.txts = make(map[semTextInherit]*semTextInherit)
	}
	p := new(semTextInherit) // not &v, which would put every v in the heap
	*p = v
	s.txts[v] = p
	return p
}

// semTextStyleOf returns the style the texts of bx have for semantics: the
// one its transition goes to, so that the frames of a hover change no node.
func semTextStyleOf(bx *Box) *style.ComputedStyle {
	if ba := bx.anim; ba != nil && ba.target != nil {
		return ba.target
	}
	return bx.cs
}

// textStyled reports whether a and b give texts different attributes.
func textStyled(a, b *style.ComputedStyle) bool {
	x, y := &a.Text, &b.Text
	return x.Color != y.Color || a.BackgroundColor != b.BackgroundColor || x.FontSize != y.FontSize || x.FontWeight != y.FontWeight ||
		x.FontStyle != y.FontStyle || x.FontStretch != y.FontStretch || x.Decoration.Lines != y.Decoration.Lines || !slices.Equal(x.FontFamily, y.FontFamily)
}

// accessSelection returns the static selection (textsel.go) as the bridges
// have it, zero when nothing is selected.
func (t *Tree) accessSelection() platform.AccessTextRange {
	s := &t.tsel
	if s.anchor.bx == nil || s.anchor == s.focus {
		return platform.AccessTextRange{}
	}
	r := platform.AccessTextRange{Anchor: t.accessPosition(s.anchor), Focus: t.accessPosition(s.focus)}
	if r.Anchor.Node == 0 || r.Focus.Node == 0 {
		return platform.AccessTextRange{}
	}
	return r
}

// selectAccessRange selects the text outside fields from r.Anchor to r.Focus,
// as a drag of the pointer would, or nothing when r is zero. An end that is not
// in text that can be selected (selectableBox: user-select none, inert), or in
// the selection root of the other (a dialog and the content under it), is an
// error and changes nothing.
func (t *Tree) selectAccessRange(r platform.AccessTextRange) error {
	if r == (platform.AccessTextRange{}) {
		t.clearSel()
		return nil
	}
	a, err := t.accessSelPos(r.Anchor)
	if err != nil {
		return err
	}
	f, err := t.accessSelPos(r.Focus)
	if err != nil {
		return err
	}
	root := t.selRoot(a.bx)
	if root == nil || t.selRoot(f.bx) != root {
		return fmt.Errorf("%w: a selection from text %d to %d, in another layer", ErrNoAction, r.Anchor.Node, r.Focus.Node)
	}
	if t.cmpPos(a, f) <= 0 {
		a, f = t.expandAll(a, f)
	} else {
		f, a = t.expandAll(f, a)
	}
	t.tsel.unit = selChar
	t.setSel(root, a, f)
	t.putPrimary()
	return nil
}

// accessSelPos is the reverse of accessPosition.
func (t *Tree) accessSelPos(p platform.AccessTextPosition) (selPos, error) {
	el := t.liveElement(semantics.NodeID(p.Node))
	if el == nil {
		return selPos{}, fmt.Errorf("%w: text %d", ErrNodeGone, p.Node)
	}
	bx := el.paraBox
	if el.kind != elemText || !t.semLaidOut(bx) || !selectableBox(bx) || int(el.paraOff)+len(el.text) > len(bx.para.lay.Text()) {
		return selPos{}, fmt.Errorf("%w: the text of node %d cannot be selected", ErrNoAction, p.Node)
	}
	return clampPos(selPos{bx, text.Cursor{Offset: int(el.paraOff) + byteOffset(el.text, p.Offset)}}), nil
}

// accessPosition returns the text node and the code point of p, zero when
// its text is gone.
func (t *Tree) accessPosition(p selPos) platform.AccessTextPosition {
	if !t.semLaidOut(p.bx) {
		return platform.AccessTextPosition{}
	}
	off := p.cur.Offset
	var found *Element
	var walk func(el *Element) bool
	walk = func(el *Element) bool {
		for _, c := range el.children {
			switch c.kind {
			case elemText:
				if c.paraBox == p.bx && c.text != "" && int(c.paraOff) <= off && off <= int(c.paraOff)+len(c.text) {
					found = c // the later one at a boundary
					if off < int(c.paraOff)+len(c.text) {
						return true
					}
				}
			case elemComponent:
				if walk(c) {
					return true
				}
			case elemPrimitive:
				if c.box.inPara == p.bx && walk(c) {
					return true
				}
			}
		}
		return false
	}
	walk(p.bx.owner)
	if found == nil {
		return platform.AccessTextPosition{}
	}
	return platform.AccessTextPosition{Node: platform.AccessID(t.semID(found)), Offset: runeOffset(found.text, off-int(found.paraOff))}
}
