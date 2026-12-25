package main

import (
	"math"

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
	// The accent as small text. On the dark background it is lightened,
	// whatever color was chosen, until it reads (WCAG's 4.5:1).
	t.Colors["accent-text"] = tela.SchemeColor{Light: accent, Dark: lighten(accent, t.Colors["background"].Dark)}
	return t
}

// lighten mixes c with white, as little as it takes to have a contrast of
// 4.5:1 over the dark color bg.
func lighten(c, bg tela.Color) tela.Color {
	for k := float32(0); k < 1; k += 0.02 {
		mixed := tela.Color{R: c.R + (1-c.R)*k, G: c.G + (1-c.G)*k, B: c.B + (1-c.B)*k, A: 1}
		if (luminance(mixed)+0.05)/(luminance(bg)+0.05) >= 4.5 {
			return mixed
		}
	}
	return tela.RGB(255, 255, 255)
}

// luminance is the relative luminance of an sRGB color (WCAG 2.2).
func luminance(c tela.Color) float64 {
	linear := func(v float32) float64 {
		x := min(max(float64(v), 0), 1)
		if x <= 0.04045 {
			return x / 12.92
		}
		return math.Pow((x+0.055)/1.055, 2.4)
	}
	return 0.2126*linear(c.R) + 0.7152*linear(c.G) + 0.0722*linear(c.B)
}

// touchStyle is kit's style with controls that a finger can hit.
var touchStyle = func() kit.Style {
	s := kit.DefaultStyle()
	s.Button.Sizes[""] += " pointer-coarse:h-11"
	s.Button.Sizes[kit.Icon] += " pointer-coarse:size-11"
	s.Input.Root += " pointer-coarse:h-11"
	s.Select.Sizes[""] += " pointer-coarse:h-11"
	s.Select.Item += " pointer-coarse:min-h-11"
	s.Toggle.Sizes[""] += " pointer-coarse:h-11"
	s.Slider.Root += " pointer-coarse:h-11"
	s.Switch.Sizes[""] += " pointer-coarse:h-7 pointer-coarse:w-12"
	s.Switch.ThumbSizes[""] += " pointer-coarse:size-6"
	return s
}()
