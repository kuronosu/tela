//go:build linux

package atspi

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/kuronosu/tela/internal/platform"
)

// Where the text of an exposed node is on the screen, how it is written and
// what of it is selected, from the nodes its text is made of (contract v23,
// ADR-376). Everything here is computed when the AT asks, on the goroutine
// that answers it: a view holds the joined text alone.

// piece is a part of the text of an exposed node: the text or value of node
// n, which starts at character start and has count characters.
type piece struct {
	n            *platform.AccessNode
	start, count int
}

// pieces returns the parts of the text of x in order. Between two there may
// be the line break that parts blocks (foldText).
func (v *view) pieces(x *vnode) []piece {
	switch {
	case !x.hasText:
		return nil
	case x.n.Kind == platform.AccessText || textField(x.n):
		return []piece{{n: x.n, count: utf8.RuneCountInString(x.text)}}
	}
	var out []piece
	at := 0
	v.eachFolded(x.n, func(c *platform.AccessNode, gap bool) {
		if gap {
			at++
		}
		p := piece{n: c, start: at, count: utf8.RuneCountInString(c.Text)}
		at += p.count
		if p.count > 0 {
			out = append(out, p)
		}
	})
	return out
}

// laidOut returns the pieces of the text of x when all of them have a
// layout, else nil: the tree of an app that lays out no text, or a text that
// is not shown.
func (v *view) laidOut(x *vnode) []piece {
	ps := v.pieces(x)
	for _, p := range ps {
		if len(p.n.Layout.Lines()) == 0 {
			return nil
		}
	}
	return ps
}

// --- lines ---

