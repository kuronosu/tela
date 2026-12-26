package win32

import (
	"math"
	"slices"
	"sort"
	unicode16 "unicode/utf16"
	"unicode/utf8"

	"github.com/kuronosu/tela/internal/platform"
)

// The text that a Text pattern reads (uiaUnitText), made from the snapshot
// when a client asks for it, and what its ranges answer besides moving
// (uiatext.go): rectangles, points, attributes, selections (ADR-376). Pure
// Go, on the client's threads.
//
// The text of a field is its Value and that of a text node its Text: one
// piece. A document (the window's root, as Chromium's, and an element with
// that role) has the text of everything in it, one piece per text or field,
// with a line break between blocks, as a word or a line may go on from one
// text node to the next. What only a few pieces need (lines, boxes) is
// computed for those alone: a window may hold thousands.

// uiaPiece is the text of one node in a uiaUnitText.
type uiaPiece struct {
	node *platform.AccessNode
	// start and end are its UTF-16 offsets, and cp the code points before
	// it. A break between blocks belongs to no piece.
	start, end, cp int
	// block reports that a block starts before the piece.
	block bool
	lang  string
}

// uiaIsDocument reports whether n has the Text pattern over all the text
// in it.
func uiaIsDocument(n *platform.AccessNode) bool {
	return n.Kind == platform.AccessRoot || n.Kind == platform.AccessElement && n.Role == "document" && !uiaIsTextField(n)
}

// textContainer returns the nearest document around exposed node id, whose
// text holds the node's (TextChild.TextContainer); 0 for the root.
func (s *uiaSnapshot) textContainer(id platform.AccessID) platform.AccessID {
	for p, _ := s.up(id); p != 0; p, _ = s.up(p) {
		if n, ok := s.tree.Node(p); ok && uiaIsDocument(n) {
			return p
		}
	}
	return 0
}

// textOf returns the text of n, a node with the Text pattern.
func (s *uiaSnapshot) textOf(n *platform.AccessNode) *uiaUnitText {
	t := &uiaUnitText{}
	cp := 0
	add := func(n *platform.AccessNode, block bool) {
		v := uiaText(n)
		p := uiaPiece{node: n, start: len(t.text), cp: cp, block: block, lang: s.tree.Language(n.ID)}
		t.text = append(t.text, unicode16.Encode([]rune(v))...)
		p.end = len(t.text)
		cp += utf8.RuneCountInString(v)
		t.pieces = append(t.pieces, p)
	}
	if !uiaIsDocument(n) {
		add(n, false)
		return t
	}
	t.elems = map[platform.AccessID]uiaTextRange{}
	gap := false
	var walk func(n *platform.AccessNode)
	walk = func(n *platform.AccessNode) {
		block := n.Kind == platform.AccessElement && !n.Has(platform.AccessInline)
		gap = gap || block
		first := len(t.pieces)
		if uiaHasText(n) {
			if gap && len(t.text) > 0 && !uiaIsBreak(t.text[len(t.text)-1]) {
				t.text = append(t.text, '\n')
				cp++
			}
			add(n, gap)
			gap = false
		} else {
			for _, c := range n.Children {
				if cn, ok := s.tree.Node(c); ok {
					walk(cn)
				}
			}
		}
		if s.exposed(n.ID) {
			r := uiaTextRange{len(t.text), len(t.text)}
			if first < len(t.pieces) {
				r = uiaTextRange{t.pieces[first].start, t.pieces[len(t.pieces)-1].end}
			}
			t.elems[n.ID] = r
		}
		gap = gap || block
	}
	for _, c := range n.Children {
		if cn, ok := s.tree.Node(c); ok {
			walk(cn)
		}
	}
	return t
}

// sameText reports whether update u of the tree of s changes nothing in the text
// of a document: it has the focus or the selection alone, or scrolls.
func (s *uiaSnapshot) sameText(u *platform.AccessUpdate) bool {
	for i := range u.Nodes {
		n := &u.Nodes[i]
		if o, ok := s.tree.Node(n.ID); !ok || uiaHasText(n) || !n.Rolled(o) {
			return false
		}
	}
	return true
}

func uiaIsBreak(u uint16) bool { return u == '\n' || u == '\r' || u == 0x2028 || u == 0x2029 }

// offsets returns the UTF-16 offset of each code point, and that of the
// end.
func (t *uiaUnitText) offsets() []int {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.offs == nil {
		_, offs := uiaRunes(t.text)
		t.offs = append(offs, len(t.text))
	}
	return t.offs
}

