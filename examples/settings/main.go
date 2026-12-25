// Command settings is Darkroom's Preferences window, a larger screen than the
// one in docs/llms/settings-screen.md: five sections, a form that is one
// comparable value, validation, confirmations and a theme applied on Save. On a
// window narrower than 640 px, a phone, the sidebar is the first screen and
// each section is a screen of its own, with a back button.
//
// Where things are:
//
//   - The preferences and their rules, which know nothing of the screen:
//     prefs.go.
//   - What is edited, what is saved, and what can be done with them: state.go.
//   - The window around a section: window.go, sidebar.go and savebar.go.
//   - A file for each section: general.go, develop.go, export.go, safelight.go
//     and account.go; controls.go has the rows and cards they share.
//   - Colors and spacing: theme.go.
package main

import (
	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/kit"
)

var App = kit.App(tela.App{
	Title: "Darkroom Preferences", Width: 1100, Height: 760,
	Theme: &theme,
	Root:  kit.Toaster{Children: Preferences{}},
})

var Previews = tela.Previews{
	"General":   preview("General", ""),
	"Develop":   preview("Develop", ""),
	"Export":    preview("Export", ""),
	"Safelight": preview("Safelight", ""),
	"Account":   preview("Account", ""),
	"Unsaved":   preview("Develop", "Unsaved"),
	"Invalid":   preview("Account", "Invalid"),
}

func preview(start, sc string) tela.Preview {
	return tela.Preview{Root: kit.Toaster{Children: Preferences{Start: start, Scenario: sc}}}
}

// scenario is what a preview has in its controls before anything is saved.
func scenario(name string) Prefs {
	p := defaults
	switch name {
	case "Unsaved":
		p.Look = "trix"
		p.Sharpen = 72
		p.Noise = 40
		p.Straighten = true
	case "Invalid":
		p.Email = "ana.ruiz@darkroom"
	}
	return p
}

func main() { tela.Main(App) }