// lineStarts returns the offsets where the visual lines of the text of x, n
// characters long, start: the first is 0; the last is n when an empty line
// follows the line break that ends the text. It is nil without a layout.
func (v *view) lineStarts(x *vnode, n int) []int {
	ps := v.laidOut(x)
	if ps == nil {
		return nil
	}
	out := []int{0}
	for _, p := range ps {
		for _, l := range p.n.Layout.Lines() {
			if l.Continued {
				continue // the line began in a piece before
			}
			out = append(out, min(p.start+l.Start, n))
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// lineEnds returns the boundaries of the lines that start at starts for the
// "line end" boundary type: the end of each line, before its line break.
func lineEnds(text []rune, starts []int) []int {
	b := []int{0}
	for _, s := range starts[1:] {
		if text[s-1] == '\n' {
			s--
		}
		b = append(b, s)
	}
	return slices.Compact(append(b, len(text)))
}

// lineSegment is segment for the lines that start at starts of a text of n
// characters. The offset at the end of the text is in the last line, empty
// or not.
func lineSegment(starts []int, n, offset, which int) (start, end int) {
	i, found := slices.BinarySearch(starts, min(max(offset, 0), n))
	if !found {
		i--
	}
	i += which
	switch {
	case i < 0:
		return 0, 0
	case i >= len(starts):
		return n, n
	case i == len(starts)-1:
		return starts[i], n
	}
	return starts[i], starts[i+1]
}

// --- extents ---

// charRect returns the box of character o of rs, the text of x; past the
// end, where the caret goes.
func (v *view) charRect(x *vnode, rs []rune, o int) platform.Rect {
	o = max(o, 0)
	ps := v.laidOut(x)
	for i := len(ps) - 1; i >= 0; i-- {
		if p := ps[i]; o >= p.start || i == 0 {
			// The line break after a piece is where its text ends.
			c, _ := v.tree.Layout(p.n.ID).CharAt(min(max(o-p.start, 0), p.count))
			return c.Rect
		}
	}
	return guessCharRect(v.bounds(x), rs, o)
}

// rangeRect returns the box around the characters [start, end) of rs, the
// text of x: that of start when none of them shows.
func (v *view) rangeRect(x *vnode, rs []rune, start, end int) platform.Rect {
	ps := v.laidOut(x)
	if ps == nil {
		r := guessCharRect(v.bounds(x), rs, start)
		if end > start {
			r = union(r, guessCharRect(v.bounds(x), rs, end-1))
		}
		return r
	}
	var out platform.Rect
	some := false
	for _, p := range ps {
		if end <= p.start || start >= p.start+p.count {
			continue
		}
		for _, r := range v.tree.Layout(p.n.ID).RangeRects(start-p.start, end-p.start) {
			if some {
				r = union(out, r)
			}
			out, some = r, true
		}
	}
	if !some {
		return v.charRect(x, rs, start)
	}
	return out
}

// offsetAt returns the character of rs, the text of x, at the point, or the
// nearest one; -1 outside x.
func (v *view) offsetAt(x *vnode, rs []rune, px, py float32) int {
	ps := v.laidOut(x)
	if ps == nil {
		return guessOffsetAt(v.bounds(x), rs, px, py)
	}
	if !contains(v.bounds(x), px, py) {
		return -1
	}
	// Of the pieces' nearest characters, one on the line of the point.
	at, bestX, bestY := -1, math.Inf(1), math.Inf(1)
	for _, p := range ps {
		l := v.tree.Layout(p.n.ID)
		o := l.OffsetAt(px, py)
		c, _ := l.CharAt(o)
		dx, dy := outside(px, c.Rect.X, c.Rect.W), outside(py, c.Rect.Y, c.Rect.H)
		if dy < bestY || dy == bestY && dx < bestX {
			at, bestX, bestY = p.start+min(o, p.count), dx, dy
		}
	}
	return at
}

// outside returns how far v is from [from, from+size].
func outside(v, from, size float32) float64 {
	return float64(max(from-v, v-from-size, 0))
}

// guessCharRect approximates the box of character o of text inside bounds
// for a text without a layout: lines (split at line feeds) share
// the height and characters a line's width evenly.
func guessCharRect(bounds platform.Rect, text []rune, o int) platform.Rect {
	lines, line, col, longest := 1, 0, 0, 0
	cur := 0
	for i, r := range text {
		if i == o {
			line, col = lines-1, cur
		}
		if r == '\n' {
			longest = max(longest, cur)
			lines++
			cur = 0
			continue
		}
		cur++
	}
	longest = max(longest, cur, 1)
	if o >= len(text) {
		line, col = lines-1, cur
	}
	w, h := bounds.W/float32(longest), bounds.H/float32(lines)
	return platform.Rect{X: bounds.X + float32(col)*w, Y: bounds.Y + float32(line)*h, W: w, H: h}
}

// guessOffsetAt inverts guessCharRect: the character at the point, -1 outside.
func guessOffsetAt(bounds platform.Rect, text []rune, x, y float32) int {
	if !contains(bounds, x, y) {
		return -1
	}
	for i := range text {
		if contains(guessCharRect(bounds, text, i), x, y) {
			return i
		}
	}
	return len(text)
}

func union(a, b platform.Rect) platform.Rect {
	x0, y0 := min(a.X, b.X), min(a.Y, b.Y)
	x1, y1 := max(a.X+a.W, b.X+b.W), max(a.Y+a.H, b.Y+b.H)
	return platform.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}
}

// --- attributes ---

// attributeRun is a run of characters written alike.
type attributeRun struct {
	start, end int
	attrs      map[string]string
}

// attributeRuns returns the runs of the text of x, n characters long, at
// least one: they cover it in order. A line break between blocks is in the
// run before it.
func (v *view) attributeRuns(x *vnode, n int) []attributeRun {
	var out []attributeRun
	for _, p := range v.pieces(x) {
		a := v.textAttributes(p.n)
		if i := len(out) - 1; i >= 0 {
			if maps.Equal(out[i].attrs, a) {
				continue
			}
			out[i].end = p.start
		}
		out = append(out, attributeRun{start: p.start, attrs: a})
	}
	if len(out) == 0 {
		out = []attributeRun{{attrs: map[string]string{}}}
	}
	out[0].start, out[len(out)-1].end = 0, n
	return out
}

// runAt returns the run of the character at offset, the last one at the end
// of the text.
func runAt(runs []attributeRun, offset int) attributeRun {
	for _, r := range runs {
		if offset < r.end {
			return r
		}
	}
	return runs[len(runs)-1]
}

// commonAttributes returns the attributes that every run has: the default
// ones of the text.
func commonAttributes(runs []attributeRun) map[string]string {
	out := maps.Clone(runs[0].attrs)
	for _, r := range runs[1:] {
		maps.DeleteFunc(out, func(k, val string) bool { return r.attrs[k] != val })
	}
	return out
}

// textAttributes returns the text attributes of node n, with ATK's names
// and values (atktext.h's AtkTextAttribute, which Orca reads): the size in
// points without a unit, colors as "r,g,b" of 8 bits (Chromium's; Pango's
// 16 bits are told apart by their size), the language as a BCP 47 tag.
func (v *view) textAttributes(n *platform.AccessNode) map[string]string {
	a := map[string]string{}
	if l := v.tree.Language(n.ID); l != "" {
		a["language"] = l
	}
	s := n.Style
	if s == nil {
		return a
	}
	if s.Family != "" {
		a["family-name"] = s.Family
	}
	a["size"] = strconv.FormatFloat(math.Round(float64(s.Size)*0.75*10)/10, 'f', -1, 64)
	a["weight"] = strconv.Itoa(s.Weight)
	a["style"], a["underline"], a["strikethrough"] = "normal", "none", strconv.FormatBool(s.Strikethrough)
	if s.Italic {
		a["style"] = "italic"
	}
	if s.Underline {
		a["underline"] = "single"
	}
	a["fg-color"] = fmt.Sprintf("%d,%d,%d", s.Color.R, s.Color.G, s.Color.B)
	if s.Background.A == 255 { // else what shows through it is not known
		a["bg-color"] = fmt.Sprintf("%d,%d,%d", s.Background.R, s.Background.G, s.Background.B)
	}
	return a
}

// posixLocale returns BCP 47 language tag as a POSIX locale without a
// charset ("es-CO": "es_CO"), "" for none. Orca reads the language and the
// territory off it. A script is left out, as a locale has it as a modifier
// Orca does not know ("sr_RS@latin"), but for Chinese, where it decides the
// territory; so is a region that is a number ("es-419").
func posixLocale(tag string) string {
	parts := strings.Split(tag, "-")
	if n := len(parts[0]); n < 2 || n > 3 {
		return ""
	}
	lang, region := strings.ToLower(parts[0]), ""
	for _, p := range parts[1:] {
		if len(p) == 1 {
			break // an extension
		}
		switch {
		case len(p) == 2:
			region = strings.ToUpper(p)
		case lang == "zh" && strings.EqualFold(p, "Hant"):
			region = "TW"
		case lang == "zh" && strings.EqualFold(p, "Hans"):
			region = "CN"
		}
	}
	if region != "" {
		return lang + "_" + region
	}
	return lang
}

// --- selection ---

// selectedRange returns the selection of the text of x: a field's own, in
// order, which is empty at the caret, else what the selection of static text
// covers of it. ok is false when there is none.
func (v *view) selectedRange(x *vnode) (start, end int, ok bool) {
	if x.n.HasSelection {
		n := utf8.RuneCountInString(x.text)
		a, f := clampOffset(x.n.Selection.Anchor, n), clampOffset(x.n.Selection.Focus, n)
		return min(a, f), max(a, f), true
	}
	if v.tree.Selection() == (platform.AccessTextRange{}) {
		return 0, 0, false
	}
	return v.joinRanges(x, v.tree.SelectedRange)
}

// joinRanges returns the characters of the static text of x that its text
// nodes have selected, as selected says.
func (v *view) joinRanges(x *vnode, selected func(platform.AccessID) (start, end int, ok bool)) (start, end int, ok bool) {
	for _, p := range v.pieces(x) {
		s, e, in := selected(p.n.ID)
		if !in {
			continue
		}
		if !ok {
			start, ok = p.start+s, true
		}
		end = p.start + e
	}
	return start, end, ok
}

// selectedRanges is the tree's SelectedRange for many nodes: it walks the
// selection once, instead of looking for the place of each node in it.
func (v *view) selectedRanges() func(platform.AccessID) (start, end int, ok bool) {
	sel := v.tree.Selection()
	ranges := map[platform.AccessID][2]int{}
	var first, last platform.AccessID
	v.eachTextBetween(sel.Anchor.Node, sel.Focus.Node, func(id platform.AccessID) {
		n, _ := v.tree.Node(id)
		ranges[id] = [2]int{0, utf8.RuneCountInString(n.Text)}
		if first == 0 {
			first = id
		}
		last = id
	})
	from, to := sel.Anchor, sel.Focus
	if from.Node == to.Node && from.Offset > to.Offset || from.Node != to.Node && from.Node == last {
		from, to = to, from
	}
	if r, in := ranges[first]; in && first == from.Node {
		ranges[first] = [2]int{min(from.Offset, r[1]), r[1]}
	}
	if r, in := ranges[last]; in && last == to.Node {
		ranges[last] = [2]int{r[0], min(to.Offset, r[1])}
	}
	return func(id platform.AccessID) (start, end int, ok bool) {
		r := ranges[id]
		return r[0], r[1], r[0] < r[1]
	}
}

// textRange returns the range of texts from character anchor to character focus
// of the text of x, either first; ok is false where it has no text.
func (v *view) textRange(x *vnode, anchor, focus int) (r platform.AccessTextRange, ok bool) {
	ps := v.pieces(x)
	if len(ps) == 0 {
		return r, false
	}
	// Where two texts meet, the first character is of the one that starts
	// there, the last of the one that ends.
	first, last := ps[0], ps[len(ps)-1]
	from, to := min(anchor, focus), max(anchor, focus)
	for _, p := range ps {
		if p.start <= from {
			first = p
		}
		if p.start < to {
			last = p
		}
	}
	at := func(p piece, o int) platform.AccessTextPosition {
		return platform.AccessTextPosition{Node: p.n.ID, Offset: min(max(o-p.start, 0), p.count)}
	}
	r = platform.AccessTextRange{Anchor: at(first, from), Focus: at(last, to)}
	if anchor > focus {
		r.Anchor, r.Focus = r.Focus, r.Anchor
	}
	return r, true
}

// eachTextBetween calls f with the text nodes of the tree from node a to
// node b, both included, in tree order; a and b in either order. It calls it
// with none when one is not in the tree.
func (v *view) eachTextBetween(a, b platform.AccessID, f func(platform.AccessID)) {
	from, to := v.path(a), v.path(b)
	if from == nil || to == nil {
		return
	}
	for i := 1; i < len(from) && i < len(to); i++ {
		if from[i] == to[i] {
			continue
		}
		p, _ := v.tree.Node(from[i-1])
		if slices.Index(p.Children, from[i]) > slices.Index(p.Children, to[i]) {
			from, to = to, from
		}
		break
	}
	// from and to are the rest of each path below id, nil when the walk is
	// past it.
	var walk func(id platform.AccessID, from, to []platform.AccessID)
	walk = func(id platform.AccessID, from, to []platform.AccessID) {
		n, _ := v.tree.Node(id)
		if n.Kind == platform.AccessText {
			f(id)
			return
		}
		i, j := 0, len(n.Children)-1
		if len(from) > 0 {
			i = slices.Index(n.Children, from[0])
		}
		if len(to) > 0 {
			j = slices.Index(n.Children, to[0])
		}
		for k := i; k <= j; k++ {
			var cf, ct []platform.AccessID
			if k == i && len(from) > 0 {
				cf = from[1:]
			}
			if k == j && len(to) > 0 {
				ct = to[1:]
			}
			walk(n.Children[k], cf, ct)
		}
	}
	walk(v.tree.Root(), from[1:], to[1:])
}

// path returns the nodes from the root to id, nil when it is not in the
// tree.
func (v *view) path(id platform.AccessID) []platform.AccessID {
	if _, in := v.tree.Node(id); !in {
		return nil
	}
	var out []platform.AccessID
	for ; id != 0; id, _ = v.tree.Parent(id) {
		out = append(out, id)
	}
	slices.Reverse(out)
	return out
}

// holder returns the exposed node whose text has that of text node id: the
// node itself, else the one that folds it, and not a link in the text of
// another, which has it too; nil when it is part of none.
func (v *view) holder(id platform.AccessID) *vnode {
	for ; id != 0; id, _ = v.tree.Parent(id) {
		if x := v.get(id); x != nil {
			if p := v.get(x.parent); p != nil && p.links != nil {
				return p
			}
			if x.hasText {
				return x
			}
			return nil
		}
	}
	return nil
}

// selectionChanged returns the exposed nodes with text, of both views, whose
// part of the static text selection differs from old to v, given what
// updateView says of them. It costs nothing without a selection, and otherwise
// what the update and the change of the selection cover (all of the
// selection when nodes came, went or moved).
func (v *view) selectionChanged(old *view, ch viewChanges) []platform.AccessID {
	was, is := old.tree.Selection(), v.tree.Selection()
	none := platform.AccessTextRange{}
	if was == none && is == none {
		return nil
	}
	seen := map[platform.AccessID]bool{}
	var out []platform.AccessID
	before, now := old.tree.SelectedRange, v.tree.SelectedRange
	check := func(x *vnode) {
		if x == nil || seen[x.n.ID] {
			return
		}
		seen[x.n.ID] = true
		o, n := old.get(x.n.ID), v.get(x.n.ID)
		if o == nil || n == nil || !o.hasText || !n.hasText || n.n.HasSelection {
			return // a field tells of its own (textEvents)
		}
		os, oe, _ := old.joinRanges(o, before)
		if s, e, _ := v.joinRanges(n, now); s != os || e != oe {
			out = append(out, x.n.ID)
		}
	}
	has := func(id platform.AccessID) bool { _, in := v.tree.Node(id); return in }
	switch {
	case was == is && !ch.moved:
	case !ch.moved && was != none && is != none && has(was.Anchor.Node) && has(was.Focus.Node):
		// An end that moved: what changed is between its two places.
		if was.Anchor != is.Anchor {
			v.eachTextBetween(was.Anchor.Node, is.Anchor.Node, func(id platform.AccessID) { check(v.holder(id)) })
		}
		if was.Focus != is.Focus {
			v.eachTextBetween(was.Focus.Node, is.Focus.Node, func(id platform.AccessID) { check(v.holder(id)) })
		}
	default:
		before, now = old.selectedRanges(), v.selectedRanges()
		old.eachTextBetween(was.Anchor.Node, was.Focus.Node, func(id platform.AccessID) { check(old.holder(id)) })
		v.eachTextBetween(is.Anchor.Node, is.Focus.Node, func(id platform.AccessID) { check(v.holder(id)) })
	}
	for _, id := range ch.touched {
		check(v.holder(id))
	}
	return out
}
