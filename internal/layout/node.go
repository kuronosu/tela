package layout

import "github.com/kuronosu/tela/internal/gfx"

// Node is a node of the tree being laid out. core implements it on its Box
// tree. During Compute the style, the children and the measure results of
// every node must not change; between runs they may, as long as the
// changed nodes are passed to MarkDirty.
type Node interface {
	// LayoutStyle returns the node's style.
	LayoutStyle() *Style
	// LayoutChildCount returns the number of children (display: none and
	// absolutely positioned children included).
	LayoutChildCount() int
	// LayoutChild returns child i.
	LayoutChild(i int) Node
	// LayoutData returns the node's layout state: its results and caches.
	// It must return the same pointer on every call.
	LayoutData() *Data
}

// InlineAnchored is implemented by an absolutely positioned node that is
// part of a paragraph's inline content, laid out by the block container
// that holds the paragraph (core hoists such boxes out of their lines,
// ADR-176). Its static position is its place on the line, and a
// positioned inline element of the paragraph may be its containing block
// (ADR-268).
type InlineAnchored interface {
	// InlineParagraph returns the paragraph node that places the node: a
	// child of the same block container, an InlinePlacer; nil if none.
	InlineParagraph() Node
}

// InlinePlacer is implemented by a paragraph node that places
// InlineAnchored nodes. Its methods are called after the paragraph's full
// layout, with the width of its border box (its layout is not committed
// yet); coordinates are in its border box.
type InlinePlacer interface {
	// StaticPosition returns the static position of anchored node c: its
	// place on its line and the line's top for a box that was
	// inline-level, the start of its line or the next for one that was
	// block-level (Chromium), and whether the box's right edge goes at x
	// (its left edge otherwise); ok is false if c is not in the
	// paragraph.
	StaticPosition(c Node, width float32) (x, y float32, right, ok bool)
	// ContainingBlock returns c's containing block when it is a
	// positioned inline element of the paragraph: the padding boxes of
	// the element's first and last fragments, from the left edge of the
	// first to the right edge of the last (at least empty) and from the
	// top of the first to the bottom of the last (CSS 2.1 section 10.1,
	// as Chromium does across lines); ok is false otherwise. For an atomic
	// inline c of the paragraph, whose lines are laid out in a content box
	// of that width, it is that of the absolutely positioned boxes that
	// escape c, from the content box.
	ContainingBlock(c Node, width float32) (r gfx.Rect, ok bool)
}

// Measurer is implemented by leaves (nodes without children) that have
// content of their own: text, images. A leaf that is not a Measurer has an
// empty content box.
type Measurer interface {
	// Measure returns the size of the node's content box (and its first
	// baseline) under the given constraints. It must be a pure function of
	// its input and the node's content: layout caches its results until
	// the node is passed to MarkDirty.
	Measure(in MeasureInput) Measurement
}

// MeasureInput is a measurement request for a leaf's content box.
type MeasureInput struct {
	// Width and Height are content-box dimensions that are already known;
	// HasWidth and HasHeight report which. A known dimension must be
	// returned unchanged ("what is the height of this text at this
	// width?").
	Width, Height       float32
	HasWidth, HasHeight bool
	// AvailableWidth and AvailableHeight are the space available to the
	// content box in each axis: a definite amount (wrap text to it, as
	// CSS fit-content: min(max-content, max(min-content, available))), or
	// a min-content or max-content constraint (return the min-content or
	// max-content size). Definite amounts are never negative. A size query
	// (Final unset) of a node without children does not tell the available
	// height: it is max-content, or the height that is known.
	AvailableWidth, AvailableHeight AvailableSpace
	// Final reports the measurement of a full layout of the node: its
	// border-box size is then settled, and a definite available space is
	// its final content box (a text field centers its line in it). In
	// MeasureInline only the width is settled: AvailableWidth is that of
	// the lines, which percentages of the children refer to, and the
	// result has the width that the content needs of it.
	Final bool
}

// Measurement is the result of Measure.
type Measurement struct {
	// Width and Height are the content-box size.
	Width, Height float32
	// Baseline is the first baseline, measured from the top of the content
	// box, when HasBaseline is set (text). Nodes without one are aligned
	// by their bottom edge in baseline alignment.
	Baseline    float32
	HasBaseline bool
	// LastBaseline is the baseline of the last line (the baseline of an
	// inline-block holding the node), when HasLastBaseline is set; else
	// the first baseline is used.
	LastBaseline    float32
	HasLastBaseline bool
	// ContentHeight is the height that align-content moves, when
	// HasContentHeight is set, for a node whose Height does not follow its
	// content (a textarea, as high as its rows); else it is Height.
	ContentHeight    float32
	HasContentHeight bool
	// ReadsWidth is set when the content would not be the same in a wider
	// box that it fits in (percentages of the width).
	ReadsWidth bool
	// Clipped is set for a node that never shows more than its box (an
	// input, whose text and default width may be larger): it has no
	// scrollable overflow.
	Clipped bool
}

