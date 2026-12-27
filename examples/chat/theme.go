package main

import (
	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/kit"
)

// theme is kit's theme with a violet primary color, for the bubbles you send
// and the focus ring.
var theme = chatTheme()

func chatTheme() tela.Theme {
	t := kit.Theme()
	t.Colors["primary"] = tela.SchemeColor{Light: tela.Hex("#7c3aed"), Dark: tela.Hex("#7c3aed")}
	t.Colors["primary-foreground"] = tela.SchemeColor{Light: tela.Hex("#ffffff"), Dark: tela.Hex("#ffffff")}
	t.Colors["ring"] = tela.SchemeColor{Light: tela.Hex("#8b5cf6"), Dark: tela.Hex("#a78bfa")}
	return t
}

// accent colors the small texts that stand out (a time with unread messages,
// the tick of a read message, "typing…"): the primary violet, a shade lighter
// on the dark background, where the primary of the bubbles is too dim for
// small text.
const accent = "text-violet-600 dark:text-violet-400"

// statusDot is the color of the presence dot per status.
var statusDot = map[Status]string{
	Online:  "bg-emerald-500",
	Away:    "bg-amber-400",
	Offline: "bg-muted-foreground/40",
}

// touch makes an icon button 44 px high and wide for a finger.
const touch = "pointer-coarse:size-11"

// touchMenus is kit's style with menu items that a finger can hit.
var touchMenus = func() kit.Style {
	s := kit.DefaultStyle()
	s.DropdownMenu.Item += " pointer-coarse:min-h-11"
	return s
}()
