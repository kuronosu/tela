package main

import (
	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/examples/login/icons"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
)

// Confirmation replaces a form once its request succeeded: a status region
// with what happened and the way on.
type Confirmation struct {
	Title, Message string
	// Action is the text of the button.
	Action   string
	OnAction func()
}

func (p Confirmation) Build() tela.Node {
	return Div(Role("status"), Class("flex flex-col items-center gap-5 py-6 text-center"),
		Div(Class("flex size-14 items-center justify-center rounded-full bg-emerald-500/10 text-emerald-600 dark:text-emerald-400"),
			Icon(icons.CircleCheck, Class("size-7"))),
		Div(Class("flex flex-col gap-1.5"),
			H1(Class("text-2xl font-bold tracking-tight"), Text(p.Title)),
			P(Class("text-sm text-muted-foreground"), Text(p.Message)),
		),
		kit.Button{Variant: kit.Outline, OnClick: p.OnAction, Text: p.Action},
	)
}
