package core

import (
	"fmt"
	"io"
	"math"
	"net/url"
	"strings"
	"time"

	"github.com/kuronosu/tela/internal/editdist"
	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/layout"
	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/style"
	"github.com/kuronosu/tela/internal/text"
	"github.com/kuronosu/tela/internal/text/edit"
	"github.com/kuronosu/tela/internal/utf16x"
)

// Text fields (ARCHITECTURE sections 11 and 14, ADR-069): Input (one
// line) and Textarea (several lines) edit a plain text value with
// internal/text/edit, which this file connects to the rest of core. The
// reference for every behavior is Chromium.
//
// # Box and layout
//
// A text field is a leaf box (modeField) that owns a field: its editor,
// the text.Layout of the editor's displayed text (rebuilt only when
// Editor.DisplayVersion or the text style changes, broken again only
// when the width changes) and that of its placeholder. Its intrinsic size
// is Chromium's: an Input is ceil(19 A + M) wide (size=20: A is the
// primary font's average character width, OS/2 xAvgCharWidth rounded to
// a whole pixel when that makes it larger, M its bounding box width
// rounded) and one line tall; a Textarea is ceil(A cols) wide (20
// columns) plus the classic scrollbar's 15 px when scrollbars are classic,
// and Rows lines tall (2 by default). field-sizing-content sizes both to
// their text (or placeholder), at least the 1 px caret wide. The line of an Input
// is centered vertically in its content box and is its baseline; an Input
// lays its line out with line-height: normal where Chromium's inner editor
// does (field.textStyle: a height taller than the line height, or a font
// size at least as large, ADR-159). With line-height: normal the fonts a
// line falls back to take part in its line box (text.Layout, as Blink's
// used fonts do), so a line of Arabic in a Latin field is taller than the
// field's one-line height: as in Chromium, the field stays one empty line
// tall and the taller line is centered in it, its baseline moving up by
// half the difference (lineBox, ADR-265). An Input's placeholder sits on
// the value's baseline, whatever its own font size and fallback fonts
// (Chromium's text control placeholder). A Textarea's baseline is its
// bottom margin edge (a scroll container).
//
// An Input clips its text to its content box horizontally and scrolls it
// itself (field.scrollX) to keep the caret visible; a Textarea is a
// scroll container (overflow auto, scroll.go) whose extents come from its
// text, so typing never lays the tree out: a keystroke shapes the field's
// own text and repaints its layer (field.go's layerField, layer.go), and
// only field-sizing-content fields are laid out again, and, with classic
// scrollbars, a Textarea whose edit makes an axis start or stop
// overflowing (its gutter, updateGutters). A Textarea whose lines do not
// wrap (text-nowrap, whitespace-pre) scrolls horizontally as well
// (fieldExtents), and its caret is revealed on both axes.
//
// # Values
//
// A field is uncontrolled (DefaultValue: the initial value, later ones
// ignored), controlled (Value: after every event the field shows Value
// again unless the app changed it, React's restoreControlledState) or
// bound to a *Value[string] (BindValue: the field writes it on the UI
// thread at once, without the update queue, and follows its changes,
// without building the component). A programmatic change (a new Value,
// a bound Value set from elsewhere) puts the caret at the end and clears
// the undo history (edit.SetText with ResetHistory), as browsers do when
// a script sets input.value; an equal value changes nothing.
//
// # Events
//
// An edit fires OnBeforeInput (cancelable, except during a composition
// and for an IME's deletion around the caret),
// then OnChange with the new value (React's onChange: every edit, the
// DOM's input event), each followed by the flush of a discrete event; the
// field's value is then restored if it is controlled. IME compositions
// fire OnCompositionStart, OnCompositionUpdate and OnCompositionEnd in
// the UI Events order (beforeinput, compositionupdate, input during the
// composition; compositionend after the commit), and OnChange during the
// composition with IsComposing set, as Chromium does. OnSelect fires
// when the user makes or changes a non-empty selection, and when code
// changes the selection (ElementRef.Select, SetSelectionRange).
//
// The keyboard, pointer, IME, clipboard and caret code live in
// fieldkeys.go and fieldime.go, the painting in fieldpaint.go, forms and
// labels in form.go.

// fieldType is the type of an Input (Type).
type fieldType uint8

const (
	fieldText fieldType = iota
	fieldPassword
	fieldEmail
	fieldSearch
	fieldURL
	fieldTel
	fieldNumber
)

var fieldTypeNames = [...]string{"text", "password", "email", "search", "url", "tel", "number"}

// buttonTypeNames are the types of a Button.
var buttonTypeNames = [...]string{"submit", "button", "reset"}

// formProps are the props of the form elements (Input, Textarea, the Type
// of a Button, the For of a Label), nil on a desc without any.
type formProps struct {
	typ         string
	hasType     bool
	value       string
	hasValue    bool
	bind        *Value[string]
	defValue    string
	placeholder string
	readOnly    bool
	maxLength   int
	rows        int
	forID       string
	name        string
	action      *FormAction
	sent        func() string // OwnValue
	reset       func()
	// set records which props were given, for the checks of Primitive.
	set uint32
}

// Bits of formProps.set.
const (
	fpType = 1 << iota
	fpValue
	fpDefault
	fpBind
	fpPlaceholder
	fpReadOnly
	fpMaxLength
	fpAutoComplete
	fpSpellCheck
	fpName
	fpRows
	fpAction
	fpFor
)

// fpFieldOnly are the props that only text fields take.
const fpFieldOnly = fpValue | fpDefault | fpBind | fpPlaceholder | fpReadOnly | fpMaxLength | fpAutoComplete | fpSpellCheck

var fpNames = map[uint32]string{
	fpType: "Type", fpValue: "Value", fpDefault: "DefaultValue", fpBind: "BindValue", fpPlaceholder: "Placeholder",
	fpReadOnly: "ReadOnly", fpMaxLength: "MaxLength", fpAutoComplete: "AutoComplete", fpSpellCheck: "SpellCheck",
	fpName: "Name", fpRows: "Rows", fpAction: "SubmitTo", fpFor: "For",
}

// f may be nil for a prop that is accepted and ignored.
func formProp(name string, bit uint32, f func(fp *formProps)) Prop {
	return Prop{name: name, apply: func(d *desc) {
		if d.fp == nil {
			d.fp = &formProps{}
		}
		d.fp.set |= bit
		if f != nil {
			f(d.fp)
		}
	}}
}

// FieldValue makes a text field controlled (h.Value): it shows s, and
// after every event it shows s again unless the app rebuilt it with a new
// value (React's controlled inputs). Give it an OnChange that stores the
// new value, or use Bind.
func FieldValue(s string) Prop {
	return formProp("Value", fpValue, func(fp *formProps) { fp.value, fp.hasValue = s, true })
}

// DefaultValue gives an uncontrolled text field its initial value; later
// values are ignored (React's defaultValue).
func DefaultValue(s string) Prop {
	return formProp("DefaultValue", fpDefault, func(fp *formProps) { fp.defValue = s })
}

