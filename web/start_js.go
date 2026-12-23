//go:build js

package web

import (
	"context"
	"syscall/js"

	"github.com/kuronosu/tela/internal/core"
	"github.com/kuronosu/tela/internal/webshell"
)

// pageData returns the answers that the server put in the page, once; old says
// that the browser had the page and did not ask the server for it (the back
// button, a tab of yesterday).
func pageData(core.Owner) (data []byte, old bool) {
	doc := js.Global().Get("document")
	if !doc.Truthy() {
		return nil, false
	}
	s := doc.Call("querySelector", "script#"+webshell.DataID+"[type='application/json']")
	if !s.Truthy() {
		return nil, false
	}
	data = []byte(s.Get("textContent").String())
	s.Call("remove")
	if nav := js.Global().Get("performance").Call("getEntriesByType", "navigation"); nav.Length() > 0 {
		size := nav.Index(0).Get("transferSize")
		old = size.Type() == js.TypeNumber && size.Int() == 0
	}
	return data, old
}

// noteAnswer and answerOf are a server's.
func noteAnswer(context.Context, *entry, []byte, error)       {}
func answerOf(context.Context, *entry) (a answer, known bool) { return }
