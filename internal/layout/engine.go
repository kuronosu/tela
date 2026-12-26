package layout

import "math/bits"

// Compute lays out the tree rooted at root into the given available space
// (for a window: DefiniteSpace of its logical size in both axes; for an
// intrinsic measurement: MinContentConstraint or MaxContentConstraint).
// Percentages on the root resolve against definite available space. The
// root is placed at (0, 0) (at the right edge in RTL) and is the
// containing block of absolutely positioned boxes without a positioned
// ancestor.
//
// Results are read from each node's Data (Layout). Compute reuses the
// results of nodes that were not marked dirty since the previous run, so a
// second run with nothing dirty and the same available space does no work.
func (e *Engine) Compute(root Node, width, height AvailableSpace) {
	avail := availSize{width, height}
	e.computes++
	e.settleContent()
	for {
		e.computeRoot(root, avail)
		if !e.relayoutBoundaries() {
			return
		}
	}
}

// relayoutBoundaries lays out again the dirty relayout boundaries that the
// root pass did not reach, from their previous input. It returns true if a
// boundary's result changed in a way that its ancestors see (its size, its
// baselines or hoisted absolutely positioned descendants); its parent is
// then marked dirty and the root pass must run again.
func (e *Engine) relayoutBoundaries() bool {
	again := false
	for len(e.pending) > 0 {
		b := e.pending[len(e.pending)-1]
		e.pending = e.pending[:len(e.pending)-1]
		n := b.node
		d := n.LayoutData()
		switch {
		case !d.needLayout:
			// An ancestor laid it out for one request: the boxes between
			// them keep the results of others, from its old baselines.
			if d.lastOut.firstBaseline == b.first && d.lastOut.lastBaseline == b.last {
				continue
			}
		case d.hasLast:
			d.needLayout = false
			old := d.lastOut
			out := e.layout(n, d.last)
			// The parent placed n with its old output; n's own layout keeps
			// its location and size and takes the new overflow.
			d.unrounded.ScrollableOverflow = out.overflow.toGfx()
			if out.size == old.size && out.firstBaseline == b.first && out.lastBaseline == b.last && out.contentShift == old.contentShift &&
				!out.escapes && !old.escapes && !out.escapesFixed && !old.escapesFixed {
				continue
			}
		}
		d.needLayout = false
		e.markParentDirty(n)
		again = true
	}
	return again
}

// MarkDirty records that n changed in a way that affects layout: its style,
// its measured content, or its list of children. The next Compute lays out
// n again, and its ancestors up to the nearest relayout boundary.
//
// A relayout boundary is a node whose size cannot depend on its content: a
// fixed width and height (px) and overflow other than visible or clip in
// both axes (ARCHITECTURE section 9). A change inside a boundary only lays
// out the boundary's subtree, unless the boundary's baseline changes or it
// hoists absolutely positioned descendants to an ancestor, in which case
// Compute continues upwards.
func (e *Engine) MarkDirty(n Node) {
	d := n.LayoutData()
	d.cache.clear()
	d.grid = nil
	if d.parent != nil {
		d.parent.LayoutData().childChanged(d, true)
	}
	e.markParentDirty(n)
}

// MarkContent records that the content of n changed (its text, its image
// with its natural ratio) and nothing else: neither the rest of its style nor
// its children. n has no children or is an InlineContainer (any other node
// is MarkDirty). Its parent's algorithm reads only n's results, so the next
// Compute first lays n out again for every request its cache holds (its size
// queries and its last full layout); if each gives what it gave before, its
// ancestors keep their layouts. Otherwise its parent, whose style did not
// change either, is checked the same way with n's new results, and so on
// up: the first ancestor whose results hold stops it, and one that cannot
// be checked (too many children, absolutely positioned descendants it does
// not contain, a cache that forgot a result) is laid out again with its
// ancestors, as MarkDirty does.
//
// anchors says that n places boxes that its parent lays out (InlinePlacer):
// they may move while n's results hold, so its parent is always checked. So
// is that of a replaced element, which measures it by itself (replaced.go).
func (e *Engine) MarkContent(n Node, anchors bool) {
	d := n.LayoutData()
	d.anchors = d.anchors || anchors
	if d.contentDirty {
		return
	}
	d.contentDirty = true
	e.content = append(e.content, n)
}

// contentCost is the most that a check of MarkContent may cost, in results
// of children: a container that needs more (its children for each request in
// its cache) is laid out again for the requests that its ancestors make.
const contentCost = 1024

// settleContent checks the nodes passed to MarkContent and then the
// containers that their new results reach, the deepest first: each of them
// once, when all its children are settled.
func (e *Engine) settleContent() {
	for _, n := range e.content {
		d := n.LayoutData()
		depth := 0
		for p := d.parent; p != nil; p = p.LayoutData().parent {
			depth++
		}
		switch {
		case !d.contentDirty:
		case n.LayoutChildCount() == 0:
			e.settle(n, depth)
		case inlineContainer(n) == nil:
			d.contentDirty, d.anchors = false, false
			e.MarkDirty(n)
		default:
			e.queueCheck(n, depth) // the boxes on its lines go first
		}
	}
	clear(e.content)
	e.content = e.content[:0]
	for depth := len(e.checks) - 1; depth >= 0; depth-- {
		for _, n := range e.checks[depth] {
			e.settle(n, depth)
		}
		clear(e.checks[depth])
		e.checks[depth] = e.checks[depth][:0]
	}
}

