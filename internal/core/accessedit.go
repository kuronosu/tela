package core

import (
	"fmt"
	"unicode/utf8"

	"github.com/kuronosu/tela/internal/semantics"
	"github.com/kuronosu/tela/internal/text/edit"
)

// The clipboard and selection actions of an assistive technology (contract
// v24, ADR-387).

// clipboardActions are the actions of EditTextNode.
const clipboardActions = semantics.ActionCut | semantics.ActionCopy | semantics.ActionPaste | semantics.ActionDelete | semantics.ActionSelectAll

// semClipboardActions returns the actions of EditTextNode that field f,
// whose node exposes its text, supports.
func semClipboardActions(f *field, disabled bool) semantics.Action {
	if disabled {
		return 0
	}
	a := semantics.ActionSelectAll
	if f.typ != fieldPassword {
		a |= semantics.ActionCopy
	}
	if !f.props().readOnly {
		a |= semantics.ActionPaste | semantics.ActionDelete
		if f.typ != fieldPassword {
			a |= semantics.ActionCut
		}
	}
	return a
}

// EditTextNode runs one of the clipboard actions (ActionCut, ActionCopy,
// ActionPaste, ActionDelete or ActionSelectAll) on the text field of node id
// as its key does: OnBeforeInput, which can cancel it, then the edit and
// OnChange. It acts on sel, in code points of the node's Value, or on the
// field's own selection when sel is nil: paste replaces it, and the others do
// nothing when it is empty. Cut, paste and delete take the focus, as FillNode
// does; copy and select all leave it and copy leaves the selection. Nothing
// happens during an IME composition. An action the field does not have (cut on
// a read-only field, copy on a password) gives ErrNoAction, a disabled field
// ErrNodeDisabled.
//
// On the root's node ActionCopy copies the text selected in the window
// outside fields (SelectedText).
func (t *Tree) EditTextNode(id semantics.NodeID, a semantics.Action, sel *semantics.TextSelection) error {
	if a == semantics.ActionCopy && t.root != nil && t.liveElement(id) == t.root {
		if s := t.selectedText(); s != "" {
			t.writeClipboard(s)
		}
		return nil
	}
	el, err := t.actionElement(id)
	if err != nil {
		return err
	}
	f := textField(el)
	if role, _ := t.semRole(el); f == nil || !fieldTextRole(role) {
		return fmt.Errorf("%w: %s is not a text field", ErrNoAction, t.describe(el))
	}
	switch {
	case semDisabled(el):
		return fmt.Errorf("%w: %s", ErrNodeDisabled, t.describe(el))
	case semClipboardActions(f, false)&a == 0:
		return fmt.Errorf("%w: %s", ErrNoAction, t.describe(el))
	case f.ed.Composing():
		return nil
	}
	switch a {
	case semantics.ActionSelectAll:
		t.selectInField(f, 0, utf8.RuneCountInString(f.ed.Display()))
		return nil
	case semantics.ActionCopy:
		s, e, _ := f.ed.SelectionRange()
		if sel != nil {
			s, e = f.valueOffset(sel.Anchor), f.valueOffset(sel.Focus)
		}
		if s, e = min(s, e), max(s, e); s < e {
			t.writeClipboard(f.ed.Value()[s:e])
		}
		return nil
	}
	if t.foc.el != el {
		t.focusElement(el)
		if t.foc.el != el {
			return fmt.Errorf("%w: %s", ErrNotFocusable, t.describe(el))
		}
	}
	if !f.alive() {
		return fmt.Errorf("%w: %s", ErrNodeGone, t.describe(el))
	}
	if sel != nil {
		t.selectInField(f, sel.Anchor, sel.Focus)
	}
	switch s, e, _ := f.ed.SelectionRange(); {
	case a == semantics.ActionPaste:
		t.fieldPaste(f)
	case s == e:
	case a == semantics.ActionCut:
		t.fieldDo(f, edit.Command{Kind: edit.Cut})
	default:
		t.fieldDo(f, edit.Command{Kind: edit.DeleteBackward})
	}
	return nil
}

// valueOffset returns the byte offset in f's value of offset i, in code
// points of what it shows.
func (f *field) valueOffset(i int) int {
	return f.ed.DisplayToValue(byteOffset(f.ed.Display(), i))
}

// OnSelectItems lets an assistive technology select without activating
// (SelectNode): the item of a collection takes ActionSelect,
// ActionAddToSelection and ActionRemoveFromSelection, the element that holds
// the items ActionSelectAll and ActionClearSelection. can are the ones that
// it has now, and fn performs one, reported as the user's. For package aria;
// it is not exposed by tela or h.
func OnSelectItems(can semantics.Action, fn func(a semantics.Action)) Prop {
	return ariaWidgetProp("OnSelectItems", func(w *ariaWidget) { w.selCan, w.selDo = can, fn })
}

// SelectNode performs one of the actions of OnSelectItems on node id. An
// element without it gives ErrNoAction, a disabled one ErrNodeDisabled.
func (t *Tree) SelectNode(id semantics.NodeID, a semantics.Action) error {
	el, err := t.actionElement(id)
	if err != nil {
		return err
	}
	p := el.node.d.aria
	if p == nil || p.w == nil || p.w.selCan&a == 0 {
		return fmt.Errorf("%w: %s", ErrNoAction, t.describe(el))
	}
	if semDisabled(el) {
		return fmt.Errorf("%w: %s", ErrNodeDisabled, t.describe(el))
	}
	p.w.selDo(a)
	t.flushDiscrete()
	return nil
}

// selectsItems reports whether node id is the holder of a collection's items
// (OnSelectItems).
func (t *Tree) selectsItems(id semantics.NodeID) bool {
	el := t.liveElement(id)
	if el == nil || el.kind != elemPrimitive {
		return false
	}
	a := el.node.d.aria
	return a != nil && a.w != nil && a.w.selCan != 0
}
