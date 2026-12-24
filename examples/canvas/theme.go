package main

import (
	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/kit"
)

// theme is kit's theme with cool neutrals, an indigo primary and five
// colors for the canvases (chart-1 to chart-5).
var theme = makeTheme()

func makeTheme() tela.Theme {
	t := kit.Theme()
	set := func(k, light, dark string) {
		t.Colors[k] = tela.SchemeColor{Light: tela.Hex(light), Dark: tela.Hex(dark)}
	}
	set("background", "#f5f6fb", "#0b0d19")
	set("foreground", "#0f1226", "#e8eaf6")
	set("card", "#ffffff", "#12152a")
	set("card-foreground", "#0f1226", "#e8eaf6")
	set("popover", "#ffffff", "#181c36")
	set("popover-foreground", "#0f1226", "#e8eaf6")
	set("secondary", "#eceef8", "#1c2040")
	set("secondary-foreground", "#0f1226", "#e8eaf6")
	set("muted", "#eceef8", "#171a33")
	set("muted-foreground", "#5d6483", "#9aa1c4")
	set("accent", "#e8eaf8", "#1f2447")
	set("accent-foreground", "#0f1226", "#e8eaf6")
	set("border", "#e0e3f1", "#242949")
	set("input", "#d3d7ea", "#2c3257")
	set("primary", "#4f46e5", "#8b8cf8")
	set("primary-foreground", "#ffffff", "#0b0d19")
	set("ring", "#4f46e5", "#8b8cf8")
	set("chart-1", "#4f46e5", "#8b8cf8")
	set("chart-2", "#0ea5e9", "#38bdf8")
	set("chart-3", "#ec4899", "#f472b6")
	set("chart-4", "#f59e0b", "#fbbf24")
	set("chart-5", "#10b981", "#34d399")
	return t
}