// BindValue binds a text field to v: the field shows v's value, writes
// every edit to it at once (on the UI thread, without rebuilding the
// component that owns v unless something reads it in a build), and
// follows v.Set from anywhere.
func BindValue(v *Value[string]) Prop {
	if v == nil {
		panic("tela: BindValue(nil): pass the *tela.Value[string] returned by tela.UseValue")
	}
	return formProp("BindValue", fpBind, func(fp *formProps) { fp.bind = v })
}

// Bind makes a text field controlled by a state: FieldValue(text) plus an
// OnChange that calls set.Set with the new value.
func Bind(text string, set Setter[string]) Prop {
	if set.s == nil {
		panic("tela: Bind(text, zero Setter): pass the Setter returned by tela.UseState")
	}
	return bindProp(text, func(s string) { set.Set(s) })
}

// BindFunc is Bind for a plain function that receives every new value,
// such as a Dispatcher's action wrapped in a closure.
func BindFunc(text string, set func(string)) Prop {
	if set == nil {
		panic("tela: Bind(text, nil): pass the Setter returned by tela.UseState, or a func(string) that stores the new value")
	}
	return bindProp(text, set)
}

func bindProp(text string, set func(string)) Prop {
	h := func(e ChangeEvent) { set(e.Value) }
	return Prop{name: "Bind", apply: func(d *desc) {
		if d.fp == nil {
			d.fp = &formProps{}
		}
		d.fp.set |= fpValue
		d.fp.value, d.fp.hasValue = text, true
		d.events = append(d.events, EventProp{Name: "change", Handler: h, kind: evChange})
		d.evMask |= evChange.mask()
	}}
}

// FieldType sets the type of an Input ("text", "password", "email",
// "search", "url", "tel", "number") or of a Button ("submit", "button",
// "reset").
func FieldType(s string) Prop {
	return formProp("Type", fpType, func(fp *formProps) { fp.typ, fp.hasType = s, true })
}

// Rows sets the number of lines a Textarea is tall (2 by default).
func Rows(n int) Prop {
	return formProp("Rows", fpRows, func(fp *formProps) { fp.rows = max(n, 0) })
}

// Placeholder sets the text a text field shows while it is empty.
func Placeholder(s string) Prop {
	return formProp("Placeholder", fpPlaceholder, func(fp *formProps) { fp.placeholder = s })
}

// ReadOnly makes a text field read-only: focusable, selectable and
// copyable, but not editable (HTML readonly).
func ReadOnly(on bool) Prop {
	return formProp("ReadOnly", fpReadOnly, func(fp *formProps) { fp.readOnly = on })
}

// MaxLength limits what the user can type into a text field to n UTF-16
// code units (HTML maxlength); 0 or less means no limit.
func MaxLength(n int) Prop {
	return formProp("MaxLength", fpMaxLength, func(fp *formProps) { fp.maxLength = n })
}

// AutoComplete is HTML's autocomplete hint. It is accepted for
// familiarity; Tela has no autofill.
func AutoComplete(s string) Prop {
	return formProp("AutoComplete", fpAutoComplete, nil)
}

// SpellCheck is HTML's spellcheck hint. It is accepted and ignored: Tela
// has no spell checker.
func SpellCheck(on bool) Prop {
	return formProp("SpellCheck", fpSpellCheck, nil)
}

// Name names a text field, a button or a Choice in its form (HTML's name).
func Name(s string) Prop {
	return formProp("Name", fpName, func(fp *formProps) { fp.name = s })
}

// OwnValue is for a component with a text field that shows its value as people
// read it, such as a number in a language: a form sends what sent returns in place
// of the text, and when it is reset the component does it, unless reset is nil. It
// is not exposed by tela or h.
func OwnValue(sent func() string, reset func()) Prop {
	return Prop{name: "OwnValue", apply: func(d *desc) {
		if d.fp == nil {
			d.fp = &formProps{}
		}
		d.fp.sent, d.fp.reset = sent, reset
	}}
}

// sentValue is what a form sends for f.
func (f *field) sentValue() string {
	if fp := f.props(); fp.sent != nil {
		return fp.sent()
	}
	return f.ed.RawValue()
}

// FormAction is what a Form does when it is submitted and no OnSubmit handler
// prevented it, as the action of an HTML form (web.SubmitTo).
type FormAction struct {
	// Key names it in the page that a server makes: the browser sends the form
	// there by itself, without a program (ADR-364).
	Key string
	// Takes reports whether it has a use for a field of this name.
	Takes func(name string) bool
	// Files says that a field that it takes is a file.
	Files bool
	// Submit gets the fields that have a name and are not disabled, in the
	// order of the tree. reset restores the DefaultValue of the uncontrolled
	// ones, for when the form is done; it may be called later.
	Submit func(fields []FormField, reset func())
}

// FormKey is the name of the field that says, in a form that the browser sends,
// which one of the page it is: the FormAction's Key, and its place among those
// with that Key, and the token of the visitor (ADR-420).
const FormKey = "_tela"

// FormField is what a field of a form that is submitted has: a text, or a file.
type FormField struct {
	Name, Value string
	File        *FormFile
}

// FormFile is a file in a form.
type FormFile struct {
	Name string // without folders
	Open func() (io.ReadSeekCloser, error)
}

// SubmitTo gives a Form its action.
func SubmitTo(a *FormAction) Prop {
	return formProp("SubmitTo", fpAction, func(fp *formProps) { fp.action = a })
}

// For makes a Label label the element whose ID is id.
func For(id string) Prop {
	return formProp("For", fpFor, func(fp *formProps) { fp.forID = id })
}

// ID gives a primitive an identifier, unique in its tree (h.ID), that
// Label's For refers to.
func ID(id string) Prop {
	return Prop{name: "ID", apply: func(d *desc) { d.id = id }}
}

// checkFormProps panics when form props are given to an element that
// does not take them (Primitive).
func checkFormProps(kind style.Kind, d *desc) {
	fp := d.fp
	field := kind.IsTextField()
	for bit := uint32(1); bit <= fpFor; bit <<= 1 {
		if fp.set&bit == 0 {
			continue
		}
		ok := true
		switch {
		case bit&fpFieldOnly != 0:
			ok = field
		case bit == fpType:
			ok = kind == style.KindInput || kind == style.KindButton
		case bit == fpName:
			ok = field || kind == style.KindButton || d.choice != nil
			if c := d.choice; c != nil && c.NoText != "" && fp.name != "" {
				panic(fmt.Sprintf("tela: Name(%q) on a %v whose keys are of type %s: a form sends strings, numbers and bools", fp.name, c.Kind, c.NoText))
			}
		case bit == fpRows:
			ok = kind == style.KindTextarea
		case bit == fpAction:
			ok = kind == style.KindForm
		case bit == fpFor:
			ok = kind == style.KindLabel
		}
		if !ok {
			panic(fmt.Sprintf("tela: %s on <%v>: %s", fpNames[bit], kind, fpWhere(bit)))
		}
	}
	if fp.hasValue && fp.bind != nil {
		panic(fmt.Sprintf("tela: Value and BindValue on one <%v>: use one of them", kind))
	}
	if fp.hasType {
		names := fieldTypeNames[:]
		if kind == style.KindButton {
			names = buttonTypeNames[:]
		}
		for _, n := range names {
			if fp.typ == n {
				return
			}
		}
		if devNow() {
			panic(fieldTypeMessage(fp.typ, fmt.Sprintf("<%v>", kind), names))
		}
	}
}

