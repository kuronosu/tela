// The behavior of this file follows React Aria's useNumberField and useSpinButton
// and react-stately's useNumberFieldState
// (https://github.com/adobe/react-spectrum, packages/@react-aria/numberfield,
// packages/@react-aria/spinbutton and packages/@react-stately/numberfield),
// Copyright 2020 Adobe, licensed under the Apache License, Version 2.0.
// Icons embedded in this file are copied unaltered from Lucide
// (https://lucide.dev, lucide-static 1.61.0), Copyright (c) 2026 Lucide Icons and
// Contributors, licensed under the ISC License (the icons derived from Feather are
// MIT, Copyright (c) 2013-present Cole Bemis).
// See THIRD_PARTY.md.

package kit

import (
	"fmt"
	"math/big"
	"strconv"
	"strings"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/aria"
	"github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/i18n"
	"github.com/kuronosu/tela/internal/core"
)

// The icons of NumberInput's buttons, from Lucide (ISC, see THIRD_PARTY.md); the
// chevron down is that of Select.
var (
	numberChevronUp = tela.Icon{SVG: `<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m18 15-6-6-6 6"/></svg>`}
	numberMinus     = tela.Icon{SVG: `<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M5 12h14"/></svg>`}
	numberPlus      = tela.Icon{SVG: `<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M5 12h14"/><path d="M12 5v14"/></svg>`}
)

// NumberButtons is where the two buttons of a [NumberInput] are.
type NumberButtons string

const (
	// NumberStacked, the default, has an arrow up and an arrow down at the end,
	// one over the other.
	NumberStacked NumberButtons = ""
	// NumberSides has a minus at the start and a plus at the end, with the
	// number centered between them: the largest buttons, for a touchscreen or a
	// small amount.
	NumberSides NumberButtons = "sides"
	// NumberEnd has a minus and a plus side by side at the end.
	NumberEnd NumberButtons = "end"
)

// NumberInputStyle is the recipe of [NumberInput].
type NumberInputStyle struct {
	// Root is the field: the box with the border and the focus ring, which
	// holds the text and the buttons.
	Root string
	// Buttons are added to Root for each NumberInput.Buttons, as the other maps
	// are to their part.
	Buttons map[NumberButtons]string
	// Invalid and Disabled are added to Root in those states.
	Invalid, Disabled string
	// Input is the text.
	Input  string
	Inputs map[NumberButtons]string
	// Stepper is the box of the buttons that are together: those of
	// NumberStacked and NumberEnd.
	Stepper map[NumberButtons]string
	// Button is each of the two buttons, and Increase and Decrease are added to
	// one of them. ButtonDisabled is added to one that is at its limit.
	Button             string
	ButtonDisabled     string
	Increase, Decrease map[NumberButtons]string
	// IncreaseTarget and DecreaseTarget are the class of an empty box in a
	// button that is smaller than a pointer needs: it reaches out of the button
	// and takes the pointer for it.
	IncreaseTarget, DecreaseTarget map[NumberButtons]string
	// Icon is the icon of a button.
	Icon  string
	Icons map[NumberButtons]string
}

