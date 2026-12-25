package web

import (
	"strconv"
	"strings"
	"syscall/js"

	"github.com/kuronosu/tela/internal/platform"
)

// settings are the system's settings as the browser tells them: media
// queries, which also say when they change.
type settings struct {
	b       *Backend
	ls      listeners
	now     platform.SystemSettings
	queries map[string]js.Value
}

const (
	queryDark     = "(prefers-color-scheme: dark)"
	queryLight    = "(prefers-color-scheme: light)"
	queryMotion   = "(prefers-reduced-motion: reduce)"
	queryContrast = "(prefers-contrast: more)"
	queryForced   = "(forced-colors: active)" // Windows' contrast themes

	queryCoarse    = "(pointer: coarse)"
	queryAnyCoarse = "(any-pointer: coarse)"
	queryAnyFine   = "(any-pointer: fine)"
)

func (s *settings) init(b *Backend) {
	s.b = b
	s.queries = map[string]js.Value{}
	for _, q := range [...]string{queryDark, queryLight, queryMotion, queryContrast, queryForced, queryCoarse, queryAnyCoarse, queryAnyFine} {
		m := global.Call("matchMedia", q)
		s.queries[q] = m
		s.ls.on(m, "change", func(js.Value) { s.changed(); b.pump() })
	}
	s.now.TextScale = textScale()
	s.read()
}

func (s *settings) on(q string) bool { return s.queries[q].Get("matches").Bool() }

func (s *settings) read() {
	s.now.DarkMode = s.on(queryDark)
	s.now.LightMode = s.on(queryLight)
	s.now.ReducedMotion = s.on(queryMotion)
	s.now.HighContrast = s.on(queryContrast) || s.on(queryForced)
	s.now.Pointers = pointersOf(s.on(queryCoarse), s.on(queryAnyCoarse), s.on(queryAnyFine))
}

func (s *settings) changed() {
	old := s.now
	s.read()
	if s.now != old {
		s.b.loop.Enqueue(nil, platform.SettingsEvent{Settings: s.now})
	}
}

// textScale is the browser's font size setting over its default, 16 pixels:
// what a page sized in rem follows. The page's own font sizes do not count.
func textScale() float64 {
	el := element("div", "font-size", "medium", "position", "absolute", "visibility", "hidden")
	document.Get("documentElement").Call("appendChild", el)
	defer el.Call("remove")
	v := global.Call("getComputedStyle", el).Get("fontSize").String()
	n, err := strconv.ParseFloat(strings.TrimSuffix(v, "px"), 64)
	if err != nil || n < 8 || n > 64 || n == 16 {
		return 0
	}
	return n / 16
}