// at returns the UTF-16 offset of code point cp of piece p, inside it.
func (t *uiaUnitText) at(p *uiaPiece, cp int) int {
	offs := t.offsets()
	return min(offs[min(max(p.cp+cp, 0), len(offs)-1)], p.end)
}

// cpIn returns the code point of p at offset off, inside p.
func (t *uiaUnitText) cpIn(p *uiaPiece, off int) int {
	return sort.SearchInts(t.offsets(), min(max(off, p.start), p.end)) - p.cp
}

// pieceAt returns the index of the piece that holds the character after
// off (the one before it, for the end of a range), -1 without pieces. The
// break after a piece goes with it.
func (t *uiaUnitText) pieceAt(off int, end bool) int {
	if end {
		off-- // the last character
	}
	i := sort.Search(len(t.pieces), func(i int) bool { return t.pieces[i].start > off }) - 1
	return min(max(i, 0), len(t.pieces)-1)
}

// overlapping returns the pieces with characters in r; for a range without
// any, the one it is at.
func (t *uiaUnitText) overlapping(r uiaTextRange) []uiaPiece {
	i := sort.Search(len(t.pieces), func(i int) bool { return t.pieces[i].end > r.start })
	j := sort.Search(len(t.pieces), func(i int) bool { return t.pieces[i].start >= r.end })
	if i < j {
		return t.pieces[i:j]
	}
	if i = t.pieceAt(r.start, false); i < 0 {
		return nil
	}
	return t.pieces[i : i+1]
}

// indexOf returns the index of the piece of node id, or -1.
func (t *uiaUnitText) indexOf(id platform.AccessID) int {
	return slices.IndexFunc(t.pieces, func(p uiaPiece) bool { return p.node.ID == id })
}

// rebase returns r, a range of old, in t, the text of the same element
// later: each end stays in its node, or goes to the next one that is still
// there.
func (t *uiaUnitText) rebase(old *uiaUnitText, r uiaTextRange) uiaTextRange {
	if old == t || old == nil {
		return r.clamp(len(t.text))
	}
	end := func(off int, isEnd bool) int {
		i := old.pieceAt(off, isEnd)
		if i < 0 {
			return min(off, len(t.text))
		}
		for k := i; k < len(old.pieces); k++ {
			j := k
			if j >= len(t.pieces) || t.pieces[j].node.ID != old.pieces[k].node.ID {
				if j = t.indexOf(old.pieces[k].node.ID); j < 0 {
					continue
				}
			}
			p := t.pieces[j]
			switch {
			case k > i:
				return p.start
			case off > old.pieces[k].end && j+1 < len(t.pieces): // after the break
				return t.pieces[j+1].start
			}
			return min(p.start+max(off-old.pieces[k].start, 0), p.end)
		}
		return len(t.text)
	}
	n := uiaTextRange{start: end(r.start, false)}
	if n.end = n.start; r.end > r.start {
		n.end = end(r.end, true)
	}
	return n.clamp(len(t.text))
}

// --- units ---

// wordStarts appends the starts of the words of text: each AccessWord, with
// the spaces after it; a line break is a word of its own.
func (t *uiaUnitText) wordStarts() []int {
	runes, offs := uiaRunes(t.text)
	starts := []int{0}
	add := func(i int) {
		if o := offs[i]; o > starts[len(starts)-1] {
			starts = append(starts, o)
		}
	}
	isBreak := func(i int) bool { return runes[i] <= 0xFFFF && uiaIsBreak(uint16(runes[i])) }
	breaks := func(from, to int) {
		for i := from; i < to; i++ {
			if isBreak(i) && !(i > 0 && runes[i-1] == '\r' && runes[i] == '\n') || i > 0 && isBreak(i-1) && !isBreak(i) {
				add(i)
			}
		}
	}
	at := 0
	for _, w := range platform.AccessWords(runes) {
		breaks(at, w.Start)
		add(w.Start)
		at = w.End
	}
	breaks(at, len(runes))
	return starts
}