// The buttons are larger where the user points with a finger. The text is larger
// below the md breakpoint, as in shadcn/ui (text-base md:text-sm). With any pointer the
// two of the default, 17 px tall, have targets of 24 px (WCAG 2.2, 2.5.8), which reach
// 7 px out of the field: less than the 8 of a Field to its label, so that they cover
// nothing around it.
func init() {
	defaultStyle.NumberInput = NumberInputStyle{
		Root: "flex h-9 w-full min-w-0 items-stretch rounded-md border border-input bg-transparent text-base shadow-xs transition-[color,box-shadow] md:text-sm dark:bg-input/30 " +
			"focus-within:border-ring focus-within:ring-[3px] focus-within:ring-ring/50",
		Buttons: map[NumberButtons]string{
			NumberStacked: "",
			NumberSides:   "overflow-hidden",
			NumberEnd:     "",
		},
		Invalid:  "border-destructive focus-within:border-destructive focus-within:ring-destructive/20 dark:focus-within:ring-destructive/40",
		Disabled: "pointer-events-none cursor-not-allowed opacity-50",
		Input: "min-w-0 flex-1 bg-transparent py-1 outline-none selection:bg-primary selection:text-primary-foreground " +
			"placeholder:text-muted-foreground",
		Inputs: map[NumberButtons]string{
			NumberStacked: "px-3",
			NumberSides:   "px-2 text-center",
			NumberEnd:     "ps-3 pe-1",
		},
		Stepper: map[NumberButtons]string{
			NumberStacked: "flex w-7 shrink-0 flex-col border-s border-input pointer-coarse:w-9",
			NumberEnd:     "flex shrink-0 items-center gap-0.5 pe-1.5 pointer-coarse:pe-0.5",
		},
		Button: "relative flex shrink-0 items-center justify-center text-muted-foreground outline-none transition-colors " +
			"hover:bg-accent hover:text-accent-foreground dark:hover:bg-accent/50",
		ButtonDisabled: "pointer-events-none text-muted-foreground/50",
		Increase: map[NumberButtons]string{
			NumberStacked: "min-h-0 flex-1 rounded-se-[calc(var(--radius-md)-1px)] border-b border-input",
			NumberSides:   "w-9 border-s border-input pointer-coarse:w-11",
			NumberEnd:     "size-6 rounded-sm pointer-coarse:size-8",
		},
		Decrease: map[NumberButtons]string{
			NumberStacked: "min-h-0 flex-1 rounded-ee-[calc(var(--radius-md)-1px)]",
			NumberSides:   "w-9 border-e border-input pointer-coarse:w-11",
			NumberEnd:     "size-6 rounded-sm pointer-coarse:size-8",
		},
		IncreaseTarget: map[NumberButtons]string{NumberStacked: "absolute -inset-x-px -top-[7px] bottom-0"},
		DecreaseTarget: map[NumberButtons]string{NumberStacked: "absolute -inset-x-px top-0 -bottom-[7px]"},
		Icon:           "pointer-events-none shrink-0",
		Icons: map[NumberButtons]string{
			NumberStacked: "size-3",
			NumberSides:   "size-4",
			NumberEnd:     "size-4",
		},
	}
}

// NumberInput is a field for a number, of any integer or float type T: React
// Aria's NumberField with the look of [Input]. The user types it, or steps it with
// the arrow keys and the two buttons.
//
//	qty := tela.UseValue(1)
//	kit.NumberInput[int]{Bind: qty, Min: new(1), Max: new(99), AriaLabel: "Quantity"}
//
//	kit.NumberInput[float64]{Bind: price, Min: new(0.0), Step: 0.5}
//
// It has a value always, but with BindOptional, where nil is no number. Its value
// follows the rule of the whole kit: Bind, or Value and OnValueChange, or
// DefaultValue to let the field keep it.
//
// Min and Max are pointers, since 0 is the most common limit and must differ from
// no limit: new(0) makes one, and nil is no limit but that of T.
//
// # Typing
//
// The field takes only what a number of the language has (i18n): its digits and the
// ASCII ones, the separators of its decimals and its groups, and a minus where Min
// lets one be. An integer T takes no decimals. A paste and an input method follow
// the same rule.
//
// The value changes at each key that makes a number within the limits, and the text
// stays as it is typed. A keypad has a point whatever the language is: in Spanish
// 1.5 is read as 1,5, and 1.500 as fifteen hundred. What is out of the limits, or
// not finished ("-", "1,"), stays as text until the field loses the focus or the
// user presses Enter, which also submits the form: then it is brought to the
// nearest limit and written as the language does, with its groups and its decimals,
// at least those of Step (with 0.5: 1.0, 1.5). An empty text, or one that is no
// number, goes back to the value; with BindOptional an empty one sets nil at once,
// and stays. A typed number need not be a multiple of Step.
//
// A change of the value from elsewhere while the user types takes the place of the
// text. So does one of the language.
//
// # Stepping
//
// ArrowUp and ArrowDown go to the next multiple of Step, counted from Min, or from
// 0 without one: with a Step of 5, 3 goes to 5. PageUp and PageDown go ten steps, and
// Home and End to Min and Max, or move the caret where there is none. A button that
// is held repeats. The wheel does nothing. The sums are those of decimals: 0.1 and
// 0.2 make 0.3.
//
// To assistive technologies it is a spinbutton. The buttons are out of the tab
// order, and named after the label of the [Field], or AriaLabel.
type NumberInput[T number] struct {
	// Bind is the value and its change in one, in place of Value and
	// OnValueChange: a *tela.Value, or a field of the struct in one
	// ([tela.Value.Field]). The control follows it, whoever changes it.
	Bind tela.Binding[T]
	// BindOptional is Bind for a number that may be missing: nil shows the empty
	// text and its Placeholder, and an empty text sets nil. A step from nil goes
	// to Min, or to 0 without one. Each change sets a new pointer. To hear of
	// each change, nil too, give it a [tela.Binding] of your own.
	//
	//	type Guest struct {
	//		Name string
	//		Age  *int // nil: not said
	//	}
	//	kit.NumberInput[int]{BindOptional: guest.Field(func(g *Guest) **int { return &g.Age }), Min: new(0)}
	BindOptional tela.Binding[*T]
	// Value points to the number of a controlled field; nil leaves it to the
	// field, which starts at DefaultValue.
	Value *T
	// DefaultValue is the initial number of an uncontrolled field, brought to
	// the nearest limit: without one, it starts at 0 or at Min.
	DefaultValue T
	// OnValueChange is called with the new number after every change of the
	// user. For a controlled field it is how the change is asked for. It is not
	// called when the user empties a field with BindOptional.
	OnValueChange func(T)
	// Min and Max are the limits, nil for none. They are pointers so that 0 can
	// be one: Min: new(0), or new(0.0) for a float64.
	Min, Max *T
	// Step is what a key or a button adds: 0 is 1.
	Step T
	// Buttons is where the buttons are: NumberStacked, NumberSides or NumberEnd.
	Buttons     NumberButtons
	Placeholder string
	// Name names the field in its h.Form, which sends the number as JSON writes
	// it and not as the language does, and an empty text for none.
	Name string
	// ID is the field's id, for a [Label]'s For. Inside a [Field] it
	// defaults to the field's.
	ID string
	// AriaLabel names a field that has no label of its own (see [Input]), and
	// its buttons.
	AriaLabel string
	Disabled  bool
	ReadOnly  bool
	// Invalid marks the value as wrong (see [Input]); a [Field] with an
	// Error sets it.
	Invalid   bool
	AutoFocus bool
	// Class is added after the recipe's classes of the whole field, and
	// InputClass after those of its text.
	Class      string
	InputClass string
	// Props are more props for the input element.
	Props tela.Child
}

