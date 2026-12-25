package core

import (
	"fmt"
	"image/color"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/semantics"
	"github.com/kuronosu/tela/internal/style"
)

// below places the floating element under its anchor's left edge, gap
// pixels down, and counts the calls.
func below(gap float32, calls *int) func(FloatInput) FloatResult {
	return func(in FloatInput) FloatResult {
		*calls++
		return FloatResult{X: in.Anchor.X, Y: in.Anchor.Bottom() + gap}
	}
}

// popRect returns the window rectangle of the box with key k as painted.
func popRect(tr *Tree, k string) gfx.Rect { return tr.boxWindowRect(keyed(tr, k).box) }

func rectNear(a, b gfx.Rect) bool {
	return near(a.X0, b.X0, 1e-3) && near(a.Y0, b.Y0, 1e-3) && near(a.X1, b.X1, 1e-3) && near(a.Y1, b.Y1, 1e-3)
}

// semByName returns the first semantics node named name.
func semByName(root *semantics.Node, name string) *semantics.Node {
	var found *semantics.Node
	root.Walk(func(n *semantics.Node) bool {
		if found == nil && n.Name == name && n.Kind == semantics.KindElement {
			found = n
		}
		return found == nil
	})
	return found
}

// TestFloatingFirstFrame: a popover in a Portal is painted, hit and
// bounded at its place in the first frame that shows it.
func TestFloatingFirstFrame(t *testing.T) {
	calls := 0
	var anchor, pop ElementRef
	comp := func() Node {
		anchor, pop = UseElementRef(), UseElementRef()
		return div(Class("p-10"),
			div(Key("anchor"), AttachRef(anchor), Class("ml-[30px] h-8 w-20"), Text("Open")),
			Portal(div(Key("pop"), AttachRef(pop), Floating(FloatOptions{Anchor: anchor, Place: below(4, &calls)}),
				Class("fixed h-20 w-40 bg-rose-500"),
				button(Key("item"), Class("block h-6 w-full"), Text("Item")))))
	}
	tr := newTestTree(t, 400, 300, Component(comp), nil)
	dl, _ := tr.Frame()
	// The anchor: x 40 + 30, y 40, 80x32; the popover 4 px below it.
	want := gfx.Rect{X0: 70, Y0: 76, X1: 230, Y1: 156}
	if g := popRect(tr, "pop"); !rectNear(g, want) {
		t.Errorf("first frame: popover at %v, want %v", g, want)
	}
	if calls != 1 {
		t.Errorf("Place ran %d times in the first frame, want 1", calls)
	}
	if b := pop.Bounds(); !rectNear(gfx.RectFromOriginSize(gfx.Point{X: b.X, Y: b.Y}, gfx.Size{W: b.Width, H: b.Height}), want) {
		t.Errorf("ElementRef.Bounds %v, want %v", b, want)
	}
	if g := hitName(tr, 100, 80); g != "item" {
		t.Errorf("hit inside the popover: %s, want item", g)
	}
	if g := hitName(tr, 100, 150); g != "pop" {
		t.Errorf("hit in the popover below its item: %s, want pop", g)
	}
	if g := hitName(tr, 10, 10); g == "pop" || g == "item" {
		t.Errorf("hit at the popover's laid-out place (0, 0): %s", g)
	}
	if n := semByName(tr.Semantics(), "Item"); n == nil || !rectNear(n.Bounds, gfx.Rect{X0: 70, Y0: 76, X1: 230, Y1: 100}) {
		t.Errorf("semantics bounds of the item: %+v", n)
	}
	img := tr.Rasterize(dl, 1)
	rose := color.RGBA{0xff, 0x20, 0x56, 0xff} // bg-rose-500, approximately
	if c := img.RGBAAt(120, 150); !nearRGBA(c, rose) {
		t.Errorf("pixel inside the popover %v, want rose", c)
	}
	if c := img.RGBAAt(5, 5); nearRGBA(c, rose) {
		t.Errorf("the popover is painted at its laid-out place too")
	}
	// Nothing changes: no further frame, no call.
	if tr.Dirty() {
		t.Errorf("the tree is dirty after the first frame")
	}
	if _, changed := tr.Frame(); changed || calls != 1 {
		t.Errorf("an idle frame changed %v, %d calls", changed, calls)
	}
}

func nearRGBA(a, b color.RGBA) bool {
	d := func(x, y uint8) int {
		if x > y {
			return int(x - y)
		}
		return int(y - x)
	}
	return d(a.R, b.R) < 40 && d(a.G, b.G) < 40 && d(a.B, b.B) < 40 && d(a.A, b.A) < 40
}

// TestFloatingFollowsScroll: scrolling the anchor's container moves the
// popover in frames that only repaint (no build, style or layout), and
// hit-testing and bounds follow.
func TestFloatingFollowsScroll(t *testing.T) {
	calls := 0
	var anchor, list ElementRef
	comp := func() Node {
		anchor, list = UseElementRef(), UseElementRef()
		return div(
			div(Key("list"), AttachRef(list), Class("h-[200px] overflow-y-auto"),
				div(Class("h-[100px]")),
				div(Key("anchor"), AttachRef(anchor), Class("h-8 w-20"), Text("Open")),
				div(Class("h-[600px]"))),
			Portal(div(Key("pop"), Floating(FloatOptions{Anchor: anchor, Place: below(0, &calls)}), Class("fixed h-10 w-30 bg-white"))))
	}
	tr := newTestTree(t, 400, 300, Component(comp), nil)
	tr.Frame()
	if g := popRect(tr, "pop"); !near(g.Y0, 132, 1e-3) {
		t.Fatalf("popover at %v, want y 132", g)
	}
	before := tr.Stats()
	for i, y := range []float32{30, 75, 76, 0} {
		list.ScrollTo(0, y)
		tr.Frame()
		s := tr.Stats()
		if s.Builds != before.Builds || s.Styles != before.Styles || s.Layouts != before.Layouts {
			t.Errorf("scroll %g: the frame built, restyled or laid out: %+v -> %+v", y, before, s)
		}
		want := 132 - y
		if g := popRect(tr, "pop"); !near(g.Y0, want, 1e-3) {
			t.Errorf("scroll %g (%d): popover at y %g, want %g", y, i, g.Y0, want)
		}
		if g := hitName(tr, 5, want+5); g != "pop" {
			t.Errorf("scroll %g: hit %s, want pop", y, g)
		}
	}
	if calls != 5 {
		t.Errorf("Place ran %d times, want 5 (one per frame that moved the anchor)", calls)
	}
	if tr.Dirty() {
		t.Error("dirty after the scroll frames")
	}
}

