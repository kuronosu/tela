package main

import (
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/examples/kit/icons"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
)

// The Button page. What a page shows is written with tr: in English here,
// and in Spanish and Arabic in the catalogs.

// saveTime is how long the "save" of a loading demo takes.
const saveTime = 2 * time.Second

// usePlay is the state of something that runs for d once it is started: start
// sets it playing and the frame clock's timer, d later, clears it. Nothing
// runs while it is not playing, so the page stays idle.
func usePlay(d time.Duration) (playing bool, start func()) {
	playing, setPlaying := tela.UseState(false)
	presses, setPresses := tela.UseState(0)
	if !playing {
		d = 0
	}
	tela.UseTimeout(d, func() { setPlaying.Set(false) }, presses)
	return playing, func() {
		setPresses.Update(func(n int) int { return n + 1 })
		setPlaying.Set(true)
	}
}

// useSaving is the state of a button that "saves": usePlay for saveTime.
func useSaving() (loading bool, start func()) { return usePlay(saveTime) }

// SaveButton is a kit.Button that shows Loading for two seconds when it is
// pressed.
type SaveButton struct {
	Variant       kit.Variant
	Size          kit.Size
	Label         string
	AriaLabel     string
	Icon, IconEnd tela.Icon
}

func (b SaveButton) Build() tela.Node {
	loading, start := useSaving()
	btn := kit.Button{Variant: b.Variant, Size: b.Size, Icon: b.Icon, IconEnd: b.IconEnd, AriaLabel: b.AriaLabel,
		Loading: loading, OnClick: start}
	if b.Label != "" {
		btn.Children = Text(b.Label)
	}
	return btn
}

// SubscribeForm is a form with an email field and a submit button that is
// Loading while the "request" is out.
type SubscribeForm struct {
	Email, Subscribe, Hint string
}

func (s SubscribeForm) Build() tela.Node {
	loading, start := useSaving()
	return Form(Class("flex w-full max-w-sm items-end gap-2"), OnSubmit(start),
		kit.Field{Label: s.Email, Class: "flex-1", Children: kit.Input{Type: "email", Placeholder: "m@telaui.dev"}},
		kit.Button{Type: "submit", Loading: loading, Icon: icons.Mail, Text: s.Subscribe})
}

func buttonPage() tela.Node {
	tr := useTr()
	clicks, setClicks := tela.UseState(0)
	return grid(
		demo(tr("button.variantsDemo", "Variants"), tr("button.variantsNote", "Default, Secondary, Outline, Ghost, Destructive and Link."), "",
			kit.Button{Text: tr("button.default", "Button")},
			kit.Button{Variant: kit.Secondary, Text: tr("button.secondary", "Secondary")},
			kit.Button{Variant: kit.Outline, Text: tr("button.outline", "Outline")},
			kit.Button{Variant: kit.Ghost, Text: tr("button.ghost", "Ghost")},
			kit.Button{Variant: kit.Destructive, Text: tr("button.destructive", "Destructive")},
			kit.Button{Variant: kit.Link, Text: tr("button.link", "Link")},
		),
		demo(tr("button.sizesDemo", "Sizes"), tr("button.sizesNote", "Xs, Sm, the default and Lg."), "",
			kit.Button{Variant: kit.Outline, Size: kit.Xs, Text: tr("button.xs", "Extra small")},
			kit.Button{Variant: kit.Outline, Size: kit.Sm, Text: tr("button.sm", "Small")},
			kit.Button{Variant: kit.Outline, Text: tr("button.md", "Default")},
			kit.Button{Variant: kit.Outline, Size: kit.Lg, Text: tr("button.lg", "Large")},
		),
		demo(tr("button.iconsDemo", "Icons"), tr("button.iconsNote", "An icon before or after the label, and icon-only buttons in four sizes (AriaLabel names them)."), "",
			kit.Button{Icon: icons.Mail, Text: tr("button.login", "Login with email")},
			kit.Button{Variant: kit.Secondary, IconEnd: icons.ChevronRight, Text: tr("button.continue", "Continue")},
			Div(Class("flex items-center gap-2"),
				kit.Button{Variant: kit.Outline, Size: kit.IconXs, Icon: icons.Plus, AriaLabel: tr("button.addXs", "Add, extra small")},
				kit.Button{Variant: kit.Outline, Size: kit.IconSm, Icon: icons.Plus, AriaLabel: tr("button.addSm", "Add, small")},
				kit.Button{Variant: kit.Outline, Size: kit.Icon, Icon: icons.Plus, AriaLabel: tr("button.add", "Add")},
				kit.Button{Variant: kit.Outline, Size: kit.IconLg, Icon: icons.Plus, AriaLabel: tr("button.addLg", "Add, large")},
			),
		),
		demo(tr("button.loadingDemo", "Loading"), tr("button.loadingNote", "Loading turns the Icon (or IconEnd) into a spinner, or draws one over a text-only label, and ignores presses; the button keeps its width and its place in the tab order. Press each one: it \"saves\" for two seconds."), "",
			SaveButton{Label: tr("button.save", "Save changes")},
			SaveButton{Variant: kit.Secondary, Icon: icons.Save, Label: tr("button.saveIcon", "Save")},
			SaveButton{Variant: kit.Outline, IconEnd: icons.ChevronRight, Label: tr("button.continue", "Continue")},
			SaveButton{Variant: kit.Outline, Size: kit.Icon, Icon: icons.Save, AriaLabel: tr("button.saveIcon", "Save")},
		),
		demo(tr("button.inAFormDemo", "In a form"), tr("button.inAFormNote", "A submit button in a form is Loading while the request is out: Enter in the field submits, and the press is ignored until it ends."), col,
			SubscribeForm{Email: tr("button.email", "Email"), Subscribe: tr("button.subscribe", "Subscribe")}),
		demo(tr("button.statesDemo", "States"), tr("button.statesNote", "Disabled, and a button that counts."), "",
			kit.Button{Disabled: true, Text: tr("button.disabled", "Disabled")},
			kit.Button{Variant: kit.Outline, Disabled: true, Text: tr("button.disabled", "Disabled")},
			kit.Button{Variant: kit.Secondary, OnClick: func() { setClicks.Update(func(n int) int { return n + 1 }) },
				Text: tr("button.clicked", "Clicked {n} times", "n", clicks)},
		),
	)
}
