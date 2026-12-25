package android

import (
	"math"
	"slices"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/internal/reader"
	"github.com/kuronosu/tela/internal/utf16x"
)

// What TalkBack is told of a node, and what it asks for: the part of
// access_android.go that needs no Android. Access.java turns a record into an
// AccessibilityNodeInfo or an AccessibilityEvent, field by field in the order
// written here.

// record is a list of numbers and texts on its way to Java: a number is two
// units, the high one first, and a text its length and its units.
type record []uint16

func (r *record) num(v int32) { *r = append(*r, uint16(uint32(v)>>16), uint16(v)) }

func (r *record) float(v float64) { r.num(int32(math.Float32bits(float32(v)))) }

func (r *record) text(s string) {
	u := utf16.Encode([]rune(s))
	r.num(int32(len(u)))
	*r = append(*r, u...)
}

// Android's actions: AccessibilityNodeInfo.ACTION_ and the ones of R.id.
const (
	actFocus           = 1
	actClick           = 16
	actLongClick       = 32
	actAccessFocus     = 64
	actClearAccess     = 128
	actNextText        = 256
	actPreviousText    = 512
	actScrollForward   = 4096
	actScrollBackward  = 8192
	actSetSelection    = 131072
	actExpand          = 262144
	actCollapse        = 524288
	actDismiss         = 1048576
	actSetText         = 2097152
	actShowOnScreen    = 16908342
	actScrollUp        = 16908344
	actScrollLeft      = 16908345
	actScrollDown      = 16908346
	actScrollRight     = 16908347
	actSetProgress     = 16908349
	granularityChar    = 1
	granularityWord    = 2
	contentText        = 2    // AccessibilityEvent.CONTENT_CHANGE_TYPE_
	contentState       = 64   // STATE_DESCRIPTION
	contentChecked     = 8192 // CHECKED, which only Android 16 knows
	maxVirtual         = math.MaxInt32
	hostView           = 0 // the virtual ID that stands for the view itself
	classText          = "android.widget.TextView"
	classGroup         = "android.view.ViewGroup"
	classScroll        = "android.widget.ScrollView"
	classScrollSide    = "android.widget.HorizontalScrollView"
	classDialog        = "android.app.Dialog"
	classAlertDialog   = "android.app.AlertDialog"
	classView          = "android.view.View"
	classButton        = "android.widget.Button"
	classToggle        = "android.widget.ToggleButton"
	classField         = "android.widget.EditText"
	classSeek          = "android.widget.SeekBar"
	accessEventScreen  = 1
	accessEventFocus   = 2
	accessEventScroll  = 3
	accessEventText    = 4
	accessEventSelect  = 5
	accessEventMove    = 6
	accessEventSay     = 7
	accessEventState   = 8
	accessEventGone    = 9
	accessEventChanged = 10
)

// The flags of a node.
const (
	nodeEnabled = 1 << iota
	nodeStop
	nodeFocusable
	nodeFocused
	nodeSelected
	nodeHeading
	nodePassword
	nodeEditable
	nodeMultiline
	nodeInvalid
	nodeRequired
	nodeVisible
	nodeModal
	nodeImage
)

// accessClasses are the widgets whose name tells TalkBack what a role is, in
// the language of the phone (Role.java of TalkBack).
var accessClasses = map[string]string{
	"button": classButton, "checkbox": "android.widget.CheckBox", "switch": "android.widget.Switch",
	"menuitemcheckbox": "android.widget.CheckBox", "radio": "android.widget.RadioButton", "menuitemradio": "android.widget.RadioButton",
	"combobox": "android.widget.Spinner", "slider": classSeek, "spinbutton": classSeek, "scrollbar": classSeek, "separator": classSeek,
	"progressbar": "android.widget.ProgressBar", "meter": "android.widget.ProgressBar",
	"img": "android.widget.ImageView", "image": "android.widget.ImageView",
	"tablist": "android.widget.TabWidget", "dialog": classDialog, "alertdialog": classAlertDialog,
}

func accessClass(e *reader.Entry) string {
	n := e.Node
	switch {
	case n.Kind == platform.AccessText, n.Role == "heading":
		return classText
	case e.Stop && e.Editable():
		return classField
	case n.Role == "button" && n.Pressed != platform.ToggleUnset:
		return classToggle
	}
	if c := accessClasses[n.Role]; c != "" {
		return c
	}
	if e.Stop {
		return classView
	}
	if x, y := n.Scroll.Max(); x > y {
		return classScrollSide
	} else if y > 0 {
		return classScroll
	}
	return classGroup
}

