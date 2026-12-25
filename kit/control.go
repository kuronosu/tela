package kit

import (
	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/internal/core"
)

// This file holds what the form controls share: the context a [Field]
// gives its control, and the props the text fields have in common.

// fieldInfo is what a [Field] tells its control: the id its label points
// to, the element that describes it and whether the field is invalid.
type fieldInfo struct {
	id      string
	desc    fieldDesc
	invalid bool
	// label is the field's label text, which names a control that has no
	// label element of its own to point to (a Select's trigger).
	label string
}

// fieldDesc is the element that describes the control of a [Field], none
// when zero: the field's description, or its error.
type fieldDesc struct {
	ref     tela.ElementRef
	isError bool
}

// props appends to kids what ties a control to d.
func (d fieldDesc) props(kids []tela.Child) []tela.Child {
	if d.ref == (tela.ElementRef{}) {
		return kids
	}
	kids = append(kids, h.AriaDescribedBy(d.ref))
	if d.isError {
		kids = append(kids, core.AriaErrorMessage(d.ref))
	}
	return kids
}

// fieldCtx carries the enclosing Field's wiring to the control below it.
// Outside a Field it is the zero fieldInfo: the control keeps its own id
// and has no description.
var fieldCtx = tela.CreateContext(fieldInfo{})

// textFieldProps are the props Input and Textarea share.
type textFieldProps struct {
	// control is the name of the component, for messages.
	control      string
	bind         tela.Binding[string]
	value        *string
	defaultValue string
	onChange     func(string)
	placeholder  string
	name, id     string
	ariaLabel    string
	disabled     bool
	readOnly     bool
	invalid      bool
	autoFocus    bool
	maxLength    int
}

// useTextField returns the props of a text field: its value, handlers and
// states, with the id and description of the enclosing [Field] when there
// is one. It is a hook (it reads the field's context).
func useTextField(p textFieldProps) []tela.Child {
	var kids []tela.Child
	useFormControl(p.bind)
	whole, _ := p.bind.(*tela.Value[string])
	if whole == nil || p.value != nil {
		p.value, p.onChange = bound(p.control, "Bind", p.bind, p.value, p.onChange)
	}
	switch {
	case whole != nil:
		// The engine writes and shows it with no build at a key.
		kids = append(kids, h.BindValue(whole))
	case p.value != nil:
		kids = append(kids, h.Value(*p.value))
	case p.defaultValue != "":
		kids = append(kids, h.DefaultValue(p.defaultValue))
	}
	if p.onChange != nil {
		on := p.onChange
		kids = append(kids, h.OnChange(func(e tela.ChangeEvent) { on(e.Value) }))
	}
	if p.placeholder != "" {
		kids = append(kids, h.Placeholder(p.placeholder))
	}
	if p.name != "" {
		kids = append(kids, h.Name(p.name))
	}
	fc := tela.UseContext(fieldCtx)
	id := p.id
	if id == "" {
		id = fc.id
	}
	if id != "" {
		kids = append(kids, h.ID(id))
	}
	if p.ariaLabel != "" {
		kids = append(kids, h.AriaLabel(p.ariaLabel))
	}
	kids = fc.desc.props(kids)
	if p.invalid || fc.invalid {
		kids = append(kids, h.AriaInvalid(true))
	}
	if p.disabled {
		kids = append(kids, h.Disabled(true))
	}
	if p.readOnly {
		kids = append(kids, h.ReadOnly(true))
	}
	if p.autoFocus {
		kids = append(kids, h.AutoFocus(true))
	}
	if p.maxLength > 0 {
		kids = append(kids, h.MaxLength(p.maxLength))
	}
	return kids
}

// bound returns the value and the change handler of a control: those of its
// binding, the field named bind ("Bind", "BindOpen"), when it has one, else
// its own. The build that calls it follows the binding.
func bound[T any](name, bind string, b tela.Binding[T], value *T, on func(T)) (*T, func(T)) {
	if b == nil {
		return value, on
	}
	if value != nil {
		panic("kit: " + name + " has a " + bind + " and a value of its own: give it one of them (" + bind + " is the value and its change)")
	}
	v := b.Get()
	return &v, func(x T) {
		b.Set(x)
		if on != nil {
			on(x)
		}
	}
}

// controlled is bound for a value that the fields named field and
// "On"+field+"Change" also give. In dev mode it warns too when the user
// changes a value that nothing stores, unless the caller knows better (quiet:
// it is disabled, or another of its handlers stores it). It is for the build
// of a control.
func controlled[T any](name, bind, field string, b tela.Binding[T], value *T, on func(T), quiet bool) (*T, func(T)) {
	value, on = bound(name, bind, b, value, on)
	if value == nil || on != nil || quiet || !devMode() {
		return value, on
	}
	warn := core.FrozenValue("kit."+name, field, "On"+field+"Change", bind)
	return value, func(T) { warn() }
}

// useControl is controlled for a control with a Bind, which may be in a
// form. It is a hook. The text fields leave the warning to the engine.
func useControl[T any](name, field string, b tela.Binding[T], value *T, on func(T), quiet bool) (*T, func(T)) {
	useFormControl(b)
	return controlled(name, "Bind", field, b, value, on, quiet)
}

// openState is controlled for what opens and closes: BindOpen, or Open and
// OnOpenChange. The component that calls it is the one that builds when the
// binding changes.
func openState(name string, b tela.Binding[bool], open *bool, on func(bool), disabled bool) (*bool, func(bool)) {
	return controlled(name, "BindOpen", "Open", b, open, on, disabled)
}
