package core

import (
	"fmt"
	"image"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/gfx/raster"
	"github.com/kuronosu/tela/internal/platform"
)

// Random trees that change at random, a step per frame. What a frame keeps
// from the one before must not show: after each step the window is compared
// with that of a tree mounted with the same content, or, when the pointer and
// the clock take part, with a full recording of the same tree. The checks that
// TestMain turns on compare the layout, the lists and the semantics.

// randClasses are what an element has: one of each row, or nothing. Those of
// the last row need the pointer or the clock.
var randClasses = [][]string{
	{"flex", "flex flex-col", "flex flex-wrap", "grid grid-cols-2", "grid grid-cols-[auto_1fr]", "inline-block", "inline-flex", "inline", "block", "hidden", "contents"},
	{"relative", "relative top-1 left-2", "absolute", "absolute top-1 right-1", "absolute top-1/2 left-1/2", "fixed bottom-1 left-1", "sticky top-0"},
	{"w-20", "w-1/2", "w-full", "w-fit", "max-w-24", "size-10"},
	{"h-10", "h-24", "h-1/2", "h-full", "min-h-12", "max-h-16"},
	{"p-1", "px-2", "m-1", "mt-3", "mx-auto", "-ml-2", "mb-[3%]"},
	{"gap-1", "gap-3", "space-x-2", "space-x-4", "space-y-1", "space-y-4", "divide-x-2", "divide-y"},
	{"flex-1", "grow", "shrink-0", "basis-1/3", "col-span-2", "order-1", "self-center", "self-end"},
	{"items-center", "items-baseline", "justify-between", "justify-end", "content-center"},
	{"overflow-hidden", "overflow-auto", "overflow-clip", "truncate", "line-clamp-2", "rounded-xl overflow-clip"},
	{"bg-sky-200", "bg-rose-300/60", "bg-linear-to-r from-sky-400 to-pink-500", "bg-white", "bg-emerald-200"},
	{"border", "border-2 border-red-500", "ring-2", "shadow-lg", "outline-2 outline-blue-500"},
	{"opacity-50", "blur-[1px]", "backdrop-blur-sm", "drop-shadow-md", "mix-blend-multiply", "translate-x-2", "rotate-6"},
	{"z-0", "z-10", "-z-10"},
	{"text-lg", "text-center", "underline", "leading-8", "whitespace-nowrap", "align-top", "invisible", "[direction:rtl]"},
	{"transition-all duration-100", "hover:bg-amber-300", "hover:opacity-70", "animate-pulse"},
}

var (
	randKinds = []string{"div", "div", "div", "span", "span", "button", "text", "text", "input", "textarea"}
	randTexts = []string{"a", "some words", "a longer text that wraps over lines", "", "\u05d0\u05d1\u05d2 abc"}
)

type randNode struct {
	id    int
	kind  string
	text  string
	rows  int
	class []string // one of each row of randClasses, or ""
	kids  []*randNode
	build func(int) // builds the component of the element again
}

// node returns the element, each one in a component of its own when live.
func (n *randNode) node(live bool) Node {
	switch {
	case n.kind == "text":
		return Text(n.text)
	case live:
		return WithKey(ComponentProps(func(n *randNode) Node {
			_, n.build = UseStateSet(0)
			return n.element(true)
		}, n), n.id)
	}
	return n.element(false)
}

func (n *randNode) element(live bool) Node {
	c := []Child{Key(n.id), Class(strings.Join(n.class, " "))}
	switch n.kind {
	case "input":
		return input(append(c, Placeholder(n.text))...)
	case "textarea":
		return textarea(append(c, Placeholder(n.text), Rows(n.rows))...)
	}
	for _, k := range n.kids {
		c = append(c, k.node(live))
	}
	switch n.kind {
	case "span":
		return span(c...)
	case "button":
		return button(c...)
	}
	return div(c...)
}

func (n *randNode) String() string {
	s := fmt.Sprintf("%s %d %q rows %d %q", n.kind, n.id, n.text, n.rows, strings.Fields(strings.Join(n.class, " ")))
	for _, k := range n.kids {
		s += "\n" + strings.ReplaceAll(k.String(), "\n", "\n  ")
	}
	return strings.ReplaceAll(s, "\n", "\n  ")
}

// randTree makes the changes; all are the nodes in the tree.
type randTree struct {
	*rand.Rand
	next  int
	class int // the rows of randClasses in use
	root  *randNode
}

func (r *randTree) all(n *randNode) []*randNode {
	out := []*randNode{n}
	for _, k := range n.kids {
		out = append(out, r.all(k)...)
	}
	return out
}

