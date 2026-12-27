package style

import (
	"fmt"
	"slices"
	"strings"

	"github.com/kuronosu/tela/internal/text"
)

// sortedMapKeys returns the keys of m in order, so that registration does
// not depend on map iteration order.
func sortedMapKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

type sideMask uint8

const (
	sTop sideMask = 1 << iota
	sRight
	sBottom
	sLeft
	// sStart and sEnd are the inline-start and inline-end sides: left
	// and right in a left-to-right element, right and left in a
	// right-to-left one (env.sides resolves them).
	sStart
	sEnd
	sAll = sTop | sRight | sBottom | sLeft
)

// sides resolves the logical sides of m against the element's direction
// (CSS logical properties map to physical ones with the element's own
// direction).
func (e *env) sides(m sideMask) sideMask {
	if m&(sStart|sEnd) == 0 {
		return m
	}
	start, end := sLeft, sRight
	if e.s.Text.Direction == text.DirectionRTL {
		start, end = sRight, sLeft
	}
	out := m &^ (sStart | sEnd)
	if m&sStart != 0 {
		out |= start
	}
	if m&sEnd != 0 {
		out |= end
	}
	return out
}

// setSides sets the sides of s that m selects to v.
func setSides[T any](s *Sides[T], m sideMask, v T) {
	if m&sTop != 0 {
		s.Top = v
	}
	if m&sRight != 0 {
		s.Right = v
	}
	if m&sBottom != 0 {
		s.Bottom = v
	}
	if m&sLeft != 0 {
		s.Left = v
	}
}

// sideRoots lists the roots of a per-side utility family: "p", "px", "py",
// "pt", "pr", "pb", "pl", "ps", "pe", "pbs", "pbe" for prefix "p". Start
// and end (s, e) are the inline sides, resolved with the element's
// direction when the op runs; block start and end (bs, be) are top and
// bottom (Tela has no vertical writing modes).
func sideRoots(prefix, sep string) []struct {
	root string
	mask sideMask
} {
	return []struct {
		root string
		mask sideMask
	}{
		{prefix, sAll}, {prefix + sep + "x", sLeft | sRight}, {prefix + sep + "y", sTop | sBottom},
		{prefix + sep + "t", sTop}, {prefix + sep + "r", sRight}, {prefix + sep + "b", sBottom}, {prefix + sep + "l", sLeft},
		{prefix + sep + "s", sStart}, {prefix + sep + "e", sEnd},
		{prefix + sep + "bs", sTop}, {prefix + sep + "be", sBottom},
	}
}

func registerLayout(r *registry) {
	registerDisplayPosition(r)
	registerInsets(r)
	registerOverflowVisibility(r)
	registerAspectContainer(r)
	registerScreenReader(r)
	registerSpacing(r)
}

// registerDisplayPosition registers the display and position keywords.
func registerDisplayPosition(r *registry) {
	displays := map[string]Display{
		"block": DisplayBlock, "inline-block": DisplayInlineBlock, "inline": DisplayInline,
		"flex": DisplayFlex, "inline-flex": DisplayInlineFlex, "grid": DisplayGrid,
		"inline-grid": DisplayInlineGrid, "contents": DisplayContents, "hidden": DisplayNone,
		"flow-root": DisplayBlock,
	}
	for _, k := range sortedMapKeys(displays) {
		r.static(k, display(displays[k]))
	}
	// The row groups of a table that pages repeat (ADR-330).
	r.static("table-header-group", tableGroup(TableHeaderGroup))
	r.static("table-footer-group", tableGroup(TableFooterGroup))

	positions := map[string]Position{
		"static": PositionStatic, "fixed": PositionFixed, "absolute": PositionAbsolute,
		"relative": PositionRelative, "sticky": PositionSticky,
	}
	for _, k := range sortedMapKeys(positions) {
		p := positions[k]
		r.static(k, op(func(e *env) { e.s.Position = p }))
	}
}

// insetRoots are the roots of the inset classes.
var insetRoots = []struct {
	root string
	mask sideMask
}{
	{"inset", sAll}, {"inset-x", sLeft | sRight}, {"inset-y", sTop | sBottom},
	{"top", sTop}, {"right", sRight}, {"bottom", sBottom}, {"left", sLeft},
	{"start", sStart}, {"end", sEnd}, {"inset-s", sStart}, {"inset-e", sEnd},
	{"inset-bs", sTop}, {"inset-be", sBottom},
}

