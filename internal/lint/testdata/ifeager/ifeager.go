// Package ifeager is a fixture of the if-eager rule.
package ifeager

import (
	"fmt"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	el "github.com/kuronosu/tela/h"
)

type User struct {
	Name   string
	Avatar tela.Node
	Boss   *User
	Tags   []string
	On     bool
}

func (u User) Title() string { return u.Name }

func (u *User) Label() string {
	if u == nil {
		return "nobody"
	}
	return u.Name
}

type Page struct{ User *User }

var current *User

func Field(u *User) tela.Node {
	return Div(If(u != nil, Text(u.Name))) // want if-eager `u.Name panics when u is nil: Go evaluates every argument of If, whatever its condition is; use a Go if before the return, or pass a component that takes u`
}

func Whole(u *User) tela.Node {
	return Div(If(nil != u, u.Avatar)) // want if-eager `u.Avatar panics when u is nil`
}

func Qualified(u *User) tela.Node {
	return el.Div(el.If(u != nil, el.Text(u.Name))) // want if-eager `u.Name panics`
}

func Conjunct(u *User, on bool) tela.Node {
	return Div(If(on && (u != nil && u.On), Text(u.Name))) // want if-eager `u.Name panics`
}

func Chain(p Page) tela.Node {
	return Div(If(p.User != nil, Text("Hi "+p.User.Name))) // want if-eager `p.User.Name panics when p.User is nil`
}

func Deeper(p *Page) tela.Node {
	return Div(If(p.User.Boss != nil, Text(p.User.Boss.Name))) // want if-eager `p.User.Boss.Name panics when p.User.Boss is nil`
}

func Package() tela.Node {
	return Div(If(current != nil, Text(current.Name))) // want if-eager `current.Name panics when current is nil`
}

func Star(u *User, n *int) tela.Node {
	return Div(
		If(n != nil, Textf("%d", *n)), // want if-eager `*n panics when n is nil`
		If(u != nil, show(*u)),        // want if-eager `*u panics when u is nil`
	)
}

func show(u User) tela.Node { return Text(u.Name) }

func Interface(err error, s fmt.Stringer) tela.Node {
	return Div(
		If(err != nil, Text(err.Error())), // want if-eager `err.Error() panics when err is nil`
		If(s != nil, Text(s.String())),    // want if-eager `s.String() panics when s is nil`
	)
}

// A method with a value receiver copies *u.
func ValueMethod(u *User) tela.Node {
	return Div(If(u != nil, Text(u.Title()))) // want if-eager `u.Title() panics when u is nil`
}

func Index(xs []string, s string, u User) tela.Node {
	return Div(
		If(len(xs) > 0, Text(xs[0])),           // want if-eager `xs[0] panics when len(xs) is less than 1`
		If(len(xs) != 0, Text(xs[0])),          // want if-eager `xs[0] panics`
		If(len(xs) > 2, Text(xs[2])),           // want if-eager `xs[2] panics when len(xs) is less than 3`
		If(len(xs) >= 2, Text(xs[0]+xs[1])),    // want if-eager `xs[1] panics when len(xs) is less than 2`
		If(0 < len(xs), Text(xs[0])),           // want if-eager `xs[0] panics`
		If(len(s) > 0, Textf("%c", s[0])),      // want if-eager `s[0] panics`
		If(len(u.Tags) > 0, Text(u.Tags[0])),   // want if-eager `u.Tags[0] panics when len(u.Tags) is less than 1`
		If(!(len(xs) == 0), Text(xs[0])),       // want if-eager `xs[0] panics`
		If(len(xs) > 0 && u.On, Text(xs[1-1])), // want if-eager `xs[1 - 1] panics`
	)
}

