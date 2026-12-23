package desktop

import "syscall/js"

// logMaxSize is smaller than elsewhere: the page writes a changed file whole
// to the browser's storage (internal/webdist's files.js).
const logMaxSize = 256 << 10

func init() {
	// A page may end without another word once it is hidden or left: the
	// settings not yet written are, and the page keeps them.
	if doc := js.Global().Get("document"); doc.Truthy() {
		save := js.FuncOf(func(js.Value, []js.Value) any {
			_ = FlushAll()
			return nil
		})
		js.Global().Call("addEventListener", "pagehide", save)
		doc.Call("addEventListener", "visibilitychange", save)
	}
}
