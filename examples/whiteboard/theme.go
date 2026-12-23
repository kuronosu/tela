package main

import (
	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/kit"
)

// The look: paper of a sewing pattern, manila by day and navy by night. Every
// color is a token of the theme with its two values, so that classes and the
// canvases name one thing and the scheme picks.

var theme = makeTheme()

func makeTheme() tela.Theme {
	t := kit.Theme()
	t.FontSans, t.FontMono = "JetBrains Mono", "JetBrains Mono"
	// Square corners. Zero would leave kit its own.
	t.Radius = 0.01
	set := func(token, light, dark string) {
		t.Colors[token] = tela.SchemeColor{Light: tela.Hex(light), Dark: tela.Hex(dark)}
	}
	set("background", "#e9dbb8", "#142036") // the paper
	set("foreground", "#1f2f4a", "#f0e4c6") // the ink
	set("card", "#fbf6e9", "#1b2a45")       // what floats over it
	set("card-foreground", "#1f2f4a", "#f0e4c6")
	set("popover", "#fbf6e9", "#1b2a45")
	set("popover-foreground", "#1f2f4a", "#f0e4c6")
	set("primary", "#1f2f4a", "#f0e4c6")
	set("primary-foreground", "#f0e4c6", "#142036")
	set("secondary", "#f0e4c6", "#26375a")
	set("secondary-foreground", "#1f2f4a", "#f0e4c6")
	set("muted", "#f0e4c6", "#1b2a45")
	set("muted-foreground", "#5c5642", "#b8ae95")
	set("accent", "#efe3c5", "#2a3d62")
	set("accent-foreground", "#1f2f4a", "#f0e4c6")
	set("border", "#1f2f4a", "#d9c9a0")
	set("input", "#1f2f4a", "#d9c9a0")
	set("ring", "#b02e1c", "#f08a72")
	set("destructive", "#b02e1c", "#f08a72")

	set("grid", "#cdbd95", "#26375a")
	set("ruler", "#f0e4c6", "#1b2a45")
	set("select", "#b02e1c", "#f08a72") // the one red
	set("handle", "#ffffff", "#ffffff")
	set("on-person", "#ffffff", "#ffffff") // on the color of a person

	// A tone is an ink for lines and text, a paper for notes, and the color of
	// a person.
	set("note-ink", "#1f2f4a", "#142036")
	for tone, c := range [tones]struct{ line, lineDark, note, noteDark, person, personDark string }{
		Plain: {"#1f2f4a", "#f0e4c6", "#fbf6e9", "#e6d8b2", "#1f2f4a", "#44536e"},
		Faint: {"#665f49", "#a99f86", "#e2d9c0", "#c6b98f", "#665f49", "#736b54"},
		Red:   {"#b02e1c", "#f08a72", "#f2b8a2", "#e39c86", "#b8321f", "#c64a35"},
		Blue:  {"#3d5a8c", "#8fb3e0", "#c5d4e6", "#9fb9d6", "#3d5a8c", "#4d6a99"},
		Green: {"#526126", "#a9bd6a", "#d5deb0", "#b7c68a", "#5b6b2c", "#64742f"},
		Ochre: {"#7f5208", "#e0b04e", "#f3d78c", "#e0bd62", "#85560a", "#91611a"},
		Plum:  {"#7d3f6b", "#d79ac4", "#e4c6da", "#cba3c1", "#7d3f6b", "#91517f"},
		Teal:  {"#1f6460", "#7cc4b8", "#bcdcd4", "#8ec1b5", "#1f6460", "#2f7570"},
	} {
		name := toneNames[tone]
		set("line-"+name, c.line, c.lineDark)
		set("note-"+name, c.note, c.noteDark)
		set("person-"+name, c.person, c.personDark)
	}
	return t
}

// toneNames end the tokens of the tones, and are what a person reads.
var toneNames = [tones]string{"plain", "faint", "red", "blue", "green", "ochre", "plum", "teal"}

// The classes of what has a tone. They are written whole for "tela lint" and
// the editor to find them.
var (
	noteClass = [tones]string{"bg-note-plain", "bg-note-faint", "bg-note-red", "bg-note-blue",
		"bg-note-green", "bg-note-ochre", "bg-note-plum", "bg-note-teal"}
	personClass = [tones]string{"bg-person-plain", "bg-person-faint", "bg-person-red", "bg-person-blue",
		"bg-person-green", "bg-person-ochre", "bg-person-plum", "bg-person-teal"}
	lineClass = [tones]string{"text-line-plain", "text-line-faint", "text-line-red", "text-line-blue",
		"text-line-green", "text-line-ochre", "text-line-plum", "text-line-teal"}
)

// The looks that several places share.
const (
	// float is a card over the board.
	float = "border-2 border-border bg-card text-card-foreground shadow-md shadow-foreground/15 dark:shadow-black/40"
	// focus shows the focus of the keyboard inside a cell of a card.
	focus = "outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-inset"
)