// The times of a button that is held, React Aria's.
const (
	numberHoldDelay      = 400 * time.Millisecond
	numberHoldTouchDelay = 600 * time.Millisecond // a tap steps when it ends
	numberHoldRepeat     = 60 * time.Millisecond
	numberPage           = 10 // steps of PageUp and PageDown
)

// Build returns the field: a box with the input and its buttons.
func (n NumberInput[T]) Build() tela.Node {
	s := &UseStyle().NumberInput
	if !(n.Step >= 0) {
		if devMode() {
			panic(fmt.Sprintf("kit: NumberInput.Step is %v: give a positive number, or leave it out for steps of 1", n.Step))
		}
		n.Step = 0
	}
	layout := pick("NumberInput", "Buttons", s.Buttons, n.Buttons)
	if _, ok := s.Buttons[n.Buttons]; !ok {
		n.Buttons = NumberStacked
	}
	f := i18n.UseFormatter()
	fc := tela.UseContext(fieldCtx)
	steps := newNumberSteps(n.Min, n.Max, n.Step)
	controlled := n.Bind != nil || n.Value != nil || n.BindOptional != nil
	value, onNumber := useControl("NumberInput", "Value", n.Bind, n.Value, n.OnValueChange, n.Disabled || n.ReadOnly)
	useFormControl(n.BindOptional)
	start := n.DefaultValue
	if r := ratOf(start); r != nil {
		start = numberOf[T](steps.clamp(r))
	}
	own, setOwn := tela.UseState(start)
	on := func(v *T) {
		switch {
		case n.BindOptional != nil:
			n.BindOptional.Set(v)
		case !controlled:
			setOwn.Set(*v)
		}
		if v != nil && onNumber != nil {
			onNumber(*v)
		}
	}
	switch {
	case n.BindOptional != nil:
		if value != nil {
			panic("kit: NumberInput has a BindOptional and a value of its own: give it one of them, BindOptional for a number that may be missing, or Bind or Value")
		}
		value = n.BindOptional.Get()
	case value == nil:
		value = &own
	}

	_, bump := tela.UseState(0)
	x := tela.UseOnce(func() *numberField[T] { return &numberField[T]{} })
	x.root, x.hold, x.shown, x.bump = tela.UseElementRef(), core.UseTimeout(), tela.UseValue(""), bump
	rtl := tela.UseDirection() == "rtl"
	text := tela.UseMemo(func() *numberText { return newNumberText(f, rtl) }, f.Locale(), rtl)
	x.steps, x.on, x.locked, x.optional = steps, on, n.Disabled || n.ReadOnly, n.BindOptional != nil
	x.negative, x.decimals, x.places = steps.lo.Sign() < 0, isFloat[T](), 0
	if x.decimals {
		x.places, _ = steps.step.FloatPrec()
	}
	x.reset = nil
	if !controlled {
		x.reset = func() {
			x.value = new(start)
			setOwn.Set(start)
			x.write()
		}
	}
	if x.locked {
		x.hold.Stop()
	}
	// What the user types stays while the value is the one it makes.
	if text != x.text || !sameNumber(value, x.value) {
		x.text, x.value, x.draft = text, clone(value), false
	}
	if !x.draft {
		x.write()
	}

	kids := []tela.Child{cls(s.Input, s.Inputs[n.Buttons], n.InputClass), n.Props,
		h.Role("spinbutton"), core.OnSetNumber(x.setNumber), core.OwnValue(x.sent, x.reset), h.OnBeforeInput(x.onBeforeInput), h.OnChange(x.onChange),
		h.OnCompositionEnd(func() { x.take(x.input().Value()) }), h.OnBlur(x.settle),
		h.OnKeyDown(func(e tela.KeyboardEvent) { x.onKeyDown(e, n.Min != nil, n.Max != nil) })}
	if !x.negative {
		// The keyboard of a touchscreen, which may have no minus.
		kids = append(kids, h.Type("number"))
	}
	r := x.rat()
	if r != nil {
		now, _ := r.Float64()
		kids = append(kids, h.AriaValueNow(now))
		if t := x.format(r); strings.TrimPrefix(t, "\u200e") != strconv.FormatFloat(now, 'f', -1, 64) {
			kids = append(kids, h.AriaValueText(t))
		}
	}
	if n.Min != nil {
		v, _ := steps.lo.Float64()
		kids = append(kids, h.AriaValueMin(v))
	}
	if n.Max != nil {
		v, _ := steps.hi.Float64()
		kids = append(kids, h.AriaValueMax(v))
	}
	kids = append(kids, useTextField(textFieldProps{
		control: "NumberInput", bind: x.shown,
		placeholder: n.Placeholder, name: n.Name, id: n.ID, ariaLabel: n.AriaLabel,
		disabled: n.Disabled, readOnly: n.ReadOnly, invalid: n.Invalid, autoFocus: n.AutoFocus,
	})...)
	input := h.Input(kids...)

	// off reports whether a button can go no further.
	off := func(by int64) bool {
		if x.locked || r == nil {
			return x.locked
		}
		_, more := steps.from(r, by)
		return !more
	}
	atMax, atMin := off(1), off(-1)
	raise, lower := x.useButton(1, atMax), x.useButton(-1, atMin)
	button := func(props tela.Prop, off bool, id string, ic tela.Icon, classes, targets map[NumberButtons]string) tela.Node {
		name := f.Label(id)
		if field := orStr(n.AriaLabel, fc.label); field != "" {
			name = f.Label(id+"Field", "field", field)
		}
		var target tela.Child
		if c := targets[n.Buttons]; c != "" {
			target = h.Div(cls(c))
		}
		return h.Button(props, h.TabIndex(-1), h.AriaLabel(name),
			cls(s.Button, classes[n.Buttons], when(off && !n.Disabled, s.ButtonDisabled)),
			target, icon(ic, s.Icon, s.Icons[n.Buttons]))
	}
	up, down := numberPlus, numberMinus
	if n.Buttons == NumberStacked {
		up, down = numberChevronUp, selectChevronDown
	}
	increase := button(raise, atMax, "tela.numberinput.increase", up, s.Increase, s.IncreaseTarget)
	decrease := button(lower, atMin, "tela.numberinput.decrease", down, s.Decrease, s.DecreaseTarget)

	root := []tela.Child{h.Ref(x.root), cls(s.Root, layout, when(n.Invalid || fc.invalid, s.Invalid), when(n.Disabled, s.Disabled), n.Class)}
	switch n.Buttons {
	case NumberSides:
		root = append(root, decrease, input, increase)
	case NumberEnd:
		root = append(root, input, h.Div(cls(s.Stepper[n.Buttons]), decrease, increase))
	default:
		root = append(root, input, h.Div(cls(s.Stepper[n.Buttons]), increase, decrease))
	}
	return h.Div(root...)
}