// TestFloatingFollowsTranslateFn: an anchor moved by a paint-phase
// TranslateFn (a drag) carries the popover in the same frames.
func TestFloatingFollowsTranslateFn(t *testing.T) {
	calls := 0
	var anchor ElementRef
	var x *Value[float32]
	comp := func() Node {
		anchor = UseElementRef()
		x = UseValue[float32](0)
		return div(
			div(Key("anchor"), AttachRef(anchor), Class("relative h-8 w-20"),
				Style(style.TranslateFn(func() (float32, float32) { return x.Get(), x.Get() / 2 }))),
			Portal(div(Key("pop"), Floating(FloatOptions{Anchor: anchor, Place: below(0, &calls)}), Class("fixed h-10 w-30"))))
	}
	tr := newTestTree(t, 400, 300, Component(comp), nil)
	tr.Frame()
	before := tr.Stats()
	x.Set(40)
	tr.Frame()
	if g := popRect(tr, "pop"); !near(g.X0, 40, 1e-3) || !near(g.Y0, 52, 1e-3) {
		t.Errorf("popover at %v, want (40, 52)", g)
	}
	if s := tr.Stats(); s.Builds != before.Builds || s.Layouts != before.Layouts {
		t.Errorf("the frame built or laid out")
	}
}

// TestFloatingSizeLimit: a size limit (the size middleware) lays the
// popover out again in the same frame, and again when scrolling changes
// the room below the anchor, without building.
func TestFloatingSizeLimit(t *testing.T) {
	calls := 0
	var anchor, list, pop ElementRef
	var size *Value[Size]
	place := func(in FloatInput) FloatResult {
		calls++
		y := in.Anchor.Bottom()
		return FloatResult{X: in.Anchor.X, Y: y, MaxHeight: in.Clip.Bottom() - y - 8, HasMaxHeight: true}
	}
	comp := func() Node {
		anchor, list, pop = UseElementRef(), UseElementRef(), UseElementRef()
		size = UseSize(pop)
		return div(
			div(Key("list"), AttachRef(list), Class("h-[300px] overflow-y-auto"),
				div(Class("h-[40px]")),
				div(Key("anchor"), AttachRef(anchor), Class("h-8 w-20"), Text("Open")),
				div(Class("h-[600px]"))),
			Portal(div(Key("pop"), AttachRef(pop), Floating(FloatOptions{Anchor: anchor, Place: place}),
				Class("fixed max-h-[400px] w-40 overflow-y-auto"),
				div(Key("content"), Class("h-[500px]")))))
	}
	tr := newTestTree(t, 400, 300, Component(comp), nil)
	tr.Frame()
	// The anchor's bottom is at 72: 300 - 72 - 8 = 220.
	if g := popRect(tr, "pop"); !near(g.Height(), 220, 1e-3) || !near(g.Y0, 72, 1e-3) {
		t.Errorf("first frame: popover %v, want height 220 at y 72", g)
	}
	if s := tr.Stats(); s.Frames != 1 {
		t.Errorf("%d frames", s.Frames)
	}
	if got := size.Get(); got.Height != 220 || got.Width != 160 {
		t.Errorf("UseSize of the limited popover: %v", got)
	}
	if s := scrollerOf(keyed(tr, "pop")); s == nil || s.max.Y != 280 {
		t.Errorf("the popover's scroll extents follow its limit in the frame: %+v", s)
	}
	before := tr.Stats()
	list.ScrollTo(0, 30) // the anchor rises: more room below
	tr.Frame()
	if g := popRect(tr, "pop"); !near(g.Height(), 250, 1e-3) || !near(g.Y0, 42, 1e-3) {
		t.Errorf("after scrolling: popover %v, want height 250 at y 42", g)
	}
	s := tr.Stats()
	if s.Builds != before.Builds || s.Styles != before.Styles {
		t.Errorf("the scroll frame built or restyled")
	}
	if s.Layouts == before.Layouts {
		t.Errorf("the new limit did not lay out again")
	}
	// The limit never exceeds the element's own max-height.
	list.ScrollTo(0, 0)
	tr.Frame()
	if g := popRect(tr, "pop"); !near(g.Height(), 220, 1e-3) {
		t.Errorf("popover %v, want height 220 again", g)
	}
}

// TestFloatingLimitsAfterSpentBudget: a size limit that still changes
// after the relayouts a frame allows is not dropped: the frame after
// calls Place again and applies it, until the limits settle; then
// nothing runs. A limit that never settles stops asking for frames.
func TestFloatingLimitsAfterSpentBudget(t *testing.T) {
	var anchor ElementRef
	var tick *Value[float32]
	calls := 0
	const floor = 50
	// Each call shrinks the element by 10 px, down to floor: it settles
	// only after several layouts.
	place := func(in FloatInput) FloatResult {
		calls++
		return FloatResult{X: in.Anchor.X, Y: in.Anchor.Bottom(), MaxHeight: max(in.Floating.Height-10, floor), HasMaxHeight: true}
	}
	comp := func() Node {
		anchor = UseElementRef()
		tick = UseValue[float32](0)
		return div(
			div(Key("anchor"), AttachRef(anchor), Class("h-8 w-20"), Style(style.TranslateFn(func() (float32, float32) { return tick.Get(), 0 })), Text("Open")),
			Portal(div(Key("pop"), Floating(FloatOptions{Anchor: anchor, Place: func(in FloatInput) FloatResult { return place(in) }}),
				Class("fixed h-[100px] w-40"))))
	}
	tr := newTestTree(t, 400, 300, Component(comp), nil)
	tr.Frame()
	if g := popRect(tr, "pop").Height(); g >= 100 {
		t.Fatalf("first frame: height %g, want a limit", g)
	}
	for i := 0; i < 10 && tr.Dirty(); i++ {
		tr.Frame()
	}
	if g := popRect(tr, "pop").Height(); !near(g, 50, 1e-3) {
		t.Errorf("after the follow-up frames: height %g, want 50", g)
	}
	if tr.Dirty() {
		t.Errorf("settled limits still ask for frames")
	}
	// A frame for something else (the anchor moves) keeps them.
	tick.storeUI(1)
	tr.Frame()
	if g := popRect(tr, "pop").Height(); !near(g, 50, 1e-3) {
		t.Errorf("after an unrelated frame: height %g, want 50", g)
	}
	// A limit that never settles (it keeps shrinking to 0 and then
	// growing back) does not spin.
	grow := false
	place2 := func(in FloatInput) FloatResult {
		calls++
		grow = !grow
		h := float32(20)
		if grow {
			h = 40
		}
		return FloatResult{X: in.Anchor.X, Y: in.Anchor.Bottom(), MaxHeight: h, HasMaxHeight: true}
	}
	place = place2
	tick.storeUI(2)
	frames := 0
	for ; frames < 50 && tr.Dirty(); frames++ {
		tr.Frame()
	}
	if frames >= 50 {
		t.Errorf("limits that never settle keep requesting frames")
	}
}