// fieldTypeMessage is the dev-mode message of a Type that on (an element
// such as "<input>", or "" when unknown) does not take (CheckFieldType).
func fieldTypeMessage(typ, on string, names []string) string {
	where := ""
	if on != "" {
		where = " on " + on
	}
	msg := fmt.Sprintf("tela: Type(%q)%s: unknown type; use one of %s", typ, where, strings.Join(names, ", "))
	if s := closestName(typ, names); s != "" {
		msg = fmt.Sprintf("tela: Type(%q)%s: unknown type; did you mean %q? (types: %s)", typ, where, s, strings.Join(names, ", "))
	}
	return msg
}

// fpWhere says which elements take a form prop.
func fpWhere(bit uint32) string {
	switch {
	case bit&fpFieldOnly != 0:
		return "only Input and Textarea take it"
	case bit == fpType:
		return "only Input (text, password, email...) and Button (submit, button, reset) take it"
	case bit == fpName:
		return "only Input, Textarea, Button and an element with the props of a checkbox, a radio or a select of package aria take it"
	case bit == fpRows:
		return "only Textarea takes it"
	case bit == fpAction:
		return "only Form takes it"
	}
	return "only Label takes it (give the labeled element an Id)"
}

// closestName returns the name closest to s, or "".
func closestName(s string, names []string) string {
	best, bestD := "", 1<<30
	for _, n := range names {
		if d := editdist.Distance(strings.ToLower(s), n); d < bestD {
			best, bestD = n, d
		}
	}
	if bestD <= max(2, len(best)/3) {
		return best
	}
	return ""
}

// fieldTypeOf returns the type of an Input node (text by default and for
// unknown types outside dev mode).
func fieldTypeOf(d *desc) fieldType {
	if d.fp != nil && d.fp.hasType && d.elem == style.KindInput {
		for i, n := range fieldTypeNames {
			if d.fp.typ == n {
				return fieldType(i)
			}
		}
	}
	return fieldText
}

// DefaultButtonType sets the type a Button has when no Type is given,
// where HTML's default is "submit": a press hook of package aria makes
// "button" the default of the element it is on, because the hook runs the
// activation itself (see ActivateButton), and a Button that is a switch, a
// select's trigger or a menu button must not be taken by a Form for its
// default button: Enter in a text field would press it. An explicit Type
// wins, whatever the order of the props. It takes no check on the element
// kind, so it may be on any element; an element other than a Button whose
// type it makes "submit" (a Div made a submit button by the hook) is a
// submit button for the Form's implicit submission too (submitButton).
// For package aria; it is not exposed by tela or h.
func DefaultButtonType(typ string) Prop {
	return Prop{name: "DefaultButtonType", apply: func(d *desc) { d.buttonDefault = typ }}
}

// buttonType returns the type of a Button: submit (the default), button
// or reset.
func buttonType(d *desc) string {
	if d.fp != nil && d.fp.hasType {
		for _, n := range buttonTypeNames {
			if d.fp.typ == n {
				return n
			}
		}
	}
	if d.buttonDefault != "" {
		return d.buttonDefault
	}
	return "submit"
}

// ---------------------------------------------------------------------
// The field.

// field is the state of a text field box.
type field struct {
	t     *Tree
	el    *Element
	bx    *Box
	typ   fieldType
	multi bool
	ed    *edit.Editor

	// bind is the bound Value (BindValue) and bobs its subscription.
	bind *Value[string]
	bobs *observer
	// edited reports that the value was last changed by a user edit
	// (HTML's rule for tooLong); raw is RawValue after the last event,
	// to fire OnChange only when it changed.
	edited bool
	raw    string

	// lay is the layout of the editor's Display, built from layVer with
	// the styles ts and ps; brokeAt is the width its lines were broken
	// (or, for an Input, aligned) at.
	lay     *text.Layout
	layVer  uint64
	ts      text.TextStyle
	ps      text.ParagraphStyle
	brokeAt float32
	// ph is the placeholder's layout, phKey what it was built from.
	ph      *text.Layout
	phText  string
	phTS    text.TextStyle
	phPS    text.ParagraphStyle
	phBroke float32
	// empty is a layout of no text in the field's style (its line
	// height).
	empty            *text.Layout
	emptyTS          text.TextStyle
	emptyPS          text.ParagraphStyle
	scrollX          float32 // an Input's horizontal scroll
	paintDirty       bool    // its layer must be recorded again
	revealQueued     bool    // in Tree.frev.q: its caret reveal waits for a layout
	revealPad        bool    // the queued reveal counts the padding (revealNowBy)
	selStart, selEnd int     // the selection of the last select check
	// stAt is the Tree's stGen when fieldStates last ran on it.
	stAt uint64
}

// textField returns the field of el, or nil.
func textField(el *Element) *field {
	if el == nil || el.kind != elemPrimitive || el.box == nil {
		return nil
	}
	return el.box.fld
}

// alive reports whether f is still the field of a mounted element.
func (f *field) alive() bool { return f.el.mounted && f.bx.fld == f }

// props returns the form props of the field's node.
func (f *field) props() *formProps {
	if fp := f.el.node.d.fp; fp != nil {
		return fp
	}
	return &noFormProps
}

var noFormProps formProps

// readOnly reports whether the user cannot edit the field: ReadOnly or
// disabled.
func (f *field) readOnly() bool {
	return f.props().readOnly || f.el.istate&style.StateDisabled != 0 || outermostDisabled(f.el) != nil
}

// options returns the editor options for the field's props.
func (f *field) options() edit.Options {
	fp := f.props()
	o := edit.Options{
		Multiline: f.multi,
		Password:  f.typ == fieldPassword,
		ReadOnly:  fp.readOnly,
		MaxLength: fp.maxLength,
		Now:       f.t.clock,
	}
	if f.t.flavor == platform.FlavorWindows {
		o.Words = edit.WordsWindows
	}
	return o
}

// clock is the tree's clock for the editor's undo grouping: the latest
// time of the backend clock it saw.
func (t *Tree) clock() time.Duration { return t.scr.now }

