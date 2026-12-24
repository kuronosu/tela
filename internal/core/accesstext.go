package core

import (
	"unicode/utf8"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/text"
)

// Where the lines and the characters of a text are, for the accessibility
// bridges (ADR-376). A node gets it only in the trees of a window whose
// bridge is active (semState.texts): a reference to the paragraph's
// geometry (text.Geometry, a snapshot that later layouts leave alone) and
// the matrix that paints it. The bridge computes lines from it when its AT
// asks, on its own goroutine.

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

// semTexts turns the layouts of texts in the semantics tree on or off, for
// the accessibility bridge.
func (t *Tree) semTexts(on bool) {
	if t.sem.texts != on {
		t.sem.texts = on
		t.semMark(t.root, semGeom) // all of it again
	}
}

// semTextLayout returns the layout of text element el, nil when it is not
// wanted or there is none.
func (t *Tree) semTextLayout(el *Element) *platform.AccessTextLayout {
	p := el.paraBox
	if !t.sem.texts || !semLaidOut(p) {
		return nil
	}
	off, end := int(el.paraOff), int(el.paraOff)+len(el.text)
	if end > len(p.para.text) || p.para.text[off:end] != el.text {
		return nil // as in textBounds
	}
	return platform.NewAccessTextLayout(&accessText{g: p.para.lay.Geometry(), off: off, end: end, m: t.paraTextMatrix(p), str: el.text})
}

// semFieldLayout is semTextLayout for the text of field f.
func (t *Tree) semFieldLayout(f *field) *platform.AccessTextLayout {
	if !t.sem.texts || !t.ownBox(f.el, false) || !t.inTree(f.bx) {
		return nil
	}
	lay := f.layout()
	if lay == nil || lay.NumLines() == 0 {
		return nil
	}
	s := lay.Text()
	return platform.NewAccessTextLayout(&accessText{g: lay.Geometry(), end: len(s), m: t.fieldTextMatrix(f), str: s})
}
