package core

import (
	"reflect"
	"strconv"

	"github.com/kuronosu/tela/internal/style"
)

// Choice is what a form sends of an element that is no text field: a checkbox, a
// radio or a select, which a hook of package aria makes of a button, or the file of
// a kit.FileInput. It is sent, as HTML does it, when the element has a Name; and
// internal/webhtml writes the element as that field of HTML, for a browser without
// the program (ADR-425).
type Choice struct {
	Kind ChoiceKind
	// On says that a checkbox or a radio is checked. Value is what a radio sends.
	On    bool
	Value string
	// Options returns those of a select, in order, and Placeholder is its text
	// while none is on. Group is the heading over an option (OptionGroups).
	Options     func() []ChoiceOption
	Placeholder string
	Group       func(i int) string
	// File returns the chosen file, nil for none, and Accept is what HTML's accept
	// says of the files that can be.
	File   func() *FormFile
	Accept string
	// NoText is the type of the keys when a form cannot send it (FormText).
	NoText string
	// ReadOnly says that only the app changes it.
	ReadOnly bool
	// Followed says that the app has the value, or a func for its changes: only
	// the program can do with them what the app says.
	Followed bool
	// Set does what the user does to choose value: one of a select, the path of a
	// file, and for the others "" to uncheck and another to check. Reset brings
	// back the default, nil for a value that the app has.
	Set   func(value string)
	Reset func()
}

// ChoiceKind is the field of HTML that a Choice is.
type ChoiceKind uint8

// The kinds of a Choice.
const (
	ChoiceCheckbox ChoiceKind = iota // a switch too
	ChoiceRadio
	ChoiceSelect
	ChoiceFile
)

func (k ChoiceKind) String() string { return [...]string{"checkbox", "radio", "select", "file"}[k] }

// ChoiceOption is an option of a select.
type ChoiceOption struct {
	Value, Label string
	On, Disabled bool
}

// CheckedValue is what a checkbox without a value sends in HTML.
const CheckedValue = "on"

// sent returns what a form sends for c, whose name is name, and false for nothing.
func (c *Choice) sent(name string) (FormField, bool) {
	switch c.Kind {
	case ChoiceCheckbox:
		return FormField{Name: name, Value: CheckedValue}, c.On
	case ChoiceRadio:
		return FormField{Name: name, Value: c.Value}, c.On
	case ChoiceFile:
		f := c.File()
		return FormField{Name: name, File: f}, f != nil
	}
	o, ok := c.chosen()
	return FormField{Name: name, Value: o.Value}, ok && !o.Disabled
}

// chosen returns the option of a select that is on.
func (c *Choice) chosen() (o ChoiceOption, ok bool) {
	for _, o := range c.Options() {
		if o.On {
			return o, true
		}
	}
	return o, false
}

// ChoiceProps is MergeProps for the props that make an element the choice c. The
// handlers in them do what a browser does by itself for a field of HTML.
func ChoiceProps(c *Choice, ps ...Prop) Prop {
	all := MergeProps(ps...)
	return Prop{name: "ChoiceProps", apply: func(d *desc) {
		n := len(d.events)
		all.apply(d)
		for i := n; i < len(d.events); i++ {
			d.events[i].choice = true
		}
		d.choice = c
	}}
}

// OptionGroups gives the element with the props of a select, before it, the
// headings of its options: that of the ith, "" for none.
func OptionGroups(group func(i int) string) Prop {
	return Prop{name: "OptionGroups", apply: func(d *desc) {
		if d.choice != nil {
			d.choice.Group = group
		}
	}}
}

// OptionIcon marks what a select has in it for the ith of its options: in a page
// (InPage) internal/webhtml puts it in that one.
func OptionIcon(i int) Prop {
	return Prop{name: "OptionIcon", apply: func(d *desc) { d.option = i + 1 }}
}

// Mark says that an element shows that a choice is on (ChoiceMark).
type Mark uint8

// The marks, by whether their choice is on when the page is made.
const (
	NoMark Mark = iota
	MarkOff
	MarkOn
)

// ChoiceMark marks what is in a choice only while that is on. In a page (InPage)
// it is always there, and internal/webhtml shows it when the choice is on.
func ChoiceMark(on bool) Prop {
	return Prop{name: "ChoiceMark", apply: func(d *desc) {
		d.mark = MarkOff
		if on {
			d.mark = MarkOn
		}
	}}
}

// InPage reports whether the component that is being built is for a page
// (BuildMarkup), where nothing is built again.
func InPage() bool { return currentElement("InPage").tree.markup != nil }

// FormText returns what a form sends for the key of a choice, and false when it
// is no string, number or bool.
func FormText(key any) (string, bool) {
	switch v := reflect.ValueOf(key); v.Kind() {
	case reflect.String:
		return v.String(), true
	case reflect.Bool:
		return strconv.FormatBool(v.Bool()), true
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return strconv.FormatInt(v.Int(), 10), true
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return strconv.FormatUint(v.Uint(), 10), true
	case reflect.Float32, reflect.Float64:
		return strconv.FormatFloat(v.Float(), 'g', -1, v.Type().Bits()), true
	}
	return "", false
}

// namedChoice returns the choice that el is in a form, with its name, nil for
// none.
func namedChoice(el *Element) (name string, c *Choice) {
	if el.kind != elemPrimitive || el.node.d.choice == nil || el.node.d.fp == nil || el.node.d.fp.name == "" {
		return "", nil
	}
	return el.node.d.fp.name, el.node.d.choice
}

// pageField returns the choice that a page of a server has as a field of HTML in
// the place of el, nil for none.
func pageField(el *Element) (name string, c *Choice) {
	if name, c = namedChoice(el); c == nil {
		return "", nil
	}
	if f := formOf(el); f == nil || f.node.d.fp == nil || f.node.d.fp.action == nil {
		return "", nil
	}
	return name, c
}

// markup returns what a page needs to know of the choice that el is, if any,
// and its state that a program has no variant for.
func (c *Choice) markup(el *Element) (*MarkupChoice, style.StateFlags) {
	if c == nil {
		return nil, 0
	}
	name, _ := namedChoice(el)
	m := &MarkupChoice{Choice: c, Name: name}
	for _, e := range el.node.d.events {
		if !e.choice {
			m.Events = append(m.Events, e.Name)
		}
	}
	if c.Kind == ChoiceSelect {
		own := *c
		// Their texts are a function of the app's, in the page's language as what is
		// built (PageLocale).
		var all []ChoiceOption
		el.tree.withBuildLock(func() { all = c.Options() })
		own.Options = func() []ChoiceOption { return all }
		m.Choice = &own
		if _, ok := own.chosen(); !ok {
			return m, style.StatePlaceholderShown
		}
	}
	return m, 0
}