// TestFloatingRetriesPerFloat: the frames that apply limits left by a
// spent relayout budget are counted per floating element. One whose
// limits never settle spends its own frames and keeps dropping limits in
// every later frame, yet another one whose limits are dropped afterwards
// still gets the frames it needs, and the frames still stop.
func TestFloatingRetriesPerFloat(t *testing.T) {
	var a, b ElementRef
	var tickB *Value[float32]
	// pop-a's limit depends on its own size and always undoes itself.
	oscillate := func(in FloatInput) FloatResult {
		h := float32(20)
		if in.Floating.Height <= 30 {
			h = 40
		}
		return FloatResult{X: in.Anchor.X, Y: in.Anchor.Bottom(), MaxHeight: h, HasMaxHeight: true}
	}
	shrink := false
	settle := func(in FloatInput) FloatResult {
		r := FloatResult{X: in.Anchor.X, Y: in.Anchor.Bottom()}
		if shrink { // 10 px per call, down to 50: several frames' worth
			r.MaxHeight, r.HasMaxHeight = max(in.Floating.Height-10, 50), true
		}
		return r
	}
	comp := func() Node {
		a, b = UseElementRef(), UseElementRef()
		tickB = UseValue[float32](0)
		return div(
			div(Key("a"), AttachRef(a), Class("h-8 w-20"), Text("A")),
			div(Key("b"), AttachRef(b), Class("h-8 w-20"), Style(style.TranslateFn(func() (float32, float32) { return tickB.Get(), 0 })), Text("B")),
			Portal(div(Key("pop-a"), Floating(FloatOptions{Anchor: a, Place: oscillate}), Class("fixed h-[100px] w-40"))),
			Portal(div(Key("pop-b"), Floating(FloatOptions{Anchor: b, Place: settle}), Class("fixed h-[100px] w-40"))))
	}
	tr := newTestTree(t, 400, 300, Component(comp), nil)
	settleFrames := func(what string) {
		t.Helper()
		frames := 0
		for ; frames < 50 && tr.Dirty(); frames++ {
			tr.Frame()
		}
		if frames >= 50 {
			t.Fatalf("%s: the frames never stop", what)
		}
	}
	tr.Frame()
	settleFrames("an oscillating float")
	// pop-a has spent its frames; pop-b's limits now need several.
	shrink = true
	tickB.storeUI(1)
	tr.Frame()
	settleFrames("a second float")
	if g := popRect(tr, "pop-b").Height(); !near(g, 50, 1e-3) {
		t.Errorf("pop-b: height %g, want 50 (its limits were starved by pop-a's spent frames)", g)
	}
}

// TestFloatingRebuildPlaces: a build of the component that renders a
// floating element gives it a new Place closure, whose captured options
// core cannot compare (functions are not comparable, and the same code
// with other captured values places elsewhere): Place runs again in that
// frame, so a changed option (here the gap) moves the element at once. A
// build elsewhere that does not render it calls nothing.
func TestFloatingRebuildPlaces(t *testing.T) {
	calls := 0
	var setGap, setOther Setter[float32]
	other := func() Node {
		n, s := UseState[float32](0)
		setOther = s
		return div(Key("other"), Textf("%g", n))
	}
	comp := func() Node {
		anchor := UseElementRef()
		gap, s := UseState[float32](4)
		setGap = s
		return div(Class("p-10"),
			div(Key("anchor"), AttachRef(anchor), Class("h-8 w-20"), Text("Open")),
			Portal(div(Key("pop"), Floating(FloatOptions{Anchor: anchor, Place: below(gap, &calls)}), Class("fixed h-20 w-40"))))
	}
	tr := newTestTree(t, 400, 300, div(Component(comp), Component(other)), nil)
	tr.Frame()
	if g := popRect(tr, "pop").Y0; !near(g, 76, 1e-3) || calls != 1 {
		t.Fatalf("first frame: y %g, %d calls", g, calls)
	}
	setGap.Set(12)
	tr.Frame()
	if g := popRect(tr, "pop").Y0; !near(g, 84, 1e-3) || calls != 2 {
		t.Errorf("a build with a new gap: y %g (want 84), %d calls (want 2)", g, calls)
	}
	setOther.Set(1)
	tr.Frame()
	if calls != 2 {
		t.Errorf("a build that does not render the floating element called Place: %d calls", calls)
	}
}