func Else(u *User, xs []string, err error) tela.Node {
	return Div(
		IfElse(u != nil, Text(u.Name), Text("nobody")),            // want if-eager `argument of IfElse`
		IfElse(u == nil, Text("nobody"), Text(u.Name)),            // want if-eager `u.Name panics when u is nil`
		IfElse(len(xs) == 0, Text("none"), Text(xs[0])),           // want if-eager `xs[0] panics`
		IfElse(len(xs) < 1, Text("none"), Text(xs[0])),            // want if-eager `xs[0] panics`
		IfElse(u == nil || !u.On, Text("off"), Text(u.Name)),      // want if-eager `u.Name panics`
		IfElse(!(u != nil), Text("nobody"), Text(u.Name)),         // want if-eager `u.Name panics`
		IfElse(err == nil, Text("saved"), Div(Text(err.Error()))), // want if-eager `err.Error() panics`
	)
}

func Nested(u *User) tela.Node {
	return Div(If(u != nil, Div(
		If(u.On, Text("on")), // want if-eager `u.On panics when u is nil`
	)))
}

// An if that does not leave says nothing after it.
func Logged(u *User) tela.Node {
	if u != nil {
		fmt.Println("user")
	}
	return Div(If(u != nil, Text(u.Name))) // want if-eager `u.Name panics`
}

// Not reported.

// Row takes the pointer and reads it when it is built.
type Row struct{ User *User }

func (r Row) Build() tela.Node { return Text(r.User.Name) }

func Component(u *User) tela.Node { return Div(If(u != nil, Row{User: u})) }

func Literal(u *User, xs []string) tela.Node {
	return Div(
		If(u != nil, Button(OnClick(func() { fmt.Println(u.Name) }))),
		If(len(xs) > 0, Map(xs, func(x string) tela.Node { return Div(Key(x), Text(xs[0]+x)) })),
	)
}

func PointerMethod(u *User) tela.Node { return Div(If(u != nil, Text(u.Label()))) }

func Maps(m map[string]string, byID map[int]int) tela.Node {
	return Div(If(m != nil, Text(m["a"])), If(len(byID) > 0, Textf("%d", byID[0])))
}

func Guarded(u *User, xs []string) tela.Node {
	return Div(
		If(u != nil, Input(Disabled(u != nil && u.On))),
		If(u != nil, Input(Disabled(u == nil || u.On))),
	)
}

// The condition says less, or more, than what the index needs.
func OtherLengths(xs, ys []string, i int, three [3]string) tela.Node {
	return Div(
		If(len(xs) > 2, Text(xs[0])),
		If(len(xs) == 2, Text(xs[1])),
		If(len(xs) > 0, Text(xs[i])),
		If(len(xs) > 0, Text(ys[0])),
		If(len(three) > 0, Text(three[0])),
		If(i < len(xs), Text(xs[0])),
	)
}

// The condition is not the one that guards the argument.
func OtherConditions(u, v *User, on bool) tela.Node {
	return Div(
		If(on, Text(u.Name)),
		If(on || u != nil, Text(u.Name)),
		If(v != nil, Text(u.Name)),
		IfElse(u == nil && on, Text("a"), Text(u.Name)),
	)
}

// The function has checked it before.
func Returned(u *User, xs []string) tela.Node {
	if u == nil || len(xs) == 0 {
		return nil
	}
	return Div(If(u != nil && u.On, Text(u.Name)), If(len(xs) > 0, Text(xs[0])))
}

func Assigned(u *User) tela.Node {
	if u == nil {
		u = &User{}
	}
	return Div(If(u != nil, Text(u.Name)))
}

func Inside(u *User, users []*User) tela.Node {
	if u != nil {
		return Div(If(u != nil, Text(u.Name)))
	}
	var out []tela.Node
	for _, u := range users {
		switch {
		case u == nil:
			continue
		}
		out = append(out, Div(Key(u.Name), If(u != nil, Text(u.Name))))
	}
	return Div(Nodes(out))
}

func Fine(u *User) tela.Node {
	if u == nil {
		return Div()
	}
	return Div(Text(u.Name))
}

func Ignored(u *User) tela.Node {
	return Div(If(u != nil, Text(u.Name))) //tela:ignore if-eager -- never nil
}
