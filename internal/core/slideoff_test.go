package core

import (
	"testing"

	"github.com/kuronosu/tela/internal/platform"
)

// TestSlideOffAButton: a finger or a pen that slides off what it pressed does
// not click it, though its events still go there; one that shakes, or slides
// inside it, does.
func TestSlideOffAButton(t *testing.T) {
	var r recorder
	root := div(r.mouse("click", "out"),
		button(Key("btn"), Class("block h-10 w-40"), r.mouse("click", "btn"), r.pointer("pointerup", "btn"), Text("b")),
		button(Key("next"), Class("block h-10 w-40"), r.mouse("click", "next"), Text("n")),
	)
	x := newInput(t, root, 400, 300)
	for _, kind := range []platform.PointerKind{platform.PointerTouch, platform.PointerPen} {
		for _, c := range []struct {
			what   string
			px, py float32
			want   string
		}{
			{"in place", 20, 30, "pointerup:btn click:btn click:out"},
			{"a little below its edge", 20, 45, "pointerup:btn click:btn click:out"},
			{"along it", 120, 30, "pointerup:btn click:btn click:out"},
			{"on the next one", 20, 60, "pointerup:btn click:out"},
			{"out of the window", 20, -40, "pointerup:btn"},
		} {
			r.reset()
			x.send(kindEv(platform.PointerDown, kind, 20, 30))
			move := kindEv(platform.PointerMove, kind, c.px, c.py)
			move.Buttons = platform.ButtonPrimary.Mask()
			x.send(move, kindEv(platform.PointerUp, kind, c.px, c.py))
			if got := r.String(); got != c.want {
				t.Errorf("%v lifted %s: %q, want %q", kind, c.what, got, c.want)
			}
		}
	}
}
