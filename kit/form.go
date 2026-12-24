package kit

import (
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"sync"
	"unsafe"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/form"
	"github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/internal/core"
)

// Form is a form that checks what the user writes: the values, a struct, and
// which of its fields have an error to show. [UseForm] makes it.
type Form[T any] struct {
	value *tela.Value[T]
	// shown has the errors on show; what it points to never changes.
	shown *tela.Value[*map[fieldKey]string]
	warn  func(key string, msg func() string)

	// What follows changes under mu: a value may be set from any goroutine.
	mu     sync.Mutex
	check  func(*T, *form.Errors)
	fields map[fieldKey]formEntry[T]
	last   map[fieldKey]string // what shown has, or will have
	// tried says that the user tried to send the form, so that every error
	// shows; states has what a field needs to show its own before that.
	tried  bool
	states map[fieldKey]fieldState

	// inside is the field that has the focus. For the UI thread.
	inside *fieldKey
}

// fieldKey is a field of the struct: where it is, and its type, which tells a
// struct from its first field.
type fieldKey struct {
	offset uintptr
	typ    reflect.Type
}

type fieldState struct {
	edited, left bool
	refused      string // what a server said of the value
}

// formEntry is a [FormField] of the form, of any type.
type formEntry[T any] struct {
	field   any
	add     func(v *T, e *form.Errors, message string)
	of      func(v *T, e *form.Errors) string
	control *tela.ElementRef // the component of its control
	asked   *bool            // something shows its error
}

// UseForm returns a form for a struct of values, which starts as initial. check
// says what is wrong with them, the rules of two fields too, and is nil for a
// form with no rules:
//
//	type Account struct{ Email, Password, Repeat string }
//
//	func (a *Account) Check(e *form.Errors) {
//	    if !strings.Contains(a.Email, "@") {
//	        e.Add(&a.Email, "Write a full e-mail address.")
//	    }
//	    if a.Repeat != a.Password {
//	        e.Add(&a.Repeat, "The passwords are different.")
//	    }
//	}
//
//	func signUp() tela.Node {
//	    f := kit.UseForm(Account{}, (*Account).Check)
//	    email := f.Field(func(a *Account) *string { return &a.Email })
//	    return Form(f.OnSubmit(func(a Account) { create(a) }),
//	        kit.Field{Label: "E-mail", Error: email.Error(), Children: kit.Input{Bind: email}},
//	        ...
//	        kit.Button{Type: "submit", Text: "Create account"})
//	}
//
// The user is told of an error when they leave a field that they changed, and of
// all of them when they try to send the form, which also moves the focus to the
// first. From then on, what a field says follows what is typed. Leave the submit
// button enabled: pressing it is how the user learns what is missing.
//
// check runs at every change, on a copy of the values, maybe on another
// goroutine: it only looks at them and at what it captured in the build. One
// that needs something of the screen, such as the language or a limit, is a func
// that captures it, and may call the method of the type.
//
// Typing builds the control and whatever reads the form ([Form.Get]); the
// component that called UseForm builds again only when an error comes or goes.
func UseForm[T any](initial T, check func(*T, *form.Errors)) *Form[T] {
	value := tela.UseValue(initial)
	shown := tela.UseValue(&map[fieldKey]string{})
	f := tela.UseOnce(func() *Form[T] {
		return &Form[T]{value: value, shown: shown, warn: core.DevWarning(),
			fields: map[fieldKey]formEntry[T]{}, states: map[fieldKey]fieldState{}}
	})
	f.mu.Lock()
	f.check = check
	f.mu.Unlock()
	// What check captured may be other, such as the language.
	tela.UseEffectDo(func() { f.change(func() {}) })
	return f
}

// Get returns the values, and subscribes the component that builds to every
// change of them. A part of the screen that shows a value while it is typed is
// better a component of its own that reads its [Form.Field].
func (f *Form[T]) Get() T { return f.value.Get() }

// Latest returns the values with the changes that are still queued, and
// subscribes nothing: it is for handlers.
func (f *Form[T]) Latest() T { return f.value.Latest() }

// Update changes the values, as [tela.Value.Update] does. It does not count as an
// edit of the user: a field that shows no error goes on without one.
func (f *Form[T]) Update(change func(T) T) {
	f.change(func() { f.value.Update(change) })
}