// virtualIDs are the numbers of the virtual views, which Android wants to be
// ints: one for each node as long as it is there.
type virtualIDs struct {
	of   map[platform.AccessID]int32
	node map[int32]platform.AccessID
	last int32
}

func (ids *virtualIDs) id(n platform.AccessID) int32 {
	if v, ok := ids.of[n]; ok {
		return v
	}
	if ids.of == nil {
		ids.of, ids.node = map[platform.AccessID]int32{}, map[int32]platform.AccessID{}
	}
	ids.last = ids.last%maxVirtual + 1
	ids.of[n], ids.node[ids.last] = ids.last, n
	return ids.last
}

// keep forgets the nodes that v does not have.
func (ids *virtualIDs) keep(v *reader.View) {
	for n, id := range ids.of {
		if v.Entry(n) == nil {
			delete(ids.of, n)
			delete(ids.node, id)
		}
	}
}

// accessState is what the main thread answers TalkBack from. Its owner locks it.
type accessState struct {
	view  *reader.View // nil while there is none
	scale float64
	words platform.Strings
	ids   virtualIDs
	at    platform.AccessID // where TalkBack is
}

// entry returns the entry of a virtual view, nil when it is gone.
func (s *accessState) entry(id int32) *reader.Entry {
	if s.view == nil {
		return nil
	}
	if id == hostView {
		return s.view.Root
	}
	return s.view.Entry(s.ids.node[id])
}

// record writes the node of a virtual view, nil when it is gone.
func (s *accessState) record(id int32) record {
	e := s.entry(id)
	if e == nil {
		return nil
	}
	var r record
	kids := func() {
		r.num(int32(len(e.Kids)))
		for _, k := range e.Kids {
			r.num(s.ids.id(k.ID))
		}
	}
	if id == hostView {
		kids()
		acts := s.actions(e)
		r.num(int32(len(acts)))
		for _, a := range acts {
			r.num(a)
		}
		return r
	}
	n, v := e.Node, s.view
	has := func(flag int32, on bool) int32 {
		if on {
			return flag
		}
		return 0
	}
	parent := int32(hostView)
	if e.Up != v.Root {
		parent = s.ids.id(e.Up.ID)
	}
	field := e.Stop && e.Editable()
	image := n.Role == "img" || n.Role == "image" || n.Role == "math"
	r.num(parent)
	kids()
	r.text(accessClass(e))
	px := func(v float32) int32 { return int32(math.Round(float64(v) * s.scale)) }
	b := e.Frame()
	r.num(px(b.X))
	r.num(px(b.Y))
	r.num(px(b.X + b.W))
	r.num(px(b.Y + b.H))
	r.num(has(nodeEnabled, !n.Has(platform.AccessDisabled)) | has(nodeStop, e.Stop) |
		has(nodeFocusable, e.Stop && n.Has(platform.AccessFocusable)) | has(nodeFocused, v.Focus() == e) |
		has(nodeSelected, e.Selected() && !radio(n.Role)) | has(nodeHeading, e.Heading > 0) |
		has(nodePassword, n.Has(platform.AccessProtected)) | has(nodeEditable, field && !n.Has(platform.AccessReadOnly)) |
		has(nodeMultiline, n.Has(platform.AccessMultiline)) | has(nodeInvalid, n.Has(platform.AccessInvalid)) |
		has(nodeRequired, n.Has(platform.AccessRequired)) | has(nodeVisible, e.Visible.W > 0) |
		has(nodeModal, n.Has(platform.AccessModal)) | has(nodeImage, image))

	// The label, the text of a field, and what is read after them.
	r.text(e.Label)
	value := ""
	if field {
		value = n.Value
	}
	r.text(value)
	hint, why := accessHint(e), v.ErrorText(e)
	if why == "" {
		// A field that says what is wrong in its description.
		if why = n.Description; why == "" {
			why = s.words.Get(platform.StringAccessInvalid, "Invalid")
		} else if n.Has(platform.AccessInvalid) {
			hint = ""
		}
	}
	r.text(hint)
	r.text(accessStateText(e, s.words))
	r.text(s.words.Get(platform.StringAccessRequired, "Required"))
	r.text(why)
	r.text(v.Tree.Language(e.ID))
	from, to := selection(n)
	r.num(from)
	r.num(to)

	toggle := e.Toggle()
	if radio(n.Role) {
		toggle = max(n.Checked, platform.ToggleFalse)
	}
	r.num(int32(toggle))
	r.num(int32(n.Expanded))
	r.num(has(1, n.Range.HasNow && (e.Adjustable() || n.Role == "progressbar" || n.Role == "meter")))
	r.float(n.Range.Min)
	r.float(n.Range.Max)
	r.float(n.Range.Now)

	// The place among its siblings, and how many a group has.
	at, _ := v.Item(e)
	r.num(int32(at))
	of := 0
	if !e.Stop {
		of = groupSize(v, e)
	}
	r.num(int32(of))
	r.num(has(1, n.Has(platform.AccessMultiSelectable)))

	acts := s.actions(e)
	r.num(int32(len(acts)))
	for _, a := range acts {
		r.num(a)
	}
	return r
}