// change changes something of n that is not its children.
func (r *randTree) change(n *randNode) {
	if n.text, n.rows = randTexts[r.IntN(len(randTexts))], 1+r.IntN(4); n.kind == "text" {
		return
	}
	row := r.IntN(r.class)
	n.class[row] = ""
	if r.IntN(3) > 0 {
		n.class[row] = randClasses[row][r.IntN(len(randClasses[row]))]
	}
}

func (r *randTree) add() (parent *randNode) {
	parent = r.root
	for _, n := range r.all(r.root) {
		if (n.kind == "div" || n.kind == "span" || n.kind == "button") && r.IntN(3) == 0 {
			parent = n
		}
	}
	r.next++
	n := &randNode{id: r.next, kind: randKinds[r.IntN(len(randKinds))], class: make([]string, len(randClasses))}
	for range 1 + r.IntN(5) {
		r.change(n)
	}
	parent.kids = slices.Insert(parent.kids, r.IntN(len(parent.kids)+1), n)
	return parent
}

// step makes a change and returns the node whose component builds it.
func (r *randTree) step() *randNode {
	all := r.all(r.root)
	n := all[r.IntN(len(all))]
	parent := r.root
	for _, p := range all {
		if slices.Contains(p.kids, n) {
			parent = p
		}
	}
	switch r.IntN(8) {
	case 0:
		return r.add()
	case 1:
		parent.kids = slices.DeleteFunc(parent.kids, func(k *randNode) bool { return k == n })
		return parent
	case 2:
		r.Shuffle(len(parent.kids), func(i, j int) { parent.kids[i], parent.kids[j] = parent.kids[j], parent.kids[i] })
		return parent
	}
	if n == r.root {
		return n
	}
	if r.change(n); n.kind == "text" {
		return parent
	}
	return n
}

const randW, randH = 240, 180

func (r *randTree) mount(t *testing.T, live bool) *Tree {
	return newTestTree(t, randW, randH, div(Class("h-screen overflow-auto text-sm"), r.root.node(live)), nil)
}

// play runs the program of a seed and says what failed.
func play(t *testing.T, seed uint64) (failed string) {
	events := seed%2 == 1
	r := &randTree{Rand: rand.New(rand.NewPCG(seed, 0)), class: len(randClasses), root: &randNode{kind: "div", class: make([]string, len(randClasses))}}
	if !events {
		r.class--
	}
	for range 10 {
		r.add()
	}
	step := 0
	defer func() {
		if e := recover(); e != nil {
			failed = fmt.Sprint(e)
		}
		if failed != "" {
			failed = fmt.Sprintf("seed %d, step %d: %s\nthe tree:\n%v", seed, step, failed, r.root)
		}
	}()
	tr := r.mount(t, true)
	fb := image.NewRGBA(image.Rect(0, 0, randW, randH))
	var ras raster.Renderer
	for ; step < 20; step++ {
		now := time.Duration(step) * 16 * time.Millisecond
		if events {
			at := platform.Point{X: r.Float32() * randW, Y: r.Float32() * randH}
			if r.IntN(2) == 0 {
				tr.HandlePointer(platform.PointerEvent{Action: platform.PointerMove, Pos: at, Time: now})
			} else {
				tr.HandleScroll(platform.ScrollEvent{Pos: at, Delta: platform.Point{Y: float32(r.IntN(9)-4) * 17}, Phase: platform.ScrollPhaseUpdate, Time: now})
			}
			tr.Animate(now)
		}
		tr.Frame()
		tr.RasterizeFrame(fb, &ras, step == 0)
		tr.FlushEffects()
		same := tr
		if !events {
			same = r.mount(t, false)
			same.Frame()
		}
		// (A frame that asks for another one is not at rest.)
		if p, ok := firstDiff(fb, same.Rasterize(same.ReferenceFrame(false), 1)); !ok && !tr.Dirty() {
			return fmt.Sprintf("the pixel at %v is stale", p)
		}
		if n := r.step(); n.build != nil {
			n.build(step + 1)
		}
	}
	return ""
}

func TestRandomChanges(t *testing.T) {
	// The first ones, and others that found a fault once.
	seeds := []uint64{131, 134, 141, 286, 524, 682, 1015, 1020, 1168, 1378, 1762, 2664, 2926, 3063, 3752, 4727}
	for seed := range uint64(60) {
		seeds = append(seeds, seed)
	}
	for _, seed := range seeds {
		if failed := play(t, seed); failed != "" {
			t.Error(failed)
		}
	}
}
