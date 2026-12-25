package kit

import (
	"errors"
	"fmt"
	"maps"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"unsafe"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/form"
	"github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/internal/core"
)

// Form is a form that checks what the user writes: the values, a struct, and
// which of its fields have an error to show. [UseForm] makes it.
type Form[T any] struct {
	value *tela.Value[formState[T]]
	rules func(*T, *form.Errors) // changes under mu
	formCore
}

// formState is the values of a form, and which row of its lists is which. It is
// an alias of a type with exported fields so that tela dev keeps it, and says
// the name of T when it cannot (ADR-113).
type formState[T any] = struct {
	Values T
	Rows   *listKeys
}

// formCore is what a form is to its fields and its lists, which do not know the
// type of the values.
type formCore struct {
	values formValues
	// shown has the errors on show; what it points to never changes. It is set
	// too when the rows of a list are others.
	shown *tela.Value[*map[fieldKey]string]
	warn  func(key string, msg func() string)

	// turn is held by what changes the form, which may be on any goroutine, also
	// while it runs the functions of the app. What follows changes with it.
	turn core.Turn
	// tried says that the user tried to send the form, so that every error
	// shows; states has what a field needs to show its own before that.
	tried  bool
	states map[fieldKey]fieldState
	edits  int       // how many times the user edited it
	rows   *listKeys // those of the values when last was made

	// mu is for what a build reads and adds to, and no function of the app runs
	// under it.
	mu     sync.Mutex
	fields map[fieldKey]formField
	lists  map[string]formList // by their path
	last   map[fieldKey]string // what shown has, or will have

	// sent is what was sent last, until its answer.
	sent atomic.Pointer[sentForm]

	// inside is the field that has the focus. For the UI thread.
	inside *focusedField
}

// sentForm is what was sent. An answer has the rows by the index that they had
// then, and knows nothing of what was edited since.
type sentForm struct {
	view  *formView
	edits int // formCore.edits then
}

// formView is a copy of the values of a form, and which row is which in it. The
// slices are those of the form until something is written (formPart.in).
type formView struct {
	values any // a *T
	rows   *listKeys
}

// formValues is a Form, for formCore.
type formValues interface {
	// get and latest are those of the Value; seen is core.Seen, for what
	// follows the rows and not the values.
	get() *formView
	seen() *formView
	latest() *formView
	set(*formView)
	// check returns what the rules of the form say, and errors what add does.
	check(*formView) *form.Errors
	errors(v *formView, add func(*form.Errors)) *form.Errors
}

func viewOf[T any](s formState[T]) *formView { return &formView{&s.Values, s.Rows} }

func (f *Form[T]) get() *formView    { return viewOf(f.value.Get()) }
func (f *Form[T]) seen() *formView   { return viewOf(core.Seen(f.value, f.shown)) }
func (f *Form[T]) latest() *formView { return viewOf(f.value.Latest()) }

func (f *Form[T]) set(v *formView) {
	f.value.Set(formState[T]{Values: *v.values.(*T), Rows: v.rows})
}

func (f *Form[T]) check(v *formView) *form.Errors {
	f.mu.Lock()
	rules := f.rules
	f.mu.Unlock()
	return form.Check(v.values.(*T), rules)
}

func (f *Form[T]) errors(v *formView, add func(*form.Errors)) *form.Errors {
	return form.Check(v.values.(*T), func(_ *T, e *form.Errors) { add(e) })
}

// fieldKey is a field of the struct, or of a row of a list: where it is, and its
// type, which tells a struct from its first field.
type fieldKey struct {
	row    string // the path of the row, "" for the struct
	offset uintptr
	typ    reflect.Type
}

type fieldState struct {
	// edited is which of the edits of the form was the last one of the field, 0
	// for none.
	edited  int
	left    bool   // the user left it, edited
	tried   bool   // as formCore.tried, for this one
	refused string // what a server said of the value
}

type focusedField struct {
	field   *fieldCore
	control tela.ElementRef
}

// AnyField is a [FormField] or a [FormList], of any type, for [Form.Validate].
type AnyField interface{ formField() formField }

// formField is a [FormField], of any type.
type formField interface {
	core() *fieldCore
	// add and of are those of form.Errors for the field in v: nothing, and
	// false, when its row is gone.
	add(v *formView, e *form.Errors, message string)
	of(v *formView, e *form.Errors) (string, bool)
}