// numberField is the state of a NumberInput, on the UI thread, and what its
// handlers need of the last build.
type numberField[T number] struct {
	root tela.ElementRef
	bump tela.Setter[int]
	hold core.Timeout

	text               *numberText
	steps              numberSteps
	on                 func(*T)
	negative, decimals bool // what may be typed
	locked             bool
	optional           bool // nil may be set (BindOptional)
	places             int  // the least decimals to write

	// value is the one of the last build, or that the user asked for since: nil
	// for none. It is not the pointer of the app.
	value *T
	// shown is the text of the input, and valid the last of it that may be a
	// number. While draft is set it is what the user types.
	shown *tela.Value[string]
	valid string
	draft bool
	// typed is whether the user wrote a separator of the groups in it
	// (numberText.parse).
	typed bool
	// reset brings back the DefaultValue, nil for a controlled field.
	reset func()
	// held is whether the button that is pressed has repeated.
	held bool
}

// sameNumber is *a == *b, but for those that are no number and nil, which are shown
// alike.
func sameNumber[T number](a, b *T) bool {
	return a != nil && b != nil && *a == *b || ratOrNil(a) == nil && ratOrNil(b) == nil
}

func ratOrNil[T number](v *T) *big.Rat {
	if v == nil {
		return nil
	}
	return ratOf(*v)
}

