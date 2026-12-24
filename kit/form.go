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
	// shown has the errors on show; what it points to never changes. It is set
	// too when the rows of a list are others.
	shown *tela.Value[*map[fieldKey]string]
	warn  func(key string, msg func() string)

	// What follows changes under mu: a value may be set from any goroutine.
	mu     sync.Mutex
	check  func(*T, *form.Errors)
	fields map[fieldKey]formEntry[formState[T]]
	lists  map[uintptr]formList[T] // by where the slice is
	last   map[fieldKey]string     // what shown has, or will have
	rows   *listKeys               // those of the values when last was made
	// tried says that the user tried to send the form, so that every error
	// shows; states has what a field needs to show its own before that.
	tried  bool
	states map[fieldKey]fieldState // each of its keys is one of fields
	// sent is what was sent last, until its answer: an answer has the rows by
	// the index that they had then.
	sent *formState[T]

	// inside is the field that has the focus. For the UI thread.
	inside *focusedField
}

// formState is the values of a form, and which row of its lists is which. It is
// an alias of a type with exported fields so that tela dev keeps it, and says
// the name of T when it cannot (ADR-113).
type formState[T any] = struct {
	Values T
	Rows   *listKeys
}

// fieldKey is a field of the struct, or of a row of a list: where it is, and its
// type, which tells a struct from its first field.
type fieldKey struct {
	list   uintptr // where the slice of the row is
	row    int     // the key of the row, 0 for a field of the struct
	offset uintptr
	typ    reflect.Type
}

type fieldState struct {
	edited, left bool
	refused      string // what a server said of the value
}

type focusedField struct {
	key     fieldKey
	control tela.ElementRef
}

// formEntry is a [FormField], of any type, of what is in an S.
type formEntry[S any] struct {
	field any
	add   func(in *S, e *form.Errors, message string)
	// of returns its error, and false when its row is gone.
	of      func(in *S, e *form.Errors) (string, bool)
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
// The rows of a slice are fields too: see [Form.List].
//
// Typing builds the control and whatever reads the form ([Form.Get]); the
// component that called UseForm builds again only when an error comes or goes.
func UseForm[T any](initial T, check func(*T, *form.Errors)) *Form[T] {
	value := tela.UseValue(formState[T]{Values: initial})
	shown := tela.UseValue(&map[fieldKey]string{})
	f := tela.UseOnce(func() *Form[T] {
		return &Form[T]{value: value, shown: shown, warn: core.DevWarning(),
			fields: map[fieldKey]formEntry[formState[T]]{}, states: map[fieldKey]fieldState{},
			lists: map[uintptr]formList[T]{}}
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
		s := f.value.Latest()
		s.Values = change(s.Values)
		f.set(s)
	})
}

// Reset starts the form again with other values: no error shows, and no field
// has been edited.
func (f *Form[T]) Reset(values T) {
	f.change(func() {
		s := f.value.Latest()
		s.Values = values
		f.set(s)
		f.tried, f.sent = false, nil
		clear(f.states)
	})
}

// set changes the values, for a do of change. The rows of each list keep their
// keys by index, and those that are new get new ones.
func (f *Form[T]) set(s formState[T]) {
	was := f.value.Latest()
	for at, l := range f.lists {
		if from, to := l.size(&was.Values), l.size(&s.Values); from != to {
			s.Rows = s.Rows.with(at, s.Rows.of(at).fit(from).fit(to))
		}
	}
	f.value.Set(s)
}

// change does do and then shows the errors there are to show, which it returns
// all in e, for the values in s.
func (f *Form[T]) change(do func()) (s *formState[T], e *form.Errors) {
	f.mu.Lock()
	defer f.mu.Unlock()
	do()
	s = new(formState[T])
	*s = f.value.Latest()
	e = form.Check(&s.Values, f.check)
	show := map[fieldKey]string{}
	for k, entry := range f.fields {
		message, ok := entry.of(s, e)
		if !ok {
			delete(f.fields, k)
			delete(f.states, k)
			continue
		}
		switch state := f.states[k]; {
		case state.refused != "":
			show[k] = state.refused
		case message != "" && (f.tried || state.left):
			show[k] = message
		}
	}
	if s.Rows != f.rows || !maps.Equal(show, f.last) {
		f.last, f.rows = show, s.Rows
		f.shown.Set(&show)
	}
	return s, e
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
			s, e := f.change(func() {
				f.tried = true
				for k, s := range f.states {
					s.refused = "" // who sends them again asks again
					f.states[k] = s
				}
			})
			if e.Len() == 0 {
				f.mu.Lock()
				f.sent = s
				f.mu.Unlock()
				send(s.Values)
				return
			}
			f.warnUnseen(s, e)
			f.focusFirst()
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
			k, at := f.inside.key, f.inside.control
			if to, ok := core.RelatedTarget(e); ok && core.Inside(to, at) || !ok && core.ContainsFocus(at) {
				return // in the same control, or the window lost the focus and not the field
			}
			f.inside = nil
			core.AfterPress(at, func() {
				f.change(func() {
					if _, ok := f.fields[k]; !ok {
						return // its row is gone, maybe by that press
					}
					s := f.states[k]
					s.left = s.edited
					f.states[k] = s
				})
			})
		}),
	)
}

