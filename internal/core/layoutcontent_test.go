package core

import (
	"image"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/kuronosu/tela/internal/gfx"
)

// TestContentRandom changes the texts and pictures of random pages, a few at
// a time, and nothing else: paragraphs with atomic inlines and out-of-flow
// boxes, and images, in containers that layout checks or lays out again
// (layout.Engine.MarkContent). TELA_CHECK_LAYOUT, on in these tests, compares
// every frame with a layout and a place from nothing.
func TestContentRandom(t *testing.T) {
	rng := rand.New(rand.NewPCG(7, 13))
	pages, steps := 60, 25
	if testing.Short() {
		pages = 12
	}
	var pics []*gfx.Image
	for _, sz := range []image.Point{{8, 8}, {8, 4}, {40, 20}, {13, 60}, {200, 9}} {
		pics = append(pics, gfx.NewImage(image.NewRGBA(image.Rectangle{Max: sz})))
	}
	pick := func(s ...string) string { return s[rng.IntN(len(s))] }
	words := strings.Repeat("some words that wrap ", 8)
	for range pages {
		var sets []func(int)
		// live is a component whose content alone changes, among a few.
		live := func(content func(i int) Node) Node {
			at := len(sets)
			sets = append(sets, nil)
			return Component(func() Node {
				i, set := UseStateSet(0)
				sets[at] = set
				return content(i)
			})
		}
		text := func(most int) Node {
			lens := []int{rng.IntN(most), rng.IntN(most), 3, rng.IntN(most)}
			return live(func(i int) Node { return Text(words[:1+lens[i%len(lens)]]) })
		}
		leaf := func() Node {
			switch rng.IntN(6) {
			case 0:
				cls := Class(pick("", "size-8", "w-full", "max-h-6", "h-5", "w-10 aspect-square", "inline"))
				return live(func(i int) Node { return img(cls, SrcImage(pics[i%len(pics)])) })
			case 1:
				atom := pick("inline-block", "inline-flex", "inline-block w-1/2", "inline-block align-top p-1", "relative inline-block")
				return div(Class(pick("", "relative p-1", "text-center")), text(60), span(Class(atom), text(30), span(Class("absolute size-2"))), Text(" end"))
			case 2:
				return div(Class(pick("relative", "", "relative h-10 overflow-auto")), text(60),
					span(Class(pick("absolute", "absolute right-0", "absolute top-full w-full", "fixed")), text(10)), Text(" end"))
			case 3:
				return div(Text("a "), span(Class("relative "+pick("px-1", "top-1")), text(60), span(Class("absolute left-1/2 size-3"))))
			}
			return div(Class(pick("", "p-1", "truncate", "w-24", "h-8")), text(len(words)))
		}
		var box func(depth int) Node
		box = func(depth int) Node {
			if depth == 0 || rng.IntN(5) == 0 {
				return leaf()
			}
			cls := pick("", "relative", "flex", "flex flex-wrap gap-1", "flex flex-col", "flex flex-col items-start", "flex items-baseline",
				"grid grid-cols-3", "grid grid-cols-[auto_1fr] items-baseline", "w-max", "h-24 overflow-auto", "absolute inset-x-0", "transform-gpu scale-90")
			kids := []Child{Class(cls)}
			n := 1 + rng.IntN(4)
			if rng.IntN(6) == 0 {
				n = 40
			}
			for range n {
				if n == 40 {
					kids = append(kids, box(min(depth-1, rng.IntN(2))))
				} else {
					kids = append(kids, box(depth-1))
				}
			}
			return div(kids...)
		}
		tr := newTestTree(t, 400, 300, div(Class("h-screen overflow-y-auto"), box(3)), nil)
		tr.Frame()
		if len(sets) == 0 {
			continue
		}
		for step := range steps {
			for range 1 + rng.IntN(3) {
				sets[rng.IntN(len(sets))](step + rng.IntN(3))
			}
			tr.Frame()
		}
	}
}

// TestContentOfLostGrid turns an inline grid into a span in the frame that
// changes the text of its items: the check of their new results does not lay
// out the grid, which has the state of children that it no longer has.
func TestContentOfLostGrid(t *testing.T) {
	var set Setter[int]
	root := Component(func() Node {
		n, s := UseState(1)
		set = s
		return div(p(Class([]string{"", "break-all"}[n]),
			p(span(Class([]string{"relative inline-grid", ""}[n]), div(Class("absolute"), Text("line\nbreak "))))))
	})
	tr := newTestTree(t, 300, 200, root, nil)
	tr.Frame()
	set.Set(0)
	tr.Frame()
	tr.SetViewport(gfx.Size{W: 140, H: 100})
	tr.Frame()
	set.Set(1)
	tr.Frame()
}

// TestContentOfLinesAndBoxes changes at once the text style of a paragraph
// and that of the box on its line, whose new height is that of the paragraph
// too: the box is checked first, or the paragraph finds its old one.
func TestContentOfLinesAndBoxes(t *testing.T) {
	var set Setter[int]
	root := Component(func() Node {
		n, s := UseState(0)
		set = s
		return div(div(Class([]string{"", "wrap-anywhere"}[n%2]), div(Class([]string{"absolute", ""}[n/2]),
			p(Class("aspect-video absolute inset-0"), span(div(Class("inline-flex w-20"), Text("extraordinary")))))))
	})
	tr := newTestTree(t, 300, 200, root, nil)
	tr.Frame()
	for _, n := range []int{2, 1, 0} {
		set.Set(n)
		tr.Frame()
	}
}

// TestBoundaryBaselineChanges changes the baselines of a box of fixed size
// that clips. The boxes around it may lay it out again for one request while
// they keep the results of others, and an inline-block takes its last one.
func TestBoundaryBaselineChanges(t *testing.T) {
	pick := func(n int, a, b string) Child { return Class([]string{a, b}[n]) }
	for name, tree := range map[string]func(n int) Node{
		"laid out by an ancestor": func(n int) Node {
			return div(Class("grid grid-flow-col items-baseline"),
				p(div(Class("grid size-8 overflow-hidden"), p(), span(pick(n, "", "p-1")))),
				div(Class("col-span-2"), pick(n, "tracking-wide", ""), Text("extraordinary")))
		},
		"last baseline": func(n int) Node {
			return p(Text("x "), span(Class("inline-block size-20"),
				div(Class("size-20 overflow-hidden"), div(Text("a")), div(pick(n, "p-2", ""), Text("b")))))
		},
	} {
		t.Run(name, func(t *testing.T) {
			var set Setter[int]
			tr := newTestTree(t, 300, 200, Component(func() Node {
				n, s := UseState(0)
				set = s
				return div(tree(n))
			}), nil)
			tr.Frame()
			for _, n := range []int{1, 0} {
				set.Set(n)
				tr.Frame()
			}
		})
	}
}

// TestGridPercentRowRechecked changes the items of a grid that is measured
// in several sizes: its 50% row is that of each when they are measured again.
func TestGridPercentRowRechecked(t *testing.T) {
	var set Setter[int]
	tr := newTestTree(t, 300, 200, Component(func() Node {
		n, s := UseState(0)
		set = s
		return div(Class("grid"), div(Class("grid grid-rows-[50%_auto] aspect-video max-h-12"),
			div(Class([]string{"", "border"}[n])), span(p(Class([]string{"", "aspect-video"}[n]))),
			p(Class("aspect-square"), div(Class([]string{"", "aspect-square mb-2"}[n])))))
	}), nil)
	tr.Frame()
	set.Set(1)
	tr.Frame()
}