// mountField creates the field of a text field being mounted.
func (t *Tree) mountField(el *Element) {
	d := el.node.d
	f := &field{t: t, el: el, bx: el.box, multi: d.elem == style.KindTextarea, typ: fieldTypeOf(d), brokeAt: nan32()}
	el.box.fld = f
	fp := f.props()
	initial := fp.defValue
	switch {
	case fp.hasValue:
		initial = fp.value
	case fp.bind != nil:
		initial = *fp.bind.cur.Load()
	}
	f.ed = edit.New(initial, f.options())
	at := f.firstCaret()
	f.ed.Select(at, at)
	f.raw = f.ed.RawValue()
	f.selStart, f.selEnd = at, at
	f.bindTo(fp.bind)
	t.fieldStates(f)
}

// firstCaret returns where the caret of a field is before anything moves it: at
// the end of an Input's text and at the start of a Textarea's, as Chromium does
// with what React does: it sets the property value of an input, which moves the
// caret, and writes a textarea's text as its content, which does not.
func (f *field) firstCaret() int {
	if f.multi {
		return 0
	}
	return len(f.ed.Value())
}

// updateField brings the field of el up to date with its new node.
func (t *Tree) updateField(el *Element, old *desc) {
	f := el.box.fld
	if f == nil {
		return
	}
	d := el.node.d
	fp := f.props()
	var ofp *formProps
	if old.fp != nil {
		ofp = old.fp
	} else {
		ofp = &noFormProps
	}
	if typ := fieldTypeOf(d); typ != f.typ {
		f.typ = typ
	}
	if o := f.options(); !sameOptions(o, f.ed.Options()) {
		composing := f.ed.Composing()
		r := f.ed.SetOptions(o)
		if composing && !f.ed.Composing() {
			t.ime.reset = true
		}
		f.edited = f.edited && !r.ValueChanged
		t.fieldChanged(f, r)
	}
	if ofp.placeholder != fp.placeholder || ofp.rows != fp.rows {
		f.ph = nil
		t.fieldResized(f)
		f.markPaint()
	}
	if ofp.rows != fp.rows {
		t.markContent(f.bx) // its height, when its class gives none
		t.dirty()
	}
	f.bindTo(fp.bind)
	if fp.hasValue {
		t.setFieldValue(f, fp.value)
	}
	t.fieldStates(f)
}

// sameOptions reports whether two editor options are the same for the
// editor (the clock is always the tree's).
func sameOptions(a, b edit.Options) bool {
	return a.Multiline == b.Multiline && a.Password == b.Password && a.ReadOnly == b.ReadOnly &&
		a.MaxLength == b.MaxLength && a.Words == b.Words
}

// unmountField ends what the field of el holds on the tree.
func (t *Tree) unmountField(el *Element) {
	f := el.box.fld
	if f == nil {
		return
	}
	dropObserver(f.bobs)
	if t.caret.f == f {
		t.caret = caretState{}
	}
	if t.in.fdrag != nil && t.in.fdrag.f == f {
		t.in.fdrag = nil
	}
	if t.in.fsel != nil && t.in.fsel.f == f {
		t.in.fsel = nil
	}
	if t.touch.f == f {
		t.touchOff()
	}
	if t.dnd.caret == f {
		t.dnd.caret = nil
	}
}

// bindTo subscribes the field to v (BindValue), or ends its
// subscription.
func (f *field) bindTo(v *Value[string]) {
	if v == f.bind {
		return
	}
	t := f.t
	f.bind = v
	if v == nil {
		dropObserver(f.bobs)
		return
	}
	if f.bobs == nil {
		f.bobs = &observer{kind: obsField, box: f.bx}
	}
	t.resubscribe(f.bobs, []*valueCore{&v.valueCore})
	t.setFieldValue(f, *v.cur.Load())
}

// bindChanged follows a change of the bound Value (obsField).
func (t *Tree) bindChanged(b *Box) {
	f := b.fld
	if f == nil || f.bind == nil || !f.alive() {
		return
	}
	t.setFieldValue(f, *f.bind.cur.Load())
}

// setFieldValue sets the value of f programmatically (a controlled or
// bound value): nothing when it is the value shown (with the preedit of a
// composition), else the caret goes to the end and the history is
// cleared, and a composition in progress is canceled (the IME is reset).
func (t *Tree) setFieldValue(f *field, s string) {
	if s == f.ed.RawValue() {
		return
	}
	composing := f.ed.Composing()
	r := f.ed.SetText(s, edit.ResetHistory)
	if composing {
		t.ime.reset = true
	}
	f.edited = false
	f.raw = f.ed.RawValue()
	t.fieldChanged(f, r)
	f.noteSelect()
}

// restoreControlled shows the Value prop again after an event (React's
// restoreControlledState) when the app did not change it.
func (t *Tree) restoreControlled(f *field) {
	if !f.alive() {
		return
	}
	if fp := f.props(); fp.hasValue {
		t.setFieldValue(f, fp.value)
	}
}

// fieldChanged updates what depends on the editor after an operation:
// the layout, the size of a field sized to its content, a Textarea's
// extents, the caret in view, the states and the painting.
func (t *Tree) fieldChanged(f *field, r edit.Result) { t.fieldChangedBy(f, r, true) }

// fieldChangedBy is fieldChanged; pad false reveals the caret without the
// padding at the ends of a Textarea's horizontal overflow (revealNowBy):
// a caret the pointer placed, which is under it. A field without the focus
// stays where it is, as in Chromium, until it gets it (fieldFocused).
func (t *Tree) fieldChangedBy(f *field, r edit.Result, pad bool) {
	if !r.ValueChanged && !r.SelectionChanged && !r.DisplayChanged {
		return
	}
	t.semMark(f.el, semSelf)
	if r.DisplayChanged {
		t.fieldResized(f)
		t.fieldStates(f)
	}
	if r.ValueChanged {
		t.autoDirChanged(f.el) // Dir("auto") follows the value
	}
	if t.foc.el == f.el {
		f.revealBy(pad)
	}
	f.markPaint()
}

// fieldResized lays the field out again when its size, or where its text
// starts, depends on its content (field-sizing-content; align-content), and updates a Textarea's extents.
func (t *Tree) fieldResized(f *field) {
	if cs := f.bx.cs; cs != nil && (cs.FieldSizing == style.FieldSizingContent || f.multi && alignsText(cs)) {
		t.markContent(f.bx)
		t.dirty()
		return
	}
	if s := f.bx.scr; s != nil && f.multi && t.layoutCurrent() {
		t.extents(s)
		if t.guttersStale(s) {
			// With classic scrollbars an overflow: auto axis reserves its
			// gutter only while it overflows (updateGutters): the edit
			// that makes a line overflow (or stop overflowing) for the
			// first time lays the field out again, once.
			t.engine.MarkDirty(f.bx)
			t.dirty()
		}
	}
}

// markPaint asks for the field's layer to be recorded again in the next
// frame (a paint-only frame when nothing else changed).
func (f *field) markPaint() {
	t := f.t
	f.paintDirty = true
	t.semMark(f.el, semSelf) // its value, caret and selection
	t.requestRepaint()
}

