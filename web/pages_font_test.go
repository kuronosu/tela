//go:build !js

package web_test

import (
	"strings"
	"testing"
	"testing/fstest"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/internal/stdfonts"
	"github.com/kuronosu/tela/web"
)

// A font of tela.FontURL, which only the browser's program fetches, is in the
// pages that the server makes too.
func TestPagesFontURL(t *testing.T) {
	var data []byte
	for _, s := range stdfonts.Sources() {
		if s.Family == "Inter" {
			data = s.Data[0]
		}
	}
	app := tela.App{
		Fonts: []tela.Font{tela.FontURL("Lora", "fonts/Lora.ttf", "fonts/Lora-Italic.ttf", "https://cdn.example/L.woff").Serif()},
		Root:  P(Class("font-serif"), Text("hi")),
	}
	h := web.Handler(web.Site(fstest.MapFS{"fonts/Lora.ttf": {Data: data}}), web.Pages(app))
	body := get(h, "/").Body.String()
	for _, want := range []string{`src:url("/fonts/Lora.ttf") format("truetype");font-weight:`, `url("https://cdn.example/L.woff") format("woff")`} {
		if !strings.Contains(body, want) {
			t.Errorf("no %s in\n%s", want, body)
		}
	}
}
