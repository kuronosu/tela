package platform

import "syscall/js"

// hostOS is the runtime.GOOS value of the system the browser runs on, read
// from its navigator: the program is js/wasm on all of them, and a Mac's
// user expects Command shortcuts there too.
func hostOS() string {
	nav := js.Global().Get("navigator")
	if !nav.Truthy() {
		return "js" // not a browser
	}
	str := func(v js.Value) string {
		if v.Type() == js.TypeString {
			return v.String()
		}
		return ""
	}
	name := ""
	if d := nav.Get("userAgentData"); d.Truthy() { // Chromium
		name = str(d.Get("platform"))
	}
	if name == "" {
		name = str(nav.Get("platform"))
	}
	return browserOS(name, str(nav.Get("userAgent")))
}