// focused returns the field whose control has the focus, nil for none.
func (f *Form[T]) focused() *focusedField {
	f.mu.Lock()
	defer f.mu.Unlock()
	for k, entry := range f.fields {
		if core.ContainsFocus(*entry.control) {
			return &focusedField{k, *entry.control}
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
func (f *Form[T]) warnUnseen(s *formState[T], e *form.Errors) {
	f.mu.Lock()
	defer f.mu.Unlock()
	unseen := e.Fields()
	for _, entry := range f.fields {
		if message, _ := entry.of(s, e); message != "" && *entry.asked {
			name, _ := nameIn(entry, s)
			delete(unseen, name)
		}
	}
	for name, message := range unseen {
		f.warn("kit.Form:"+name, func() string {
			return fmt.Sprintf("kit: the form was not sent because of %s (%q), and nothing shows it: give its kit.Field the Error of the field, as in name := f.Field(...); kit.Field{Error: name.Error(), ...}", name, message)
		})
	}
}

// nameIn returns the name in form.Errors.Fields that a field has in s, and false
// when s does not have its row.
func nameIn[T any](entry formEntry[formState[T]], s *formState[T]) (string, bool) {
	for name := range form.Check(&s.Values, func(_ *T, e *form.Errors) { entry.add(s, e, "x") }).Fields() {
		return name, true
	}
	return "", false
}

// Refuse shows what a server said of the values, each message at its field until
// the user edits it or sends the form again. It returns what there is still to say: nil for a nil error
// and for one whose messages were all shown, otherwise err.
//
// The error, or one that it wraps, has the messages by the name of the field in
// the JSON, in letters of any case: a *web.Error does, in its Fields. A row of a
// list goes by its index in the values that were sent, as in "lines.2.qty", and
// the message finds it where it is now.
func (f *Form[T]) Refuse(err error) error {
	f.mu.Lock()
	sent := f.sent
	f.sent = nil
	f.mu.Unlock()
	var by interface{ FieldErrors() map[string]string }
	if !errors.As(err, &by) {
		return err
	}
	said := by.FieldErrors()
	rest := len(said)
	f.change(func() {
		if sent == nil {
			sent = new(formState[T])
			*sent = f.value.Latest()
		}
		for k, entry := range f.fields {
			if !*entry.asked {
				continue // it would show nowhere
			}
			own, ok := nameIn(entry, sent)
			for name, message := range said {
				if ok && strings.EqualFold(name, own) && message != "" {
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
// for the same field. For a field of an element of a slice, see [Form.List].
func (f *Form[T]) Field[V any](at func(*T) *V) *FormField[V] {
	return fieldOf(partOf[T, T]{f: f, in: func(s *formState[T], _ bool) *T { return &s.Values }}, "Form.Field", at)
}

// formPart is what has fields in a form, the struct or a row of a list, for who
// does not know the type of the values of the form.
type formPart[E any] interface {
	// field returns the FormField at k, a place in an E, which create makes.
	field(k fieldKey, create func(k fieldKey) formEntry[E]) any
	// get returns the part, nil for a row that is gone, and subscribes the
	// component that builds to the form.
	get() *E
	// set changes the field at k: change writes its value, and is nil to keep it.
	set(k fieldKey, s fieldState, change func(*E))
	message(k fieldKey) string
}

// partOf is the formPart of a form of T.
type partOf[T, E any] struct {
	f    *Form[T]
	list uintptr
	row  int
	// in returns the part in s, nil for a row that is gone. With own, one that
	// may be written.
	in func(s *formState[T], own bool) *E
}

func (p partOf[T, E]) field(k fieldKey, create func(k fieldKey) formEntry[E]) any {
	k.list, k.row = p.list, p.row
	p.f.mu.Lock()
	defer p.f.mu.Unlock()
	if entry, ok := p.f.fields[k]; ok {
		return entry.field
	}
	made := create(k)
	p.f.fields[k] = formEntry[formState[T]]{
		field: made.field,
		add: func(s *formState[T], e *form.Errors, message string) {
			if x := p.in(s, false); x != nil {
				made.add(x, e, message)
			}
		},
		of: func(s *formState[T], e *form.Errors) (string, bool) {
			if x := p.in(s, false); x != nil {
				return made.of(x, e)
			}
			return "", false
		},
		control: made.control,
		asked:   made.asked,
	}
	return made.field
}

func (p partOf[T, E]) get() *E {
	s := p.f.value.Get()
	return p.in(&s, false)
}

func (p partOf[T, E]) set(k fieldKey, state fieldState, change func(*E)) {
	f := p.f
	f.change(func() {
		s := f.value.Latest()
		x := p.in(&s, change != nil)
		if x == nil {
			f.warn("kit.FormField:gone", func() string {
				return "kit: a field of a row was set after the row was removed from its list, which does nothing: something kept the field, such as a handler or a goroutine; take it with FormList.Field in each build"
			})
			return
		}
		if change != nil {
			change(x)
			f.set(s)
		}
		if _, ok := f.fields[k]; ok {
			state.left = state.left || f.states[k].left
			f.states[k] = state
		}
	})
}

func (p partOf[T, E]) message(k fieldKey) string { return (*p.f.shown.Get())[k] }

// fieldOf returns the field of p that at points to. method is the one that got at.
func fieldOf[E, V any](p formPart[E], method string, at func(*E) *V) *FormField[V] {
	k := fieldKey{offset: offsetOf(method, at), typ: reflect.TypeFor[V]()}
	return p.field(k, func(k fieldKey) formEntry[E] {
		x := &FormField[V]{
			get: func() (v V) {
				if in := p.get(); in != nil {
					v = *core.FieldIn(method, in, at)
				}
				return v
			},
			set: func(v *V, s fieldState) {
				if v == nil {
					p.set(k, s, nil)
					return
				}
				p.set(k, s, func(in *E) { *core.FieldIn(method, in, at) = *v })
			},
			message: func() string { return p.message(k) },
		}
		return formEntry[E]{
			field:   x,
			add:     func(in *E, e *form.Errors, message string) { e.Add(at(in), message) },
			of:      func(in *E, e *form.Errors) (string, bool) { return e.Of(at(in)), true },
			control: &x.control,
			asked:   &x.asked,
		}
	}).(*FormField[V])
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
// A control of your own reads Get and calls Set. The form knows when the user
// leaves the controls of this package, and focuses them; what is wrong with
// another one shows when the form is sent.
type FormField[V any] struct {
	get     func() V
	set     func(v *V, s fieldState) // a nil v keeps the value
	message func() string
	control tela.ElementRef
	asked   bool
}

// Get returns the value, and subscribes the component that builds to the form. Of
// a row that is no longer in its list, it is the zero value.
func (x *FormField[V]) Get() V { return x.get() }

// Set sets the value, as the user does: when they leave the field, its error
// shows. Safe from any goroutine. For a row that is no longer in its list it does
// nothing, and warns in dev mode.
func (x *FormField[V]) Set(v V) { x.set(&v, fieldState{edited: true}) }

// Error returns the error to show now, "" for none, for the Error of a [Field].
// It subscribes the component that builds.
func (x *FormField[V]) Error() string {
	x.asked = true
	return x.message()
}

// Refuse shows a message at the field until the user edits it, such as that a
// name is taken. For the answer of a server see [Form.Refuse].
func (x *FormField[V]) Refuse(message string) {
	x.set(nil, fieldState{edited: true, refused: message})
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
