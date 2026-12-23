package text

import "syscall/js"

// platformLanguage is the browser's first preferred language ("es-CO").
func platformLanguage() string {
	nav := js.Global().Get("navigator")
	if !nav.Truthy() {
		return ""
	}
	if l := nav.Get("language"); l.Type() == js.TypeString {
		return l.String()
	}
	return ""
}