// registerInsets registers the inset classes and z-index.
func registerInsets(r *registry) {
	// Insets: top, right, bottom, left, inset, inset-x, inset-y, the
	// logical inset-s, inset-e (and their older names start, end),
	// inset-bs and inset-be.
	insetOpts := dimAuto | dimFull | dimFrac | dimSpacing | dimNeg
	for _, p := range insetRoots {
		mask := p.mask
		r.dimUtil(p.root, insetOpts, axisX, func(e *env, d Dim) { setSides(&e.s.Inset, e.sides(mask), d) })
		r.safeUtil(p.root, mask, true, func(e *env, m sideMask, d Dim) { setSides(&e.s.Inset, m, d) })
	}

	// z-index.
	r.add("z", true, zIndexUtility, func(*Theme) []string { return []string{"auto", "0", "10", "20", "30", "40", "50"} })
}

// zIndexUtility parses z-auto, z-<n> and -z-<n>.
func zIndexUtility(c *pctx, a *arg) (Op, error) {
	if a.raw == "auto" {
		return op(func(e *env) { e.s.ZIndex = ZIndex{} }), nil
	}
	n, ok := numberArg(a)
	if !ok || n != float32(int32(n)) {
		return Op{}, errNoMatch
	}
	if a.neg {
		n = -n
	}
	z := int32(n)
	return op(func(e *env) { e.s.ZIndex = ZIndex{Explicit: true, Value: z} }), nil
}

// registerOverflowVisibility registers overflow, isolation and visibility.
func registerOverflowVisibility(r *registry) {
	ov := map[string]Overflow{"visible": OverflowVisible, "hidden": OverflowHidden, "clip": OverflowClip,
		"scroll": OverflowScroll, "auto": OverflowAuto}
	for _, root := range []string{"overflow", "overflow-x", "overflow-y"} {
		keys := map[string]Op{}
		for _, k := range sortedMapKeys(ov) {
			keys[k] = overflowOp(root, ov[k])
		}
		r.enum(root, false, keys)
	}

	r.static("isolate", op(func(e *env) { e.s.Isolate = true }))
	r.static("isolation-auto", op(func(e *env) { e.s.Isolate = false }))
	r.static("visible", op(func(e *env) { e.s.Visibility = VisibilityVisible }))
	r.static("invisible", op(func(e *env) { e.s.Visibility = VisibilityHidden }))
	r.static("collapse", op(func(e *env) { e.s.Visibility = VisibilityCollapse }))
}

// overflowOp builds the op of an overflow class: root is overflow,
// overflow-x or overflow-y.
func overflowOp(root string, v Overflow) Op {
	switch root {
	case "overflow":
		return op(func(e *env) { e.s.OverflowX, e.s.OverflowY = v, v })
	case "overflow-x":
		return op(func(e *env) { e.s.OverflowX = v })
	default:
		return op(func(e *env) { e.s.OverflowY = v })
	}
}

// registerAspectContainer registers aspect-* and container.
func registerAspectContainer(r *registry) {
	r.add("aspect", false, aspectUtility, func(th *Theme) []string {
		return append([]string{"auto", "square", "3/2", "4/3", "16/9", "21/9"}, th.Keys(NamespaceAspect)...)
	})
	r.add("container", false, containerUtility, func(*Theme) []string { return []string{""} })
}

// aspectUtility parses aspect-<ratio>, aspect-[<ratio>] and the theme
// ratios.
func aspectUtility(c *pctx, a *arg) (Op, error) {
	var ratio float32
	switch {
	case a.arb && !a.hasMod:
		rv, ok := parseRatio(a.inner)
		if !ok {
			return Op{}, fmt.Errorf("%q is not a ratio; use [4/3] or [1.5]", a.inner)
		}
		ratio = rv
	case a.hasMod:
		rv, ok := parseRatio(a.raw)
		if !ok {
			return Op{}, errNoMatch
		}
		ratio = rv
	case a.value == "auto":
		ratio = 0
	case a.value == "square":
		ratio = 1
	default:
		rv, ok := c.th.Aspect[a.value]
		if !ok {
			return Op{}, errNoMatch
		}
		ratio = rv
	}
	return op(func(e *env) { e.s.AspectRatio = ratio }), nil
}

// containerUtility parses container: width 100% and, from each breakpoint
// up, that max-width.
func containerUtility(c *pctx, a *arg) (Op, error) {
	if a.raw != "" {
		return Op{}, errNoMatch
	}
	var bps []float32
	for _, k := range c.th.Keys(NamespaceBreakpoint) {
		l := c.th.Breakpoints[k]
		bps = append(bps, l.Resolve(c.th.RootFontSize, c.th.RootFontSize))
	}
	slices.Sort(bps)
	return op(func(e *env) {
		e.s.Width = DimPct(100)
		for _, px := range bps {
			if e.viewport.W >= px {
				e.s.MaxWidth = DimPx(px)
			}
		}
	}), nil
}

