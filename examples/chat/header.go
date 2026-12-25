package main

import (
	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/examples/chat/icons"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
)

// Header is the top of the conversation: who it is with, whether they are
// around (or typing), and the call buttons, each with a tooltip, and a menu.
// In a narrow window it starts with the button back to the list.
type Header struct {
	Person  Person
	Muted   bool
	Typing  bool
	Do      tela.Callback[func(Action)]
	Back    tela.Callback[func()]
	BackRef tela.ElementRef // of the back button
}

func (hd Header) Build() tela.Node {
	p := hd.Person
	mute := "Mute notifications"
	if hd.Muted {
		mute = "Unmute notifications"
	}
	menu := []kit.MenuItem[string]{
		{Key: "mute", Label: mute, Icon: icons.BellOff, OnSelect: func() { hd.Do.Fn()(Action{Kind: ToggleMute, ID: p.ID}) }},
		{Kind: kit.MenuSeparator},
		{Key: "clear", Label: "Clear messages", Icon: icons.Trash2, Variant: kit.Destructive, OnSelect: func() { hd.Do.Fn()(Action{Kind: Clear, ID: p.ID}) }},
	}

	status := Div(Class("flex items-center gap-1.5 text-xs text-muted-foreground"),
		Span(Class("size-1.5 rounded-full", statusDot[p.Status])), Text(string(p.Status)))
	if hd.Typing {
		status = Div(Class("text-xs font-medium", accent), Text("typing…"))
	}

	return Div(Class("flex h-16 shrink-0 items-center gap-3 border-b border-border px-5 max-[640px]:gap-2 max-[640px]:px-2"),
		kit.Button{Variant: kit.Ghost, Size: kit.Icon, Icon: icons.ChevronLeft, AriaLabel: "Back to conversations",
			Class: "min-[640px]:hidden " + touch, Props: Ref(hd.BackRef), OnClick: func() { hd.Back.Fn()() }},
		Face{Person: p, Size: kit.Lg},
		Div(Class("flex min-w-0 flex-1 flex-col gap-0.5"),
			H2(Class("truncate text-sm leading-none font-semibold"), Text(p.Name)),
			status,
		),
		Div(Class("flex items-center gap-1 text-muted-foreground max-[640px]:gap-0"),
			tip("Voice call", kit.Button{Variant: kit.Ghost, Size: kit.Icon, Icon: icons.Phone, AriaLabel: "Voice call", Class: touch}),
			tip("Video call", kit.Button{Variant: kit.Ghost, Size: kit.Icon, Icon: icons.Video, AriaLabel: "Video call", Class: touch}),
			// A tooltip and a menu on one button: a button takes one overlay's
			// props, so the tooltip goes on a span around the menu's button.
			tip("More", kit.TriggerFunc(func(p tela.Prop) tela.Node {
				return Span(p, Class("flex"), kit.DropdownMenu[string]{
					Align: "end", AriaLabel: "More actions", Items: menu,
					// Escape closes the menu and no more: it does not also leave
					// the conversation.
					Props: OnKeyDown(func(e tela.KeyboardEvent) {
						if e.Key == tela.KeyEscape {
							e.StopPropagation()
						}
					}),
					Trigger: kit.Button{Variant: kit.Ghost, Size: kit.Icon, Icon: icons.Ellipsis, AriaLabel: "More actions", Class: touch},
				})
			})),
		),
	)
}

// tip puts a tooltip with a text on a trigger.
func tip(text string, trigger kit.Trigger) tela.Node {
	return kit.Tooltip{Trigger: trigger, Text: text, Placement: "bottom"}
}
