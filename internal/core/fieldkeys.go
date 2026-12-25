package core

import (
	"strings"
	"unicode/utf8"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/text"
	"github.com/kuronosu/tela/internal/text/edit"
)

// Keyboard and pointer editing of text fields (ADR-069).
//
// # Keys
//
// A keydown that no handler prevented runs the field's key binding
// (fieldBinding) before the other default actions. The bindings are
// those of the Tree's flavor (Config.Flavor, the host's by default,
// ADR-221), so every platform's are tested on any OS, and follow Chromium
// on each platform: pcKeys has those of Linux and Windows, macKeys the
// Mac's. A key without one keeps its default actions (Tab moves the focus,
// Escape, the function keys), and a key's Text is typed when neither Ctrl
// nor Meta is held, nor Alt on Windows and Linux (Option types characters
// on macOS). During an IME composition and for KeyProcess keys nothing
// runs: the IME owns the keys.
//
// Edits run as edit commands: Plan, OnBeforeInput (canceled by
// PreventDefault), Apply, OnChange; movements and selections fire no
// input events. Enter in a single-line field submits its form
// (form.go).
//
// # Pointer
//
// A primary press on a field that focuses it (or keeps it focused) puts
// the caret under the pointer, extends the selection with Shift, selects
// a word on the second click and a paragraph (a whole Input) on the
// third; while the button is held with a mouse or a pen the selection
// follows the pointer, by the unit of the press, and the field scrolls
// when the pointer is past its edges (autoscroll: every frame it scrolls
// by the distance past the edge, as Blink's selection autoscroll does: an
// Input's caret moves to the text under the pointer and is revealed, a
// Textarea scrolls toward the pointer and the selection follows,
// animateFields). A caret the pointer placed is revealed without the
// padding (revealNowBy). A press finishes an IME composition first and
// resets the IME. A single press on the selected text of a field that
// had the focus is the exception: it may drag the selection
// (fielddnd.go), and puts the caret only at its release.

// fieldAction is what a key does in a text field.
type fieldAction uint8

const (
	actNone    fieldAction = iota // not handled: the other default actions run
	actConsume                    // handled, nothing to do (no page scroll)
	actCommand                    // run the command
	actPaste                      // paste from the clipboard
	actSubmit                     // implicit submission (form.go)
)

// keyRow is what a key does in a text field, by the modifiers held; what is
// left out is no command. With Shift a movement extends the selection.
type keyRow struct {
	plain, ctrl edit.CommandKind
	// Linux and Windows, where Alt and Meta have no commands.
	shift, ctrlShift edit.CommandKind
	// A Mac, where a modifier that the row does not name changes nothing:
	// Control+Left is Left. Only commandShift tells Shift apart.
	option, command, commandShift edit.CommandKind
}

// pcKeys are the keys of a text field on Linux and Windows, by name or, for
// the shortcuts, by letter. The commands of several lines are those of a
// Textarea: singleLine has the Input's.
var pcKeys = map[platform.Key]keyRow{
	platform.KeyArrowLeft:  {plain: edit.MoveLeft, shift: edit.MoveLeft, ctrl: edit.MoveWordLeft, ctrlShift: edit.MoveWordLeft},
	platform.KeyArrowRight: {plain: edit.MoveRight, shift: edit.MoveRight, ctrl: edit.MoveWordRight, ctrlShift: edit.MoveWordRight},
	platform.KeyArrowUp:    {plain: edit.MoveUp, shift: edit.MoveUp, ctrl: edit.MoveUp, ctrlShift: edit.MoveUp},
	platform.KeyArrowDown:  {plain: edit.MoveDown, shift: edit.MoveDown, ctrl: edit.MoveDown, ctrlShift: edit.MoveDown},
	platform.KeyPageUp:     {plain: edit.MovePageUp, shift: edit.MovePageUp, ctrl: edit.MovePageUp, ctrlShift: edit.MovePageUp},
	platform.KeyPageDown:   {plain: edit.MovePageDown, shift: edit.MovePageDown, ctrl: edit.MovePageDown, ctrlShift: edit.MovePageDown},
	platform.KeyHome:       {plain: edit.MoveLineStart, shift: edit.MoveLineStart, ctrl: edit.MoveDocumentStart, ctrlShift: edit.MoveDocumentStart},
	platform.KeyEnd:        {plain: edit.MoveLineEnd, shift: edit.MoveLineEnd, ctrl: edit.MoveDocumentEnd, ctrlShift: edit.MoveDocumentEnd},

	platform.KeyBackspace: {plain: edit.DeleteBackward, shift: edit.DeleteBackward, ctrl: edit.DeleteWordBackward, ctrlShift: edit.DeleteWordBackward},
	platform.KeyDelete:    {plain: edit.DeleteForward, shift: edit.Cut, ctrl: edit.DeleteWordForward},
	platform.KeyInsert:    {shift: edit.Paste, ctrl: edit.Copy},
	platform.KeyEnter:     {plain: edit.InsertLineBreak, shift: edit.InsertLineBreak},
	platform.KeyTab:       {},
	platform.KeyEscape:    {},

	"a": {ctrl: edit.SelectAll},
	"c": {ctrl: edit.Copy},
	"v": {ctrl: edit.Paste, ctrlShift: edit.Paste}, // Ctrl+Shift+V pastes plain text, as all pastes here
	"x": {ctrl: edit.Cut},
	"y": {ctrl: edit.Redo},
	"z": {ctrl: edit.Undo, ctrlShift: edit.Redo},
}

