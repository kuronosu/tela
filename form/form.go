// Package form says what is wrong with the values of a form, field by field.
// It knows nothing of screens: the type that a form edits has its rules in a
// method, which kit.UseForm runs while the user types and a server runs on what
// it got.
//
//	type Account struct {
//	    Email, Password, Repeat string
//	}
//
//	func (a *Account) Check(e *form.Errors) {
//	    if !strings.Contains(a.Email, "@") {
//	        e.Add(&a.Email, "Write a full e-mail address.")
//	    }
//	    if a.Repeat != a.Password {
//	        e.Add(&a.Repeat, "The passwords are different.")
//	    }
//	}
package form

import (
	"fmt"
	"reflect"
	"strings"
	"unsafe"
)

// Errors is what is wrong with a struct: a message for each field that does not
// pass. [Check] makes it and gives it to the rules.
type Errors struct {
	typ  reflect.Type
	base unsafe.Pointer
	all  []wrong
}

type wrong struct {
	place
	message string
}

// place is a field of the struct. The type tells a struct from its first field.
type place struct {
	offset uintptr
	typ    reflect.Type
}

// Check runs check on v and returns what it found. A check only looks: it must
// not change v.
//
//	func TestShortPassword(t *testing.T) {
//	    a := Account{Password: "123"}
//	    if form.Check(&a, (*Account).Check).Of(&a.Password) == "" { ... }
//	}
//
// A server answers with it what a screen shows under its fields
// (kit.Form.Refuse):
//
//	if e := form.Check(&req, (*Account).Check); e.Len() > 0 {
//	    return nil, &web.Error{Code: web.Invalid, Fields: e.Fields()}
//	}
func Check[T any](v *T, check func(*T, *Errors)) *Errors {
	e := &Errors{typ: reflect.TypeFor[T](), base: unsafe.Pointer(v)}
	if check != nil {
		check(v, e)
	}
	return e
}

// Add says what is wrong with a field, given by its address in the struct that
// is being checked, such as &a.Email. The first message of a field is the one
// that stays, and an empty one adds nothing.
//
// What is wrong with an element of a slice or a map goes to the field that has
// the slice or the map: Add panics for an address that is not in the struct.
func (e *Errors) Add[T any](field *T, message string) {
	p := e.place("Add", unsafe.Pointer(field), reflect.TypeFor[T]())
	if message != "" && e.of(p) == "" {
		e.all = append(e.all, wrong{p, message})
	}
}

// Of returns the message of a field, "" when nothing is wrong with it. The field
// is an address in the struct that was checked.
func (e *Errors) Of[T any](field *T) string {
	return e.of(e.place("Of", unsafe.Pointer(field), reflect.TypeFor[T]()))
}

func (e *Errors) of(p place) string {
	for _, w := range e.all {
		if w.place == p {
			return w.message
		}
	}
	return ""
}

// Len returns how many fields are wrong.
func (e *Errors) Len() int { return len(e.all) }

// Fields returns the messages by the names of the fields: the one in the JSON of
// the struct, with those of the structs it is in before it ("address.city"). It
// is nil when nothing is wrong.
func (e *Errors) Fields() map[string]string {
	if len(e.all) == 0 {
		return nil
	}
	out := make(map[string]string, len(e.all))
	for _, w := range e.all {
		name, _ := nameIn(e.typ, w.place)
		out[name] = w.message
	}
	return out
}

func (e *Errors) place(method string, p unsafe.Pointer, t reflect.Type) place {
	from, at := uintptr(e.base), uintptr(p)
	if p == nil || at < from || at+t.Size() > from+e.typ.Size() {
		panic(fmt.Sprintf("form: Errors.%s got a *%s that is not in the %s being checked (it is nil, of another %s, or reached through a pointer, a slice or a map): pass the address of a field, such as &x.Name; what is wrong with an element goes to the field that has the slice",
			method, t, e.typ, e.typ))
	}
	return place{at - from, t}
}

// nameIn returns the name of the field of t at p, "" for the whole of t.
func nameIn(t reflect.Type, p place) (string, bool) {
	if p.offset == 0 && p.typ == t {
		return "", true
	}
	if t.Kind() == reflect.Array && t.Len() > 0 && t.Elem().Size() > 0 {
		i := p.offset / t.Elem().Size()
		p.offset %= t.Elem().Size()
		rest, ok := nameIn(t.Elem(), p)
		return join(fmt.Sprint(i), rest), ok
	}
	if t.Kind() != reflect.Struct {
		return "", false
	}
	for f := range t.Fields() {
		if p.offset < f.Offset || p.offset+p.typ.Size() > f.Offset+f.Type.Size() {
			continue
		}
		if rest, ok := nameIn(f.Type, place{p.offset - f.Offset, p.typ}); ok {
			return join(nameOf(f), rest), true
		}
	}
	return "", false
}

// nameOf is the name of f in JSON, "" for an embedded struct without one.
func nameOf(f reflect.StructField) string {
	name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
	switch {
	case name != "" && name != "-":
		return name
	case f.Anonymous && f.Type.Kind() == reflect.Struct:
		return ""
	}
	return f.Name
}

func join(a, b string) string {
	if a == "" || b == "" {
		return a + b
	}
	return a + "." + b
}