// lineStarts returns the starts of the lines as they show: those of the
// layout of each piece, or without one its line breaks. With hard, only
// those after a line break, the paragraphs.
func (t *uiaUnitText) lineStarts(hard bool) []int {
	starts := []int{0}
	add := func(o int) {
		if o > starts[len(starts)-1] && (!hard || uiaIsBreak(t.text[o-1])) {
			starts = append(starts, o)
		}
	}
	breaks := func(from, to int) {
		for i := from; i < to; i++ {
			if uiaIsBreak(t.text[i]) && !(t.text[i] == '\r' && i+1 < len(t.text) && t.text[i+1] == '\n') {
				add(i + 1)
			}
		}
	}
	if t.pieces == nil {
		breaks(0, len(t.text))
	}
	for i := range t.pieces {
		p := &t.pieces[i]
		if p.block {
			add(p.start)
		}
		var lines []platform.AccessLine
		if !hard {
			lines = p.node.Layout.Lines()
		}
		if lines == nil {
			breaks(p.start, p.end)
		}
		for j, ln := range lines {
			if j > 0 || !ln.Continued {
				add(t.at(p, ln.Start))
			}
		}
	}
	return starts
}

// formatStarts returns the starts of the runs of text written the same way.
func (t *uiaUnitText) formatStarts() []int {
	starts := []int{0}
	last := -1
	for i, p := range t.pieces {
		if p.start == p.end {
			continue
		}
		if last >= 0 && !t.pieces[last].sameFormat(p) {
			starts = append(starts, p.start)
		}
		last = i
	}
	return starts
}

func (p uiaPiece) sameFormat(o uiaPiece) bool {
	a, b := p.node.Style, o.node.Style
	return p.lang == o.lang && (a == b || a != nil && b != nil && *a == *b) &&
		p.attribute(uiaIsReadOnlyAttributeID) == o.attribute(uiaIsReadOnlyAttributeID)
}

// emptyLastLine reports whether the text ends in a line break with an empty
// line after it, where the caret can be.
func (t *uiaUnitText) emptyLastLine() bool {
	if len(t.pieces) == 0 || len(t.text) == 0 || !uiaIsBreak(t.text[len(t.text)-1]) {
		return false
	}
	n := t.pieces[len(t.pieces)-1].node
	if lines := n.Layout.Lines(); len(lines) > 0 {
		ln := lines[len(lines)-1]
		return ln.Start == ln.End
	}
	return n.Has(platform.AccessMultiline)
}

// --- geometry ---

// view returns the part of the window where the text of n can show: the
// boxes of a text are not clipped by the field and the containers that
// scroll it.
func (s *uiaSnapshot) view(n *platform.AccessNode) platform.Rect {
	v := s.tree.Clip(n.ID)
	if uiaIsTextField(n) {
		v = platform.Intersect(v, s.tree.Bounds(n.ID))
	}
	return v
}

// near reports whether some of the text of p may show in v. The lines of a
// text are in its bounds, which are known without laying it out.
func (p *uiaPiece) near(s *uiaSnapshot, v platform.Rect) bool {
	b := s.tree.Bounds(p.node.ID)
	return b.W <= 0 || b.H <= 0 || b.X <= v.X+v.W && v.X <= b.X+b.W && b.Y <= v.Y+v.H && v.Y <= b.Y+b.H
}

// rects returns the boxes of the characters of r that show, one for each
// line (more on a line that mixes directions), in the window's logical
// pixels. A range without characters has the caret's, without width.
func (t *uiaUnitText) rects(s *uiaSnapshot, r uiaTextRange) []platform.Rect {
	if r.start == r.end {
		if c, n := t.caret(s, r.start); n != nil {
			if v := s.view(n); c.X >= v.X && c.X <= v.X+v.W && platform.Intersect(c, v).H > 0 {
				return []platform.Rect{c}
			}
		}
		return nil
	}
	var out []platform.Rect
	for _, p := range t.overlapping(r) {
		v := s.view(p.node)
		if !p.near(s, v) {
			continue
		}
		boxes := []platform.Rect{s.tree.Bounds(p.node.ID)}
		if p.node.Layout != nil {
			boxes = s.tree.Layout(p.node.ID).RangeRects(t.cpIn(&p, r.start), t.cpIn(&p, r.end))
		}
		for _, b := range boxes {
			if b = platform.Intersect(b, v); b.W <= 0 || b.H <= 0 {
				continue
			}
			// The parts of a line in two nodes are one.
			if n := len(out); n > 0 && p.node.Layout != nil {
				if o := &out[n-1]; o.Y == b.Y && o.H == b.H && b.X >= o.X && b.X <= o.X+o.W+0.5 {
					o.W = max(o.W, b.X+b.W-o.X)
					continue
				}
			}
			out = append(out, b)
		}
	}
	return out
}

