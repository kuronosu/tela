package web

import (
	"strconv"
	"strings"

	"github.com/kuronosu/tela/internal/platform"
)

// The safe area of a phone's browser: what viewport-fit=cover lets a page
// draw under (the cutouts, the home indicator). CSS alone tells it, with
// env(safe-area-inset-*), so an element nobody sees takes it as its padding.

// probe makes that element.
func (p *page) probe() {
	p.safe = element("div", "position", "fixed", "left", "0", "top", "0", "visibility", "hidden", "pointer-events", "none",
		"padding", "env(safe-area-inset-top, 0px) env(safe-area-inset-right, 0px) env(safe-area-inset-bottom, 0px) env(safe-area-inset-left, 0px)")
	p.safe.Call("setAttribute", "aria-hidden", "true")
	p.root.Call("insertBefore", p.safe, p.last)
}

// insets returns the safe area's insets of the app. An app that is a part of
// a page has none: the page keeps it off the edges, or scrolls it there.
func (p *page) insets() platform.Insets {
	if !p.fills() {
		return platform.Insets{}
	}
	css := global.Call("getComputedStyle", p.safe)
	side := func(name string) float32 {
		v, err := strconv.ParseFloat(strings.TrimSuffix(css.Get(name).String(), "px"), 32)
		if err != nil || !(v >= 0) {
			return 0
		}
		return float32(v)
	}
	return platform.Insets{Top: side("paddingTop"), Right: side("paddingRight"), Bottom: side("paddingBottom"), Left: side("paddingLeft")}
}

// fills reports whether the app is the page and not a part of one.
func (p *page) fills() bool {
	s := p.size()
	return float64(s.W) >= number(global.Get("innerWidth"), 0)-1 && float64(s.H) >= number(global.Get("innerHeight"), 0)-1
}
