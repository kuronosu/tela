package core

import (
	"fmt"
	"unsafe"
)

// Binding is a value that a control shows and changes: a *Value, or a
// field of one (Value.Field).
type Binding[T any] interface {
	// Get returns the value, and subscribes what is being built to it.
	Get() T
	// Set queues setting it. Safe from any goroutine.
	Set(T)
}

// Field returns a binding to one field of the struct that v holds, for a
// control to show and edit: at returns the address of that field in the
// struct it is given. Its Get reads v, so what builds with it builds again
// when any field of v changes; its Set is an Update of v that changes the
// field and keeps the others.
//
//	note := tela.UseValue(Note{})
//	title := note.Field(func(n *Note) *string { return &n.Title })
//
// at runs at every Get and Set, on a copy of the struct, and must only
// return an address inside it, of a nested struct or an array too. One
// reached through a pointer, a slice or a map belongs to the value that is
// being shown, which nothing may write: it panics. Edit such an element
// with Update, on a copy of the slice.
func (v *Value[S]) Field[T any](at func(*S) *T) Binding[T] {
	v.load("Field")
	if at == nil {
		panic("tela: Value.Field(nil): pass a function that returns the address of a field, such as func(n *Note) *string { return &n.Title }")
	}
	return valueField[S, T]{v, at}
}

// valueField is the binding of Value.Field.
type valueField[S, T any] struct {
	v  *Value[S]
	at func(*S) *T
}

func (f valueField[S, T]) Get() T {
	s := f.v.Get()
	return *FieldIn("Value.Field", &s, f.at)
}

func (f valueField[S, T]) Set(x T) {
	f.v.Update(func(s S) S {
		*FieldIn("Value.Field", &s, f.at) = x
		return s
	})
}

// FieldIn returns the address that at gives for a field of s, which must be
// inside s: a write through a pointer or a slice of s would change the value on
// show. method is the one that was given at.
func FieldIn[S, T any](method string, s *S, at func(*S) *T) *T {
	p := at(s)
	from, a := uintptr(unsafe.Pointer(s)), uintptr(unsafe.Pointer(p))
	if p == nil || a < from || a+unsafe.Sizeof(*p) > from+unsafe.Sizeof(*s) {
		panic(fmt.Sprintf("tela: the function given to %s returned a %s that is not inside the %s it got (it is nil, or reached through a pointer, a slice or a map), so a control would write into the value on show: return the address of a field, such as &x.Name, and change an element of a slice with Update, on a copy of the slice, or with List in a kit.Form",
			method, typeName[T](), typeName[S]()))
	}
	return p
}
