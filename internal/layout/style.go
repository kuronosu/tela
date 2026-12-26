package layout

// This file defines the layout style: the subset of CSS that the layout
// algorithms read (ADR-039). core maps its ComputedStyle onto it. Box sizing
// is always border-box (ARCHITECTURE section 9): Width, Height and their
// min/max bounds include padding and border.

// Unit is the unit or keyword of a Dim.
type Unit uint8

const (
	// UnitInitial is the zero value: the property's CSS initial value,
	// which is auto for sizes, insets and flex-basis, none for max sizes
	// and 0 for margins, padding, borders and gaps.
	UnitInitial Unit = iota
	// UnitPx is a length in logical pixels.
	UnitPx
	// UnitPercent is a percentage stored as a fraction (0.5 is 50%) of the
	// property's percentage basis.
	UnitPercent
	// UnitAuto is the auto keyword (none for max sizes). Padding, borders
	// and gaps cannot be auto; they treat it as 0.
	UnitAuto
	// UnitMinContent is the min-content keyword (sizes and flex-basis).
	UnitMinContent
	// UnitMaxContent is the max-content keyword (sizes and flex-basis).
	UnitMaxContent
	// UnitFitContent is the fit-content keyword (sizes and flex-basis):
	// the available space clamped between min-content and max-content.
	UnitFitContent
	// UnitFitContentPx is fit-content(Value px).
	UnitFitContentPx
	// UnitFitContentPercent is fit-content(Value), Value a fraction.
	UnitFitContentPercent
	// UnitStretch is the stretch keyword (sizes and flex-basis): the
	// available space minus margins.
	UnitStretch
	// UnitContent is the content keyword of flex-basis; elsewhere it is
	// auto.
	UnitContent
	// UnitCalc is calc(Px px + Value), a length plus a percentage given as
	// a fraction: calc(100% - 2rem) is Calc(-32, 1). Like a percentage,
	// it resolves only against a known basis.
	UnitCalc
	// UnitFr is a flexible length of Value fr: the maximum of a grid
	// track size only (TrackSize.Max). Elsewhere it is auto.
	UnitFr
)

// Dim is the value of a sizing or spacing property: a length, a
// percentage, the sum of both (calc) or a keyword. The zero Dim is the
// property's initial value (see UnitInitial).
type Dim struct {
	Value float32
	Unit  Unit
	// NotNegative makes a UnitCalc value 0 where it resolves to less, as a
	// padding does (CSS Values 4 section 10.10). It is beside Unit so that a
	// Dim takes 12 bytes.
	NotNegative bool
	// Px is the length part of a UnitCalc value, or of a grid track's
	// fit-content(calc()) as UnitFitContentPercent; other units ignore it.
	Px float32
}

// Px returns a length of v logical pixels.
func Px(v float32) Dim { return Dim{Value: v, Unit: UnitPx} }

// Percent returns a percentage given as a fraction: Percent(0.5) is 50%.
func Percent(f float32) Dim { return Dim{Value: f, Unit: UnitPercent} }

// Calc returns calc(px + f), a length plus a percentage given as a
// fraction: Calc(-32, 1) is calc(100% - 32px). It returns Px or Percent
// when one of the parts is zero.
func Calc(px, f float32) Dim {
	switch {
	case f == 0:
		return Px(px)
	case px == 0:
		return Percent(f)
	}
	return Dim{Value: f, Unit: UnitCalc, Px: px}
}

// FitContentPx returns fit-content(v px).
func FitContentPx(v float32) Dim { return Dim{Value: v, Unit: UnitFitContentPx} }

// FitContentPercent returns fit-content(f), f a fraction.
func FitContentPercent(f float32) Dim { return Dim{Value: f, Unit: UnitFitContentPercent} }

// Fr returns a flexible length of v fr (a grid track maximum).
func Fr(v float32) Dim { return Dim{Value: v, Unit: UnitFr} }

// Keyword values.
var (
	Auto       = Dim{Unit: UnitAuto}
	MinContent = Dim{Unit: UnitMinContent}
	MaxContent = Dim{Unit: UnitMaxContent}
	FitContent = Dim{Unit: UnitFitContent}
	Stretch    = Dim{Unit: UnitStretch}
	Content    = Dim{Unit: UnitContent}
)

// Edges holds one Dim per side of a box.
type Edges struct {
	Top, Right, Bottom, Left Dim
}

// EdgesAll returns Edges with d on every side.
func EdgesAll(d Dim) Edges { return Edges{d, d, d, d} }