// Layout is the computed layout of one node. Coordinates are logical
// pixels.
type Layout struct {
	// Location is the position of the node's border box relative to its
	// parent's border box. It includes relative offsets (insets of
	// position: relative); scroll offsets are core's.
	Location gfx.Point
	// Size is the border-box size.
	Size gfx.Size
	// Border, Padding and Margin are the resolved edges (auto margins
	// resolved to their used values). Padding.Top has ContentShift in it,
	// and Padding.Bottom has that much less.
	Border, Padding, Margin Insets
	// ContentShift is how far align-content moves the lines of a block of
	// text down.
	ContentShift float32
	// ScrollbarSize is the space taken by scrollbars: Width by a vertical
	// scrollbar (on the right in LTR, on the left in RTL), Height by a
	// horizontal one (at the bottom).
	ScrollbarSize gfx.Size
	// ScrollableOverflow is the node's scrollable overflow rectangle (the
	// border boxes of its in-flow and positioned descendants plus their
	// own non-clipped overflow), measured from the node's scroll origin:
	// the inline-start, block-start corner of its padding box (top-left in
	// LTR, top-right in RTL, with x growing towards the inline end).
	// X0 and Y0 are <= 0 and X1 and Y1 >= 0.
	ScrollableOverflow gfx.Rect
	// FirstBaseline is the distance from the top of the border box to the
	// node's first baseline, when HasBaseline is set.
	FirstBaseline float32
	HasBaseline   bool
}

// Insets holds four edge lengths.
type Insets struct{ Top, Right, Bottom, Left float32 }

// ScrollWidth returns the maximum horizontal scroll offset: how far the
// content reaches past the padding box, at least 0.
func (l *Layout) ScrollWidth() float32 {
	return fmax(0, l.ScrollableOverflow.X1+fmin(l.ScrollbarSize.W, l.Size.W)-l.Size.W+l.Border.Left+l.Border.Right)
}

// ScrollHeight returns the maximum vertical scroll offset.
func (l *Layout) ScrollHeight() float32 {
	return fmax(0, l.ScrollableOverflow.Y1+fmin(l.ScrollbarSize.H, l.Size.H)-l.Size.H+l.Border.Top+l.Border.Bottom)
}

func (r rect) toGfx() gfx.Rect { return gfx.Rect{X0: r.l, Y0: r.t, X1: r.r, Y1: r.b} }

func insets(r rect) Insets { return Insets{Top: r.t, Right: r.r, Bottom: r.b, Left: r.l} }

// Data is the layout state that layout keeps on each node: the computed
// layout and the caches. core embeds one in each
// Box and returns it from LayoutData. The zero Data is ready to use.
type Data struct {
	parent Node // the parent that last laid this node out
	// grid is what a grid container keeps between layouts (grid_state.go).
	grid *gridState

	unrounded Layout

	cache cache

	// last is the input of the node's last full layout, out its output:
	// relayout boundaries are re-laid out from them.
	last       input
	lastOut    output
	hasLast    bool
	boundary   bool // the node is a relayout boundary (see MarkDirty)
	needLayout bool // the node is a dirty relayout boundary
	// contentDirty: the node is in Engine.content (MarkContent), or a child
	// of it is in Engine.checks.
	contentDirty bool
	// gridItem is 1 + the node's index among the items of the grid that
	// last laid it out (gridState.items), 0 for no item.
	gridItem int32

	// static is the static position of an absolutely positioned node,
	// relative to its parent's border box, recorded by the parent.
	static staticPos

	anchors bool // MarkContent's argument
}

// Layout returns the node's computed layout. It is not rounded: paint snaps
// boxes to device pixels itself.
func (d *Data) Layout() *Layout { return &d.unrounded }

// ChangeObserver is implemented by nodes that want to know when their
// layout result changes: Compute calls LayoutChanged after it records a
// layout (or the zero layout of a hidden node) that differs from the
// node's previous one, for any field, and when the InlineHeight of a node
// with inline content changes. core marks the semantics bounds of the box's
// subtree stale (ADR-277). It must not change the tree.
type ChangeObserver interface {
	LayoutChanged()
}

// layoutChanged tells n, if it observes its layout, that it changed.
func layoutChanged(n Node) {
	if o, ok := n.(ChangeObserver); ok {
		o.LayoutChanged()
	}
}

// setLayoutOf records the unrounded layout of node n and tells it when
// the layout changed (ChangeObserver).
func setLayoutOf(n Node, loc point, sz size, border, padding, margin rect, scrollbar point, overflow rect, baseline opt) {
	if n.LayoutData().setLayout(loc, sz, border, padding, margin, scrollbar, overflow, baseline) {
		layoutChanged(n)
	}
}

// setLayout records the unrounded layout of a node and reports whether
// it differs from the previous one.
func (d *Data) setLayout(loc point, sz size, border, padding, margin rect, scrollbar point, overflow rect, baseline opt) bool {
	shift := d.lastOut.contentShift
	padding.t, padding.b = padding.t+shift, padding.b-shift
	l := Layout{
		Location:           gfx.Point{X: loc.x, Y: loc.y},
		Size:               gfx.Size{W: sz.w, H: sz.h},
		Border:             insets(border),
		Padding:            insets(padding),
		Margin:             insets(margin),
		ScrollbarSize:      gfx.Size{W: scrollbar.x, H: scrollbar.y},
		ScrollableOverflow: overflow.toGfx(),
		FirstBaseline:      baseline.v,
		HasBaseline:        baseline.ok,
		ContentShift:       shift,
	}
	changed := l != d.unrounded
	d.unrounded = l
	return changed
}

// setHidden records the zero layout of a hidden node and reports whether
// it differs from the previous one.
func (d *Data) setHidden() bool {
	changed := d.unrounded != Layout{}
	d.unrounded = Layout{}
	return changed
}