// macKeys are the keys of a text field on a Mac, as pcKeys. Home, End, Page
// Up and Page Down are not there: they scroll and leave the caret.
var macKeys = map[platform.Key]keyRow{
	platform.KeyArrowLeft:  {plain: edit.MoveLeft, option: edit.MoveWordLeft, command: edit.MoveLineStart},
	platform.KeyArrowRight: {plain: edit.MoveRight, option: edit.MoveWordRight, command: edit.MoveLineEnd},
	platform.KeyArrowUp:    {plain: edit.MoveUp, command: edit.MoveDocumentStart},
	platform.KeyArrowDown:  {plain: edit.MoveDown, command: edit.MoveDocumentEnd},

	platform.KeyBackspace: {plain: edit.DeleteBackward, option: edit.DeleteWordBackward, command: edit.DeleteToLineStart},
	platform.KeyDelete:    {plain: edit.DeleteForward, option: edit.DeleteWordForward},
	platform.KeyEnter:     {plain: edit.InsertLineBreak},
	platform.KeyTab:       {},
	platform.KeyEscape:    {},

	"a": {ctrl: edit.MoveLineStart, command: edit.SelectAll},
	"c": {command: edit.Copy},
	"e": {ctrl: edit.MoveLineEnd},
	"k": {ctrl: edit.DeleteToLineEnd},
	"v": {command: edit.Paste},
	"x": {command: edit.Cut},
	"z": {command: edit.Undo, commandShift: edit.Redo},
}

// singleLine returns what an Input does with command k, for the ones of
// several lines: Enter submits, and up and down go to the ends of the text,
// or do nothing on Windows.
func singleLine(fl platform.Flavor, k edit.CommandKind) (edit.CommandKind, fieldAction) {
	edge := edit.MoveDocumentStart
	switch k {
	case edit.InsertLineBreak:
		return edit.CommandNone, actSubmit
	case edit.MoveUp, edit.MovePageUp:
	case edit.MoveDown, edit.MovePageDown:
		edge = edit.MoveDocumentEnd
	default:
		return k, actCommand
	}
	if fl == platform.FlavorWindows {
		return edit.CommandNone, actConsume
	}
	return edge, actCommand
}

// pc returns the command of row r of pcKeys for the modifiers of e.
func (r keyRow) pc(e KeyboardEvent) edit.CommandKind {
	switch {
	case e.Alt || e.Meta:
		return edit.CommandNone
	case e.Ctrl && e.Shift:
		return r.ctrlShift
	case e.Ctrl:
		return r.ctrl
	case e.Shift:
		return r.shift
	}
	return r.plain
}