// Display selects the layout algorithm of a node's children.
type Display uint8

const (
	// DisplayBlock stacks children vertically (block layout without margin
	// collapsing, ADR-006). It is the default, like an HTML div.
	DisplayBlock Display = iota
	// DisplayFlex lays children out with the flexbox algorithm.
	DisplayFlex
	// DisplayNone hides the node and its subtree: they get zero layouts.
	DisplayNone
	// DisplayGrid lays children out with the CSS grid algorithm (grid.go).
	DisplayGrid
)

// Position is the CSS position property.
type Position uint8

const (
	// PositionStatic is the default: the node is in flow, its insets are
	// ignored and it is not the containing block of absolutely positioned
	// descendants.
	PositionStatic Position = iota
	// PositionRelative keeps the node in flow and offsets it by its insets
	// after layout; it is the containing block of absolutely positioned
	// descendants.
	PositionRelative
	// PositionAbsolute takes the node out of flow and places it against
	// the padding box of its nearest positioned ancestor (or the nearest
	// ancestor with ContainingBlock, or the layout root), using its insets
	// or, where they are auto, its static position. With Style.Fixed it
	// is CSS's position: fixed instead (fixed.go).
	PositionAbsolute
	// Sticky positioning is relative positioning for layout: core moves
	// the box when it paints.
)

// Overflow is one axis of the CSS overflow property. Layout only uses its
// secondary effects: scroll containers (Hidden, Scroll, Auto) have a zero
// automatic minimum size as flex items and contain the scrollable overflow
// of their content, Scroll reserves ScrollbarWidth for a scrollbar, and
// Clip clips its own axis' overflow.
type Overflow uint8

const (
	OverflowVisible Overflow = iota
	OverflowClip
	OverflowHidden
	OverflowScroll
	// OverflowAuto is a scroll container that reserves no scrollbar space
	// (overlay scrollbars). Browsers with classic scrollbars reserve the
	// gutter only when the content overflows, which needs a second layout
	// pass; Tela does not do that.
	OverflowAuto
)

// isScrollContainer reports whether o makes a box a scroll container.
func (o Overflow) isScrollContainer() bool {
	return o == OverflowHidden || o == OverflowScroll || o == OverflowAuto
}

// Direction is the inline base direction (CSS direction). It is not
// inherited here: core resolves inheritance and sets it on every node.
type Direction uint8

const (
	LTR Direction = iota
	RTL
)

// FlexDirection is the CSS flex-direction property.
type FlexDirection uint8

const (
	Row FlexDirection = iota
	Column
	RowReverse
	ColumnReverse
)

func (d FlexDirection) isRow() bool     { return d == Row || d == RowReverse }
func (d FlexDirection) isReverse() bool { return d == RowReverse || d == ColumnReverse }

// FlexWrap is the CSS flex-wrap property.
type FlexWrap uint8

const (
	NoWrap FlexWrap = iota
	Wrap
	WrapReverse
)

// Align is a value of align-items, align-self, align-content or
// justify-content. AlignSafe may be or-ed with a positional value
// (AlignEnd|AlignSafe is "safe end"): if the item overflows its alignment
// container it is aligned to the start instead.
type Align uint8

const (
	// AlignNormal is the zero value: the property's initial value (normal
	// for align-items, align-content, justify-content and justify-items;
	// auto, which means the parent's align-items or justify-items, for
	// align-self and justify-self). For flex items normal behaves as
	// stretch; for justify-content as flex-start. In a grid container
	// normal content distribution behaves as stretch, and normal self
	// alignment as stretch, or as start for an item with a definite size
	// or an aspect ratio in that axis.
	AlignNormal Align = iota
	AlignStart
	AlignEnd
	AlignFlexStart
	AlignFlexEnd
	AlignSelfStart
	AlignSelfEnd
	AlignCenter
	AlignBaseline
	AlignStretch
	AlignSpaceBetween
	AlignSpaceAround
	AlignSpaceEvenly

	// AlignSafe is the safe overflow-position modifier.
	AlignSafe Align = 0x80
)

// keyword returns a without the safe modifier.
func (a Align) keyword() Align { return a &^ AlignSafe }

// isSafe reports whether a has the safe modifier.
func (a Align) isSafe() bool { return a&AlignSafe != 0 }