// fieldStates sets the read-only:, placeholder-shown: and invalid: states
// of f. A read-only or disabled field (ReadOnly, Disabled on it or an
// ancestor) is barred from constraint validation (HTML), so it never
// matches invalid:, whatever its value, as in Chromium; its value is
// checked again once it is editable.
func (t *Tree) fieldStates(f *field) {
	t.stGen++
	f.stAt = t.stGen
	el := f.el
	fp := f.props()
	ro := f.readOnly()
	raw := f.ed.RawValue()
	shown := fp.placeholder != "" && raw == ""
	invalid := !ro && (f.typeMismatch(raw) ||
		f.edited && fp.maxLength > 0 && utf16x.Len(f.ed.Value()) > fp.maxLength)
	t.setState(el, style.StateReadOnly, ro)
	t.setState(el, style.StatePlaceholderShown, shown)
	t.setState(el, style.StateInvalid, invalid)
}

// disabledChanged updates the field states of the text fields below el,
// whose Disabled changed (its update calls it after reconciling its
// children, with since the Tree's stGen at the change): a field inside a
// disabled element is disabled too (read-only:, and barred from
// invalid:), and its own node, which may be unchanged, does not tell it.
// It skips the subtrees of descendants that are disabled themselves
// (their fields' state does not change) and the fields whose states were
// updated since the change (by their own update, or their mount, in the
// reconciliation: those saw el's new state).
func (t *Tree) disabledChanged(el *Element, since uint64) {
	for _, c := range el.children {
		if c.kind == elemPrimitive {
			if c.istate&style.StateDisabled != 0 {
				continue
			}
			if f := c.box.fld; f != nil && f.stAt <= since {
				t.fieldStates(f)
			}
		}
		t.disabledChanged(c, since)
	}
}

// typeMismatch reports HTML's type mismatch of an email or url value
// (an empty value matches).
func (f *field) typeMismatch(v string) bool {
	if v == "" {
		return false
	}
	switch f.typ {
	case fieldEmail:
		return !validEmail(v)
	case fieldURL:
		return !validURL(v)
	}
	return false
}

// validEmail reports whether s is a valid e-mail address (HTML's
// definition, without the multiple attribute): a local part of
// atext and dots, "@", and a domain of labels of letters, digits and
// hyphens that neither start nor end with a hyphen.
func validEmail(s string) bool {
	at := strings.IndexByte(s, '@')
	if at <= 0 || at == len(s)-1 || strings.IndexByte(s[at+1:], '@') >= 0 {
		return false
	}
	for i := 0; i < at; i++ {
		c := s[i]
		if !(isAlnum(c) || strings.IndexByte(".!#$%&'*+/=?^_`{|}~-", c) >= 0) {
			return false
		}
	}
	for _, lab := range strings.Split(s[at+1:], ".") {
		if lab == "" || len(lab) > 63 || lab[0] == '-' || lab[len(lab)-1] == '-' {
			return false
		}
		for i := 0; i < len(lab); i++ {
			if !isAlnum(lab[i]) && lab[i] != '-' {
				return false
			}
		}
	}
	return true
}

func isAlnum(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}

// validURL reports whether s is a valid absolute URL, approximating the
// URL Standard as Chromium applies it: a scheme, and a host for the
// special schemes.
func validURL(s string) bool {
	u, err := url.Parse(s)
	if err != nil || u.Scheme == "" {
		return false
	}
	c := u.Scheme[0]
	if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z') {
		return false
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https", "ws", "wss", "ftp":
		return u.Host != ""
	}
	return true
}

// fieldRestyled follows a new style of f: a change of what its text is
// laid out with lays the field out again; anything else only repaints.
func (t *Tree) fieldRestyled(f *field, old, cs *style.ComputedStyle) {
	f.markPaint()
	if old == nil {
		return
	}
	ots, nts := f.textStyle(old), f.textStyle(cs)
	ots.Paint, nts.Paint = nil, nil // colors do not lay out
	ots.Decoration.Paint, nts.Decoration.Paint = nil, nil
	if !sameTextStyle(&ots, &nts) || f.paraStyle(old) != f.paraStyle(cs) || old.FieldSizing != cs.FieldSizing ||
		old.Placeholder != cs.Placeholder || t.classicBars(old) != t.classicBars(cs) {
		t.markContent(f.bx) // a new layout style is remapped
		f.ph = nil
	}
}

// ---------------------------------------------------------------------
// Layout.

// paraStyle returns the paragraph style of the field's text: an Input's
// line never wraps (white-space: pre); neither truncates.
func (f *field) paraStyle(cs *style.ComputedStyle) text.ParagraphStyle {
	ps := cs.ParagraphStyle()
	ps.TextOverflow, ps.LineClamp = text.TextOverflow(0), 0
	ps.FinalLine = true
	if !f.multi {
		ps.WhiteSpace = text.WhiteSpacePre
	}
	return ps
}

// textStyle returns the text style of the field's text. An Input lays its
// line out with line-height: normal, as Chromium's inner editor does
// (TextControlInnerEditorElement::CreateInnerEditorStyle), when its font
// size is at least its line height in whole device pixels ("do not allow
// line-height to be smaller than our default") or when its height is a
// percentage or a length larger than that line height ("remove
// line-height if the INPUT fixed height is taller than the line-height",
// border and padding included whatever the box-sizing): then the font's
// content area is what is centered in its content box (h-9 with
// text-sm). Measured against Chromium 154 (ADR-159).
func (f *field) textStyle(cs *style.ComputedStyle) text.TextStyle {
	ts := cs.TextStyle()
	ts.Invisible = false // an invisible field is not painted at all
	if f.multi {
		return ts
	}
	var lh float64
	switch ts.LineHeight.Kind {
	case text.LineHeightScale:
		lh = float64(float64(ts.LineHeight.Value) * float64(ts.Size))
	case text.LineHeightPx:
		lh = float64(ts.LineHeight.Value)
	default:
		return ts
	}
	k := float64(f.t.scale)
	dev := math.Trunc(lh * k) // Blink's int ComputedLineHeight, in device px
	h := cs.Height
	if float64(ts.Size)*k >= dev || (h.Kind == style.DimLength && (h.HasPercent() || float64(h.Px)*k > dev)) {
		ts.LineHeight = text.LineHeight{}
	}
	return ts
}

// rescale follows a new scale of the tree: the field's layouts are
// quantized for it (text.Layout.SetScale), their lines broken again, and
// the field laid out again (an Input's line height is in device pixels,
// and textStyle depends on the scale).
func (f *field) rescale() {
	s := f.t.scale
	for _, l := range []*text.Layout{f.lay, f.ph, f.empty} {
		if l != nil {
			l.SetScale(s)
		}
	}
	f.brokeAt, f.phBroke = nan32(), nan32()
	f.t.markContent(f.bx)
	f.markPaint()
	f.t.dirty()
}