// mac returns the command of row r of macKeys for the modifiers of e. A
// letter (not a named key) has none with Control and Command together.
func (r keyRow) mac(e KeyboardEvent, named bool) edit.CommandKind {
	switch {
	case e.Ctrl && e.Meta && !named:
		return edit.CommandNone
	case e.Meta && e.Shift && r.commandShift != edit.CommandNone:
		return r.commandShift
	case e.Meta && r.command != edit.CommandNone:
		return r.command
	case e.Ctrl && r.ctrl != edit.CommandNone:
		return r.ctrl
	case e.Alt && r.option != edit.CommandNone:
		return r.option
	}
	return r.plain
}

// shortcutLetter returns the lower-case Latin letter of a shortcut key:
// the logical key when it is a letter, else the physical key's ("KeyZ"),
// so Ctrl+Z works on non-Latin layouts as in Chromium. A named key, as Home on
// the A key in Neo's fourth layer, has none.
func shortcutLetter(e KeyboardEvent) string {
	k := string(e.Key)
	if len(k) > 1 && k[0] < utf8.RuneSelf && platform.Key(k) != platform.KeyDead && platform.Key(k) != platform.KeyUnidentified {
		return ""
	}
	if len(k) == 1 && (k[0] >= 'a' && k[0] <= 'z' || k[0] >= 'A' && k[0] <= 'Z') {
		return strings.ToLower(k)
	}
	if c := string(e.Code); len(c) == 4 && strings.HasPrefix(c, "Key") {
		return strings.ToLower(c[3:])
	}
	return ""
}

// fieldBinding returns what keydown e does in a text field, multi a
// Textarea, with the bindings of flavor fl (resolved); txt is the text the
// key produces.
func fieldBinding(fl platform.Flavor, multi bool, e KeyboardEvent, txt string) (edit.Command, fieldAction) {
	mac := fl == platform.FlavorMac
	keys := pcKeys
	if mac {
		keys = macKeys
	}
	row, named := keys[platform.Key(e.Key)]
	named = named && len(e.Key) > 1 // not a letter's row
	if !named && (e.Ctrl || e.Meta) {
		row = keys[platform.Key(shortcutLetter(e))]
	}
	var k edit.CommandKind
	if mac {
		k = row.mac(e, named)
	} else {
		k = row.pc(e)
	}
	switch k {
	case edit.CommandNone:
		// Alt chords are shortcuts, not text (Chromium: WM_SYSCHAR on
		// Windows, GTK's accelerators on Linux). AltGr is never reported as
		// Alt, so its characters type; an Alt+numpad character arrives after
		// the Alt release, without Alt (win32).
		if txt != "" && !named && !e.Ctrl && !e.Meta && (mac || !e.Alt) {
			return edit.Command{Kind: edit.InsertText, Text: txt}, actCommand
		}
		return edit.Command{}, actNone
	case edit.Paste:
		return edit.Command{}, actPaste
	}
	act := actCommand
	if !multi {
		k, act = singleLine(fl, k)
	}
	return edit.Command{Kind: k, Extend: e.Shift}, act
}

// fieldKey runs the default action of keydown e in the focused field f
// (see the comment at the top of fieldkeys.go). It reports whether the
// key was handled, so the other default actions do not run.
func (t *Tree) fieldKey(f *field, e KeyboardEvent, txt string) bool {
	if e.Key == KeyValue(platform.KeyProcess) {
		return true
	}
	if f.ed.Composing() {
		return e.Key != KeyValue(platform.KeyTab)
	}
	cmd, act := fieldBinding(t.flavor, f.multi, e, txt)
	switch act {
	case actNone:
		return false
	case actPaste:
		t.fieldPaste(f)
	case actSubmit:
		t.implicitSubmit(f)
	case actCommand:
		if cmd.Kind == edit.MovePageUp || cmd.Kind == edit.MovePageDown {
			if s := f.bx.scr; s != nil {
				cmd.Height = s.client.H
			}
		}
		t.fieldDo(f, cmd)
	}
	return true
}

