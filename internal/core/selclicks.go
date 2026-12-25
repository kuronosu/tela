package core

import (
	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/text"
	"github.com/kuronosu/tela/internal/text/edit"
)

// What the other buttons do to a selection, as in Chromium:
//
//   - A context click under the Mac flavor selects the word under the
//     pointer, or the text of its link, before its contextmenu event, unless
//     it is on the selection (SelectionController::
//     UpdateSelectionForContextMenuEvent; a field's caret under the press
//     stays, so that a menu's Paste pastes there).
//   - Under the Linux flavor, where the clipboard has a primary selection
//     (platform.PrimarySelection), the selection a user makes is put on it
//     when the button is released or the key pressed, except a password's; an
//     empty one leaves what it holds. A middle press in a text field puts its
//     caret there and the release pastes the primary selection.

// contextPress notes, at a press that may be a Mac context click, whether it
// is on the caret of the field target.
func (t *Tree) contextPress(ps *pointerState, target *Element) {
	ps.onCaret = false
	f := textField(target)
	if t.flavor != platform.FlavorMac || f == nil || !f.alive() || t.foc.el != target || !f.ed.Selection().IsCollapsed() {
		return
	}
	if lay := f.layout(); lay != nil {
		pt := t.fieldPoint(f, ps.pos)
		ps.onCaret = lay.HitTest(pt.X, pt.Y).Offset == f.ed.Selection().Focus.Offset
	}
}

// contextSelect is the selection of a context click of ps on target.
func (t *Tree) contextSelect(ps *pointerState, target *Element) {
	if t.flavor != platform.FlavorMac || ps.key.kind == platform.PointerTouch || ps.onCaret {
		return
	}
	if f := textField(target); f != nil {
		t.fieldContextSelect(ps, f)
		return
	}
	if ps.noSelect || !t.pointerHitAt(ps).text || t.onSel(ps.pos) {
		return
	}
	bx := t.geomBox(target)
	if ok, _ := canStartSel(target); !ok || bx == nil {
		return
	}
	root := t.selRoot(bx)
	if root == nil {
		return
	}
	var a, b selPos
	ok := false
	if link := linkAt(target); link != nil {
		a, b, ok = t.elementRange(link)
	} else if pos, found := t.posAtPointer(root, ps); found {
		a, b = t.unitAt(selWord, pos, ps.pos)
		ok = true
	}
	if !ok {
		return
	}
	t.mouseFocus(target)
	s := &t.tsel
	s.unit = selWord
	s.ustart, s.uend = t.expandAll(a, b)
	t.setSel(root, s.ustart, s.uend)
	t.flushDiscrete()
}

func (t *Tree) fieldContextSelect(ps *pointerState, f *field) {
	if !f.alive() || outermostDisabled(f.el) != nil {
		return
	}
	if s, e, _ := f.ed.SelectionRange(); t.foc.el == f.el && t.inSelection(f, ps.pos, s, e) {
		return
	}
	if !t.fieldTake(f) {
		return
	}
	pt := t.fieldPoint(f, ps.pos)
	r := f.ed.Do(edit.Command{Kind: edit.SelectWordAt, X: pt.X, Y: pt.Y}, f.layout())
	t.caretReset(f)
	t.fieldChangedBy(f, r, false)
	t.fieldSelect(f, true)
}

// fieldTake gives the focus to f and ends its composition, for a press that
// is not the primary button's, and reports whether f can take a command that
// needs its layout.
func (t *Tree) fieldTake(f *field) bool {
	t.mouseFocus(f.el)
	t.flushDiscrete()
	if !f.alive() || t.foc.el != f.el {
		return false
	}
	if f.ed.Composing() {
		t.finishComposition(f)
		t.ime.reset = true
	}
	return f.alive() && f.layout() != nil
}

// primary returns the primary selection, nil where there is none.
func (t *Tree) primary() platform.PrimarySelection {
	if t.flavor != platform.FlavorLinux {
		return nil
	}
	p, _ := t.clip.(platform.PrimarySelection)
	return p
}

// putPrimary puts the static selection on the primary selection.
func (t *Tree) putPrimary() {
	if p := t.primary(); p != nil {
		if s := t.selectedText(); s != "" {
			_ = p.WritePrimary(s) // a compositor without one: as before
		}
	}
}

// putFieldPrimary puts the selection of f on the primary selection.
func (t *Tree) putFieldPrimary(f *field) {
	p := t.primary()
	if p == nil || f.ed.Options().Password {
		return
	}
	if s, e, _ := f.ed.SelectionRange(); s < e {
		_ = p.WritePrimary(f.ed.Value()[s:e])
	}
}

// primaryPress puts the caret of the text field target under the middle press
// of ps, whose release pastes there.
func (t *Tree) primaryPress(ps *pointerState, target *Element, prevented bool) {
	ps.pasteIn = nil
	f := textField(target)
	if f == nil || prevented || ps.key.kind != platform.PointerMouse || t.primary() == nil || outermostDisabled(target) != nil {
		return
	}
	if t.fieldTake(f) {
		t.fieldClickAt(f, ps.pos, false)
		ps.pasteIn = f
	}
}

// primaryRelease pastes the primary selection in the field of the press.
func (t *Tree) primaryRelease(ps *pointerState, prevented bool) {
	f := ps.pasteIn
	ps.pasteIn = nil
	p := t.primary()
	if f == nil || prevented || p == nil || f.readOnly() {
		return
	}
	p.ReadPrimary(func(s string, err error) { t.fieldPasted(f, s, err) })
}

// elementRange returns the first and last positions of the text of el, and
// whether it has any.
func (t *Tree) elementRange(el *Element) (a, b selPos, ok bool) {
	if pb := el.box.inPara; pb != nil && paraBox(pb) {
		// An inline element: its text in its paragraph.
		i := pb.para.inlineIndex(el)
		if i < 0 || i >= len(pb.para.inlines) {
			return selPos{}, selPos{}, false
		}
		in := pb.para.inlines[i]
		lay := pb.para.lay
		return selPos{pb, lay.SnapCursor(text.Cursor{Offset: in.Start, Affinity: text.Upstream})},
			selPos{pb, lay.SnapCursor(text.Cursor{Offset: in.End, Affinity: text.Downstream})}, true
	}
	if bx := t.geomBox(el); bx != nil {
		return t.selBounds(bx)
	}
	return selPos{}, selPos{}, false
}