// reshape drops the field's layouts, which layout, placeholder and
// lineHeight make again with the tree's fonts (the desktop's families
// changed, fonts.go), and lays the field out again.
func (f *field) reshape() {
	f.lay, f.ph, f.empty = nil, nil, nil
	f.brokeAt, f.phBroke = nan32(), nan32()
	f.t.markContent(f.bx)
	f.markPaint()
	f.t.dirty()
}

// layout returns the layout of the editor's Display, rebuilt when the
// display or the style changed and broken (aligned, for an Input) at the
// width of the field's text area; nil before the field has a style.
func (f *field) layout() *text.Layout {
	cs := f.bx.cs
	if cs == nil {
		return nil
	}
	return f.layoutAt(cs, f.textWidth())
}

// layoutAt is layout at width w.
func (f *field) layoutAt(cs *style.ComputedStyle, w float32) *text.Layout {
	t := f.t
	ts, ps := f.textStyle(cs), f.paraStyle(cs)
	if f.lay == nil || f.layVer != f.ed.DisplayVersion() || f.ps != ps || !sameTextStyle(&f.ts, &ts) {
		f.lay = text.NewLayout(t.fonts, &text.Paragraph{Text: f.ed.Display(), Style: ps, Default: ts, Scale: t.scale})
		t.stats.Shapes++
		f.layVer, f.ts, f.ps = f.ed.DisplayVersion(), ts, ps
		f.brokeAt = nan32()
	}
	if f.lay.Scale() != t.scale {
		f.lay.SetScale(t.scale)
		f.brokeAt = nan32()
	}
	if f.brokeAt != w {
		switch {
		case f.multi:
			f.lay.BreakLines(w)
			t.stats.Breaks++
		case math.IsInf(float64(w), 1):
			return f.lay // a measurement: the line is never broken
		case f.lay.RTL():
			// A right-to-left line that overflows starts at the right
			// edge and runs off to the left (negative x): the start
			// shows at scrollX 0, and scrollXRange goes negative.
			f.lay.AlignTo(w)
		default:
			f.lay.AlignTo(max(w, f.lay.MaxContentWidth()))
		}
		f.brokeAt = w
	}
	return f.lay
}

// placeholder returns the layout of the placeholder at width w, nil
// without one.
func (f *field) placeholder(cs *style.ComputedStyle, w float32) *text.Layout {
	s := f.props().placeholder
	if s == "" {
		f.ph = nil
		return nil
	}
	if !f.multi {
		s = strings.Map(func(r rune) rune {
			if r == '\n' || r == '\r' {
				return -1 // HTML strips line breaks from an input's placeholder
			}
			return r
		}, s)
	}
	ts, ps := f.placeholderStyle(cs), f.paraStyle(cs)
	if f.ph == nil || f.phText != s || f.phPS != ps || !sameTextStyle(&f.phTS, &ts) {
		f.ph = text.NewLayout(f.t.fonts, &text.Paragraph{Text: s, Style: ps, Default: ts, Scale: f.t.scale})
		f.phText, f.phTS, f.phPS = s, ts, ps
		f.phBroke = nan32()
	}
	if f.ph.Scale() != f.t.scale {
		f.ph.SetScale(f.t.scale)
		f.phBroke = nan32()
	}
	if f.phBroke != w {
		switch {
		case f.multi:
			f.ph.BreakLines(w)
		case math.IsInf(float64(w), 1):
			return f.ph
		default:
			f.ph.AlignTo(max(w, f.ph.MaxContentWidth()))
		}
		f.phBroke = w
	}
	return f.ph
}

// placeholderStyle returns the placeholder's text style: its
// placeholder: classes, or the field's text in its color at half opacity
// (Tailwind's Preflight: color-mix(in oklab, currentcolor 50%,
// transparent)).
func (f *field) placeholderStyle(cs *style.ComputedStyle) text.TextStyle {
	if cs.Placeholder != nil {
		c := style.ComputedStyle{Text: *cs.Placeholder}
		ts := c.TextStyle()
		if !f.multi && f.textStyle(cs).LineHeight.Kind == text.LineHeightNormal {
			// An Input's placeholder sits where its value does
			// (Chromium; see textStyle).
			ts.LineHeight = text.LineHeight{}
		}
		return ts
	}
	ts := f.textStyle(cs)
	col := cs.Text.Color
	col.A = float32(col.A * 0.5)
	ts.Paint = col
	return ts
}

// lineHeight returns the height of one line of the field's text: the
// line box of an empty line in its style.
func (f *field) lineHeight(cs *style.ComputedStyle) float32 {
	ts, ps := f.textStyle(cs), f.paraStyle(cs)
	if f.empty == nil || f.emptyPS != ps || !sameTextStyle(&f.emptyTS, &ts) {
		f.empty = text.NewLayout(f.t.fonts, &text.Paragraph{Text: "", Style: ps, Default: ts, Scale: f.t.scale})
		f.emptyTS, f.emptyPS = ts, ps
	}
	f.empty.SetScale(f.t.scale)
	return f.empty.Line(0).Height
}

// contentBox returns the field's content box size from its last layout,
// and the width its text breaks at (a Textarea's classic scrollbar
// gutter left out).
func (f *field) textWidth() float32 {
	l := f.bx.ld.Layout()
	w := l.Size.W - l.Border.Left - l.Border.Right - l.Padding.Left - l.Padding.Right - l.ScrollbarSize.W
	return max(w, 0)
}

// charWidths returns Chromium's average and maximum character widths of
// the field's primary font (see the comment at the top of field.go), in
// device pixels at display scale k: Chromium sizes the font for the
// device and rounds them there, so a 14 px Input is 219.5 px wide at x2
// and 220 at x1.
func (f *field) charWidths(cs *style.ComputedStyle, k float32) (avg, maxW float32) {
	ts := cs.TextStyle()
	size := cs.Text.FontSize
	face := f.t.fonts.Face(text.Query{Families: ts.Families, Weight: ts.Weight, Style: ts.Style, Stretch: ts.Stretch}, size)
	if face == nil {
		return float32(size * 0.5 * k), float32(size * k)
	}
	m := face.Metrics().Scale(float32(size * k))
	avg = m.AvgCharWidth
	if r := float32(math.Round(float64(avg))); r > avg {
		avg = r
	}
	return avg, float32(math.Floor(float64(m.MaxCharWidth) + 0.5))
}

// textareaRows returns the Rows of a Textarea (2 by default).
func (f *field) textareaRows() int {
	if r := f.props().rows; r > 0 {
		return r
	}
	return 2
}

// caretWidth is the width of the caret and of the room an Input keeps for
// it after its text (Chromium's).
const caretWidth = 1