// fieldDo runs an editing or selection command of the user on f: for an
// edit, OnBeforeInput (cancelable) then the edit and OnChange (fieldEdit).
func (t *Tree) fieldDo(f *field, cmd edit.Command) {
	var lay *text.Layout
	if cmd.Kind.NeedsLayout() {
		if lay = f.layout(); lay == nil {
			return
		}
	}
	p := f.ed.Plan(cmd, lay)
	if p.Empty() {
		return
	}
	if p.InputType != "" {
		st := fire(t, evBeforeInput, f.el, InputEvent{InputType: string(p.InputType), Data: p.Data}, true)
		t.flushDiscrete()
		if st.defaultPrevented() || !f.alive() {
			return
		}
	}
	r := f.ed.Apply(p)
	if r.Clipboard != "" && (cmd.Kind == edit.Copy || cmd.Kind == edit.Cut) {
		t.writeClipboard(r.Clipboard)
	}
	t.caretReset(f)
	t.fieldEdit(f, r, r.IsComposing)
	t.fieldSelect(f, true)
}

// fieldEdit updates f after an editor operation r of the user and, when
// it changed the value (with the preedit, RawValue), writes a bound Value
// and fires OnChange, then restores a controlled value (React).
// composing is the IsComposing of the event.
func (t *Tree) fieldEdit(f *field, r edit.Result, composing bool) {
	t.fieldChanged(f, r)
	raw := f.ed.RawValue()
	if raw == f.raw {
		return
	}
	f.raw = raw
	f.edited = true
	if t.touch.f == f {
		t.touchOff()
	}
	t.fieldStates(f)
	if f.bind != nil {
		f.bind.storeUI(raw)
	}
	it := r.InputType
	if it == "" {
		return
	}
	st := fire(t, evChange, f.el, ChangeEvent{Value: raw, InputType: string(it), Data: r.Data, IsComposing: composing}, true)
	if st == nil && f.props().hasValue {
		t.warnFrozenField(f)
	}
	t.flushDiscrete()
	t.restoreControlled(f)
}

// fieldSelect records the selection of f and fires OnSelect when it
// changed: on any change for code (user false), on a change to a
// non-empty selection for the user.
func (t *Tree) fieldSelect(f *field, user bool) {
	if !f.alive() {
		return
	}
	s, e, _ := f.ed.SelectionRange()
	if s == f.selStart && e == f.selEnd {
		return
	}
	f.selStart, f.selEnd = s, e
	if user && s == e {
		return
	}
	if user && t.in.fdrag == nil {
		t.putFieldPrimary(f)
	}
	fire(t, evSelect, f.el, SelectEvent{Start: s, End: e}, true)
	t.flushDiscrete()
}

// noteSelect records the selection of f without firing OnSelect (a
// value set by code moves the caret silently).
func (f *field) noteSelect() {
	f.selStart, f.selEnd, _ = f.ed.SelectionRange()
}

// ---------------------------------------------------------------------
// Pointer.

// fieldDrag is a selection being dragged with the pointer ps in f.
type fieldDrag struct {
	f  *field
	ps *pointerState
	// off is where the end of the selection is from the finger that has its
	// handle, and caret that the handle is the caret's (touchsel.go).
	off   gfx.Point
	caret bool
}

// fieldPoint returns the window point p in the coordinates of f's text
// layout.
func (t *Tree) fieldPoint(f *field, p gfx.Point) gfx.Point {
	l := t.localPoint(f.el, p)
	x, y := f.textOrigin()
	l = l.Sub(gfx.Point{X: x, Y: y})
	if s := f.bx.scr; s != nil && f.multi {
		l = l.Add(s.soff)
	}
	return l
}

// fieldPress handles a primary press of ps on target (see the comment at
// the top of fieldkeys.go), after the press moved the focus; focused
// reports that target had the focus before the press.
func (t *Tree) fieldPress(ps *pointerState, target *Element, focused bool) {
	f := textField(target)
	if f == nil || !f.alive() || t.foc.el != target || outermostDisabled(target) != nil {
		return
	}
	if !t.endComposition(f) || f.layout() == nil {
		return
	}
	if focused && t.selectionDraggable(ps, f) {
		// A press on the selection of the focused field may drag it
		// (fielddnd.go): the caret waits for the release. The selection
		// a field kept while it was not focused is not painted, and a
		// press that focuses it puts the caret, as in Chromium.
		t.in.fsel = &fieldSelPress{f: f, ps: ps}
		return
	}
	cmd := edit.Command{Kind: edit.ClickAt, Extend: ps.mods&platform.ModShift != 0}
	switch {
	case ps.clickCount == 2:
		cmd = edit.Command{Kind: edit.SelectWordAt}
	case ps.clickCount >= 3:
		cmd = edit.Command{Kind: edit.SelectParagraphAt}
	}
	t.fieldDoAt(f, cmd, ps.pos)
	if ps.key.kind != platform.PointerTouch {
		t.in.fdrag = &fieldDrag{f: f, ps: ps}
	}
}