// fieldCore is what a field has that does not depend on its type.
type fieldCore struct {
	f   *formCore
	key fieldKey

	// What follows changes under f.mu.
	asked bool // something shows its error
	// controls are the components of its controls that are on the screen: nil when
	// it never had one, as with a control of the app's own.
	controls []tela.ElementRef
}

func (x *fieldCore) core() *fieldCore { return x }

// shows reports whether the screen has a place for the error of the field. f.mu is
// held.
func (x *fieldCore) shows() bool { return x.asked && (x.controls == nil || len(x.controls) > 0) }

// control is told of a control that comes to the screen or leaves it.
func (x *fieldCore) control(c tela.ElementRef, mounted bool) {
	x.f.mu.Lock()
	defer x.f.mu.Unlock()
	if mounted {
		x.controls = append(x.controls, c)
	} else {
		x.controls = slices.DeleteFunc(x.controls, func(o tela.ElementRef) bool { return o == c })
	}
}

// has reports whether the element of r is in a control of the field.
func (x *fieldCore) has(r tela.ElementRef) bool {
	x.f.mu.Lock()
	defer x.f.mu.Unlock()
	return slices.ContainsFunc(x.controls, func(c tela.ElementRef) bool { return core.Inside(r, c) })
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
// The rows of a slice are fields too: see [Form.List].
//
// Typing builds the control and whatever reads the form ([Form.Get]); the
// component that called UseForm builds again only when an error comes or goes.
func UseForm[T any](initial T, check func(*T, *form.Errors)) *Form[T] {
	value := tela.UseValue(formState[T]{Values: initial})
	shown := tela.UseValue(&map[fieldKey]string{})
	f := tela.UseOnce(func() *Form[T] {
		f := &Form[T]{value: value, formCore: formCore{shown: shown, warn: core.DevWarning(),
			fields: map[fieldKey]formField{}, lists: map[string]formList{}, states: map[fieldKey]fieldState{}}}
		f.values = f
		return f
	})
	f.mu.Lock()
	f.rules = check
	f.mu.Unlock()
	// What check captured may be other, such as the language.
	tela.UseEffectDo(func() { f.change(func() {}) })
	return f
}

// Get returns the values, and subscribes the component that builds to every
// change of them. A part of the screen that shows a value while it is typed is
// better a component of its own that reads its [Form.Field].
func (f *Form[T]) Get() T { return f.value.Get().Values }

// Latest returns the values with the changes that are still queued, and
// subscribes nothing: it is for handlers.
func (f *Form[T]) Latest() T { return f.value.Latest().Values }

// Update changes the values, as [tela.Value.Update] does: an element of a slice,
// on a copy of the slice. It does not count as an edit of the user: a field that
// shows no error goes on without one.
//
// The form does not know what became of each row of a list: it takes the one at
// an index for the one that was there. To remove or move one, use its [FormList].
func (f *Form[T]) Update(change func(T) T) {
	if change == nil {
		panic("kit: Form.Update(nil): pass a function that returns the new values from the current ones")
	}
	f.change(func() {
		v := f.latest()
		v.values = new(change(*v.values.(*T)))
		f.put(v, "")
	})
}

// Reset starts the form again with other values: no error shows, and no field
// has been edited.
func (f *Form[T]) Reset(values T) {
	f.change(func() {
		f.put(&formView{&values, f.latest().rows}, "")
		f.tried = false
		f.sent.Store(nil)
		clear(f.states)
	})
}

// put changes the values, for a do of change. The rows of each list keep their
// keys by index, and those that are new get new ones; but for the list at the
// path own, whose keys v has.
func (f *formCore) put(v *formView, own string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	was := f.values.latest()
	for path, l := range f.lists {
		switch from, to := l.size(was), l.size(v); {
		case to < 0: // it was in a row that is gone
			delete(f.lists, path)
			v.rows = v.rows.without(path)
		case from >= 0 && from != to && path != own:
			v.rows = v.rows.with(path, v.rows.of(path).fit(from).fit(to))
		}
	}
	f.values.set(v)
}

// change does do and then shows the errors there are to show, which it returns
// all in e, for the values in v. Inside a function that the app gave to the form
// it does nothing, and e is nil.
func (f *formCore) change(do func()) (v *formView, e *form.Errors) {
	if !f.turn.Take() {
		if devMode() {
			panic("kit: a function given to a Form changed the Form: the one of Update gets the values and returns the new ones, and the check of UseForm only looks at them. Change what the function returns, or call the method of the Form after it")
		}
		return f.values.latest(), nil
	}
	defer f.turn.Leave()
	do()
	v = f.values.latest()
	e = f.values.check(v)
	f.mu.Lock()
	defer f.mu.Unlock()
	show := map[fieldKey]string{}
	for k, x := range f.fields {
		message, ok := x.of(v, e)
		if !ok {
			delete(f.fields, k)
			delete(f.states, k)
			continue
		}
		switch s := f.states[k]; {
		case s.refused != "":
			show[k] = s.refused
		case message != "" && (f.tried || s.tried || s.left):
			show[k] = message
		}
	}
	if v.rows != f.rows || !maps.Equal(show, f.last) {
		f.last, f.rows = show, v.rows
		f.shown.Set(&show)
	}
	return v, e
}

// Validate shows the errors of these fields, or every one without any, and reports
// whether there is none. It is for the Next of a form in steps, with the fields of
// the step, or for a form that opens with values that may be wrong:
//
//	kit.Button{Type: "button", Text: "Next", OnClick: func() {
//	    if f.Validate(email, password) {
//	        setStep.Set(1)
//	    }
//	}}
//
// Give the elements of each step another Key, or its submit button takes the place
// of that Next in the middle of the click, which then sends the form. A list counts
// with its rows, and a struct with its fields. The focus stays where it is.
func (f *Form[T]) Validate(fields ...AnyField) bool {
	var names []string
	of := func(name string) bool {
		return len(fields) == 0 || slices.ContainsFunc(names, func(n string) bool {
			return n == "" || n == name || strings.HasPrefix(name, n+".")
		})
	}
	_, e := f.change(func() {
		if len(fields) == 0 {
			f.tried = true
			return
		}
		v := f.latest()
		for _, a := range fields {
			x := a.formField()
			if x.core().f != &f.formCore {
				panic("kit: Form.Validate got a field of another Form: pass those that Field and List of this one return")
			}
			if name, ok := f.nameIn(v, x); ok {
				names = append(names, name)
			}
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		for k, x := range f.fields {
			if name, ok := f.nameIn(v, x); ok && of(name) {
				s := f.states[k]
				s.tried = true
				f.states[k] = s
			}
		}
	})
	if e == nil {
		return false
	}
	for name := range e.Fields() {
		if of(name) {
			return false
		}
	}
	return true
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
//
// While the answer has not come, give the submit button [Button].Loading: a second
// send makes the form forget the first, and [Form.Refuse] takes the answer that comes
// before for that of the last.
func (f *Form[T]) OnSubmit(send func(T)) tela.Prop {
	if send == nil {
		panic("kit: Form.OnSubmit(nil): pass the function that sends the values")
	}
	return tela.MergeProps(
		h.OnSubmit(func() {
			var edits int
			v, e := f.change(func() {
				f.tried, edits = true, f.edits
				for k, s := range f.states {
					s.refused = "" // who sends them again asks again
					f.states[k] = s
				}
			})
			switch {
			case e == nil:
			case e.Len() == 0:
				f.sent.Store(&sentForm{v, edits})
				send(*v.values.(*T))
			default:
				f.warnUnseen(v, e)
				f.focusFirst()
			}
		}),
		h.OnFocus(func() {
			if f.inside == nil || !core.ContainsFocus(f.inside.control) {
				f.inside = f.focused()
			}
		}),
		h.OnBlur(func(e tela.FocusEvent) {
			if f.inside == nil {
				return
			}
			x, at := f.inside.field, f.inside.control
			if to, ok := core.RelatedTarget(e); ok && x.has(to) || !ok && core.ContainsFocus(at) {
				return // in the same field, or the window lost the focus and not the field
			}
			f.inside = nil
			core.AfterPress(at, func() {
				f.change(func() {
					if s := f.states[x.key]; s.edited > 0 {
						s.left = true
						f.states[x.key] = s
					}
				})
			})
		}),
	)
}

// focused returns the field that has the focus in one of its controls, nil for
// none.
func (f *formCore) focused() *focusedField {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, x := range f.fields {
		for _, c := range x.core().controls {
			if core.ContainsFocus(c) {
				return &focusedField{x.core(), c}
			}
		}
	}
	return nil
}

// focusFirst focuses the first control on the screen whose field shows an error.
func (f *formCore) focusFirst() {
	f.mu.Lock()
	var controls []tela.ElementRef
	for k := range f.last {
		controls = append(controls, f.fields[k].core().controls...)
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
func (f *formCore) warnUnseen(v *formView, e *form.Errors) {
	if !devMode() {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	unseen := e.Fields()
	for _, x := range f.fields {
		if message, _ := x.of(v, e); message != "" && x.core().shows() {
			name, _ := f.nameIn(v, x)
			delete(unseen, name)
		}
	}
	for name, message := range unseen {
		f.warn("kit.Form:"+name, func() string {
			return fmt.Sprintf("kit: the form was not sent because of %s (%q), and nothing shows it: give its kit.Field the Error of the field, as in name := f.Field(...); kit.Field{Error: name.Error(), ...}. If the field is in another step or tab, check it before the user leaves that one, with Validate(name)", name, message)
		})
	}
}

// nameIn returns the name in form.Errors.Fields that a field has in v, and false
// when v does not have its row.
func (f *formCore) nameIn(v *formView, x formField) (string, bool) {
	for name := range f.values.errors(v, func(e *form.Errors) { x.add(v, e, "x") }).Fields() {
		return name, true
	}
	return "", false
}

// Refuse shows what a server said of the values, each message at its field until
// the user edits it or sends the form again. A field that was edited since the form
// was sent shows nothing: the message was about another value. It returns what there
// is still to say: nil for a nil error and for one whose messages are all of fields
// on the screen, otherwise err. Safe from any goroutine.
//
// The error, or one that it wraps, has the messages by the name of the field in
// the JSON, in letters of any case: a *web.Error does, in its Fields. A row of a
// list goes by its index in the values that were sent, as in "lines.2.qty", and
// the message finds it where it is now.
func (f *Form[T]) Refuse(err error) error {
	sent := f.sent.Swap(nil)
	var by interface{ FieldErrors() map[string]string }
	if !errors.As(err, &by) {
		return err
	}
	messages, said := by.FieldErrors(), map[string]bool{}
	f.change(func() {
		if sent == nil {
			sent = &sentForm{f.latest(), f.edits}
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		for k, x := range f.fields {
			if !x.core().shows() {
				continue
			}
			own, ok := f.nameIn(sent.view, x)
			for name, message := range messages {
				if !ok || !strings.EqualFold(name, own) || message == "" {
					continue
				}
				said[name] = true
				if s := f.states[k]; s.edited <= sent.edits {
					s.refused = message
					f.states[k] = s
				}
			}
		}
	})
	if len(messages) > 0 && len(said) == len(messages) {
		return nil
	}
	return err
}

// Field returns one field of the values, for the Bind of a control and the Error
// of its [Field]: at returns the address of the field in the struct that it is
// given, as for [tela.Value.Field]. It is not a hook, and it returns the same
// for the same field. For a field of an element of a slice, see [Form.List].
func (f *Form[T]) Field[V any](at func(*T) *V) *FormField[V] {
	return fieldOf(f.whole(), "Form.Field", at)
}

// formPart is what has fields and lists in a form: the struct, or a row of a
// list.
type formPart[E any] struct {
	f    *formCore
	path string // see listKeys
	// in returns the part in v, nil for a row that is gone. With own, one that
	// may be written: the slices on the way to it are copies.
	in func(v *formView, own bool) *E
}

// whole returns the struct as a part.
func (f *Form[T]) whole() formPart[T] {
	return formPart[T]{f: &f.formCore, in: func(v *formView, _ bool) *T { return v.values.(*T) }}
}

// fieldOf returns the field of p that at points to. method is the one that got at.
func fieldOf[E, V any](p formPart[E], method string, at func(*E) *V) *FormField[V] {
	f, k := p.f, fieldKey{p.path, offsetOf(method, at), reflect.TypeFor[V]()}
	f.mu.Lock()
	defer f.mu.Unlock()
	if x, ok := f.fields[k]; ok {
		return x.(*FormField[V])
	}
	x := &FormField[V]{fieldCore: fieldCore{f: f, key: k}, in: func(v *formView, own bool) *V {
		if part := p.in(v, own); part != nil {
			return (*V)(unsafe.Add(unsafe.Pointer(part), k.offset))
		}
		return nil
	}}
	f.fields[k] = x
	return x
}

// offsetOf returns where at points in an S.
func offsetOf[S, V any](method string, at func(*S) *V) uintptr {
	s := new(S)
	defer func() {
		switch err := recover().(type) {
		case nil:
		case runtime.Error:
			panic(fmt.Sprintf("kit: the function given to %s failed on an empty %T (%v): it gets one, to know which field it is, and must only return the address of a field, such as &x.Name; for an element of a slice use Form.List", method, *s, err))
		default:
			panic(err)
		}
	}()
	return uintptr(unsafe.Pointer(core.FieldIn(method, s, at))) - uintptr(unsafe.Pointer(s))
}

// FormField is a field of a [Form], or of a row of a [FormList]. It is a
// [tela.Binding], for the Bind of a control of this package.
//
// A control of your own reads Get and calls Set, as h.BindValue does for a plain
// h.Input. The form knows when the user leaves the controls of this package, and
// focuses them; what is wrong with another one shows when the form is sent.
type FormField[V any] struct {
	fieldCore
	in func(v *formView, own bool) *V // as that of formPart
}

func (x *FormField[V]) formField() formField { return x }

func (x *FormField[V]) add(v *formView, e *form.Errors, message string) {
	if at := x.in(v, false); at != nil {
		e.Add(at, message)
	}
}

func (x *FormField[V]) of(v *formView, e *form.Errors) (string, bool) {
	if at := x.in(v, false); at != nil {
		return e.Of(at), true
	}
	return "", false
}

// Get returns the value, and subscribes the component that builds to the form. Of
// a row that is no longer in its list, it is the zero value.
func (x *FormField[V]) Get() (value V) {
	if at := x.in(x.f.values.get(), false); at != nil {
		value = *at
	}
	return value
}

// Set sets the value, as the user does: when they leave the field, its error
// shows. Safe from any goroutine. For a row that is no longer in its list it does
// nothing, and warns in dev mode.
func (x *FormField[V]) Set(value V) {
	x.edit(func(v *formView, s *fieldState) {
		*x.in(v, true) = value
		x.f.edited(s, v, "")
	})
}

// Error returns the error to show now, "" for none, for the Error of a [Field].
// It subscribes the component that builds.
func (x *FormField[V]) Error() string {
	x.f.mu.Lock()
	x.asked = true
	x.f.mu.Unlock()
	return (*x.f.shown.Get())[x.key]
}

// Refuse shows a message at the field until the user edits it, such as that a
// name is taken. For the answer of a server see [Form.Refuse].
func (x *FormField[V]) Refuse(message string) {
	x.edit(func(_ *formView, s *fieldState) { s.refused = message })
}

// edit changes the latest values or the state of the field, unless its row is gone.
func (x *FormField[V]) edit(do func(v *formView, s *fieldState)) {
	f := x.f
	f.change(func() {
		v := f.values.latest()
		if x.in(v, false) == nil {
			f.warn("kit.FormField:gone", func() string {
				return "kit: a field or a list of a row was changed after the row was removed, which does nothing: something kept it, such as a handler or a goroutine; take it from its FormList in each build"
			})
			return
		}
		s := f.states[x.key]
		do(v, &s)
		f.states[x.key] = s
	})
}

// edited puts the values that the user made (see put) by editing the field of s.
func (f *formCore) edited(s *fieldState, v *formView, own string) {
	f.put(v, own)
	f.edits++
	s.edited, s.refused = f.edits, ""
}

// useFormControl tells the form of b, if it is of one, that the component that
// is being built is its control. It is a hook.
func useFormControl(b any) {
	if x, ok := b.(AnyField); ok {
		c := x.formField().core()
		core.UseControlOf(c, c.control)
	} else {
		core.UseControlOf(nil, nil)
	}
}
