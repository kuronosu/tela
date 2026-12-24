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

func init() {
	platformLangs = func() (out []string) {
		nav := js.Global().Get("navigator")
		if !nav.Truthy() {
			return nil
		}
		l := nav.Get("languages")
		if l.Type() != js.TypeObject {
			return nil
		}
		for i := range l.Length() {
			out = append(out, l.Index(i).String())
		}
		return out
	}
}
