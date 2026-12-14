package core

import (
	"fmt"
	"testing"
)

// The outline gallery: outlines and the boxes painted after them,
// compared with Chromium by cssGallery (ADR-335). Chromium 159 paints the
// outline of a block in flow after every in-flow box of its outline root
// (paint.go, "Outlines"), so the blocks after it do not cover it, while a
// positioned box after it does; a stacking context's own outline goes
// over its in-flow content and under its positioned children; flex and
// grid items paint atomically, as inline blocks, and a scroll container
// or an overflow-hidden ancestor only clips the outlines of its content.
// Regenerate Chromium's files with
//
//	TELA_CHROMIUM=1 TELA_TAILWIND=/path/to/node_modules/.bin/tailwindcss \
//	  go test -run TestChromiumOutlines ./internal/core/

// outlineCell is a cell of the gallery: a positioned block of class wrap
// around kids, laid out in flow.
func outlineCell(wrap string, kids ...inode) inode {
	return iel("div", "relative h-[80px] w-[112px] shrink-0 p-2 "+wrap, kids...)
}

const (
	oRed   = "outline-4 outline-red-500"
	oBlue  = "outline-4 outline-blue-600"
	oCover = "bg-sky-500"
	oBase  = "bg-amber-200"
)

// oPair is an outlined block a and a block over its lower right part.
func oPair(a string, kids ...inode) []inode {
	return []inode{iel("div", "h-8 w-12 "+oBase+" "+oRed+" "+a, kids...), iel("div", "-mt-2 ml-6 h-8 w-12 "+oCover)}
}

var outlineGallery = &cssGallery{
	name:  "outlines",
	width: 680,
	rows: []cssRow{
		{name: "in-flow", height: 100, class: "gap-4", kids: []inode{
			// A later block in flow.
			outlineCell("", oPair("")...),
			// The block after the outlined box's parent.
			outlineCell("", iel("div", "p-1", oPair("")[0]), iel("div", "-mt-3 ml-6 h-8 w-12 "+oCover)),
			// A negative offset over the box's own content.
			outlineCell("", oPair("p-1 -outline-offset-8", iel("div", "size-full bg-emerald-400"))...),
			// A ring is a box shadow: painted with the box.
			outlineCell("", iel("div", "h-8 w-12 ring-4 ring-red-500 "+oBase), iel("div", "-mt-2 ml-6 h-8 w-12 "+oCover)),
			// Flex items paint atomically, as inline blocks: the next item
			// covers the outline.
			outlineCell("flex items-start", iel("div", "h-8 w-12 shrink-0 "+oBase+" "+oRed), iel("div", "mt-6 -ml-6 h-8 w-12 shrink-0 "+oCover)),
		}},
		{name: "positioned", height: 100, class: "gap-4", kids: []inode{
			// A positioned later sibling covers the outline.
			outlineCell("", iel("div", "h-8 w-12 "+oBase+" "+oRed), iel("div", "relative -mt-2 ml-6 h-8 w-12 "+oCover)),
			// So does an absolute descendant.
			outlineCell("", iel("div", "h-8 w-12 "+oBase+" "+oRed, iel("div", "absolute left-[40px] top-[30px] h-8 w-12 "+oCover))),
			// A stacking context's outline and its positioned child.
			outlineCell("", iel("div", "relative z-10 h-8 w-12 "+oBase+" "+oRed, iel("div", "absolute left-8 top-6 h-8 w-12 "+oCover))),
			// A stacking context's in-flow descendant's outline and its
			// positioned child.
			outlineCell("", iel("div", "relative z-10 h-14 w-20 p-2 "+oBase,
				iel("div", "h-6 w-10 bg-white "+oBlue), iel("div", "absolute left-8 top-6 h-8 w-12 "+oCover))),
			// A positioned box without a z-index: its in-flow descendant's
			// outline and its own over its in-flow content.
			outlineCell("", iel("div", "relative h-14 w-20 p-2 "+oBase+" "+oRed,
				iel("div", "h-6 w-10 bg-white "+oBlue), iel("div", "-mt-2 ml-5 h-8 w-12 "+oCover))),
		}},
		{name: "nested", height: 100, class: "gap-4", kids: []inode{
			// Outlines of a block and its child in flow.
			outlineCell("", iel("div", "h-14 w-20 p-2 "+oBase+" "+oRed, iel("div", "-ml-4 h-6 w-10 bg-white "+oBlue))),
			// The same in a positioned block.
			outlineCell("", iel("div", "relative h-14 w-20 p-2 "+oBase+" "+oRed, iel("div", "-ml-4 h-6 w-10 bg-white "+oBlue))),
			// Inside a stacking context (opacity).
			outlineCell("opacity-90", oPair("")...),
			// An inline element's outline and the block after its
			// paragraph.
			// (The block starts below the element's background: Chromium
			// paints a paragraph's inline content over the blocks after it,
			// Tela paints a box in flow atomically; the glyphs are transparent:
			// their anti-aliasing differs.)
			outlineCell("", iel("p", "w-24 text-sm text-transparent", itext("ab "), iel("span", "bg-amber-200 outline-2 outline-offset-2 outline-red-500", itext("cdef"))),
				iel("div", "ml-6 h-8 w-12 "+oCover)),
			// A block in a flex item (atomic) and its later sibling there.
			outlineCell("flex", iel("div", "w-24", oPair("")...)),
		}},
		{name: "clipped", height: 100, class: "gap-4", kids: []inode{
			// An overflow-hidden ancestor clips the outline, painted over a
			// later block inside it.
			outlineCell("", iel("div", "h-14 w-24 overflow-hidden bg-slate-200 p-2", oPair("-ml-4 outline-offset-2")...)),
			// ... and over a later block outside it, within its clip.
			outlineCell("", iel("div", "h-12 w-20 overflow-hidden bg-slate-200 p-2", iel("div", "h-6 w-16 outline-offset-2 "+oBase+" "+oRed)),
				iel("div", "-mt-4 ml-8 h-8 w-12 "+oCover)),
			// Overflow hidden with content that overflows it.
			outlineCell("", iel("div", "h-12 w-20 overflow-hidden bg-slate-200 p-2", iel("div", "h-6 w-16 "+oBase+" "+oRed), iel("div", "h-24")),
				iel("div", "-mt-4 ml-8 h-8 w-12 "+oCover)),
			// A scroll container that scrolls.
			outlineCell("", noGeom(iel("div", "h-12 w-20 overflow-auto bg-slate-200 p-2", noGeom(iel("div", "h-6 w-16 "+oBase+" "+oRed)), noGeom(iel("div", "h-24")))),
				iel("div", "-mt-4 ml-8 h-8 w-12 "+oCover)),
			// The outline of a scroll container.
			outlineCell("", noGeom(iel("div", "h-8 w-12 overflow-auto bg-slate-200 "+oRed, noGeom(iel("div", "h-24")))),
				iel("div", "-mt-2 ml-6 h-8 w-12 "+oCover)),
		}},
	},
	// Every row is within a few levels of Chromium's pixels (anti-aliased
	// outline corners); an outline painted under a block differs by 251
	// levels.
	mean: [2]float64{0.1, 0.1},
	maxd: [2]int{16, 16},
	geom: [2]float64{0.02, 0.02},
}

