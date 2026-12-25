package main

import (
	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"

	"github.com/kuronosu/tela/examples/settings/lucide"
)

// accountSection has the profile, the plan and the signed-in devices.
type accountSection struct{ Settings settings }

func (x accountSection) Build() tela.Node {
	edited := x.Settings.Edited
	wrongEmail := emailError(x.Settings.Get().Email)
	return Fragment(
		kit.Card{TitleLevel: 2, Title: "Profile", Description: "How you appear on shared contact sheets.",
			Children: Div(Class("flex flex-col gap-5"),
				kit.Field{Label: "Name", Children: kit.Input{Bind: edited.Field(func(p *Prefs) *string { return &p.Name })}},
				kit.Field{Label: "E-mail", Description: "For receipts and sign-in. Never shared.", Error: wrongEmail,
					Children: kit.Input{Type: "email", Invalid: wrongEmail != "",
						Bind: edited.Field(func(p *Prefs) *string { return &p.Email })}})},
		kit.Card{TitleLevel: 2, Title: "Plan",
			Action:      kit.Badge{Icon: lucide.Gem, Text: "Fixer plan"},
			Description: "Unlimited develops, 100 GB of archive.",
			Children: Div(Class("flex flex-col gap-3"),
				Div(Class("flex flex-wrap items-baseline justify-between gap-x-4 text-sm"),
					Span(Class("font-medium"), Text("Storage used")),
					Span(Class("text-muted-foreground tabular-nums"), Text("41.2 GB of 100 GB"))),
				kit.Progress{Value: 41.2, Max: 100, AriaLabel: "Storage used"},
				P(Class("text-xs text-muted-foreground max-[640px]:text-sm"), Text("58.8 GB free. Originals count; previews do not.")))},
		kit.Card{TitleLevel: 2, Title: "Devices",
			Children: Div(Class("flex flex-wrap items-center justify-between gap-x-6 gap-y-4"),
				Div(Class("flex min-w-48 flex-1 flex-col gap-1.5"),
					Span(Class("text-sm leading-snug font-medium"), Text("Sign out of all devices")),
					Span(Class("text-sm text-muted-foreground"), Text("Every other computer and phone will need to sign in again."))),
				kit.AlertDialog{
					Trigger:     kit.Button{Variant: kit.Outline, Icon: lucide.LogOut, Text: "Sign out everywhere"},
					Title:       "Sign out of all devices?",
					Description: "You will stay signed in here. Other devices lose access until you sign in again.",
					Action:      "Sign out", Destructive: true,
					OnAction: x.Settings.SignOutEverywhere, OnOpenChange: x.Settings.PopupOpen,
				})},
	)
}
