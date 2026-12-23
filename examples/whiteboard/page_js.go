package main

import (
	"strings"
	"syscall/js"

	"github.com/kuronosu/tela"
)

// boardLink returns the link of a board, "" when it has none.
func boardLink(id string) string {
	root, _, _ := strings.Cut(js.Global().Get("location").Get("href").String(), "/b/")
	return root + "/b/" + id
}

// holdPage keeps the browser from zooming the page, which it does with two
// fingers, with Ctrl and the wheel, and with a pinch of the touchpad, that
// comes as the same. The last two are given to zoom, and the first is then the
// board's. It lasts until stop is called.
func holdPage(zoom func(delta float64, at pt)) (stop func()) {
	window, document := js.Global(), js.Global().Get("document")
	wheel := js.FuncOf(func(_ js.Value, args []js.Value) any {
		e := args[0]
		if !e.Get("ctrlKey").Bool() {
			return nil
		}
		e.Call("preventDefault")
		delta, at := e.Get("deltaY").Float(), pt{e.Get("clientX").Float(), e.Get("clientY").Float()}
		if e.Get("deltaMode").Int() == 1 { // lines
			delta *= 16
		}
		tela.Post(func() { zoom(delta, at) })
		return nil
	})
	options := map[string]any{"capture": true, "passive": false}
	window.Call("addEventListener", "wheel", wheel, options)

	sheet := window.Get("CSSStyleSheet").New()
	sheet.Call("replaceSync", "body * { touch-action: none !important }")
	document.Get("adoptedStyleSheets").Call("push", sheet)
	return func() {
		window.Call("removeEventListener", "wheel", wheel, options)
		wheel.Release()
		sheets := document.Get("adoptedStyleSheets")
		sheets.Call("splice", sheets.Call("indexOf", sheet), 1)
	}
}