// clone returns a pointer to a copy.
func clone[T any](v *T) *T {
	if v == nil {
		return nil
	}
	return new(*v)
}

// rat returns the value, nil when it is no number.
func (x *numberField[T]) rat() *big.Rat { return ratOrNil(x.value) }

func (x *numberField[T]) input() tela.ElementRef { return core.FieldOf(x.root) }

// sent is what a form sends: the number as Go and JSON write it.
func (x *numberField[T]) sent() string {
	r := x.rat()
	if r == nil {
		return ""
	}
	n, _ := r.FloatPrec()
	return r.FloatString(n)
}

func (x *numberField[T]) format(r *big.Rat) string { return x.text.format(r, x.places) }

func (x *numberField[T]) parse(text string) *big.Rat { return x.text.parse(text, x.typed, x.decimals) }

// accepts reports whether text may be in the field. The minus of a value that is
// under the limits may stay while the user corrects it.
func (x *numberField[T]) accepts(text string) bool {
	shown, _ := x.text.normal(x.valid)
	return x.text.accepts(text, x.negative || strings.HasPrefix(shown, "-"), x.decimals)
}

// write shows the value in place of what was typed.
func (x *numberField[T]) write() {
	x.draft, x.typed, x.valid = false, false, ""
	if r := x.rat(); r != nil {
		x.valid = x.format(r)
	}
	core.PublishValue(x.shown, x.valid)
}

// set asks for a value. The build that follows shows the one there is, also when
// nobody took it.
func (x *numberField[T]) set(v *T) {
	if sameNumber(v, x.value) {
		return
	}
	x.value = v
	x.on(clone(v))
	x.bump.Update(func(n int) int { return n + 1 })
}

// change sets the value nearest to r and shows it.
func (x *numberField[T]) change(r *big.Rat) {
	x.set(new(numberOf[T](x.steps.clamp(r))))
	x.write()
}

func (x *numberField[T]) setNumber(v float64) {
	if r := ratOf(v); r != nil && !x.locked {
		x.change(r)
	}
}

// step goes n steps from the number on show, and reports whether it moved.
func (x *numberField[T]) step(n int64) bool {
	if x.locked {
		return false
	}
	was := x.value
	from := x.rat()
	if x.draft {
		if r := x.parse(x.valid); r != nil {
			from = r
		}
	}
	if from == nil { // it starts at Min, or at 0
		x.change(x.steps.base)
		return true
	}
	to, ok := x.steps.from(from, n)
	if !ok {
		to = from
	}
	x.change(to)
	return !sameNumber(was, x.value)
}

