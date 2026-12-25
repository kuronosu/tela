package core

import (
	"syscall/js"

	"github.com/kuronosu/tela/internal/gfx"
)

// aheadInput reads what the visitor did in the page before the program ran. The
// page's script is of the tela command that built the site and this of the
// module, which may be another version: what one of them does not know is left
// out.
func aheadInput() aheadState {
	var s aheadState
	take := js.Global().Get("telaAhead")
	if take.Type() != js.TypeFunction {
		return s
	}
	js.Global().Delete("telaAhead")
	in := take.Invoke()
	ref := func(v js.Value) *aheadRef {
		if !v.Truthy() {
			return nil
		}
		str := func(name string) string {
			if v := v.Get(name); v.Type() == js.TypeString {
				return v.String()
			}
			return ""
		}
		num := func(name string) int {
			if v := v.Get(name); v.Type() == js.TypeNumber {
				return v.Int()
			}
			return -1
		}
		return &aheadRef{button: v.Get("button").Bool(), checked: v.Get("checked").Truthy(), at: num("at"), of: num("of"), words: str("words"),
			name: str("name"), value: str("value"), start: num("start"), end: num("end")}
	}
	list := func(name string) (all []js.Value) {
		if v := in.Get(name); v.Type() == js.TypeObject {
			for i := range v.Length() {
				all = append(all, v.Index(i))
			}
		}
		return all
	}
	for _, v := range list("fields") {
		s.fields = append(s.fields, *ref(v))
	}
	for _, v := range list("scrolled") {
		s.scrolled = append(s.scrolled, aheadScroll{at: v.Get("at").Int(), of: v.Get("of").Int(), words: v.Get("words").String(),
			pos: gfx.Point{X: float32(v.Get("x").Float()), Y: float32(v.Get("y").Float())}})
	}
	s.focus, s.click = ref(in.Get("focus")), ref(in.Get("click"))
	return s
}