// caret returns the box of a caret at off, without width, and the node it
// is in, nil without text nodes.
func (t *uiaUnitText) caret(s *uiaSnapshot, off int) (platform.Rect, *platform.AccessNode) {
	i := t.pieceAt(off, false)
	if i < 0 {
		return platform.Rect{}, nil
	}
	p := &t.pieces[i]
	if c, ok := s.tree.Layout(p.node.ID).CharAt(t.cpIn(p, off)); ok {
		c.Rect.W = 0
		return c.Rect, p.node
	}
	b := s.tree.Bounds(p.node.ID)
	if p.end > p.start && !p.node.Has(platform.AccessMultiline) {
		b.X += b.W * float32(min(off, p.end)-p.start) / float32(p.end-p.start)
	}
	b.W = 0
	return b, p.node
}

// offsetAt returns the offset of the character at (x, y), or the nearest:
// in the element there, which may be over others with text, if it has any.
func (t *uiaUnitText) offsetAt(s *uiaSnapshot, x, y float32) int {
	ps := t.pieces
	if t.elems != nil {
		// The bounds of an inline element that wraps hold its neighbors'
		// text too: the block around it says which are there.
		id := s.at(x, y)
		for n, ok := s.tree.Node(id); ok && n.Has(platform.AccessInline); n, ok = s.tree.Node(id) {
			id, _ = s.up(id)
		}
		if r := t.elems[id]; r.start < r.end {
			ps = t.overlapping(r)
		}
	}
	if len(ps) == 0 {
		return 0
	}
	// The line at the height of the point, or the nearest, as in
	// AccessTextLayout.OffsetAt. The piece with the nearest bounds is
	// looked at first, as the lines of one whose bounds are farther than a
	// line already found are not computed.
	far := func(r platform.Rect) (h, v float32) {
		return max(r.X-x, x-(r.X+r.W), 0), max(r.Y-y, y-(r.Y+r.H), 0)
	}
	at := -1
	var dx, dy float32
	nearer := func(h, v float32) bool { return at < 0 || v < dy || v == dy && h < dx }
	first := 0
	for i := range ps {
		if h, v := far(s.tree.Bounds(ps[i].node.ID)); nearer(h, v) {
			at, first, dx, dy = i, i, h, v
		}
	}
	at = -1
	look := func(i int) {
		n := ps[i].node
		if h, v := far(s.tree.Bounds(n.ID)); !nearer(h, v) {
			return
		} else if n.Layout == nil {
			at, dx, dy = i, h, v
		}
		for _, ln := range s.tree.Layout(n.ID).Lines() {
			if h, v := far(ln.Rect); nearer(h, v) {
				at, dx, dy = i, h, v
			}
		}
	}
	look(first)
	for i := range ps {
		look(i)
	}
	if at < 0 {
		at = first
	}
	p := &ps[at]
	return t.at(p, max(s.tree.Layout(p.node.ID).OffsetAt(x, y), 0))
}

// visible returns the ranges of the lines that show, one without characters
// when none does.
func (t *uiaUnitText) visible(s *uiaSnapshot) []uiaTextRange {
	var out []uiaTextRange
	joined := false // the last line looked at is the end of out
	for i := range t.pieces {
		p := &t.pieces[i]
		v := s.view(p.node)
		if !p.near(s, v) {
			joined = false
			continue
		}
		line := func(start, end int, r platform.Rect) {
			// An empty line has no width.
			if r.X > v.X+v.W || r.X+r.W < v.X || platform.Intersect(r, v).H <= 0 {
				joined = false
				return
			}
			if joined {
				out[len(out)-1].end = end
			} else {
				out = append(out, uiaTextRange{start, end})
			}
			joined = true
		}
		lines := s.tree.Layout(p.node.ID).Lines()
		if lines == nil {
			line(p.start, p.end, s.tree.Bounds(p.node.ID))
		}
		for _, ln := range lines {
			line(t.at(p, ln.Start), t.at(p, ln.End), ln.Rect)
		}
	}
	if out == nil {
		return []uiaTextRange{{}}
	}
	return out
}

// --- attributes ---

// The text attributes the ranges answer (UIAutomationClient.h).
const (
	uiaBackgroundColorAttributeID    = 40001
	uiaCultureAttributeID            = 40004
	uiaFontNameAttributeID           = 40005
	uiaFontSizeAttributeID           = 40006
	uiaFontWeightAttributeID         = 40007
	uiaForegroundColorAttributeID    = 40008
	uiaIsItalicAttributeID           = 40014
	uiaIsReadOnlyAttributeID         = 40015
	uiaStrikethroughStyleAttributeID = 40026
	uiaUnderlineStyleAttributeID     = 40030
	uiaCaretPositionAttributeID      = 40038

	uiaTextDecorationLineStyleSingle = 1
)

