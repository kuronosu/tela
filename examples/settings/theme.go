package main

import (
	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/kit"
)

var safelight = tela.Hex("#c0281c")

// accents are the preset accent colors.
var accents = []struct {
	Key, Label string
	Color      tela.Color
}{
	{"safelight", "Safelight", safelight},
	{"amber", "Amber", tela.Hex("#b7650f")},
	{"sepia", "Sepia", tela.Hex("#8a5a3c")},
	{"cyanotype", "Cyanotype", tela.Hex("#1f6f9c")},
	{"silver", "Silver", tela.Hex("#5b6470")},
}

// accentKey is the preset of a color, or "" if it is none of them.
func accentKey(c tela.Color) string {
	for _, a := range accents {
		if a.Color == c {
			return a.Key
		}
	}
	return ""
}

// accentColor is the color of a preset.
func accentColor(key string) tela.Color {
	for _, a := range accents {
		if a.Key == key {
			return a.Color
		}
	}
	return safelight
}

var schemes = map[string]tela.ColorScheme{"light": tela.Light, "dark": tela.Dark, "system": tela.System}

// densityGap is the space between the blocks of a section for each density.
var densityGap = map[string]string{"compact": "gap-4", "default": "gap-6", "comfortable": "gap-8"}

var theme = makeTheme(safelight)

// makeTheme is the kit theme tinted like a darkroom: warm neutrals, one accent.
func makeTheme(accent tela.Color) tela.Theme {
	t := kit.Theme()
	set := func(k, l, d string) { t.Colors[k] = tela.SchemeColor{Light: tela.Hex(l), Dark: tela.Hex(d)} }
	set("background", "#f4f0ea", "#141110")
	set("foreground", "#1f1a17", "#ece6df")
	set("card", "#fbf9f5", "#1c1816")
	set("card-foreground", "#1f1a17", "#ece6df")
	set("popover", "#fbf9f5", "#201b19")
	set("popover-foreground", "#1f1a17", "#ece6df")
	set("secondary", "#e9e3da", "#2a2421")
	set("secondary-foreground", "#1f1a17", "#ece6df")
	set("muted", "#ebe5dc", "#241f1c")
	set("muted-foreground", "#6f655c", "#a0948a")
	set("accent", "#e6dfd4", "#2e2723")
	set("accent-foreground", "#1f1a17", "#ece6df")
	set("border", "#ddd5c9", "#332c28")
	set("input", "#d3cabc", "#40372f")
	set("destructive", "#b42318", "#f0645a")
	set("primary-foreground", "#ffffff", "#ffffff")
	t.Colors["primary"] = tela.SchemeColor{Light: accent, Dark: accent}
	t.Colors["ring"] = tela.SchemeColor{Light: accent, Dark: accent}
	return t
}