// settle checks n, at the given depth, whose content or children's results
// changed, and queues its parent if its own results did.
func (e *Engine) settle(n Node, depth int) {
	d := n.LayoutData()
	own := d.contentDirty
	read := own && (d.anchors || n.LayoutStyle().Replaced)
	d.contentDirty, d.anchors, d.queued = false, false, false
	switch ok := e.checkable(n); {
	case read || own && !ok:
		// Its parent's check measures it again: it reads more than n's
		// results, or they are not known (n forgot one, or was never
		// laid out).
		d.cache.clear()
	case !ok:
		e.markDirty(n)
		return
	case e.sameResults(n):
		return
	}
	if p := d.parent; p != nil { // of the root, computeRoot takes the new layout
		p.LayoutData().childChanged(d, false)
		e.queueCheck(p, depth-1)
	}
}

// queueCheck queues n, at the given depth, to be settled after what is
// deeper.
func (e *Engine) queueCheck(n Node, depth int) {
	d := n.LayoutData()
	if d.queued {
		return
	}
	d.queued = true
	for len(e.checks) <= depth {
		e.checks = append(e.checks, nil)
	}
	e.checks[depth] = append(e.checks[depth], n)
}

// checkable reports whether n's cache can be checked by sameResults: it
// holds its last full layout and every size result computed since it was
// cleared, n's layout does not lay out absolutely positioned or fixed
// descendants that an ancestor contains (that ancestor reads them), and the
// check costs at most contentCost. A grid without the children it keeps the
// state of left the tree after one of them was marked.
func (e *Engine) checkable(n Node) bool {
	d := n.LayoutData()
	c := &d.cache
	return d.hasLast && c.hasFinal && !c.evicted && !c.lent && c.finalKey == makeKey(&d.last) &&
		!c.final.escapes && !c.final.escapesFixed &&
		(d.grid == nil || n.LayoutChildCount() != 0) &&
		(1+bits.OnesCount16(c.used))*(1+n.LayoutChildCount()) <= contentCost
}

// sameResults lays n, which is checkable, out again for every request its
// cache holds and reports whether its parent would read in each result what
// it read in the one cached. The size queries go first and the last full
// layout last, so n's subtree ends laid out as its parent placed it. A size
// query is compared in the axes it was asked for, and the scrollable
// overflow of the full layout by what of it leaves the box
// (overflowContribution).
func (e *Engine) sameResults(n Node) bool {
	d := n.LayoutData()
	c := &d.cache
	old := *c
	last := d.last
	*c = cache{}
	same := true
	for i := range old.entries {
		if !old.has(i) {
			continue
		}
		en := &old.entries[i]
		out := e.layout(n, en.key.request(computeSize))
		switch en.key.axis {
		case axisHorizontal:
			same = same && out.size.w == en.size.w
		case axisVertical:
			same = same && out.size.h == en.size.h
		default:
			same = same && out.size == en.size
		}
		same = same && out.firstBaseline == en.base && out.lastBaseline == en.last
	}
	out := e.layout(n, last)
	of := out.overflow
	if of == old.final.overflow || !same {
		return same && out == old.final
	}
	st, sz := n.LayoutStyle(), size{d.unrounded.Size.W, d.unrounded.Size.H}
	if out.overflow = old.final.overflow; out != old.final ||
		overflowContribution(point{}, sz, of, st, false) != overflowContribution(point{}, sz, old.final.overflow, st, false) {
		return false
	}
	// Its parent, which records it, does not run again.
	d.unrounded.ScrollableOverflow = of.toGfx()
	layoutChanged(n)
	return true
}

// markParentDirty invalidates the ancestors of n, whose results may have
// changed (markDirty).
func (e *Engine) markParentDirty(n Node) {
	d := n.LayoutData()
	if d.parent != nil {
		d.parent.LayoutData().childChanged(d, false)
		e.markDirty(d.parent)
	}
}

// markDirty invalidates n, a container with a child whose results may have
// changed, and its ancestors, up to and including the nearest relayout
// boundary, which is queued for Compute.
func (e *Engine) markDirty(n Node) {
	for {
		d := n.LayoutData()
		cleared := d.cache.clear()
		if d.boundary && d.parent != nil {
			// What its parent uses of it does not change; if it does
			// (its baseline), relayoutBoundaries goes on from here.
			if !d.needLayout {
				d.needLayout = true
				e.pending = append(e.pending, dirtyBoundary{n, d.lastOut.firstBaseline, d.lastOut.lastBaseline})
			}
			return
		}
		// An ancestor that was already dirty has dirty ancestors too.
		if !cleared || d.parent == nil {
			return
		}
		d.parent.LayoutData().childChanged(d, false)
		n = d.parent
	}
}