// measure implements layout.Measurer for a text field (see the comment at
// the top of field.go).
func (f *field) measure(in layout.MeasureInput) layout.Measurement {
	cs := f.bx.cs
	if cs == nil {
		return knownOnly(in)
	}
	lh := f.lineHeight(cs)
	content := cs.FieldSizing == style.FieldSizingContent
	var m layout.Measurement
	switch {
	case in.HasWidth:
		m.Width = in.Width
	case content:
		// Chromium: the text's width, the caret's when there is none. A
		// Textarea wraps, so it is fit-content: its min-content width is
		// its longest word, not its line (Chromium 155: a Textarea with
		// long text fits its card's 1fr column through a Field-like
		// wrapper, and is as wide as "jumps" plus its padding in a
		// w-min box; ADR-268).
		w, minW := float32(0), float32(0)
		if lay := f.layoutAt(cs, float32(math.Inf(1))); lay != nil {
			w, minW = lay.MaxContentWidth(), lay.MinContentWidth()
		}
		if ph := f.placeholder(cs, float32(math.Inf(1))); ph != nil && f.ed.RawValue() == "" {
			w, minW = max(w, ph.MaxContentWidth()), max(minW, ph.MinContentWidth())
		}
		m.Width = max(w, caretWidth)
		if f.multi {
			minW = max(minW, caretWidth)
			switch in.AvailableWidth.Kind {
			case layout.MinContentSpace:
				m.Width = minW
			case layout.Definite:
				m.Width = max(min(m.Width, in.AvailableWidth.Value), minW)
			}
		}
	default:
		k := f.t.scale
		if !(k > 0) {
			k = 1
		}
		avg, mx := f.charWidths(cs, k)
		if f.multi {
			m.Width = float32(math.Ceil(float64(avg)*float64(20))) / k
			if f.t.classicBars(cs) {
				m.Width += classicGutter
			}
		} else {
			m.Width = float32(math.Ceil(float64(avg)*19+float64(mx))) / k
		}
	}
	switch {
	case in.HasHeight:
		m.Height = in.Height
	case !f.multi:
		m.Height = lh
	case content:
		m.Height = f.textHeight(cs, m.Width)
	default:
		m.Height = float32(lh * float32(f.textareaRows()))
	}
	if f.multi && in.Final && alignsText(cs) {
		w := m.Width
		if in.AvailableWidth.Kind == layout.Definite {
			w = in.AvailableWidth.Value
		}
		m.ContentHeight, m.HasContentHeight = f.textHeight(cs, w), true
	}
	if !f.multi {
		m.Clipped = true
		// The line is centered in the content box: in a full layout the
		// available height is the final content box.
		h := m.Height
		if in.Final && !in.HasHeight && in.AvailableHeight.Kind == layout.Definite {
			h = in.AvailableHeight.Value
		}
		if lay := f.layoutAt(cs, max(m.Width, 0)); lay != nil {
			ln := lay.Line(0)
			m.Baseline, m.HasBaseline = (h-ln.Height)/2+ln.Baseline, true
		}
	}
	return m
}

// alignsText reports whether align-content may move the text of a Textarea.
func alignsText(cs *style.ComputedStyle) bool { return alignOf(cs.AlignContent) != layout.AlignNormal }

// textHeight returns the height of a Textarea's text at width w: of its
// placeholder's when it is empty and that is higher, and of a line at least.
func (f *field) textHeight(cs *style.ComputedStyle, w float32) float32 {
	h := f.lineHeight(cs)
	if lay := f.layoutAt(cs, w); lay != nil {
		h = max(h, lay.Height())
	}
	if ph := f.placeholder(cs, w); ph != nil && f.ed.RawValue() == "" {
		h = max(h, ph.Height())
	}
	return h
}

// lineOffset returns the offset of an Input's line in its content box:
// centered vertically.
func (f *field) lineOffset() float32 {
	cs := f.bx.cs
	if cs == nil || f.multi {
		return 0
	}
	l := f.bx.ld.Layout()
	ch := l.Size.H - l.Border.Top - l.Border.Bottom - l.Padding.Top - l.Padding.Bottom
	return (ch - f.lineBox(cs)) / 2
}

// lineBox returns the height of an Input's line as laid out: with
// line-height: normal, taller than lineHeight when the text falls back to
// a font with a larger ascent or descent (Noto Sans Arabic after Inter),
// as Blink's inner editor line is. Chromium centers that line, not the
// empty one, in the content box (measured in Chromium 155,
// TestChromiumInputFallbackBaselines).
func (f *field) lineBox(cs *style.ComputedStyle) float32 {
	if lay := f.layout(); lay != nil {
		return lay.Line(0).Height
	}
	return f.lineHeight(cs)
}

// placeholderDY returns how far below the field's text origin an Input's
// placeholder ph is painted: its baseline on the baseline of the field's
// (empty) line, as Chromium aligns its placeholder with its inner editor,
// whatever the placeholder's font size or fallback fonts. A Textarea's
// starts at the origin.
func (f *field) placeholderDY(lay, ph *text.Layout) float32 {
	if f.multi || lay == nil || ph == nil {
		return 0
	}
	return lay.Line(0).Baseline - ph.Line(0).Baseline
}

// textOrigin returns the origin of the field's text layout relative to
// its border box, before a Textarea's scroll offset: the content box,
// moved by an Input's horizontal scroll and centered line.
func (f *field) textOrigin() (x, y float32) {
	l := f.bx.ld.Layout()
	x, y = l.Border.Left+l.Padding.Left, l.Border.Top+l.Padding.Top
	if !f.multi {
		x -= f.scrollX
		y += f.lineOffset()
	}
	return x, y
}

// ---------------------------------------------------------------------
// Keeping the caret in view.

// revealState holds the caret reveals that wait for a layout.
type revealState struct {
	// hold reports that the layout may not be done for the code that
	// runs, and that the code holding it runs the reveals when it ends: a
	// frame from its start (its passive effects, posted functions and
	// scroll handlers, whose updates its build applies) to the end of its
	// scroll phase (which may lay out again; revealFields, or, in a frame
	// with nothing to build or lay out, the end of its layout effects), and
	// the passive effects run outside a frame (FlushEffects,
	// revealAfterEffects), which may queue updates.
	hold bool
	// q are the fields whose reveal waits, in the order they asked.
	q []*field
}

// reveal scrolls the field so that the selection's focus (the caret) is
// visible: an Input's own horizontal scroll, a Textarea's scroll
// container (at once, "nearest"). It needs the field's laid-out content
// box, so while the layout may not be current it waits: in a frame until
// its layout is done (the focus an AutoFocus field takes after the style
// phase, a caret moved by a controlled Value in the build,
// ElementRef.Focus in a passive effect, a posted function or OnScroll
// that runs at the frame's start), in the passive effects run after a
// frame until they end (then at once if they left the layout current,
// else in the next frame: ElementRef.Focus in a UseEffect that also
// resizes the field, whose update that frame applies) and outside a
// frame while a frame's work is pending or an update is queued
// (revealReady: a key that resizes a field-sizing-content Input, a
// handler or a posted function that sets the state resizing the field
// and then focuses it or moves its caret). The content width of a field
// never laid out is zero, which scrolled an AutoFocus Input whose value
// fits by the caret's 1 px, and a width the coming layout changes is
// stale. A field is queued once; only a reveal that waits for a frame's
// work outside a frame requests that frame (whoever holds runs the
// reveals itself).
func (f *field) reveal() { f.revealBy(true) }

