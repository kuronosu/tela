package kit_test

import (
	"testing"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
	"github.com/kuronosu/tela/telatest"
)

// An Input and an Alert whose content fits the room their recipe keeps build
// once, as when it takes no room at all; a wider one builds them once more.
func TestMeasuredPaddingBuildsOnceWhenItFits(t *testing.T) {
	t.Parallel()
	box := func(class string) tela.Component {
		return tela.C(func() tela.Node { return h.Div(h.Class(class)) })
	}
	for _, c := range []struct {
		name string
		at   func(tela.Component) tela.Component
	}{
		{"Input", func(b tela.Component) tela.Component { return kit.Input{AriaLabel: "x", EndContent: b} }},
		{"Alert", func(b tela.Component) tela.Component { return kit.Alert{Title: "x", Action: b} }},
	} {
		builds := func(class string) int { return telatest.Mount(t, c.at(box(class))).Stats().Builds }
		none := builds("hidden")
		if n := builds("size-6"); n != none {
			t.Errorf("%s: %d builds with a content that fits, %d with none", c.name, n, none)
		}
		if n := builds("h-6 w-32"); n <= none {
			t.Errorf("%s: %d builds with a wide content, %d with none: the padding cannot have followed it", c.name, n, none)
		}
	}
}