// TestFloatingPublish: Place publishes the arrow's offset (read by its
// TranslateFn in the same frame) and the final side (read by a build,
// which runs again in the same frame).
func TestFloatingPublish(t *testing.T) {
	var anchor, arrow ElementRef
	var arrowX *Value[float32]
	var side *Value[string]
	builds := 0
	place := func(in FloatInput) FloatResult {
		x := in.Anchor.X + 40
		PublishValue(arrowX, in.Anchor.X+in.Anchor.Width/2-x-in.Arrow.Width/2)
		PublishValue(side, "bottom")
		return FloatResult{X: x, Y: in.Anchor.Bottom()}
	}
	label := func() Node {
		builds++
		return span(Key("side"), Text(side.Get()))
	}
	comp := func() Node {
		anchor, arrow = UseElementRef(), UseElementRef()
		arrowX = UseValue[float32](0)
		side = UseValue("top")
		return div(Class("pl-[100px]"),
			div(Key("anchor"), AttachRef(anchor), Class("h-8 w-20")),
			Portal(div(Key("pop"), Floating(FloatOptions{Anchor: anchor, Arrow: arrow, Place: place}), Class("fixed h-10 w-40"),
				div(Key("arrow"), AttachRef(arrow), Class("absolute top-0 left-0 size-2"),
					Style(style.TranslateFn(func() (float32, float32) { return arrowX.Get(), 0 }))),
				Component(label))))
	}
	tr := newTestTree(t, 400, 300, Component(comp), nil)
	tr.Frame()
	// The popover at x 140; the arrow centered under the anchor's center
	// (140): 140 - 140 - 4 = -4 from the popover's left edge.
	if g := popRect(tr, "arrow"); !near(g.X0, 136, 1e-3) {
		t.Errorf("arrow at %v in the first frame, want x 136", g)
	}
	if side.Get() != "bottom" {
		t.Errorf("published side %q", side.Get())
	}
	// The build reader of the published side ran again in the same frame,
	// before it was shown (ADR-164): the label built twice, no frame is
	// left to run, and the label shows the side.
	if builds != 2 {
		t.Errorf("the reader of the side built %d times in the first frame, want 2 (the first one and the one after Place)", builds)
	}
	if tr.Dirty() {
		t.Error("the frame left work after rebuilding the reader of the published side")
	}
	b := builds
	tr.Frame()
	if builds != b {
		t.Errorf("a frame built the reader of the side again: %d builds", builds-b)
	}
}

// flipPopover mounts a page whose popover, opened after the first frame,
// flips: Place publishes the side "top" to a Value that starts at initial,
// and the popover is rendered from it by pop (a build reader). It returns
// the tree after the frame that opened the popover, and closePop, which
// closes it and runs a frame. The animation clock drives the tree, so the
// popover enters from its starting style.
func flipPopover(t *testing.T, initial string, pop func(side string, place FloatOptions) Node) (tr *Tree, closePop func()) {
	t.Helper()
	var anchor ElementRef
	var side *Value[string]
	var open Setter[bool]
	place := func(in FloatInput) FloatResult {
		PublishValue(side, "top")
		return FloatResult{X: in.Anchor.X, Y: in.Anchor.Y - in.Floating.Height}
	}
	content := func() Node { return pop(side.Get(), FloatOptions{Anchor: anchor, Place: place}) }
	comp := func() Node {
		anchor = UseElementRef()
		side = UseValue(initial)
		o, s := UseState(false)
		open = s
		return div(Class("pt-[250px] pl-[100px]"),
			div(Key("anchor"), AttachRef(anchor), Class("h-8 w-20")),
			If(o, Portal(Component(content))))
	}
	tr = newTestTree(t, 400, 300, Component(comp), nil)
	tr.Animate(0)
	tr.Frame()
	open.Set(true)
	tr.Animate(16 * time.Millisecond)
	tr.Frame()
	if side.Get() != "top" {
		t.Fatalf("published side %q, want top", side.Get())
	}
	return tr, func() {
		open.Set(false)
		tr.Frame()
	}
}

// TestFloatingRerunRestylesWhatTheSideChanges: the second pass of a frame
// whose popover flipped (ADR-164) restyles the popover like any restyle:
// the classes of the top side change inherited values (text color and
// font size: the children and a text field inside follow) and the display
// (block to flex: the box structure is built again), and only the entry
// starts again, from the top side's starting style. The first frame shown
// is the one of a popover mounted on the top side directly.
func TestFloatingRerunRestylesWhatTheSideChanges(t *testing.T) {
	pop := func(side string, o FloatOptions) Node {
		cls := "fixed w-40 block text-[#ff0000] text-[10px] starting:translate-y-[-8px] transition-transform duration-200"
		if side == "top" {
			cls = "fixed w-40 flex text-[#0000ff] text-[20px] starting:translate-y-[8px] transition-transform duration-200"
		}
		return div(Key("pop"), Floating(o), Class(cls),
			span(Key("child"), Text("Hi")), Text("there"),
			input(Key("field"), Class("w-16"), DefaultValue("hello")))
	}
	type frame struct {
		pop, child, field    gfx.Rect
		color                gfx.Color
		childSize, fieldSize float32
		translate            style.LP
	}
	first := func(initial string) frame {
		tr, _ := flipPopover(t, initial, pop)
		return frame{
			pop: popRect(tr, "pop"), child: popRect(tr, "child"), field: popRect(tr, "field"),
			color:     keyed(tr, "child").box.cs.Text.Color,
			childSize: keyed(tr, "child").box.cs.Text.FontSize,
			fieldSize: keyed(tr, "field").box.cs.Text.FontSize,
			translate: keyed(tr, "pop").box.cs.Transform.TranslateY,
		}
	}
	got, want := first("bottom"), first("top")
	blue := gfx.Color{B: 1, A: 1}
	if got.color != blue || got.childSize != 20 {
		t.Errorf("the child of the flipped popover has color %v and font size %g in the first frame, want the top side's %v and 20", got.color, got.childSize, blue)
	}
	if got.fieldSize != 20 {
		t.Errorf("the field in the flipped popover has font size %g in the first frame, want 20", got.fieldSize)
	}
	if !rectNear(got.pop, want.pop) || !rectNear(got.child, want.child) || !rectNear(got.field, want.field) {
		t.Errorf("first frame of the flipped popover: popover %v, child %v, field %v; mounted on the top side: %v, %v, %v",
			got.pop, got.child, got.field, want.pop, want.child, want.field)
	}
	if got.translate != (style.LP{Px: 8}) || want.translate != (style.LP{Px: 8}) {
		t.Errorf("the popover enters from translate-y %v (flipped) and %v (top side), want the top side's starting 8px", got.translate, want.translate)
	}
}

