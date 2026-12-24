package main

import (
	"fmt"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
)

// Page is the whole screen. Its fields seed the state (useCard), so a preview
// can start it in any state; the zero Page is the real app: an empty Sign in
// form.
type Page struct {
	Initial Values
	// Mode is the form on the card.
	Mode Mode
	// ShowPassword reveals the password.
	ShowPassword bool
	// Submitted means the user tried to send the form, so the errors show.
	Submitted bool
	// Status is where the request of the mode is.
	Status Status
}

func (p Page) Build() tela.Node {
	c := useCard(p)
	// The outer box scrolls: with large text or in a short window the card is
	// taller than the window. When it is shorter, it is centered.
	return Div(Class("h-screen overflow-y-auto bg-muted/50"),
		Div(Class("flex min-h-full items-center justify-center p-6 md:p-8"),
			kit.Card{
				Class:        "w-full max-w-4xl gap-0 overflow-hidden py-0 shadow-xl md:min-h-[640px]",
				ContentClass: "grid flex-1 px-0 md:grid-cols-2",
				Children:     Fragment(formColumn{c}, Panel{Mode: c.Mode}),
			},
		),
	)
}

// formColumn is the side of the card with the brand mark and, under it, the
// form of the mode or what it ended in.
type formColumn struct{ Card card }

func (x formColumn) Build() tela.Node {
	c := x.Card
	var body tela.Node
	switch {
	case c.Status == SignedIn:
		body = Confirmation{
			Title: "You're signed in", Message: fmt.Sprintf("Welcome back, %s.", c.Form.Get().Email),
			Action: "Sign out", OnAction: c.Restart,
		}
	case c.Status == Created:
		v := c.Form.Get()
		body = Confirmation{
			Title:   "Account created",
			Message: fmt.Sprintf("Welcome, %s. We sent a confirmation link to %s.", v.Name, v.Email),
			Action:  "Continue to sign in", OnAction: func() { c.SwitchTo(SignIn) },
		}
	case c.Mode == CreateAccount:
		body = CreateForm{c}
	default:
		body = SignInForm{c}
	}

	// Create account is the taller form: a tighter column keeps it in the
	// window. min-w-0 lets the grid shrink the column below the width of a
	// growing Textarea's text (field-sizing-content), which a narrow window
	// needs.
	column := "flex min-w-0 flex-col justify-center gap-5 p-8 md:px-10"
	if c.Mode == CreateAccount {
		column = "flex min-w-0 flex-col justify-center gap-4 px-8 py-5 md:px-10"
	}
	return Div(Class(column), Logo(), body)
}