func radio(role string) bool { return role == "radio" || role == "menuitemradio" }

// groupSize is the number of items of a group, 0 when it is not known.
func groupSize(v *reader.View, e *reader.Entry) int {
	for _, k := range e.Kids {
		if _, of := v.Item(k); of > 0 {
			return of
		}
	}
	return 0
}

// accessHint returns the description, and the placeholder of a field whose
// label is another.
func accessHint(e *reader.Entry) string {
	out := e.Node.Description
	if p := e.Node.Placeholder; e.Node.Value == "" && p != "" && p != e.Label && p != out {
		if out != "" {
			out = ", " + out
		}
		out = p + out
	}
	return out
}

// accessStateText returns the state that Android has no words for, or that is
// a value: "" lets TalkBack say its own.
func accessStateText(e *reader.Entry, words platform.Strings) string {
	switch n := e.Node; {
	case !e.Stop:
		return ""
	case e.Toggle() == platform.ToggleMixed:
		return words.Get(platform.StringAccessMixed, "Partially checked")
	case n.Has(platform.AccessBusy):
		return words.Get(platform.StringAccessBusy, "Busy")
	case e.Editable():
		return ""
	}
	return e.Value()
}

// selection returns the selection of a field in UTF-16 units, -1 without one.
func selection(n *platform.AccessNode) (from, to int32) {
	if !n.HasSelection {
		return -1, -1
	}
	return int32(utf16x.FromCodePoints(n.Value, n.Selection.Anchor)), int32(utf16x.FromCodePoints(n.Value, n.Selection.Focus))
}

// actions returns what TalkBack may do with e.
func (s *accessState) actions(e *reader.Entry) []int32 {
	has := e.Node.Actions.Has
	var out []int32
	add := func(ok bool, a ...int32) {
		if ok {
			out = append(out, a...)
		}
	}
	scrolls := func(d ...reader.Direction) bool {
		return slices.ContainsFunc(d, func(d reader.Direction) bool { _, _, ok := e.Page(d); return ok })
	}
	add(!e.Stop && e.Node.Has(platform.AccessModal), actDismiss)
	add(scrolls(reader.Down, reader.Right), actScrollForward)
	add(scrolls(reader.Up, reader.Left), actScrollBackward)
	add(scrolls(reader.Up), actScrollUp)
	add(scrolls(reader.Down), actScrollDown)
	add(scrolls(reader.Left), actScrollLeft)
	add(scrolls(reader.Right), actScrollRight)
	if !e.Stop {
		return out
	}
	enabled := !e.Node.Has(platform.AccessDisabled)
	add(true, actShowOnScreen)
	add(enabled && (has(platform.AccessActionDefault) || e.Editable()), actClick)
	add(enabled && s.view.Menu(e) != 0, actLongClick)
	add(enabled && has(platform.AccessActionFocus) && !e.Node.Has(platform.AccessFocused), actFocus)
	add(enabled && has(platform.AccessActionIncrement), actScrollForward)
	add(enabled && has(platform.AccessActionDecrement), actScrollBackward)
	add(enabled && has(platform.AccessActionSetNumber), actSetProgress)
	add(enabled && e.Node.Expanded == platform.ToggleFalse && (has(platform.AccessActionExpand) || has(platform.AccessActionDefault)), actExpand)
	add(enabled && e.Node.Expanded == platform.ToggleTrue && (has(platform.AccessActionCollapse) || has(platform.AccessActionDefault)), actCollapse)
	add(enabled && e.Editable() && has(platform.AccessActionSetValue), actSetText)
	add(enabled && e.Editable() && has(platform.AccessActionSetSelection), actSetSelection, actNextText, actPreviousText)
	return out
}