// TestFloatingRerunCountsTextColorFns: a popover whose bottom side has a
// TextColorFn and whose top side has one or none is counted once, as the
// style it ends with in the frame says, and not at all once it is closed
// (an extra count would make every later paint look for deferred text
// colors).
func TestFloatingRerunCountsTextColorFns(t *testing.T) {
	red := func() gfx.Color { return gfx.Color{R: 1, A: 1} }
	for _, top := range []bool{false, true} {
		pop := func(side string, o FloatOptions) Node {
			var ops []style.Op
			if side != "top" || top {
				ops = append(ops, style.TextColorFn(red))
			}
			return div(Key("pop"), Floating(o), Class("fixed h-10 w-40"), Style(ops...), Text("Hi"))
		}
		tr, closePop := flipPopover(t, "bottom", pop)
		want := 0
		if top {
			want = 1
		}
		if tr.textColorFns != want {
			t.Errorf("TextColorFn on the top side %v: %d boxes counted in the first frame, want %d", top, tr.textColorFns, want)
		}
		closePop()
		if tr.textColorFns != 0 {
			t.Errorf("TextColorFn on the top side %v: %d boxes counted after the popover closed, want 0", top, tr.textColorFns)
		}
	}
}

// TestFloatingRerunWithVirtualList: a popover with a VirtualList inside
// (whose pass in the scroll phase starts a new structure pass) still
// enters from the top side's starting style when it flips.
func TestFloatingRerunWithVirtualList(t *testing.T) {
	pop := func(side string, o FloatOptions) Node {
		cls := "fixed w-40 h-32 starting:translate-y-[-8px] transition-transform duration-200"
		if side == "top" {
			cls = "fixed w-40 h-32 starting:translate-y-[8px] transition-transform duration-200"
		}
		return div(Key("pop"), Floating(o), Class(cls),
			VirtualList(50, func(int) float32 { return 20 }, func(i int) Node {
				return div(Class("h-5"), Textf("item %d", i))
			}, Class("h-full")))
	}
	tr, _ := flipPopover(t, "bottom", pop)
	if g := keyed(tr, "pop").box.cs.Transform.TranslateY; g != (style.LP{Px: 8}) {
		t.Errorf("the flipped popover enters from translate-y %v, want the top side's starting 8px", g)
	}
}

// TestFloatingPublishAfterEarlierPublish: a Value that a layout effect
// published earlier in the frame (queued for the end of the frame) and that
// Place then publishes again, a new value or the same one, is read by its
// build readers in that frame. One that a build published (a direct store,
// ADR-162) is read in the frame as well.
func TestFloatingPublishAfterEarlierPublish(t *testing.T) {
	for _, c := range []struct {
		by    string // "effect" or "build"
		early string
	}{{"effect", "effect"}, {"effect", "top"}, {"build", "build"}, {"build", "top"}} {
		var anchor ElementRef
		var side *Value[string]
		var seen []string
		place := func(in FloatInput) FloatResult {
			PublishValue(side, "top")
			return FloatResult{X: in.Anchor.X, Y: in.Anchor.Y - in.Floating.Height}
		}
		label := func() Node {
			s := side.Get()
			seen = append(seen, s)
			return span(Key("label"), Text(s))
		}
		builds := 0
		pop := func() Node {
			if c.by == "build" {
				if builds++; builds == 1 {
					PublishValue(side, c.early)
				}
			} else {
				UseLayoutEffect(func() func() {
					PublishValue(side, c.early)
					return nil
				}, Once)
			}
			return div(Key("pop"), Floating(FloatOptions{Anchor: anchor, Place: place}), Class("fixed h-10 w-40"), Component(label))
		}
		comp := func() Node {
			anchor = UseElementRef()
			side = UseValue("bottom")
			return div(Class("pt-[200px] pl-[100px]"),
				div(Key("anchor"), AttachRef(anchor), Class("h-8 w-20")),
				Portal(Component(pop)))
		}
		tr := newTestTree(t, 400, 300, Component(comp), nil)
		tr.Frame()
		if len(seen) == 0 || seen[len(seen)-1] != "top" {
			t.Errorf("%s publishes %q: the reader built %v in the first frame, want it to end with top", c.by, c.early, seen)
		}
		if tr.Dirty() {
			t.Errorf("%s publishes %q: the first frame left work", c.by, c.early)
		}
	}
}