// Reset starts the form again with other values: no error shows, and no field
// has been edited.
func (f *Form[T]) Reset(values T) {
	f.change(func() {
		f.value.Set(values)
		f.tried = false
		clear(f.states)
	})
}

// change does do and then shows the errors there are to show, which it returns
// all in e, for the values v.
func (f *Form[T]) change(do func()) (v *T, e *form.Errors) {
	f.mu.Lock()
	defer f.mu.Unlock()
	do()
	v = new(T)
	*v = f.value.Latest()
	e = form.Check(v, f.check)
	show := map[fieldKey]string{}
	for k, entry := range f.fields {
		s := f.states[k]
		switch message := entry.of(v, e); {
		case s.refused != "":
			show[k] = s.refused
		case message != "" && (f.tried || s.left):
			show[k] = message
		}
	}
	if !maps.Equal(show, f.last) {
		f.last = show
		f.shown.Set(&show)
	}
	return v, e
}

// Validate shows every error, as trying to send the form does, and reports
// whether there is none: for the Next of a form in steps, or a form that opens
// with values that may be wrong.
func (f *Form[T]) Validate() bool {
	_, e := f.change(func() { f.tried = true })
	return e.Len() == 0
}

// OnSubmit is the prop of the h.Form that has the fields. When the user sends
// the form it calls send with the values if nothing is wrong with them;
// otherwise it shows every error and focuses the first field with one.
//
//	Form(f.OnSubmit(func(a Account) {
//	    create.Mutate(a, func(_ User, err error) {
//	        if err := f.Refuse(err); err != nil {
//	            toast.Error(err.Error())
//	        }
//	    })
//	}), ...)
func (f *Form[T]) OnSubmit(send func(T)) tela.Prop {
	if send == nil {
		panic("kit: Form.OnSubmit(nil): pass the function that sends the values")
	}
	return tela.MergeProps(
		h.OnSubmit(func() {
			v, e := f.change(func() {
				f.tried = true
				for k, s := range f.states {
					s.refused = "" // who sends them again asks again
					f.states[k] = s
				}
			})
			if e.Len() == 0 {
				send(*v)
				return
			}
			f.warnUnseen(v, e)
			f.focusFirst()
		}),
		h.OnFocus(func() {
			if f.inside == nil || !core.ContainsFocus(*f.fields[*f.inside].control) {
				f.inside = f.focused()
			}
		}),
		h.OnBlur(func(e tela.FocusEvent) {
			if f.inside == nil {
				return
			}
			k, at := *f.inside, *f.fields[*f.inside].control
			if to, ok := core.RelatedTarget(e); ok && core.Inside(to, at) || !ok && core.ContainsFocus(at) {
				return // in the same control, or the window lost the focus and not the field
			}
			f.inside = nil
			core.AfterPress(at, func() {
				f.change(func() {
					s := f.states[k]
					s.left = s.edited
					f.states[k] = s
				})
			})
		}),
	)
}

// focused returns the field whose control has the focus, nil for none.
func (f *Form[T]) focused() *fieldKey {
	for k, entry := range f.fields {
		if core.ContainsFocus(*entry.control) {
			return &k
		}
	}
	return nil
}

// focusFirst focuses the first control on the screen whose field shows an error.
func (f *Form[T]) focusFirst() {
	f.mu.Lock()
	var controls []tela.ElementRef
	for k := range f.last {
		if c := *f.fields[k].control; c != (tela.ElementRef{}) {
			controls = append(controls, c)
		}
	}
	f.mu.Unlock()
	for i := core.FirstOf(controls); i >= 0; i = core.FirstOf(controls) {
		if core.FocusFirst(controls[i], core.FocusOptions{Tabbable: true}) {
			return
		}
		controls = slices.Delete(controls, i, i+1) // it is disabled
	}
}

// warnUnseen says, in dev mode, which errors kept the form from being sent with
// nothing on the screen that says so.
func (f *Form[T]) warnUnseen(v *T, e *form.Errors) {
	f.mu.Lock()
	defer f.mu.Unlock()
	unseen := e.Fields()
	for _, entry := range f.fields {
		if entry.of(v, e) != "" && *entry.asked {
			delete(unseen, entry.name())
		}
	}
	for name, message := range unseen {
		f.warn("kit.Form:"+name, func() string {
			return fmt.Sprintf("kit: the form was not sent because of %s (%q), and nothing shows it: give its kit.Field the Error of the field, as in name := f.Field(...); kit.Field{Error: name.Error(), ...}", name, message)
		})
	}
}

