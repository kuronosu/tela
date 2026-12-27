package core

import (
	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/text"
)

// The focused text field, for the keyboards of phones, which move the
// selection and ask where the text is.

var _ platform.TextFieldHandler = (*Host)(nil)

// SelectText implements platform.TextFieldHandler.
func (h *Host) SelectText(w platform.Window, anchor, cursor int) {
	v := h.viewOf(w)
	if v == nil || h.cut(v, false, h.backend.Now()) || v.tree.pickSwallows() {
		return
	}
	t := v.tree
	f := t.focusedField()
	if f == nil || f.ed.Composing() {
		return
	}
	was := f.ed.Selection()
	r := f.ed.Select(anchor, cursor)
	if now := f.ed.Selection(); now.Anchor.Offset != was.Anchor.Offset || now.Focus.Offset != was.Focus.Offset {
		t.touchOff() // the keyboard has it now
	}
	t.caretReset(f)
	t.fieldChanged(f, r)
	t.fieldSelect(f, true)
	h.syncTextInput(v)
	h.armTimer()
	h.commitPaused()
	h.syncAccess()
}

// shownField returns the focused text field of window w and its layout, nil
// for one that hides its text.
func (h *Host) shownField(w platform.Window) (*field, *text.Layout) {
	v := h.viewOf(w)
	if v == nil {
		return nil, nil
	}
	f := v.tree.focusedField()
	if f == nil || f.typ == fieldPassword || f.bx.pcs == nil || !v.tree.inTree(f.bx) {
		return nil, nil
	}
	return f, f.layout()
}

// TextRect implements platform.TextFieldHandler.
func (h *Host) TextRect(w platform.Window, start, end int) (platform.Rect, bool) {
	f, lay := h.shownField(w)
	if lay == nil {
		return platform.Rect{}, false
	}
	n := len(f.ed.Display())
	at := func(o int) text.Cursor { return text.Cursor{Offset: min(max(o, 0), n)} }
	c := lay.Caret(at(start))
	r := gfx.Rect{X0: c.X, Y0: c.Top, X1: c.X, Y1: c.Top + c.Height}
	if start < end {
		if rs := lay.SelectionRects(text.NewSelection(at(start), at(end)), nil); len(rs) > 0 {
			r = rs[0]
		}
	}
	r = f.t.fieldToWindow(f, r)
	return platform.Rect{X: r.X0, Y: r.Y0, W: max(r.Width(), 0), H: max(r.Height(), 0)}, true
}

// TextAt implements platform.TextFieldHandler.
func (h *Host) TextAt(w platform.Window, p platform.Point) (int, bool) {
	f, lay := h.shownField(w)
	if lay == nil {
		return 0, false
	}
	pt := f.t.fieldPoint(f, gfx.Point{X: p.X, Y: p.Y})
	return lay.HitTest(pt.X, pt.Y).Offset, true
}