// Style is the layout style of a node. The zero Style is the CSS initial
// style except for FlexShrink (initial 1, zero here); use DefaultStyle for
// the CSS initial style.
type Style struct {
	Display   Display
	Position  Position
	Direction Direction

	// OverflowX and OverflowY are the two axes of overflow.
	OverflowX, OverflowY Overflow
	// ScrollbarWidth is the space a scrollbar takes in an OverflowScroll
	// axis (a vertical scrollbar takes width). Overlay scrollbars use 0.
	ScrollbarWidth float32

	// Width and Height are the preferred border-box size; MinWidth,
	// MinHeight, MaxWidth and MaxHeight bound it (UnitInitial/UnitAuto
	// mean no bound). Percentages resolve against the containing block.
	Width, Height       Dim
	MinWidth, MinHeight Dim
	MaxWidth, MaxHeight Dim
	// AspectRatio is width divided by height; 0 (or NaN) means none.
	AspectRatio float32

	// Inset holds top, right, bottom and left. They offset relative
	// nodes and place absolute ones; percentages resolve against the
	// containing block's width (left, right) or height (top, bottom).
	Inset Edges
	// Margin may be auto. Percentages of margins, padding and borders
	// resolve against the containing block's width, on all four sides.
	Margin  Edges
	Padding Edges
	Border  Edges

	// Flex container properties. AlignContent also applies to block
	// containers: it aligns their content as a whole (css-align-3).
	FlexDirection FlexDirection
	FlexWrap      FlexWrap
	// RowGap and ColumnGap are the gaps between flex lines and items, or
	// between grid tracks; percentages resolve against the container's
	// content box.
	RowGap, ColumnGap Dim
	AlignItems        Align
	AlignContent      Align
	JustifyContent    Align

	// Flex item properties.
	AlignSelf  Align
	FlexGrow   float32
	FlexShrink float32
	FlexBasis  Dim
	// Order reorders flex items (stable: equal orders keep tree order).
	Order int32

	// Grid container properties (with AlignItems, AlignContent,
	// JustifyContent and the gaps above). Grid holds the track lists,
	// line names and named areas; nil is none for all of them (implicit
	// auto tracks only). It is compared by pointer: callers keep the same
	// pointer while the template does not change (GridTemplate.Equal).
	// JustifyItems is also a block container's, whose children it aligns.
	Grid         *GridTemplate
	GridAutoFlow GridAutoFlow
	JustifyItems Align

	// Grid item properties (with AlignSelf above).
	GridRow, GridColumn GridPlacement
	// JustifySelf also aligns a child of a block container, whose auto
	// width is then fit-content.
	JustifySelf Align

	// Replaced marks a replaced element (an image), which measures its
	// natural size and with it its ratio; AspectRatio is only that of the
	// aspect-ratio property (replaced.go).
	Replaced bool
	// Field marks a text field with a size of its own (an Input or a
	// Textarea without field-sizing: content), which compresses when its
	// width is a percentage (compress.go) and does not fill a block when it
	// is auto.
	Field bool
	// Anonymous marks an anonymous block box whose inline content can have
	// heights or insets in percent: they are of the height of its
	// containing block, as if the box were not there (CSS 2.1 section
	// 9.2.1.1).
	Anonymous bool
	// NoNaturalSize marks a replaced element with a natural ratio but
	// neither a natural width nor a natural height (an SVG with only a
	// viewBox): the size it measures says only the ratio. An auto width is
	// that of the space there is (replacedSize).
	NoNaturalSize bool

	// Fixed makes a PositionAbsolute node CSS's position: fixed: its
	// containing block is the nearest ancestor with ContainingBlock, or
	// the layout root (the viewport), never a positioned ancestor. Its
	// parent records its static position like an absolute node's, and its
	// containing block lays it out after its own subtree (fixed.go). A
	// fixed node laid out by the root adds nothing to the root's
	// scrollable overflow (it does not scroll with it).
	Fixed bool
	// ContainingBlock makes the node the containing block of its
	// absolutely positioned and fixed descendants even when it is static:
	// CSS's transform, filter and backdrop-filter do this.
	ContainingBlock bool
}

// absContainer reports whether a node with style s is the containing
// block of its absolutely positioned (not fixed) descendants; root
// reports the layout root.
func (s *Style) absContainer(root bool) bool {
	return s.Position != PositionStatic || s.ContainingBlock || root
}

// passesAbs reports whether the absolutely positioned descendants that a
// node with style s hoists go on to its parent: it is not their
// containing block.
func (s *Style) passesAbs() bool {
	return s.Position == PositionStatic && !s.ContainingBlock
}