// name is the name of the field in form.Errors.Fields.
func (n formEntry[T]) name() string {
	for name := range form.Check(new(T), func(v *T, e *form.Errors) { n.add(v, e, "x") }).Fields() {
		return name
	}
	return ""
}

// Refuse shows what a server said of the values, each message at its field until
// the user edits it or sends the form again. It returns what there is still to say: nil for a nil error
// and for one whose messages were all shown, otherwise err.
//
// The error, or one that it wraps, has the messages by the name of the field in
// the JSON, in letters of any case: a *web.Error does, in its Fields.
func (f *Form[T]) Refuse(err error) error {
	var by interface{ FieldErrors() map[string]string }
	if !errors.As(err, &by) {
		return err
	}
	said := by.FieldErrors()
	rest := len(said)
	f.change(func() {
		for k, entry := range f.fields {
			if !*entry.asked {
				continue // it would show nowhere
			}
			for name, message := range said {
				if strings.EqualFold(name, entry.name()) && message != "" {
					s := f.states[k]
					s.refused = message
					f.states[k] = s
					rest--
				}
			}
		}
	})
	if len(said) > 0 && rest == 0 {
		return nil
	}
	return err
}

// Field returns one field of the values, for the Bind of a control and the Error
// of its [Field]: at returns the address of the field in the struct that it is
// given, as for [tela.Value.Field]. It is not a hook, and it returns the same
// for the same field.
func (f *Form[T]) Field[V any](at func(*T) *V) *FormField[V] {
	bind := f.value.Field(at)
	v := new(T)
	p := at(v)
	k := fieldKey{typ: reflect.TypeFor[V]()}
	// Errors knows whether p is in v: Of panics when it is not.
	form.Check(v, func(_ *T, e *form.Errors) { e.Of(p) })
	k.offset = uintptr(unsafe.Pointer(p)) - uintptr(unsafe.Pointer(v))
	f.mu.Lock()
	defer f.mu.Unlock()
	if entry, ok := f.fields[k]; ok {
		return entry.field.(*FormField[V])
	}
	field := &FormField[V]{bind: bind, set: func(do func(), s fieldState) {
		f.change(func() {
			do()
			s.left = s.left || f.states[k].left
			f.states[k] = s
		})
	}, message: func() string { return (*f.shown.Get())[k] }}
	f.fields[k] = formEntry[T]{
		field:   field,
		add:     func(v *T, e *form.Errors, message string) { e.Add(at(v), message) },
		of:      func(v *T, e *form.Errors) string { return e.Of(at(v)) },
		control: &field.control,
		asked:   &field.asked,
	}
	return field
}

// FormField is a field of a [Form]. It is a [tela.Binding], for the Bind of a
// control of this package.
//
// A control of your own reads Get and calls Set. The form knows when the user
// leaves the controls of this package, and focuses them; what is wrong with
// another one shows when the form is sent.
type FormField[V any] struct {
	bind    tela.Binding[V]
	set     func(do func(), s fieldState)
	message func() string
	control tela.ElementRef
	asked   bool
}

// Get returns the value, and subscribes the component that builds to the form.
func (x *FormField[V]) Get() V { return x.bind.Get() }

// Set sets the value, as the user does: when they leave the field, its error
// shows. Safe from any goroutine.
func (x *FormField[V]) Set(v V) { x.set(func() { x.bind.Set(v) }, fieldState{edited: true}) }

// Error returns the error to show now, "" for none, for the Error of a [Field].
// It subscribes the component that builds.
func (x *FormField[V]) Error() string {
	x.asked = true
	return x.message()
}

// Refuse shows a message at the field until the user edits it, such as that a
// name is taken. For the answer of a server see [Form.Refuse].
func (x *FormField[V]) Refuse(message string) {
	x.set(func() {}, fieldState{edited: true, refused: message})
}

// mounted is called by the control in each build, with the ref of its component.
func (x *FormField[V]) mounted(control tela.ElementRef) { x.control = control }

// useFormControl tells the form of b, if it is of one, that the component that
// is being built is its control.
func useFormControl(b any) {
	ref := tela.UseElementRef()
	if x, ok := b.(interface{ mounted(tela.ElementRef) }); ok {
		core.RefComponent(ref)
		x.mounted(ref)
	}
}
