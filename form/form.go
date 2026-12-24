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
	at   map[place]string // the messages of all
}

type wrong struct{ name, message string }

// place is a field of the struct, or of an element of its slices. The type tells
// a struct from its first field.
type place struct {
	// elems has where each slice on the way to the field is, and the index in
	// it. The offset is from the last element, or from the struct.
	elems  string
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
	e := &Errors{typ: reflect.TypeFor[T](), base: unsafe.Pointer(v), at: map[place]string{}}
	if check != nil {
		check(v, e)
	}
	return e
}

// Add says what is wrong with a field, given by its address in the struct that
// is being checked, such as &a.Email. The first message of a field is the one
// that stays, and an empty one adds nothing.
//
// An element of a slice, and a field of it, are fields too. Take the address in
// the slice: the variable of a range is a copy.
//
//	for i := range o.Lines {
//	    if o.Lines[i].Qty < 1 {
//	        e.Add(&o.Lines[i].Qty, "At least one.")
//	    }
//	}
//
// Add panics for an address that is not in the struct nor in its slices. What is
// wrong with a value of a map, or behind a pointer, goes to the field that has
// the map or the pointer.
func (e *Errors) Add[T any](field *T, message string) {
	p, name := e.find("Add", unsafe.Pointer(field), reflect.TypeFor[T]())
	if message != "" && e.at[p] == "" {
		e.all = append(e.all, wrong{name, message})
		e.at[p] = message
	}
}

// Of returns the message of a field, "" when nothing is wrong with it. The field
// is an address in the struct that was checked, as for [Errors.Add].
func (e *Errors) Of[T any](field *T) string {
	p, _ := e.find("Of", unsafe.Pointer(field), reflect.TypeFor[T]())
	return e.at[p]
}

// Len returns how many fields are wrong.
func (e *Errors) Len() int { return len(e.all) }

// Fields returns the messages by the names of the fields: the one in the JSON of
// the struct, with those of the structs it is in before it ("address.city") and
// the index of an element ("lines.2.qty"). It is nil when nothing is wrong.
func (e *Errors) Fields() map[string]string {
	if len(e.all) == 0 {
		return nil
	}
	out := make(map[string]string, len(e.all))
	for _, w := range e.all {
		out[w.name] = w.message
	}
	return out
}

// find returns the place and the name of the field of type t at p.
func (e *Errors) find(method string, p unsafe.Pointer, t reflect.Type) (place, string) {
	at, name, ok := finder{p, t}.in(e.typ, e.base, 0)
	if !ok {
		panic(fmt.Sprintf("form: Errors.%s got a *%s that is not in the %s being checked (it is nil, of another %s, of a copy, as the variable of a range is, or reached through a pointer or a map): pass the address of a field, such as &x.Name or &x.Lines[i].Name; what is wrong with a value of a map goes to the field that has the map",
			method, t, e.typ, e.typ))
	}
	return at, name
}

// finder looks for the field of a type at an address.
type finder struct {
	p   unsafe.Pointer
	typ reflect.Type
}

// in looks in the value of type t at base, and in its slices. offset is where
// that value is in the struct or the element that has it.
func (f finder) in(t reflect.Type, base unsafe.Pointer, offset uintptr) (place, string, bool) {
	if d, ok := f.within(base, t.Size()); ok {
		name, _ := nameIn(t, d, f.typ)
		return place{"", offset + d, f.typ}, name, true
	}
	if !hasSlice(t) {
		return place{}, "", false
	}
	switch t.Kind() {
	case reflect.Struct:
		for sf := range t.Fields() {
			if at, name, ok := f.in(sf.Type, unsafe.Add(base, sf.Offset), offset+sf.Offset); ok {
				return at, join(nameOf(sf), name), true
			}
		}
	case reflect.Array:
		size := t.Elem().Size()
		for i := range uintptr(t.Len()) {
			if at, name, ok := f.in(t.Elem(), unsafe.Add(base, i*size), offset+i*size); ok {
				return at, join(fmt.Sprint(i), name), true
			}
		}
	case reflect.Slice:
		s, size := reflect.NewAt(t, base).Elem(), t.Elem().Size()
		from, to := uintptr(0), uintptr(s.Len())
		if d, ok := f.within(s.UnsafePointer(), to*size); ok {
			from, to = d/size, min(to, d/size+1)
		} else if !hasSlice(t.Elem()) {
			break
		}
		for i := from; i < to; i++ {
			if at, name, ok := f.in(t.Elem(), unsafe.Add(s.UnsafePointer(), i*size), 0); ok {
				at.elems = fmt.Sprintf("%d[%d]%s", offset, i, at.elems)
				return at, join(fmt.Sprint(i), name), true
			}
		}
	}
	return place{}, "", false
}

// within returns where the field is in the size bytes at base, if it is there.
func (f finder) within(base unsafe.Pointer, size uintptr) (uintptr, bool) {
	from, at := uintptr(base), uintptr(f.p)
	return at - from, f.p != nil && at >= from && at+f.typ.Size() <= from+size
}

// hasSlice reports whether a value of type t has slices of its own. One whose
// elements have no size does not count: they are all at one address.
func hasSlice(t reflect.Type) bool {
	switch t.Kind() {
	case reflect.Slice:
		return t.Elem().Size() > 0
	case reflect.Array:
		return t.Len() > 0 && hasSlice(t.Elem())
	case reflect.Struct:
		for f := range t.Fields() {
			if hasSlice(f.Type) {
				return true
			}
		}
	}
	return false
}

// nameIn returns the name of the field of t at offset, of type typ, "" for the
// whole of t.
func nameIn(t reflect.Type, offset uintptr, typ reflect.Type) (string, bool) {
	if offset == 0 && typ == t {
		return "", true
	}
	if t.Kind() == reflect.Array && t.Len() > 0 && t.Elem().Size() > 0 {
		size := t.Elem().Size()
		rest, ok := nameIn(t.Elem(), offset%size, typ)
		return join(fmt.Sprint(offset/size), rest), ok
	}
	if t.Kind() != reflect.Struct {
		return "", false
	}
	for f := range t.Fields() {
		if offset < f.Offset || offset+typ.Size() > f.Offset+f.Type.Size() {
			continue
		}
		if rest, ok := nameIn(f.Type, offset-f.Offset, typ); ok {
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