// isFixed reports a fixed node: out of flow, placed against the nearest
// fixed containing block.
func (s *Style) isFixed() bool { return s.Fixed && s.Position == PositionAbsolute }

// DefaultStyle returns the CSS initial style: the zero Style with
// FlexShrink 1.
func DefaultStyle() Style { return Style{FlexShrink: 1} }

// aspectRatio returns the style's aspect ratio, if any.
func (s *Style) aspectRatio() opt {
	if r := s.AspectRatio; r > 0 && r < inf {
		return some(r)
	}
	return none
}

// ratioGrowsHeight reports whether a height that comes from the box's
// width through its aspect ratio is only a minimum that taller content
// exceeds: min-height is auto and the box is neither a scroll container
// nor replaced (css-sizing-4 section 5.2: the automatic minimum size of a
// box with a preferred aspect ratio is its min-content size, capped by its
// max size; ADR-268).
func (s *Style) ratioGrowsHeight() bool {
	return s.aspectRatio().ok && s.MinHeight.IsAuto() && !s.isScrollContainer() && !s.Replaced
}

// ratioGrowsWidth is ratioGrowsHeight for a width that comes from the box's
// height: its min-content width is its minimum.
func (s *Style) ratioGrowsWidth() bool {
	return s.aspectRatio().ok && s.MinWidth.IsAuto() && !s.isScrollContainer() && !s.Replaced
}

// ratioLimits resolves the min and max sizes against basis. The heights
// limit the width through the aspect ratio only while both sizes are auto,
// and the width's own limits win over a min height (css-sizing-4 section
// 5.1); the widths limit no height, which follows the width.
// Without own sizes (contentSize) only the limits of each axis count.
func (s *Style) ratioLimits(basis optSize, sizing sizingMode) (minSize, maxSize optSize) {
	minSize, maxSize = s.minSize().resolve(basis), s.maxSize().resolve(basis)
	ratio := s.aspectRatio()
	if !ratio.ok || s.Replaced || sizing == contentSize {
		return minSize, maxSize
	}
	if own := s.size().resolve(basis); own.w.ok || own.h.ok {
		return minSize, maxSize
	}
	ownMax := maxSize.w
	if h := maxSize.h; h.ok {
		maxSize.w = some(fminOpt(float32(h.v*ratio.v), ownMax))
	}
	if h := minSize.h; h.ok {
		h.v = fmax(h.v, s.Padding.resolveOrZero(basis.w).vsum()+s.Border.resolveOrZero(basis.w).vsum())
		minSize.w = some(fmaxOpt(fminOpt(float32(h.v*ratio.v), ownMax), minSize.w))
	}
	return minSize, maxSize
}

func (s *Style) isScrollContainer() bool {
	return s.OverflowX.isScrollContainer() || s.OverflowY.isScrollContainer()
}

// scrollbarGutter returns the space reserved for scrollbars in each axis:
// x is the width taken by a vertical scrollbar (overflow-y: scroll), y the
// height taken by a horizontal one.
func (s *Style) scrollbarGutter() point {
	var g point
	if s.OverflowY == OverflowScroll {
		g.x = s.ScrollbarWidth
	}
	if s.OverflowX == OverflowScroll {
		g.y = s.ScrollbarWidth
	}
	return g
}

// gutterEdges returns scrollbarGutter as edges: a vertical scrollbar is on the
// inline-end side.
func (s *Style) gutterEdges() rect {
	g := s.scrollbarGutter()
	if s.Direction == RTL {
		return rect{l: g.x, b: g.y}
	}
	return rect{r: g.x, b: g.y}
}

func (s *Style) size() dimSize    { return dimSize{s.Width, s.Height} }
func (s *Style) minSize() dimSize { return dimSize{s.MinWidth, s.MinHeight} }
func (s *Style) maxSize() dimSize { return dimSize{s.MaxWidth, s.MaxHeight} }

// gap returns the gaps as a size: width is the column gap (between items
// of a row), height the row gap.
func (s *Style) gap() dimSize { return dimSize{s.ColumnGap, s.RowGap} }

// dimSize is a pair of Dims, one per axis.
type dimSize struct{ w, h Dim }

func (d dimSize) main(dir FlexDirection) Dim {
	if dir.isRow() {
		return d.w
	}
	return d.h
}

func (d dimSize) cross(dir FlexDirection) Dim {
	if dir.isRow() {
		return d.h
	}
	return d.w
}

