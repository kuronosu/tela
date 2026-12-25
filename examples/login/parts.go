package main

import (
	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/examples/login/icons"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
)

// Logo is the brand mark: a gradient tile with an icon, and the name.
func Logo() tela.Node {
	return Div(Class("flex items-center gap-2.5 text-lg font-semibold tracking-tight"),
		Div(Class("flex size-8 items-center justify-center rounded-lg bg-linear-to-br from-teal-400 to-emerald-600 text-white shadow-sm"),
			Icon(icons.Layers, Class("size-4"))),
		Text("Tela"),
	)
}

// Header is the title of the form, with a line under it when it has a
// Description.
type Header struct {
	Title, Description string
}

func (p Header) Build() tela.Node {
	return Div(Class("flex flex-col gap-1.5"),
		H1(Class("text-2xl font-bold tracking-tight"), Text(p.Title)),
		If(p.Description != "", P(Class("text-sm text-muted-foreground"), Text(p.Description))),
	)
}

// SubmitButton is the primary action. It is never disabled for a form that is
// not right yet: pressing it says what is missing. While the request is in flight it is
// disabled and shows a spinner: an icon with animate-spin.
type SubmitButton struct {
	Label, LoadingLabel string
	Loading             bool
}

func (p SubmitButton) Build() tela.Node {
	label := Fragment(Text(p.Label))
	if p.Loading {
		label = Fragment(Icon(icons.LoaderCircle, Class("size-4 animate-spin")), Text(p.LoadingLabel))
	}
	return kit.Button{Type: "submit", Disabled: p.Loading, Class: "w-full", Children: label}
}

// Alternatives are the other ways in, under a separator with a caption. The
// buttons are outline kit.Buttons with generic Lucide icons: no brand
// logos.
type Alternatives struct {
	Disabled bool
}

func (p Alternatives) Build() tela.Node {
	option := func(icon tela.Icon, label string) tela.Node {
		return kit.Button{Type: "button", Variant: kit.Outline, Class: "flex-1", Icon: icon, Disabled: p.Disabled, Text: label}
	}
	return Div(Class("flex flex-col gap-5"),
		kit.Separator{Caption: "Or continue with"},
		// Three in a row; in a narrow window those that do not fit go under.
		Div(Class("flex flex-wrap gap-3 md:grid md:grid-cols-3"),
			option(icons.KeyRound, "Passkey"),
			option(icons.Mail, "Magic link"),
			option(icons.Building, "SSO"),
		),
	)
}

// ModeSwitch is the footer of each form: the link button that switches the
// card to the other mode. Its AriaLabel says where it goes ("Sign up for an
// account") and contains the visible text, so it is clear out of the
// sentence it sits in.
type ModeSwitch struct {
	Prompt, Label, AriaLabel string
	OnClick                  func()
}

func (p ModeSwitch) Build() tela.Node {
	return P(Class("text-center text-sm text-muted-foreground"),
		Text(p.Prompt),
		kit.Button{Type: "button", Variant: kit.Link, Class: "h-auto p-0 text-foreground",
			AriaLabel: p.AriaLabel, OnClick: p.OnClick, Text: p.Label})
}