// TestFloatingRerunShownAgain: a popover that stays mounted, hidden with
// display: none while closed, and is shown again in a frame whose float
// pass flips it (ADR-164's second pass) enters once, from the starting
// style of the side it is shown on, as one mounted on that side does: the
// first pass is never presented, so its entrance from the old side's
// starting style is dropped (CSS @starting-style applies when the element
// starts being rendered; ADR-272). A popover shown again without a flip,
// and one whose flip comes a frame after it was shown, keep their
// entrance.
func TestFloatingRerunShownAgain(t *testing.T) {
	var anchor ElementRef
	var side *Value[string]
	var shown *Value[bool]
	var top *Value[int]
	flip := false
	place := func(in FloatInput) FloatResult {
		if flip {
			PublishValue(side, "top")
			return FloatResult{X: in.Anchor.X, Y: in.Anchor.Y - in.Floating.Height}
		}
		PublishValue(side, "bottom")
		return FloatResult{X: in.Anchor.X, Y: in.Anchor.Bottom()}
	}
	pop := func() Node {
		cls := "fixed w-40 h-10 starting:translate-y-[-8px] starting:opacity-0 transition duration-200"
		if side.Get() == "top" {
			cls = "fixed w-40 h-10 starting:translate-y-[8px] starting:opacity-0 transition duration-200"
		}
		if !shown.Get() {
			cls += " hidden"
		}
		return div(Key("pop"), Floating(FloatOptions{Anchor: anchor, Place: place}), Class(cls), Text("Hi"))
	}
	comp := func() Node {
		anchor = UseElementRef()
		side = UseValue("bottom")
		shown = UseValue(false)
		top = UseValue(200)
		return div(Class(fmt.Sprintf("pt-[%dpx] pl-[100px]", top.Get())),
			div(Key("anchor"), AttachRef(anchor), Class("h-8 w-20")),
			Portal(Component(pop)))
	}
	tr := newTestTree(t, 400, 300, Component(comp), nil)
	now := time.Duration(0)
	step := func(d time.Duration) *style.ComputedStyle {
		now += d
		tr.Animate(now)
		tr.Frame()
		return keyed(tr, "pop").box.cs
	}
	step(0)
	// Shown on the bottom side: it enters from above, faded out.
	shown.Set(true)
	if cs := step(16 * time.Millisecond); cs.Transform.TranslateY != (style.LP{Px: -8}) || cs.Opacity != 0 {
		t.Errorf("shown on the bottom side: translate-y %v, opacity %g; want the bottom side's starting -8px and 0", cs.Transform.TranslateY, cs.Opacity)
	}
	step(time.Second)
	shown.Set(false)
	step(16 * time.Millisecond)
	// Shown again where it flips to the top: it enters from below, once.
	flip = true
	shown.Set(true)
	cs := step(time.Second)
	if side.Get() != "top" {
		t.Fatalf("published side %q, want top", side.Get())
	}
	if cs.Transform.TranslateY != (style.LP{Px: 8}) || cs.Opacity != 0 {
		t.Errorf("shown again and flipped: translate-y %v, opacity %g; want the top side's starting 8px and 0", cs.Transform.TranslateY, cs.Opacity)
	}
	cs = step(100 * time.Millisecond)
	if y := cs.Transform.TranslateY.Px; y <= 0 || y >= 8 || cs.Opacity <= 0 || cs.Opacity >= 1 {
		t.Errorf("halfway: translate-y %v, opacity %g; want between the top side's starting style and its own", cs.Transform.TranslateY, cs.Opacity)
	}
	cs = step(time.Second)
	if cs.Transform.TranslateY != (style.LP{}) || cs.Opacity != 1 {
		t.Errorf("at rest: translate-y %v, opacity %g", cs.Transform.TranslateY, cs.Opacity)
	}
	// Hidden and shown again on the same side: it enters again, from the
	// top side's starting style, without a second pass.
	shown.Set(false)
	step(16 * time.Millisecond)
	shown.Set(true)
	if cs := step(time.Second); cs.Transform.TranslateY != (style.LP{Px: 8}) || cs.Opacity != 0 {
		t.Errorf("shown again on the top side: translate-y %v, opacity %g; want 8px and 0", cs.Transform.TranslateY, cs.Opacity)
	}
	// A flip in a later frame (the anchor moved) is no entrance: the
	// running transitions go on toward the new side's style.
	step(100 * time.Millisecond)
	flip = false
	top.Set(40)
	cs = step(16 * time.Millisecond)
	if side.Get() != "bottom" {
		t.Fatalf("published side %q after the anchor moved, want bottom", side.Get())
	}
	if y := cs.Transform.TranslateY.Px; y <= 0 || y >= 8 || cs.Opacity <= 0 || cs.Opacity >= 1 {
		t.Errorf("flipped back a frame after it was shown: translate-y %v, opacity %g; want the entrance going on", cs.Transform.TranslateY, cs.Opacity)
	}
}

// TestFloatingRerunLayoutAnimation: boxes with a layout animation in a
// popover that appears (mounted, or shown again after display: none) in a
// frame whose float pass flips it appear at their places on the final
// side, as boxes that appear do (ADR-081): the places of the first pass,
// never presented, start no animation (ADR-272).
func TestFloatingRerunLayoutAnimation(t *testing.T) {
	for _, mount := range []bool{false, true} {
		var anchor ElementRef
		var side *Value[string]
		var shown *Value[bool]
		flip := false
		place := func(in FloatInput) FloatResult {
			if flip {
				PublishValue(side, "top")
				return FloatResult{X: in.Anchor.X, Y: in.Anchor.Y - in.Floating.Height}
			}
			PublishValue(side, "bottom")
			return FloatResult{X: in.Anchor.X, Y: in.Anchor.Bottom()}
		}
		pop := func() Node {
			// The top side is taller and puts its rows in reverse order.
			cls, rows := "fixed w-40 h-20 flex flex-col", "flex flex-col"
			if side.Get() == "top" {
				cls, rows = "fixed w-40 h-32 flex flex-col", "flex flex-col-reverse"
			}
			if !shown.Get() {
				cls += " hidden"
			}
			return div(Key("pop"), Floating(FloatOptions{Anchor: anchor, Place: place}), AnimateLayout(), Class(cls),
				div(Class(rows),
					div(Key("a"), AnimateLayout(), Class("h-6"), Text("A")),
					div(Key("b"), AnimateLayout(), Class("h-6"), Text("B"))))
		}
		comp := func() Node {
			anchor = UseElementRef()
			side = UseValue("bottom")
			shown = UseValue(!mount)
			var p Node
			if shown.Get() || !mount {
				p = Portal(Component(pop))
			}
			return div(Class("pt-[200px] pl-[100px]"),
				div(Key("anchor"), AttachRef(anchor), Class("h-8 w-20")), p)
		}
		tr := newTestTree(t, 400, 300, Component(comp), nil)
		now := time.Duration(0)
		step := func(d time.Duration) {
			now += d
			tr.Animate(now)
			tr.Frame()
		}
		step(0)
		if !mount {
			// Presented once on the bottom side, then hidden.
			shown.Set(false)
			step(time.Second)
		}
		flip = true
		shown.Set(true)
		step(time.Second)
		if side.Get() != "top" {
			t.Fatalf("mount %v: published side %q, want top", mount, side.Get())
		}
		check := func(when string) {
			t.Helper()
			p, a, b := popRect(tr, "pop"), popRect(tr, "a"), popRect(tr, "b")
			if p.Height() != 128 || !near(b.Y0, p.Y0, 1e-3) || !near(a.Y0, p.Y0+24, 1e-3) {
				t.Errorf("mount %v, %s: popover %v, a %v, b %v; want a 128 px popover with b above a", mount, when, p, a, b)
			}
		}
		check("first frame")
		step(50 * time.Millisecond)
		check("50 ms later")
		if tr.anim.tk.Active() {
			t.Errorf("mount %v: a layout animation runs after the popover appeared", mount)
		}
	}
}