// onBeforeInput keeps out of the field what no number has, before it happens, so
// that the caret stays where it is. A composition cannot be refused: its text is
// looked at when it ends.
func (x *numberField[T]) onBeforeInput(e tela.InputEvent) {
	if !strings.HasPrefix(e.InputType, "insert") {
		return
	}
	data, _ := x.text.normal(strings.TrimSpace(e.Data)) // a paste may bring spaces around it
	groups := strings.Contains(data, ",")
	if e.IsComposing || e.InputType == "insertFromDrop" {
		x.typed = x.typed || groups
		return // onChange looks at the text of a drop, which is not where the caret is
	}
	in := x.input()
	text := in.Value()
	from, to := in.SelectionRange()
	_, plain := x.text.normal(e.Data)
	if !plain && e.InputType == "insertText" || !x.accepts(text[:from]+e.Data+text[to:]) {
		e.PreventDefault()
		return
	}
	x.typed = x.typed || groups
}

func (x *numberField[T]) onChange(e tela.ChangeEvent) {
	if e.IsComposing {
		x.draft = true
		return
	}
	x.take(e.Value)
}

// take takes the text of the user: a number within the limits is the value, and an
// empty text none where there may be none.
func (x *numberField[T]) take(text string) {
	if !x.accepts(text) {
		core.PublishValue(x.shown, x.valid)
		return
	}
	x.draft, x.valid = true, text
	if n, _ := x.text.normal(strings.TrimSpace(text)); !strings.Contains(n, ",") {
		x.typed = false
	}
	if r := x.parse(text); r != nil && x.steps.contains(r) {
		x.set(new(numberOf[T](r)))
	} else if x.optional && strings.TrimSpace(text) == "" {
		x.set(nil)
	}
}

// settle makes a value of what was typed, when the user is done.
func (x *numberField[T]) settle() {
	if !x.draft {
		return
	}
	if r := x.parse(x.valid); r != nil {
		x.change(r)
		return
	}
	x.write()
}

// onKeyDown steps, but with a modifier the keys are those of the text.
func (x *numberField[T]) onKeyDown(e tela.KeyboardEvent, hasMin, hasMax bool) {
	if x.locked || e.DefaultPrevented() || e.Shift || e.Ctrl || e.Alt || e.Meta {
		return
	}
	switch e.Key {
	case tela.KeyEnter:
		x.settle()
		return // and the form is sent
	case tela.KeyArrowUp:
		x.step(1)
	case tela.KeyArrowDown:
		x.step(-1)
	case tela.KeyPageUp:
		x.step(numberPage)
	case tela.KeyPageDown:
		x.step(-numberPage)
	case tela.KeyHome:
		if !hasMin {
			return
		}
		x.change(x.steps.lo)
	case tela.KeyEnd:
		if !hasMax {
			return
		}
		x.change(x.steps.hi)
	default:
		return
	}
	e.PreventDefault()
}

// useButton returns the props of the button that steps by: once when it is
// pressed, and again while it is held. A finger may be scrolling, so its first step
// waits for the release. It is a hook.
func (x *numberField[T]) useButton(by int64, disabled bool) tela.Prop {
	var ref tela.ElementRef
	b := aria.UseButton(aria.ButtonOptions{
		Disabled: disabled, PreventFocusOnPress: true,
		OnPressStart: func(e aria.PressEvent) {
			x.held = false
			delay := numberHoldDelay
			if e.PointerType == aria.PointerTouch {
				delay = numberHoldTouchDelay
			}
			// As React Aria: a mouse goes on to the text, and a finger to the
			// button, which brings no keyboard up.
			switch in := x.input(); {
			case in.Focused():
			case e.PointerType == aria.PointerMouse:
				in.Focus()
			case e.PointerType == aria.PointerTouch, e.PointerType == aria.PointerPen:
				ref.Focus()
			}
			if e.PointerType != aria.PointerTouch {
				x.step(by)
			}
			x.hold.Start(delay, func() { x.repeat(by) })
		},
		OnPressEnd: func(aria.PressEvent) { x.hold.Stop() },
		OnPress: func(e aria.PressEvent) {
			if e.PointerType == aria.PointerTouch && !x.held {
				x.step(by)
			}
		},
	})
	ref = b.Ref
	return b.Props
}

func (x *numberField[T]) repeat(by int64) {
	x.held = true
	if x.step(by) {
		x.hold.Start(numberHoldRepeat, func() { x.repeat(by) })
	}
}
