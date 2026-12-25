package core

import "testing"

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