// registerScreenReader registers sr-only and not-sr-only.
func registerScreenReader(r *registry) {
	// Screen-reader-only text: visually hidden but still laid out as a
	// 1px box.
	r.static("sr-only", op(func(e *env) {
		s := e.s
		s.Position = PositionAbsolute
		s.Width, s.Height = DimPx(1), DimPx(1)
		s.Padding = AllSides(LP{})
		s.Margin = AllSides(DimPx(-1))
		s.OverflowX, s.OverflowY = OverflowHidden, OverflowHidden
		s.Text.WhiteSpace = text.WhiteSpaceNowrap
		for _, b := range []*Border{&s.Border.Top, &s.Border.Right, &s.Border.Bottom, &s.Border.Left} {
			b.Width = 0
		}
	}))
	r.static("not-sr-only", op(func(e *env) {
		s := e.s
		s.Position = PositionStatic
		s.Width, s.Height = Auto, Auto
		s.Padding = AllSides(LP{})
		s.Margin = AllSides(Dim{Kind: DimLength})
		s.OverflowX, s.OverflowY = OverflowVisible, OverflowVisible
		s.Text.WhiteSpace = text.WhiteSpaceNormal
	}))
}

// registerSpacing registers padding, margin, gap and space between.
func registerSpacing(r *registry) {
	// Padding and margin.
	for _, p := range sideRoots("p", "") {
		mask := p.mask
		r.dimUtil(p.root, dimSpacing, axisX, func(e *env, d Dim) { setSides(&e.s.Padding, e.sides(mask), d.LP) })
		r.safeUtil(p.root, mask, false, func(e *env, m sideMask, d Dim) { setSides(&e.s.Padding, m, d.LP) })
	}
	for _, p := range sideRoots("m", "") {
		mask := p.mask
		r.dimUtil(p.root, dimAuto|dimSpacing|dimNeg, axisX, func(e *env, d Dim) { setSides(&e.s.Margin, e.sides(mask), d) })
		r.safeUtil(p.root, mask, true, func(e *env, m sideMask, d Dim) { setSides(&e.s.Margin, m, d) })
	}

	// Gap.
	for _, g := range []struct {
		root string
		x, y bool
	}{{"gap", true, true}, {"gap-x", true, false}, {"gap-y", false, true}} {
		g := g
		r.dimUtil(g.root, dimSpacing, axisX, func(e *env, d Dim) {
			if g.x {
				e.s.ColumnGap = d.LP
			}
			if g.y {
				e.s.RowGap = d.LP
			}
		})
	}
	// Space between children: margins on the children, not a gap, so the
	// value may be negative (-space-x-2, Tailwind's overlapping avatars).
	r.dimUtil("space-x", dimSpacing|dimNeg, axisX, func(e *env, d Dim) { e.s.SpaceX = d.LP })
	r.dimUtil("space-y", dimSpacing|dimNeg, axisX, func(e *env, d Dim) { e.s.SpaceY = d.LP })
}

// parseRatio parses "16/9", "16 / 9" or "1.5".
func parseRatio(s string) (float32, bool) {
	s = strings.ReplaceAll(s, " ", "")
	if i := strings.IndexByte(s, '/'); i >= 0 {
		a, ok1 := parseFloat(s[:i])
		b, ok2 := parseFloat(s[i+1:])
		if !ok1 || !ok2 || a <= 0 || b <= 0 {
			return 0, false
		}
		return a / b, true
	}
	v, ok := parseFloat(s)
	return v, ok && v > 0
}

// registerSizing registers w, h, size and the min/max variants.
func registerSizing(r *registry) {
	wOpts := dimAuto | dimFull | dimFrac | dimSpacing | dimIntrinsic | dimContainer | dimScreen
	hOpts := dimAuto | dimFull | dimFrac | dimSpacing | dimIntrinsic | dimScreen
	r.dimUtil("w", wOpts, axisX, func(e *env, d Dim) { e.s.Width = d })
	r.dimUtil("h", hOpts, axisY, func(e *env, d Dim) { e.s.Height = d })
	r.dimUtil("size", dimAuto|dimFull|dimFrac|dimSpacing|dimIntrinsic|dimContainer, axisX,
		func(e *env, d Dim) { e.s.Width, e.s.Height = d, d })
	r.dimUtil("min-w", dimAuto|dimFull|dimFrac|dimSpacing|dimIntrinsic|dimContainer|dimScreen, axisX,
		func(e *env, d Dim) { e.s.MinWidth = d })
	r.dimUtil("min-h", dimAuto|dimFull|dimFrac|dimSpacing|dimIntrinsic|dimScreen, axisY,
		func(e *env, d Dim) { e.s.MinHeight = d })
	r.dimUtil("max-w", dimNone|dimFull|dimFrac|dimSpacing|dimIntrinsic|dimContainer|dimScreen, axisX,
		func(e *env, d Dim) { e.s.MaxWidth = d })
	r.dimUtil("max-h", dimNone|dimFull|dimFrac|dimSpacing|dimIntrinsic|dimScreen, axisY,
		func(e *env, d Dim) { e.s.MaxHeight = d })
}
