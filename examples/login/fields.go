package main

import (
	"fmt"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/examples/login/icons"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
)

// EmailField is a Field around an e-mail Input. Its Error marks the input
// invalid (a red border and ring from the recipe, `[invalid]` for assistive
// technologies) and shows the message below it. When there is one is for
// kit.UseForm to say: once the field was left, or the form sent.
type EmailField struct {
	Email *kit.FormField[string]
	// AutoFocus takes the focus when the field mounts.
	AutoFocus bool
}

func (p EmailField) Build() tela.Node {
	return kit.Field{
		Label: "E-mail", Error: p.Email.Error(),
		Children: kit.Input{
			Name: "email", Type: "email", Placeholder: "you@telaui.dev", AutoFocus: p.AutoFocus,
			Bind:  p.Email,
			Props: AutoComplete("email"),
		},
	}
}

// NameField is a plain field. Input takes input-method text
// (Japanese, Chinese, Korean) like any browser field.
type NameField struct {
	Name *kit.FormField[string]
}

func (p NameField) Build() tela.Node {
	return kit.Field{
		Label: "Display name", Error: p.Name.Error(),
		Children: kit.Input{
			Name: "name", Placeholder: "Ana García", AutoFocus: true,
			Bind:  p.Name,
			Props: AutoComplete("name"),
		},
	}
}

// PasswordField has a show/hide button inside the end of the field
// (kit.Input's EndContent): a ghost icon kit.Button with AriaPressed and a
// kit.Tooltip that names what the next press does. Type is just a prop, so
// toggling it swaps the dots for the text without remounting the input. For
// a new account (New) it adds a strength meter under the field.
type PasswordField struct {
	Password *kit.FormField[string]
	// Show reveals the password; the button writes it.
	Show *tela.Value[bool]
	// New is the password of an account being created: the browser may
	// suggest one, and the meter rates it.
	New bool
}

func (p PasswordField) Build() tela.Node {
	shown := p.Show.Get()
	typ, icon, tip := "password", icons.Eye, "Show password"
	if shown {
		typ, icon, tip = "text", icons.EyeOff, "Hide password"
	}
	placeholder, complete := "Your password", "current-password"
	if p.New {
		placeholder, complete = "At least 8 characters", "new-password"
	}
	field := kit.Input{
		Name: "password", Type: typ, Placeholder: placeholder,
		Bind:  p.Password,
		Props: AutoComplete(complete),
		EndContent: kit.Tooltip{
			Trigger: kit.Button{
				Type: "button", Variant: kit.Ghost, Size: kit.IconXs, Icon: icon,
				AriaLabel: "Show password", Class: "text-muted-foreground", IconClass: "size-4",
				Props:   AriaPressed(shown),
				OnClick: func() { p.Show.Update(func(on bool) bool { return !on }) },
			},
			Text: tip,
		},
	}
	if !p.New {
		return kit.Field{Label: "Password", Error: p.Password.Error(), Children: field}
	}
	return kit.Field{
		Label: "Password", Error: p.Password.Error(),
		Children: Div(Class("flex flex-col gap-2.5"), field, StrengthMeter{Password: p.Password}),
	}
}

// StrengthMeter is a kit.Progress from 0 to 4 and a word, colored by the
// score. It reads the password itself, so typing one builds the meter and the
// field, and nothing around them.
type StrengthMeter struct {
	Password tela.Binding[string]
}

var (
	strengthWords  = []string{"Empty", "Weak", "Fair", "Good", "Strong"}
	strengthColors = []string{"", "bg-red-500", "bg-amber-500", "bg-lime-500", "bg-emerald-500"}
)

func (m StrengthMeter) Build() tela.Node {
	score := Strength(m.Password.Get())
	word := strengthWords[score]
	if score == 0 {
		word = ""
	}
	return Div(Class("flex items-center gap-3"),
		kit.Progress{
			Value: float64(score), Max: 4, AriaLabel: "Password strength",
			FormatValue:    func(v float64) string { return strengthWords[int(v)] },
			Class:          "h-1.5 flex-1 bg-muted",
			IndicatorClass: strengthColors[score],
		},
		Span(Class("w-11 text-right text-xs font-medium text-muted-foreground"), Text(word)),
	)
}

// BioField is a Textarea that grows with its text between a minimum and a
// maximum height (the recipe's field-sizing-content with min-h and max-h;
// past the maximum it scrolls). It has a Bind to a tela.Value,
// and its counter is a TextFn that reads that Value: a keystroke repaints
// the counter and nothing builds. The counter is the Field's LabelEnd, on
// the label's line at the other end.
type BioField struct {
	Bio *tela.Value[string]
}

func (p BioField) Build() tela.Node {
	bio := p.Bio
	return kit.Field{
		Label: "Short bio (optional)",
		LabelEnd: Span(Class("text-xs text-muted-foreground tabular-nums"),
			TextFn(func() string { return fmt.Sprintf("%d/%d", units(bio.Get()), bioLimit) })),
		Children: kit.Textarea{
			Name: "bio", MaxLength: bioLimit, Placeholder: "Tell us what you build…",
			Class: "max-h-40 min-h-16 leading-5",
			Bind:  bio,
		},
	}
}

// termsLabel is the accessible name of the terms checkbox: the text of its
// Label.
const termsLabel = "Accept terms and conditions"

// TermsField is a horizontal Field with a kit.Checkbox: the label sits after
// the box, and clicking it toggles the box.
type TermsField struct {
	On *kit.FormField[bool]
}

func (p TermsField) Build() tela.Node {
	return kit.Field{
		Orientation: kit.Horizontal,
		Label:       termsLabel, Error: p.On.Error(),
		Children: kit.Checkbox{Bind: p.On, Class: "mt-px"},
	}
}

// RememberRow has the "Remember me" checkbox, a horizontal Field, and the
// link to reset the password at the other end.
type RememberRow struct {
	On tela.Binding[bool]
}

func (p RememberRow) Build() tela.Node {
	return Div(Class("flex flex-wrap items-center justify-between gap-x-4 gap-y-2"),
		kit.Field{
			Orientation: kit.Horizontal,
			Label:       "Remember me",
			Class:       "w-auto items-center gap-2",
			Children:    kit.Checkbox{Bind: p.On},
		},
		kit.Button{Type: "button", Variant: kit.Link, Class: "h-auto p-0 font-normal text-muted-foreground hover:text-foreground",
			Text: "Forgot password?"},
	)
}