func TestChromiumOutlines(t *testing.T) { outlineGallery.compare(t) }

// TestOutlineDamage: outlines that come and go (state, hover, a color
// transition from transparent), painted after the blocks that follow
// them, under an overflow-hidden ancestor, in a scroll container that
// scrolls, on inline elements, around positioned boxes and stacking
// contexts: every incremental frame equals a full rasterization, and every
// partial recording a full one (TELA_CHECK_LAYERS), at integer and
// fractional scales.
func TestOutlineDamage(t *testing.T) {
	t.Parallel()
	for _, scale := range []float64{1, 1.5, 2} {
		t.Run(fmt.Sprintf("x%g", scale), func(t *testing.T) {
			var set Setter[int]
			root := Component(func() Node {
				n, s := UseState(0)
				set = s
				on := func(i int, c string) string {
					if n>>i&1 == 1 {
						return " " + c
					}
					return ""
				}
				rows := []Child{Class("h-32 w-36 shrink-0 overflow-y-auto bg-slate-100 p-1")}
				for i := range 12 {
					rows = append(rows, div(Key(i), Class("mb-1 h-6 bg-white outline-2 outline-transparent transition-colors duration-150 hover:outline-rose-500"+on(i%4, "bg-amber-100")),
						div(Class("h-3 w-10 bg-amber-200"+on(4+i%3, "outline-2 outline-offset-1 outline-blue-600")))))
				}
				return div(Class("flex gap-3 p-3"),
					div(Class("w-36 shrink-0"),
						div(Class("h-6 bg-amber-200 hover:outline-4 hover:outline-red-500"+on(0, "outline-2 outline-red-500"))),
						div(Class("-mt-1 ml-4 h-6 bg-sky-500"+on(1, "outline-2 outline-blue-600"))),
						div(Class("mt-2 h-12 overflow-hidden bg-slate-200 p-1"),
							div(Class("h-6 bg-white"+on(2, "outline-4 outline-offset-2 outline-red-500"))),
							div(Class("-mt-1 h-6 bg-sky-500"))),
						p(Class("text-sm"), Text("ab "), span(Class("bg-amber-200"+on(3, "outline-2 outline-red-500")), Text("cd"))),
						div(Class("h-4 bg-sky-500"))),
					div(rows...),
					div(Class("relative h-32 w-36 shrink-0"),
						div(Class("h-8 bg-amber-200"+on(5, "outline-4 outline-red-500")),
							div(Class("absolute left-6 top-6 h-8 w-12 bg-sky-500"))),
						div(Class("relative z-10 mt-4 h-10 p-1 opacity-90 bg-white"+on(6, "outline-2 outline-red-500")),
							div(Class("h-4 bg-amber-200"+on(7, "outline-2 outline-blue-600"))),
							div(Class("absolute left-8 top-4 h-8 w-12 bg-sky-500"))),
						div(Class("mt-2 flex"),
							div(Class("h-6 w-10 bg-amber-200"+on(1, "outline-2 outline-red-500"))),
							div(Class("-ml-2 h-6 w-10 bg-sky-500")))))
			})
			x := newDamageHarness(t, root, 480, 160, scale, Config{}, 11)
			for i := range 60 {
				what := x.randomOp()
				if i%3 == 0 {
					v := x.rng.IntN(256)
					set.Set(v)
					what += fmt.Sprintf(" set(%d)", v)
				}
				x.frame(what)
			}
			if x.partial+x.shifted == 0 {
				t.Error("no frame was rasterized partially")
			}
		})
	}
}