// fieldDoAt runs cmd, which puts the caret or selects at a point, at the window
// point p.
func (t *Tree) fieldDoAt(f *field, cmd edit.Command, p gfx.Point) {
	if lay := f.layout(); lay != nil {
		pt := t.fieldPoint(f, p)
		cmd.X, cmd.Y = pt.X, pt.Y
		t.fieldSet(f, f.ed.Do(cmd, lay))
	}
}

// fieldSet follows a change r of the selection of f by a pointer, which the
// caret is under.
func (t *Tree) fieldSet(f *field, r edit.Result) {
	t.caretReset(f)
	t.fieldChangedBy(f, r, false)
	t.fieldSelect(f, true)
}

// fieldDragTo extends the dragged selection to the pointer.
func (t *Tree) fieldDragTo(d *fieldDrag) {
	f := d.f
	if !f.alive() || t.foc.el != f.el {
		t.in.fdrag = nil
		return
	}
	t.fieldDragBy(d, t.fieldPoint(f, d.ps.pos.Add(d.off)))
}

// fieldDragBy is fieldDragAt for the drag d, or moves the caret when its
// handle is dragged. A finger leaves a character selected at least.
func (t *Tree) fieldDragBy(d *fieldDrag, pt gfx.Point) {
	f := d.f
	if t.touchDrags(d.ps) {
		lay := f.layout()
		if lay == nil {
			return
		}
		c := lay.HitTest(pt.X, pt.Y)
		switch sel := f.ed.Selection(); {
		case d.caret && c != sel.Focus:
			t.fieldSet(f, f.ed.Reselect(text.CaretSelection(c)))
			return
		case d.caret, t.touch.drag != nil && c.Offset == sel.Anchor.Offset:
			return
		}
	}
	t.fieldDragAt(f, pt)
}

// fieldDragAt extends the selection of f to pt, in the coordinates of its
// text layout. The caret it moves is under the pointer (or at the edge an
// autoscroll step brought the pointer's text to): it is revealed without
// the padding (fieldChangedBy).
func (t *Tree) fieldDragAt(f *field, pt gfx.Point) {
	lay := f.layout()
	if lay == nil {
		return
	}
	r := f.ed.Do(edit.Command{Kind: edit.DragTo, X: pt.X, Y: pt.Y}, lay)
	if r.SelectionChanged {
		t.fieldSet(f, r)
	}
}

// fieldPointerMove follows a pointer move: the drag of a selection. A
// move past the edges starts the autoscroll's frames, which a move that
// changes nothing (past the end of a line shorter than the longest) would
// not request.
func (t *Tree) fieldPointerMove(ps *pointerState) {
	if d := t.in.fdrag; d != nil && d.ps == ps {
		if !ps.pressing {
			t.in.fdrag = nil
			return
		}
		t.fieldDragTo(d)
		if t.fieldAutoscrolling() {
			t.requestRepaint()
		}
	}
}

// fieldPointerUp ends the drag of a selection by ps. A release (cancel
// false) of a press on a field's selection that did not drag it puts the
// caret under the pointer (fielddnd.go).
func (t *Tree) fieldPointerUp(ps *pointerState, cancel bool) {
	if d := t.in.fdrag; d != nil && d.ps == ps {
		t.in.fdrag = nil
		if d.f.alive() {
			t.putFieldPrimary(d.f)
		}
	}
	if d := t.in.fsel; d != nil && d.ps == ps {
		t.in.fsel = nil
		if f := d.f; !cancel && f.alive() && t.foc.el == f.el && !f.ed.Composing() {
			t.fieldDoAt(f, edit.Command{Kind: edit.ClickAt}, ps.pos)
		}
	}
}