// isAuto reports whether d is auto for a size property.
func (d Dim) IsAuto() bool { return d.Unit == UnitInitial || d.Unit == UnitAuto }

// isStretch reports whether d is the stretch keyword.
func (d Dim) isStretch() bool { return d.Unit == UnitStretch }

// hasPercent reports whether d resolves against a percentage basis.
func (d Dim) hasPercent() bool {
	return d.Unit == UnitPercent || d.Unit == UnitCalc || d.Unit == UnitFitContentPercent
}

// usesParentHeight reports whether a layout of a node with style s reads
// the height of the size its parent gives (input.parent): only its own
// height, min-height and max-height resolve against it (margins, padding
// and borders resolve against the width; the children get the node's
// own size).
func (s *Style) usesParentHeight() bool {
	return s.Height.hasPercent() || s.MinHeight.hasPercent() || s.MaxHeight.hasPercent() || s.Anonymous
}

// isSizingKeyword reports whether d is one of the intrinsic or stretch
// sizing keywords (not content).
func (d Dim) isSizingKeyword() bool {
	return d.Unit >= UnitMinContent && d.Unit <= UnitStretch
}

// resolveSize resolves a size, min/max size, inset or flex-basis value:
// lengths, and percentages of a known basis. Auto, keywords and
// percentages of an unknown basis give none.
func (d Dim) resolveSize(basis opt) opt {
	switch d.Unit {
	case UnitPx:
		return some(d.Value)
	case UnitPercent:
		if basis.ok {
			return some(float32(basis.v * d.Value))
		}
	case UnitCalc:
		if basis.ok {
			return some(float32(basis.v*d.Value) + d.Px)
		}
	}
	return none
}

// resolveSpacing resolves a margin, padding, border or gap value: the
// initial value is 0, auto gives none (only margins can be auto), and a
// percentage of an unknown basis gives none.
func (d Dim) resolveSpacing(basis opt) opt {
	switch d.Unit {
	case UnitInitial:
		return some(0)
	case UnitPx:
		return some(d.Value)
	case UnitPercent:
		if basis.ok {
			return some(float32(basis.v * d.Value))
		}
	case UnitCalc:
		if basis.ok {
			v := float32(basis.v*d.Value) + d.Px
			if d.NotNegative {
				v = fmax(v, 0)
			}
			return some(v)
		}
	}
	return none
}

// resolveOrZero resolves a margin, padding, border or gap value, with auto
// and percentages of an unknown basis as 0 (the length of a calc() stays).
func (d Dim) resolveOrZero(basis opt) float32 {
	if d.Unit == UnitCalc && !basis.ok {
		basis = some(0)
	}
	return d.resolveSpacing(basis).or0()
}

// isAutoMargin reports whether d is an auto margin.
func (d Dim) isAutoMargin() bool { return d.Unit == UnitAuto }

// resolve resolves a dimSize against a basis per axis.
func (d dimSize) resolve(basis optSize) optSize {
	return optSize{d.w.resolveSize(basis.w), d.h.resolveSize(basis.h)}
}

// resolveOrZero resolves spacing edges (margin, padding, border) against
// one basis for all four sides, with auto as 0.
func (e Edges) resolveOrZero(basis opt) rect {
	return rect{
		l: e.Left.resolveOrZero(basis),
		r: e.Right.resolveOrZero(basis),
		t: e.Top.resolveOrZero(basis),
		b: e.Bottom.resolveOrZero(basis),
	}
}

// resolveMargins resolves margins against one basis, keeping auto as none.
func (e Edges) resolveMargins(basis opt) optRect {
	return optRect{
		l: e.Left.resolveSpacing(basis),
		r: e.Right.resolveSpacing(basis),
		t: e.Top.resolveSpacing(basis),
		b: e.Bottom.resolveSpacing(basis),
	}
}

// resolveInsets resolves insets against a basis per axis (auto is none).
func (e Edges) resolveInsets(basis optSize) optRect {
	return optRect{
		l: e.Left.resolveSize(basis.w),
		r: e.Right.resolveSize(basis.w),
		t: e.Top.resolveSize(basis.h),
		b: e.Bottom.resolveSize(basis.h),
	}
}

// autoMargins reports which margins are auto.
func (e Edges) autoMargins() boolRect {
	return boolRect{e.Left.isAutoMargin(), e.Right.isAutoMargin(), e.Top.isAutoMargin(), e.Bottom.isAutoMargin()}
}
