package kit_test

import (
	"testing"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
	"github.com/kuronosu/tela/telatest"
)

// An Input whose content fits the room its recipe keeps builds once, as when it
// takes no room at all; a wider one builds it once more. The room of an Alert's
// action comes from the layout: it always builds once.
func TestMeasuredPaddingBuildsOnceWhenItFits(t *testing.T) {
	t.Parallel()
	box := func(class string) tela.Component {
		return tela.C(func() tela.Node { return h.Div(h.Class(class)) })
	}
	for _, c := range []struct {
		name string
		wide int // the builds that a wide content adds
		at   func(tela.Component) tela.Component
	}{
		{"Input", 1, func(b tela.Component) tela.Component { return kit.Input{AriaLabel: "x", EndContent: b} }},
		{"Alert", 0, func(b tela.Component) tela.Component { return kit.Alert{Title: "x", Action: b} }},
	} {
		builds := func(class string) int { return telatest.Mount(t, c.at(box(class))).Stats().Builds }
		none := builds("hidden")
		if n := builds("size-6"); n != none {
			t.Errorf("%s: %d builds with a content that fits, %d with none", c.name, n, none)
		}
		if n := builds("h-6 w-32"); n != none+c.wide {
			t.Errorf("%s: %d builds with a wide content and %d with none, want %d more", c.name, n, none, c.wide)
		}
	}
}