// TestFloatingWithoutAnchor: when the anchor goes, the popover stays where
// it was; one placed for the first time without an anchor goes where the
// result says.
func TestFloatingWithoutAnchor(t *testing.T) {
	var anchor ElementRef
	var set Setter[bool]
	var anchored []bool
	place := func(in FloatInput) FloatResult {
		anchored = append(anchored, in.Anchored)
		return FloatResult{X: in.Anchor.X + 10, Y: in.Anchor.Y + 20}
	}
	comp := func() Node {
		anchor = UseElementRef()
		show, s := UseState(true)
		set = s
		return div(Class("p-8"),
			If(show, div(Key("anchor"), AttachRef(anchor), Class("h-8 w-20"))),
			Portal(div(Key("pop"), Floating(FloatOptions{Anchor: anchor, Place: place}), Class("fixed size-10"))))
	}
	tr := newTestTree(t, 400, 300, Component(comp), nil)
	tr.Frame()
	if g := popRect(tr, "pop"); !near(g.X0, 42, 1e-3) || !near(g.Y0, 52, 1e-3) {
		t.Fatalf("popover at %v", g)
	}
	set.Set(false)
	tr.Frame()
	if g := popRect(tr, "pop"); !near(g.X0, 42, 1e-3) || !near(g.Y0, 52, 1e-3) {
		t.Errorf("without its anchor the popover moved to %v", g)
	}
	if len(anchored) != 2 || anchored[1] {
		t.Errorf("Anchored inputs %v, want [true false]", anchored)
	}
}

// TestFloatingNested: a submenu anchored to an item of a menu that is
// itself floating is placed after the menu in the same frame, even when
// its portal comes first in tree order.
func TestFloatingNested(t *testing.T) {
	var anchor, item ElementRef
	right := func(in FloatInput) FloatResult { return FloatResult{X: in.Anchor.Right(), Y: in.Anchor.Y} }
	var c1 int
	comp := func() Node {
		anchor, item = UseElementRef(), UseElementRef()
		return div(Class("p-4"),
			Portal(div(Key("sub"), Floating(FloatOptions{Anchor: item, Place: right}), Class("fixed h-10 w-20"))),
			div(Key("anchor"), AttachRef(anchor), Class("h-8 w-20")),
			Portal(div(Key("menu"), Floating(FloatOptions{Anchor: anchor, Place: below(2, &c1)}), Class("fixed w-24 p-1"),
				div(Key("i0"), Class("h-6")),
				div(Key("i1"), AttachRef(item), Class("h-6")))))
	}
	tr := newTestTree(t, 400, 300, Component(comp), nil)
	tr.Frame()
	// The menu at (16, 50); its second item at (20, 78), 88 wide: the
	// submenu at (108, 78).
	if g := popRect(tr, "menu"); !near(g.X0, 16, 1e-3) || !near(g.Y0, 50, 1e-3) {
		t.Errorf("menu at %v", g)
	}
	if g := popRect(tr, "sub"); !near(g.X0, 108, 1e-3) || !near(g.Y0, 78, 1e-3) {
		t.Errorf("submenu at %v, want (108, 78)", g)
	}
}

// TestFloatingSnapsToDevicePixels: at a fractional scale the popover moves
// by whole device pixels.
func TestFloatingSnapsToDevicePixels(t *testing.T) {
	var anchor ElementRef
	place := func(in FloatInput) FloatResult { return FloatResult{X: 10.3, Y: 20.45} }
	comp := func() Node {
		anchor = UseElementRef()
		return div(div(Key("anchor"), AttachRef(anchor), Class("h-8 w-20")),
			Portal(div(Key("pop"), Floating(FloatOptions{Anchor: anchor, Place: place}), Class("fixed size-10"))))
	}
	tr := newTestTree(t, 400, 300, Component(comp), nil)
	tr.SetScale(1.5)
	tr.Frame()
	g := popRect(tr, "pop")
	for _, v := range []float32{g.X0, g.Y0} {
		d := float64(v) * 1.5
		if r := d - float64(int(d+0.5)); r > 1e-4 || r < -1e-4 {
			t.Errorf("popover edge %g is not on the device pixel grid (%g device px)", v, d)
		}
	}
	if !near(g.X0, 10, 1e-3) || !near(g.Y0, 20.666667, 1e-3) {
		t.Errorf("popover at %v, want (10, 20.67): 10.3 and 20.45 rounded to device pixels", g)
	}
}

// A floating element limited to the room there is ends in the window, not a
// device pixel past it, wherever the anchor is; one that is larger than the
// window, and one that has room, only round to the nearest device pixel.
func TestFloatingLimitEndsInWindow(t *testing.T) {
	for _, scale := range []float32{1, 1.25, 1.5, 2} {
		for y := float32(100); y < 102; y += 0.1 {
			for _, height := range []float32{40, 400} {
				at := y
				root := div(Portal(div(Key("pop"), Class("fixed overflow-auto bg-rose-500"), Floating(FloatOptions{
					AnchorRect: func() Rect { return Rect{X: 10, Y: at} },
					Place: func(in FloatInput) FloatResult {
						return FloatResult{X: at, Y: at, MaxHeight: in.Clip.Bottom() - at, HasMaxHeight: true, MaxWidth: in.Clip.Right() - at, HasMaxWidth: true}
					},
				}), div(Class(fmt.Sprintf("size-[%gpx]", height))))))
				tr := newTestTree(t, 200, 200, root, nil)
				tr.SetScale(scale)
				tr.Frame()
				bx := keyed(tr, "pop").box
				p := painter{t: tr, scale: float64(scale)}
				r := p.snapRect(bx.u)
				d := ownShift(bx)
				r = r.Translate(d.X, d.Y)
				if r.X1 > 200 || r.Y1 > 200 {
					t.Errorf("x%g at %g, %g px high: ends at %g, %g in a window of 200", scale, y, height, r.X1, r.Y1)
				}
				if near(r.Y0, y, 0.5/scale+1e-3) {
					continue
				}
				if height < 100 || !near(r.Y0, y, 1/scale) {
					t.Errorf("x%g at %g, %g px high: starts at %g", scale, y, height, r.Y0)
				}
			}
		}
	}
}

