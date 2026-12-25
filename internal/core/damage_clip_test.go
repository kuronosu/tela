package core

import (
	"fmt"
	"testing"

	"github.com/kuronosu/tela/internal/gfx"
)

// clipScene is a page before and after a change that moves pixels of
// something that did not change.
type clipScene struct {
	name     string
	from, to func() Node
}

func clipScenes() []clipScene {
	var out []clipScene
	add := func(name string, page func(class string) Node, from, to string) {
		out = append(out, clipScene{name, func() Node { return page(from) }, func() Node { return page(to) }})
	}
	// A box starts to clip what a page that scrolls paints out of tree
	// order, in the chunk of a box around it that clips (hoistChain).
	inPage := func(kid Node) func(string) Node {
		return func(class string) Node {
			return div(Class("h-screen overflow-auto"),
				div(Class("overflow-hidden p-4"), div(Class("h-10 "+class), kid)),
				div(Class("h-96")))
		}
	}
	red := "bg-red-500 "
	add("relative", inPage(div(Class("relative h-20 w-20 "+red))), "", "overflow-clip")
	add("badge", inPage(div(Class("relative -top-2 left-2 size-5 "+red))), "", "overflow-hidden")
	add("shadow", inPage(div(Class("relative size-10 shadow-2xl "+red))), "", "overflow-hidden")
	add("outline", inPage(div(Class("size-10 outline-4 outline-blue-500 "+red))), "", "overflow-hidden")
	add("span", inPage(p(Text("a "), span(Class("relative top-5 "+red), Text("span")))), "", "overflow-hidden")

	// A clip comes around a layer with filters (recut).
	around := func(kid Node) func(string) Node {
		return func(class string) Node { return div(Class("p-10"), div(Class("h-20 "+class), kid)) }
	}
	for _, fx := range []string{"blur-md", "drop-shadow-2xl", "drop-shadow-md"} {
		add(fx, around(div(Class("size-20 "+red+fx))), "", "overflow-hidden")
		add(fx+", rounded", around(div(Class("size-20 "+red+fx))), "", "rounded-xl overflow-clip")
	}
	add("outside the clip", around(div(Class("relative top-21 size-6 blur-md "+red))), "", "overflow-hidden")

	// What changes under an opaque panel, on glass that spreads it (spread).
	add("under a panel on glass", func(class string) Node {
		return div(Class("relative h-screen"),
			div(Class("absolute top-12 left-12 size-16 "+class)),
			div(Class("absolute inset-0 backdrop-blur-md"), div(Class("absolute top-10 left-10 size-20 bg-white"))))
	}, "bg-red-500", "bg-black")
	return out
}

func TestDamageOfClips(t *testing.T) {
	for _, s := range clipScenes() {
		t.Run(s.name, func(t *testing.T) {
			likeMounted(t, 200, 200, s.from, s.to)
			likeMounted(t, 200, 200, s.to, s.from)
		})
	}
}

// TestDamageOfScrollAndClip: what a scroll shifts and does not move with it
// is drawn again: a box in a list of its own (a field, a layer) that gets a
// clip in the same frame, and one that does not scroll in a layer that does.
func TestDamageOfScrollAndClip(t *testing.T) {
	for _, s := range []struct {
		name string
		kid  func(clip string) Node
	}{
		{"clip", func(clip string) Node { return div(Class("w-24 "+clip), textarea(Class("w-40 bg-red-500"))) }},
		{"fixed in place", func(string) Node {
			return div(div(Class("h-20 bg-sky-200")), div(Class("mix-blend-multiply"), textarea(Class("absolute top-24 left-20"), Placeholder("text"))))
		}},
	} {
		for _, scale := range []float64{1, 1.5} {
			t.Run(fmt.Sprint(s.name, scale), func(t *testing.T) {
				var set func(bool)
				x := newDamageHarness(t, Component(func() Node {
					on, st := UseStateSet(false)
					set = st
					clip := ""
					if on {
						clip = "overflow-hidden"
					}
					return div(Key("page"), Class("h-screen overflow-auto"), s.kid(clip), div(Class("h-96")))
				}), 200, 200, scale, Config{}, 1)
				for i, y := range []float32{40, 20, 0, 40, 0} {
					sc := x.tree().rootBox.kids[0].scr
					x.tree().setScroll(sc, gfx.Point{Y: y})
					set(i%2 == 1)
					x.frame(fmt.Sprint("scroll to ", y))
				}
			})
		}
	}
}