// uiaLocaleID returns the LCID of a BCP 47 tag, 0 when Windows has none:
// LocaleNameToLCID, set by uia_windows.go.
var uiaLocaleID = func(string) int32 { return 0 }

// uiaCulture returns the Culture of a language, empty when not known.
func uiaCulture(lang string) uiaVal {
	if lang != "" {
		if id := uiaLocaleID(lang); id != 0 {
			return uiaI(id)
		}
	}
	return uiaVal{}
}

// attribute returns the text attribute id of p, empty when it is not
// supported.
func (p uiaPiece) attribute(id int32) uiaVal {
	switch id {
	case uiaIsReadOnlyAttributeID:
		return uiaB(p.node.Kind == platform.AccessText || uiaValueReadOnly(p.node))
	case uiaCultureAttributeID:
		return uiaCulture(p.lang)
	}
	st := p.node.Style
	if st == nil {
		return uiaVal{}
	}
	line := func(on bool) uiaVal {
		if on {
			return uiaI(uiaTextDecorationLineStyleSingle)
		}
		return uiaI(0)
	}
	bg := st.Background
	switch id {
	case uiaFontNameAttributeID:
		return uiaSOpt(st.Family)
	case uiaFontSizeAttributeID: // points: 96 logical pixels are 72
		return uiaF(math.Round(float64(st.Size)*75) / 100)
	case uiaFontWeightAttributeID:
		return uiaI(int32(st.Weight))
	case uiaIsItalicAttributeID:
		return uiaB(st.Italic)
	case uiaUnderlineStyleAttributeID:
		return line(st.Underline)
	case uiaStrikethroughStyleAttributeID:
		return line(st.Strikethrough)
	case uiaBackgroundColorAttributeID:
		if bg.A == 0xFF { // else what shows behind the text is not known
			return uiaColorRef(bg.R, bg.G, bg.B)
		}
	case uiaForegroundColorAttributeID:
		c := st.Color
		if bg.A == 0xFF {
			over := func(f, b uint8) uint8 { return uint8((int(f)*int(c.A) + int(b)*(255-int(c.A)) + 127) / 255) }
			c.R, c.G, c.B = over(c.R, bg.R), over(c.G, bg.G), over(c.B, bg.B)
		}
		return uiaColorRef(c.R, c.G, c.B)
	}
	return uiaVal{}
}

// uiaColorRef returns a COLORREF, 0x00BBGGRR.
func uiaColorRef(r, g, b uint8) uiaVal { return uiaI(int32(r) | int32(g)<<8 | int32(b)<<16) }

// attribute returns the text attribute id over r, empty when it is not
// supported; mixed reports that it changes in r.
func (t *uiaUnitText) attribute(id int32, r uiaTextRange) (v uiaVal, mixed bool) {
	if id == uiaCaretPositionAttributeID {
		if r.start == r.end {
			return uiaI(t.caretPosition(r.start)), false
		}
		return uiaI(uiaCaretPositionUnknown), false
	}
	first := true
	ps := t.overlapping(r)
	for _, p := range ps {
		if p.start == p.end && len(ps) > 1 {
			continue // an empty field among the text
		}
		if pv := p.attribute(id); first {
			v, first = pv, false
		} else if pv != v {
			return uiaVal{}, true
		}
	}
	return v, false
}

// findAttribute returns the first (or, backward, the last) run of r where
// the text attribute id is want.
func (t *uiaUnitText) findAttribute(id int32, want uiaVal, r uiaTextRange, backward bool) (found uiaTextRange, ok bool) {
	if r.start == r.end || want.kind == uiaEmpty {
		return found, false
	}
	open := false
	for _, p := range t.overlapping(r) {
		start, end := max(p.start, r.start), min(p.end, r.end)
		if start >= end {
			continue
		}
		v := p.attribute(id)
		if v != want && !(v.kind == uiaFloat && want.kind == uiaFloat && math.Abs(v.f-want.f) < 0.01) {
			if ok && !backward {
				return found, true
			}
			open = false
			continue
		}
		if !open {
			found.start = start
		}
		found.end, open, ok = end, true, true
	}
	return found, ok
}

// --- selection and elements ---