// TestFloatingVirtualAnchor: AnchorRect's Value reads place the popover
// again when they change (a context menu following the pointer).
func TestFloatingVirtualAnchor(t *testing.T) {
	var at *Value[Point]
	calls := 0
	comp := func() Node {
		at = UseValue(Point{X: 50, Y: 60})
		return div(Portal(div(Key("pop"), Floating(FloatOptions{
			AnchorRect: func() Rect { p := at.Get(); return Rect{X: p.X, Y: p.Y} },
			Place:      below(0, &calls),
		}), Class("fixed size-10"))))
	}
	tr := newTestTree(t, 400, 300, Component(comp), nil)
	tr.Frame()
	if g := popRect(tr, "pop"); !near(g.X0, 50, 1e-3) || !near(g.Y0, 60, 1e-3) {
		t.Errorf("popover at %v", g)
	}
	before := tr.Stats()
	at.Set(Point{X: 70, Y: 90})
	tr.Frame()
	if g := popRect(tr, "pop"); !near(g.X0, 70, 1e-3) || !near(g.Y0, 90, 1e-3) {
		t.Errorf("popover at %v after the anchor moved", g)
	}
	if s := tr.Stats(); s.Builds != before.Builds || s.Layouts != before.Layouts {
		t.Error("a virtual anchor's move built or laid out")
	}
}

// TestFloatingExitAndLayoutAnimation: a popover keeps following its
// anchor while its Presence exit runs, and follows an anchor moved by a
// layout animation through frames that only repaint.
func TestFloatingExitAndLayoutAnimation(t *testing.T) {
	var anchor, list ElementRef
	var setOpen Setter[bool]
	var setPad Setter[int]
	calls := 0
	comp := func() Node {
		anchor, list = UseElementRef(), UseElementRef()
		open, so := UseState(true)
		pad, sp := UseState(50)
		setOpen, setPad = so, sp
		return div(
			div(Key("list"), AttachRef(list), Class("h-[200px] overflow-y-auto"),
				div(Style(style.Height(float32(pad)))),
				div(Key("anchor"), AttachRef(anchor), AnimateLayout(), Class("h-8 w-20 duration-300 ease-linear")),
				div(Class("h-[600px]"))),
			Presence(If(open, Portal(div(Key("pop"), Floating(FloatOptions{Anchor: anchor, Place: below(0, &calls)}),
				Exit("opacity-0"), Class("fixed size-10 bg-white transition-opacity duration-300"))))))
	}
	x := newInput(t, Component(comp), 400, 300)
	tr := x.tree()
	if g := popRect(tr, "pop"); !near(g.Y0, 82, 1e-3) {
		t.Fatalf("popover at %v, want y 82", g)
	}
	// The anchor moves down by 40 px, animated by a 300 ms linear tween
	// (paint-only frames after the first): the popover follows its drawn
	// position on every frame.
	setPad.Set(90)
	x.frame()
	builds := tr.Stats().Builds
	var ys []float32
	for range 5 {
		x.frame()
		a := tr.boxWindowRect(keyed(tr, "anchor").box)
		g := popRect(tr, "pop")
		if !near(g.Y0, a.Y1, 0.5) { // rounded to device pixels
			t.Errorf("popover at y %g, the drawn anchor's bottom at %g", g.Y0, a.Y1)
		}
		ys = append(ys, g.Y0)
	}
	if ys[0] >= ys[len(ys)-1] || ys[len(ys)-1] > 122 || tr.Stats().Builds != builds {
		t.Errorf("popover positions %v during the layout animation, builds %d -> %d", ys, builds, tr.Stats().Builds)
	}
	for range 30 {
		x.frame()
	}
	if g := popRect(tr, "pop"); !near(g.Y0, 122, 1e-3) {
		t.Fatalf("popover at %v after the animation, want y 122", g)
	}
	// Closing: the popover exits (inert, still painted) and still follows
	// a scroll.
	setOpen.Set(false)
	x.frame()
	list.ScrollTo(0, 20)
	x.frame()
	pop := keyed(tr, "pop")
	if pop == nil || !pop.inert {
		t.Fatal("the popover is not exiting")
	}
	if g := popRect(tr, "pop"); !near(g.Y0, 102, 1e-3) {
		t.Errorf("exiting popover at %v, want y 102", g)
	}
	for range 30 {
		x.frame()
	}
	if keyed(tr, "pop") != nil {
		t.Error("the popover did not unmount after its exit")
	}
}

// TestUseSizeIgnoresScrollAndTransforms: UseSize follows layout only.
func TestUseSizeIgnoresScrollAndTransforms(t *testing.T) {
	var box, list ElementRef
	var size *Value[Size]
	var w *Value[float32]
	var tx *Value[float32]
	var sizes []Size
	reader := func() Node {
		sizes = append(sizes, size.Get())
		return span()
	}
	comp := func() Node {
		box, list = UseElementRef(), UseElementRef()
		size = UseSize(box)
		w = UseValue[float32](100)
		tx = UseValue[float32](0)
		return div(Component(reader),
			div(Key("list"), AttachRef(list), Class("h-[100px] overflow-y-auto"),
				div(Class("h-10")),
				div(Key("box"), AttachRef(box), Class("h-12 scale-150"),
					Style(style.WidthFn(func() float32 { return w.Get() }), style.TranslateFn(func() (float32, float32) { return tx.Get(), 0 }))),
				div(Class("h-[400px]"))))
	}
	tr := newTestTree(t, 400, 300, Component(comp), nil)
	tr.Frame()
	if got := size.Get(); got != (Size{Width: 100, Height: 48}) {
		t.Fatalf("UseSize %v, want 100x48 (the transform does not count)", got)
	}
	tr.Frame() // the reader's build
	n := len(sizes)
	list.ScrollTo(0, 25)
	tr.Frame()
	tx.Set(30)
	tr.Frame()
	if tr.Dirty() || len(sizes) != n {
		t.Errorf("scrolling or moving the box changed its size: %v", sizes[n-1:])
	}
	w.Set(140)
	tr.Frame()
	if got := size.Get(); got != (Size{Width: 140, Height: 48}) {
		t.Errorf("UseSize %v after the width changed", got)
	}
	tr.Frame()
	if got := sizes[len(sizes)-1]; got.Width != 140 {
		t.Errorf("the reader built with %v", got)
	}
}