// request returns the event of an action of TalkBack on e. a and b are its
// arguments: the units of a selection, or the bits of a number. ok is false for
// one that e cannot do.
func (s *accessState) request(e *reader.Entry, action, a, b int32, text string) (ev platform.AccessActionEvent, ok bool) {
	if !slices.Contains(s.actions(e), action) {
		return ev, false
	}
	n := e.Node
	ev.Node = e.ID
	page := func(ds ...reader.Direction) {
		ev.Action = platform.AccessActionScrollBy
		for _, d := range ds {
			if dx, dy, can := e.Page(d); can {
				ev.DX, ev.DY = dx, dy
				return
			}
		}
	}
	switch action {
	case actClick:
		ev.Action = platform.AccessActionDefault
		if e.Editable() && n.Actions.Has(platform.AccessActionFocus) {
			ev.Action = platform.AccessActionFocus
		}
	case actLongClick:
		ev.Node, ev.Action = s.view.Menu(e), platform.AccessActionShowMenu
	case actFocus:
		ev.Action = platform.AccessActionFocus
	case actShowOnScreen:
		ev.Action = platform.AccessActionScrollIntoView
	case actExpand, actCollapse:
		ev.Action = platform.AccessActionExpand
		if action == actCollapse {
			ev.Action = platform.AccessActionCollapse
		}
		if !n.Actions.Has(ev.Action) {
			ev.Action = platform.AccessActionDefault
		}
	case actScrollForward, actScrollBackward:
		switch {
		case !e.Stop || !e.Adjustable():
			if action == actScrollForward {
				page(reader.Down, reader.Right)
			} else {
				page(reader.Up, reader.Left)
			}
		case action == actScrollForward:
			ev.Action = platform.AccessActionIncrement
		default:
			ev.Action = platform.AccessActionDecrement
		}
	case actScrollUp:
		page(reader.Up)
	case actScrollDown:
		page(reader.Down)
	case actScrollLeft:
		page(reader.Left)
	case actScrollRight:
		page(reader.Right)
	case actSetProgress:
		ev.Action, ev.Number = platform.AccessActionSetNumber, float64(math.Float32frombits(uint32(a)))
		return ev, ev.Number == ev.Number && !math.IsInf(ev.Number, 0)
	case actSetText:
		ev.Action, ev.Value = platform.AccessActionSetValue, text
	case actSetSelection:
		ev.Action = platform.AccessActionSetSelection
		ev.Selection = platform.AccessSelection{Anchor: codePoint(n.Value, a), Focus: codePoint(n.Value, b)}
	default:
		return ev, false
	}
	return ev, true
}

// codePoint returns the code point at a UTF-16 unit of s.
func codePoint(s string, unit int32) int {
	return utf8.RuneCountInString(s[:utf16x.ToByte(s, max(int(unit), 0))])
}

// step returns the characters or the word that the caret of a field goes over,
// in code points; ok is false at the end of the text.
func step(n *platform.AccessNode, granularity int32, forward bool) (from, to int, ok bool) {
	text := []rune(n.Value)
	at := min(max(n.Selection.Focus, 0), len(text))
	if granularity == granularityWord {
		words := platform.AccessWords(text)
		if forward {
			for _, w := range words {
				if w.End > at {
					return max(w.Start, at), w.End, true
				}
			}
			return 0, 0, false
		}
		for _, w := range slices.Backward(words) {
			if w.Start < at {
				return w.Start, min(w.End, at), true
			}
		}
		return 0, 0, false
	}
	if !forward {
		if at == 0 {
			return 0, 0, false
		}
		at--
	}
	if at >= len(text) {
		return 0, 0, false
	}
	if c, ok := n.Layout.CharAt(at); ok && c.End > c.Start {
		return c.Start, c.End, true
	}
	return at, at + 1, true
}

// move moves the caret of a field over a character or a word, and returns what
// TalkBack is told of it: what it went over.
func (s *accessState) move(id int32, e *reader.Entry, action, granularity int32, selects bool) (ev platform.AccessActionEvent, moved record, ok bool) {
	if !slices.Contains(s.actions(e), action) || granularity != granularityChar && granularity != granularityWord {
		return ev, nil, false
	}
	n, forward := e.Node, action == actNextText
	from, to, ok := step(n, granularity, forward)
	if !ok {
		return ev, nil, false
	}
	at := to
	if !forward {
		at = from
	}
	ev = platform.AccessActionEvent{Node: e.ID, Action: platform.AccessActionSetSelection,
		Selection: platform.AccessSelection{Anchor: at, Focus: at}}
	if selects {
		ev.Selection.Anchor = n.Selection.Anchor
	}
	moved.num(accessEventMove)
	moved.num(id)
	moved.num(action)
	moved.num(granularity)
	moved.num(int32(utf16x.FromCodePoints(n.Value, from)))
	moved.num(int32(utf16x.FromCodePoints(n.Value, to)))
	moved.text(n.Value)
	return ev, moved, true
}