// selectRange returns the action that selects r of t: in the field that holds
// all of it, or from a text to another. ok is false where there is none, as for
// a range from a text into a field.
func (s *uiaSnapshot) selectRange(t *uiaUnitText, r uiaTextRange) (e platform.AccessActionEvent, ok bool) {
	i := t.pieceAt(r.start, false)
	if i < 0 {
		return e, false
	}
	p, q := &t.pieces[i], &t.pieces[i]
	n := p.node
	if n.Kind == platform.AccessText {
		n, _ = s.tree.Node(s.tree.Root())
		q = &t.pieces[max(t.pieceAt(r.end, true), i)]
	}
	e = platform.AccessActionEvent{Node: n.ID, Action: platform.AccessActionSetSelection}
	switch from, to := t.cpIn(p, r.start), t.cpIn(q, r.end); {
	case !n.Actions.Has(e.Action):
		return e, false
	case n != p.node:
		e.Range = platform.AccessTextRange{Anchor: platform.AccessTextPosition{Node: p.node.ID, Offset: from},
			Focus: platform.AccessTextPosition{Node: q.node.ID, Offset: to}}
		return e, q.node.Kind == platform.AccessText
	default:
		e.Selection = platform.AccessSelection{Anchor: from, Focus: to}
		return e, r.start >= p.start && r.end <= p.end
	}
}

// selection returns the selection of the element with the text t: a
// field's, or the part of the static text selected that is in t, or in a
// document that of the field with the focus. ok is false without one.
func (s *uiaSnapshot) selection(t *uiaUnitText) (r uiaTextRange, ok bool) {
	field := func(p *uiaPiece) (uiaTextRange, bool) {
		if !p.node.HasSelection {
			return uiaTextRange{}, false
		}
		a, f := t.at(p, p.node.Selection.Anchor), t.at(p, p.node.Selection.Focus)
		return uiaTextRange{min(a, f), max(a, f)}, true
	}
	if t.elems == nil && len(t.pieces) == 1 && t.pieces[0].node.Kind != platform.AccessText {
		return field(&t.pieces[0])
	}
	if sel := s.tree.Selection(); sel.Anchor.Node != 0 {
		pos := func(e platform.AccessTextPosition) int {
			if i := t.indexOf(e.Node); i >= 0 {
				return t.at(&t.pieces[i], e.Offset)
			}
			return -1
		}
		if a, f := pos(sel.Anchor), pos(sel.Focus); a >= 0 && f >= 0 {
			return uiaTextRange{min(a, f), max(a, f)}, a != f
		}
		// An end is outside the text: the parts of the nodes in it.
		for i := range t.pieces {
			p := &t.pieces[i]
			if from, to, in := s.tree.SelectedRange(p.node.ID); in {
				if !ok {
					r.start = t.at(p, from)
				}
				r.end, ok = t.at(p, to), true
			}
		}
		if ok {
			return r, true
		}
	}
	if i := t.indexOf(s.focus); i >= 0 {
		return field(&t.pieces[i])
	}
	return r, false
}

// enclosing returns the innermost exposed element of the text of node id
// that holds all of r.
func (s *uiaSnapshot) enclosing(t *uiaUnitText, id platform.AccessID, r uiaTextRange) platform.AccessID {
	i, j := t.pieceAt(r.start, false), t.pieceAt(r.end, r.end > r.start)
	if t.elems == nil || i < 0 {
		return id
	}
	owner := func(i int) platform.AccessID {
		if n := t.pieces[i].node.ID; s.exposed(n) {
			return n
		} else {
			return s.anc(n)
		}
	}
	for e := owner(i); e != 0 && e != id; e, _ = s.up(e) {
		for o := owner(j); o != 0 && o != id; o, _ = s.up(o) {
			if o == e {
				return e
			}
		}
	}
	return id
}

// children returns the elements in r, without those inside them: the
// exposed children of enclosing that are not texts.
func (s *uiaSnapshot) children(t *uiaUnitText, id platform.AccessID, r uiaTextRange) []platform.AccessID {
	if t.elems == nil || r.start == r.end {
		return nil
	}
	var out []platform.AccessID
	for _, c := range s.kids(s.enclosing(t, id, r)) {
		if n, _ := s.tree.Node(c); n.Kind == platform.AccessText {
			continue
		}
		if e, ok := t.elems[c]; ok && e.start >= r.start && e.end <= r.end {
			out = append(out, c)
		}
	}
	return out
}