// fieldAutoscrolling reports whether a selection drag is past the edges
// of its field, so frames must go on (autoscroll). Every step of a
// Textarea's moves it (textareaAutoscroll), so frames stop at the extents.
func (t *Tree) fieldAutoscrolling() bool {
	d := t.in.fdrag
	if d == nil || !d.f.alive() || !d.ps.pressing {
		return false
	}
	f := d.f
	pt := t.fieldPoint(f, d.ps.pos.Add(d.off))
	if !f.multi {
		left := f.scrollX
		right := left + f.textWidth()
		lo, hi := f.scrollXRange()
		return pt.X < left && f.scrollX > lo || pt.X > right && f.scrollX < hi
	}
	_, ok := t.textareaAutoscroll(f, pt)
	return ok
}

// textareaAutoscroll returns the offset one autoscroll step of a
// selection drag at pt (in the coordinates of the text layout) scrolls
// the Textarea f to, and whether it moves: as Blink's selection
// autoscroll (LayoutBox::Autoscroll), the point under the pointer is
// scrolled into view, so each step moves by the distance past the edge,
// on both axes, within the extents. It scrolls toward the pointer however
// far the text there goes: dragging right of a line shorter than the
// longest scrolls on to the extent, where revealing the caret, which
// stays at the end of the short line, did not.
func (t *Tree) textareaAutoscroll(f *field, pt gfx.Point) (gfx.Point, bool) {
	s := f.bx.scr
	if s == nil {
		return gfx.Point{}, false
	}
	l := f.bx.ld.Layout()
	// The client area as painted (soff, physical: negative toward the
	// left in a right-to-left field), in the coordinates of the text.
	left, top := s.soff.X-l.Padding.Left, s.soff.Y-l.Padding.Top
	past := func(v, lo, hi float32) float32 {
		switch {
		case v < lo:
			return v - lo
		case v > hi:
			return v - hi
		}
		return 0
	}
	p := s.flip(s.pos)
	p.X += past(pt.X, left, left+s.client.W)
	p.Y += past(pt.Y, top, top+s.client.H)
	p = s.clamp(s.flip(p))
	return p, p != s.pos
}

// scrollXRange returns the smallest and largest horizontal scroll of an
// Input: from 0 to the overflow of its line, or, for a right-to-left
// line, whose overflow is on the left, from minus that overflow to 0.
func (f *field) scrollXRange() (lo, hi float32) {
	lay := f.layout()
	if lay == nil {
		return 0, 0
	}
	m := max(lay.MaxContentWidth()+caretWidth-f.textWidth(), 0)
	if lay.RTL() {
		return -m, 0
	}
	return 0, m
}

// animateFields runs one autoscroll step of a selection drag past the
// edges of its field (Animate): an Input's caret moves to the text under
// the pointer and is revealed; a Textarea scrolls toward the pointer
// (textareaAutoscroll) and the selection extends to the text the step
// brought to the edge, where the pointer's was before it.
func (t *Tree) animateFields() {
	if !t.fieldAutoscrolling() {
		return
	}
	d := t.in.fdrag
	f := d.f
	if !f.multi || t.foc.el != f.el {
		t.fieldDragTo(d)
		return
	}
	pt := t.fieldPoint(f, d.ps.pos.Add(d.off))
	if p, ok := t.textareaAutoscroll(f, pt); ok {
		if s := f.bx.scr; t.touchDrags(d.ps) {
			p = s.pos.Add(times(p.Sub(s.pos), min(touchSpeed*t.touchStep(), 1)))
		}
		t.scrollDirect(f.bx.scr, p)
	}
	t.fieldDragBy(d, pt)
}

// isTextFieldEl reports whether el is a text field.
func isTextFieldEl(el *Element) bool {
	return el != nil && el.kind == elemPrimitive && el.box != nil && el.box.kind.IsTextField()
}

// focusedField returns the focused text field, or nil.
func (t *Tree) focusedField() *field {
	el := t.foc.el
	if el == nil || !el.mounted {
		return nil
	}
	return textField(el)
}