// accessEvents returns the events of an update, each a record that starts with
// its kind, after an empty tree or old.
func (s *accessState) accessEvents(old *reader.View, says []platform.Announcement) []record {
	var out []record
	event := func(kind int32, e *reader.Entry) *record {
		out = append(out, nil)
		r := &out[len(out)-1]
		r.num(kind)
		if e == nil || e == s.view.Root {
			r.num(hostView)
		} else {
			r.num(s.ids.id(e.ID))
		}
		return r
	}
	c := s.view.Since(old, s.at)
	event(accessEventChanged, nil) // Android keeps the nodes it was given
	if c.Gone {
		event(accessEventGone, nil)
	}
	if c.Screen && old != nil {
		title := ""
		if s.view.Modal != nil {
			title = s.view.Modal.Label
		}
		event(accessEventScreen, s.view.Modal).text(title)
	}
	if old != nil {
		if f, was := s.view.Focus(), old.Focus(); f != nil && (was == nil || was.ID != f.ID) {
			event(accessEventFocus, f)
		} else if f != nil && f.Editable() && was.Editable() {
			s.fieldEvents(event, was.Node, f)
		}
		s.scrollEvents(event, old)
		if a, b := old.Entry(s.at), s.view.Entry(s.at); a != nil && b != nil && b.Stop && !b.Editable() {
			var what int32
			if a.Toggle() != b.Toggle() || a.Node.Checked != b.Node.Checked {
				what |= contentChecked | contentState
			}
			if a.Value() != b.Value() || a.Node.Expanded != b.Node.Expanded || a.Selected() != b.Selected() {
				what |= contentState
			}
			if a.Label != b.Label {
				what |= contentText
			}
			if what != 0 {
				event(accessEventState, b).num(what)
			}
		}
	}
	for _, a := range says {
		r := event(accessEventSay, nil)
		r.num(map[bool]int32{true: 1}[a.Assertive])
		r.text(a.Text)
	}
	return out
}

// fieldEvents tells of what is written in the field with the focus.
func (s *accessState) fieldEvents(event func(int32, *reader.Entry) *record, was *platform.AccessNode, f *reader.Entry) {
	if was.Value != f.Node.Value {
		a, b := utf16.Encode([]rune(was.Value)), utf16.Encode([]rune(f.Node.Value))
		from := 0
		for from < min(len(a), len(b)) && a[from] == b[from] {
			from++
		}
		end := 0
		for end < min(len(a), len(b))-from && a[len(a)-1-end] == b[len(b)-1-end] {
			end++
		}
		r := event(accessEventText, f)
		r.num(int32(from))
		r.num(int32(len(a) - from - end))
		r.num(int32(len(b) - from - end))
		r.text(was.Value)
		r.text(f.Node.Value)
	}
	if was.Selection != f.Node.Selection || was.Value != f.Node.Value {
		from, to := selection(f.Node)
		r := event(accessEventSelect, f)
		r.num(from)
		r.num(to)
		r.text(f.Node.Value)
	}
}

// scrollEvents tells of what scrolled.
func (s *accessState) scrollEvents(event func(int32, *reader.Entry) *record, old *reader.View) {
	var walk func(e *reader.Entry)
	walk = func(e *reader.Entry) {
		if was := old.Entry(e.ID); was != nil && was.Node.Scroll != e.Node.Scroll {
			px := func(v float32) int32 { return int32(math.Round(float64(v) * s.scale)) }
			a, b := was.Node.Scroll, e.Node.Scroll
			if dx, dy := px(b.X)-px(a.X), px(b.Y)-px(a.Y); dx != 0 || dy != 0 {
				r := event(accessEventScroll, e)
				maxX, maxY := b.Max()
				for _, v := range []int32{px(b.X), px(b.Y), px(maxX), px(maxY), dx, dy} {
					r.num(v)
				}
			}
		}
		for _, k := range e.Kids {
			walk(k)
		}
	}
	walk(s.view.Root)
}