// revealBy is reveal; pad false leaves out the padding at the ends of a
// Textarea's horizontal overflow (revealNowBy). A queued reveal counts it
// when any of the reveals it stands for did.
func (f *field) revealBy(pad bool) {
	t := f.t
	if !t.frev.hold && t.revealReady() {
		f.revealNowBy(pad)
		return
	}
	f.revealPad = f.revealPad || pad
	if f.revealQueued {
		return
	}
	f.revealQueued = true
	t.frev.q = append(t.frev.q, f)
	if !t.frev.hold {
		t.requestRepaint() // the frame of the pending work, which runs it
	}
}

// revealReady reports whether a caret reveal not held can run with the
// current layout: in a frame (after its layout; until then the frame
// holds the reveals), and outside a frame when no frame work and no
// update waits, since the next frame's build applies the updates (the
// state a handler, a posted function or a passive effect set before
// asking for the reveal) and may resize the field.
func (t *Tree) revealReady() bool {
	return t.inFrame || !t.changed && !t.updatesQueued()
}

// revealFields runs the caret reveals that waited for the frame's layout,
// after its scroll phase (the extents of a Textarea's scroll container are
// current); the reveals asked for from now on run at once.
func (t *Tree) revealFields() {
	t.frev.hold = false
	t.runReveals()
}

// revealAfterEffects runs the caret reveals that the passive effects run
// outside a frame asked for (FlushEffects): at once when the layout is
// still current (revealReady: the effects left no frame work and no
// update, which the next frame would apply), else in the next frame,
// which it requests (a tree without a frame request reports it with
// Dirty).
func (t *Tree) revealAfterEffects() {
	if len(t.frev.q) == 0 {
		return
	}
	if t.revealReady() {
		t.runReveals()
		return
	}
	t.requestRepaint()
}

// runReveals runs the queued caret reveals with the current layout.
func (t *Tree) runReveals() {
	q := t.frev.q
	if len(q) == 0 {
		return
	}
	for _, f := range q {
		pad := f.revealPad
		f.revealQueued, f.revealPad = false, false
		if f.alive() {
			f.revealNowBy(pad) // never queues: the layout is current
		}
	}
	clear(q)
	t.frev.q = q[:0]
}

// revealNowBy is revealBy with the field's current layout; pad false
// leaves out the padding at the ends of a Textarea's horizontal overflow.
func (f *field) revealNowBy(pad bool) {
	lay := f.layout()
	if lay == nil || f.bx.cs == nil {
		return
	}
	c := lay.Caret(f.ed.Selection().Focus)
	if !f.multi {
		w := f.textWidth()
		lo, hi := f.scrollXRange()
		x := f.scrollX
		switch {
		case c.X < x:
			x = c.X
		case c.X+caretWidth > x+w:
			x = c.X + caretWidth - w
		}
		x = min(max(x, lo), hi)
		if x != f.scrollX {
			f.scrollX = x
			f.markPaint()
		}
		return
	}
	s := f.bx.scr
	if s == nil {
		return
	}
	l := f.bx.ld.Layout()
	top := l.Padding.Top + c.Top
	p := s.pos
	p.Y += nearest(top, top+c.Height, s.pos.Y, s.pos.Y+s.client.H)
	if s.max.X > 0 || s.pos.X != 0 {
		// A Textarea whose lines do not wrap scrolls horizontally too
		// (fieldExtents), in physical offsets (scroller.flip: negative
		// toward the left in a right-to-left field), from lo to hi. Like
		// Blink, the caret's rect is what is revealed, as vertically, so
		// a click near the edge of a scrolled, padded field leaves the
		// text under the pointer where it is. A caret at an end of the
		// overflow (the start of a line at its start edge, the end of the
		// longest line) brings the padding there too (pad), so Home
		// scrolls back to the start and End on the longest line to the
		// extent; a caret placed by the pointer (pad false) does not.
		x := l.Padding.Left + c.X
		px := s.flip(s.pos).X
		lo, hi := float32(0), s.max.X
		if s.rtl {
			lo, hi = -s.max.X, 0
		}
		a, b := x, x+caretWidth
		if pad {
			const near = 0.5 // a caret this close to an end is at it
			if c.X <= lo+near {
				a = lo // the start padding: c.X is x without it
			}
			if b+l.Padding.Right >= hi+s.client.W-near {
				b = hi + s.client.W
			}
		}
		px += nearest(a, b, px, px+s.client.W)
		p.X = s.flip(gfx.Point{X: px}).X
	}
	if p != s.pos {
		f.t.scrollDirect(s, s.clamp(p))
	}
}

// fieldExtents returns the largest scroll offsets of a Textarea's scroll
// container from its text (extents, scroll.go), without a layout of the
// tree.
//
// Horizontally a Textarea scrolls only when its lines do not wrap
// (text-nowrap, whitespace-pre, whitespace-nowrap; newlines still break
// them): then its widest line (or its placeholder's, while the value is
// empty) overflows the content box past the end padding. Lines that
// overflow are start-aligned (text.Layout.AlignTo), so a left-to-right
// field overflows to the right and a right-to-left one to the left, where
// its scroll origin is (scroller.rtl). Like Blink, which gives a scroll
// container that is a root editable element an end padding of 1 px when
// it has none (LayoutBlockFlow::AddOverflowFromInlineChildren), a
// left-to-right field keeps room after the longest line for the caret
// there. Wrapping lines never scroll horizontally (they fit, but for a
// word longer than the field without overflow-wrap).
func (f *field) fieldExtents() (maxX, maxY float32) {
	lay := f.layout()
	if lay == nil {
		return 0, 0
	}
	cs := f.bx.cs
	l := f.bx.ld.Layout()
	w := f.textWidth()
	h := max(lay.Height(), f.lineHeight(cs))
	wide := lay.Width()
	if f.ed.RawValue() == "" {
		if ph := f.placeholder(cs, w); ph != nil {
			h = max(h, ph.Height())
			wide = max(wide, ph.Width())
		}
	}
	clientH := l.Size.H - l.Border.Top - l.Border.Bottom - l.ScrollbarSize.H
	maxY = max(h+l.Padding.Top+l.Padding.Bottom-clientH, 0)
	if f.ps.WhiteSpace.Wraps() { // f.ps is lay's paragraph style (layoutAt)
		return 0, maxY
	}
	room := float32(0)
	if cs.Text.Direction != text.DirectionRTL {
		room = max(caretWidth-l.Padding.Right, 0)
	}
	return max(wide+room-w, 0), maxY
}

func nan32() float32 { return float32(math.NaN()) }
