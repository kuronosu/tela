package core

import (
	"slices"

	"github.com/kuronosu/tela/internal/style"
)

// Where the overlay scrollbars of a scroll container are painted, as in
// Blink (PaintLayerStackingNode::CollectLayers and HighestLayers).
//
// The bars of a stacking context are painted last in it. Those of any other
// container are painted with it, after its in-flow content, unless some
// participant of its stacking context would then cover them: its positioned
// descendants are painted by the stacking context around both, later
// (paint.go, "Stacking"). Such bars are an item of that stacking context
// (pieceBars), right after the highest of the participants (the highest
// z-index, the last in tree order among equals) that
//
//   - are inside the container,
//   - have a z-index of 0 or more, and
//   - are contained by the container: it is on their containing-block chain,
//     so it clips and scrolls them. An absolute box whose containing block
//     is outside the container is not, and covers the bars.
//
// So a participant from elsewhere with a higher z-index covers the bars, and
// one between those of the container does not. Containers with the same
// highest participant are one inside the other: the bars of the inner one
// are painted first. Classic bars stay with their container, whose overflow
// clip leaves their gutters out.
//
// Whether the bars of a container are out of place is decided when it is
// placed (scroller.barsOut), from what the boxes below it report (Box.above):
// the lists that paint it leave them out, and go stale when that changes
// (paintIn, paintOut). Their place is found once the participants are
// collected and sorted, from the scroll space each is in (placeBars).

// Box.above: what contains the participants with a z-index of 0 or more
// that are the box or in it, outside the box.
const (
	aboveFlow  = 1 << iota // its parent
	aboveAbs               // the containing block of its absolute siblings
	aboveFixed             // that of its fixed ones
)

// noteBars decides, for bx being placed, whether its overlay bars are
// painted out of place, and what it reports to its parent. in is what its
// children report.
func (p *painter) noteBars(bx *Box, in uint8) {
	if bx.ilay {
		in = bx.aboveInlines(in)
	}
	bx.above = 0
	if bx.scr != nil {
		bx.scr.barsOut = false
	}
	pk := participant(bx)
	if in == 0 && !pk {
		return
	}
	mine := uint8(aboveFlow) // what bx contains
	if bx.placedCB {
		mine |= aboveAbs | aboveFixed
	} else if bx.bits().flags&sbPositioned != 0 {
		mine |= aboveAbs
	}
	held, out := in&mine != 0, in&^mine
	if pk && stacking(bx) {
		held, out = false, 0 // its own participants
	} else if held && bx.parent != nil && p.t.pr == nil && bx.scr.scrolls() && !p.t.classicBars(bx.pcs) {
		bx.scr.barsOut = true
	}
	if out&aboveAbs != 0 && bx.inSpan() {
		out = out&^aboveAbs | aboveFlow
	}
	if held || pk && zIndex(bx) >= 0 {
		switch {
		case bx.pcs.Position == style.PositionFixed:
			out |= aboveFixed
		case bx.pcs.Position == style.PositionAbsolute && !bx.inSpan():
			out |= aboveAbs
		default:
			out |= aboveFlow
		}
	}
	bx.above = out
}

// aboveInlines returns what the content of paragraph box bx, whose
// positioned inline elements are painted by its stacking context, reports: in
// is what its atomic inlines do. What is in an inline element that is a
// stacking context is among its participants, not those around it.
func (bx *Box) aboveInlines(in uint8) uint8 {
	pa := bx.para
	if in != 0 && slices.ContainsFunc(pa.layers, func(l inlineLayer) bool { return l.stacks }) {
		in = 0
		for i, k := range bx.kids {
			if !k.hiddenAtom && !pa.stacksIn(bx.atomLayer(i)) {
				in |= k.above
			}
		}
	}
	last := -1 // of the stacking context before
	for _, l := range pa.layers {
		if l.k <= last {
			continue
		}
		if l.z >= 0 {
			in |= aboveFlow
		}
		if l.stacks {
			last = pa.lastIn(l.k)
		}
	}
	return in
}

// stacksIn reports whether inline element k of the paragraph (-1 for none)
// is in, or is, one that is a stacking context.
func (p *paragraph) stacksIn(k int) bool {
	return slices.ContainsFunc(p.layers, func(l inlineLayer) bool { return l.stacks && p.holds(l, k) })
}

// aboveOf returns what child k of a box adds to what the box's children
// report: nothing for an out-of-flow box whose place in the text is in an
// inline element that is a stacking context.
func aboveOf(k *Box) uint8 {
	if k.above != 0 && k.withAnchor() && k.anchor.para.stacksIn(k.anchorLayer()) {
		return 0
	}
	return k.above
}

// markAnchored marks the runs of the siblings of paragraph box bx (aggChunks,
// which goes through them next) that hold out-of-flow boxes of its content:
// what they add changed with its inline elements (aboveOf).
func (bx *Box) markAnchored() {
	if a := bx.parent; a != nil && a.runs != nil {
		for _, k := range bx.anchoredKids() {
			a.runs.mark(int(k.kidIdx))
		}
	}
}

// inSpan reports whether an inline element of the paragraph around bx is
// the containing block of bx, an absolute box, or of the absolute boxes that
// escape bx, an atomic inline: containingBlock is then the box that holds the
// paragraph, or the paragraph.
func (bx *Box) inSpan() bool {
	if bx.anchorCB < 0 || bx.parent == nil {
		return false
	}
	return bx.parent.mode == modeParagraph || bx.anchor != nil && bx.anchor.parent == bx.parent
}

// barsOut reports whether bx is a scroll container whose bars are painted by
// its stacking context.
func (bx *Box) barsOut() bool { return bx.scr != nil && bx.scr.barsOut }

// placeBars adds to the participants of one stacking context, p.items from
// start on, sorted, the bars out of place of its containers, p.bars from
// first on, which it takes from there. A container contains what is in its
// scroll space or in one inside it.
func (p *painter) placeBars(start, first int) {
	i := len(p.items) - 1
	for ; len(p.bars) > first && i >= start && p.items[i].z >= 0; i-- {
		at := i + 1
		for s := p.items[i].space; s != nil; s = s.outer() {
			if !s.barsOut {
				continue
			}
			// (One that is not there has its place already, or is around the
			// stacking context.)
			if k := slices.Index(p.bars[first:], s); k >= 0 {
				p.bars = slices.Delete(p.bars, first+k, first+k+1)
				p.items = slices.Insert(p.items, at, paintItem{bx: s.box, piece: pieceBars})
				at++ // the inner ones first
			}
		}
	}
	// Those that contain none now, in a hit test before the next place, go
	// before the participants of z-index 0 and more.
	for _, s := range p.bars[first:] {
		p.items = slices.Insert(p.items, i+1, paintItem{bx: s.box, piece: pieceBars})
	}
	clear(p.bars[first:])
	p.bars = p.bars[:first]
}
