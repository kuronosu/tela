package de_test

import (
	"testing"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/hyphen/de"
	"github.com/kuronosu/tela/telatest"
)

// German nouns have a capital, with which an English word does not break.
func TestHyphenation(t *testing.T) {
	page := tela.C(func() tela.Node {
		p := func(lang string) tela.Node {
			return P(TestID(lang), Class("hyphens-auto w-[100px] text-base leading-6"), Lang(lang), Text("Die Geschwindigkeitsbegrenzung gilt"))
		}
		return Div(Class("flex items-start"), p("de"), p("de-AT"), p("de-CH"), p("en"))
	})
	app := telatest.Mount(t, page, telatest.Size(600, 200), telatest.Hyphenation(de.German))
	without := app.Bounds(telatest.ByTestID("en")).Height
	for _, lang := range []string{"de", "de-AT", "de-CH"} {
		if got := app.Bounds(telatest.ByTestID(lang)).Height; got <= without {
			t.Errorf("%s: %g px high, and %g px without a dictionary", lang, got, without)
		}
	}
}
