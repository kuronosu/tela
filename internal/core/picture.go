package core

import (
	"cmp"
	"image"
	"math"
	"slices"
	"time"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/gfx/raster"
	"github.com/kuronosu/tela/internal/style"
)

// Pictures of what moves (ADR-359): will-change-transform.
//
// A shape or a letter at another scale is another shape to draw: nothing that
// a renderer worked out for the last frame serves for the next, so zooming a
// drawing draws all of it in every frame. A box with will-change-transform
// says that its transform is going to change, and while it does its content is
// drawn into a picture once and the frames draw that, moved and scaled. It is
// soft where it is enlarged, for as long as the movement lasts.
//
// The first frame of a movement makes a picture of what the last one showed,
// at that size: the shapes that the renderer still has. After that a picture
// serves until the view goes out of it, or it is shown much larger (picRules)
// or at less than half of its size. Then the next one is begun: larger than the
// view, at one of a ladder of scales, so that what was worked out for a scale
// serves when it comes back. Pictures are drawn in tiles, some in each frame
// (picBudget), and one takes the place of the last when it has all that the
// view shows. What the last one does not have is shown from the next one, and
// nothing is drawn twice. Only when a frame would need far too much at once
// (picMuch: hundreds of shapes come into view) does it show a part, and the
// rest comes in the next ones, from the middle on.
//
// picSettle after the last change the pictures end, and the frame is that of
// a box without them, bit for bit. For the GPU, whose encoder keeps what it
// works out for each shape at a size, the shapes are first drawn at their
// last place into a picture that nobody sees, some in each frame too, so that
// the last frame finds them made. (The CPU rasterizer keeps next to nothing:
// its last frame is a whole one.) Then nothing is left, no memory and no
// frames.
//
// A change of the content is shown in the frame that has it: the tiles it is
// in are drawn again, with the same limit. When next to nothing is where it
// was, the frame is drawn without pictures and a later one starts anew: the
// app may have changed the content and the transform together, one for the
// other, and then an old picture would be at the wrong place.
//
// Everything else about the box is around its picture: its opacity, filters,
// clips. A box inside one that has a picture is part of its content, whatever
// its own class says. Content with a backdrop filter reads what is behind the
// box and has no picture.
//
// A box keeps two pictures at most, each of picSpare² times the pixels of the
// window that it is in, and all of them together those of two boxes as large as
// the window (picRoom). Boxes over that are drawn as any other.

const (
	// picSettle is how long after the frame of its last change a transform is
	// at rest.
	picSettle = 150 * time.Millisecond
	// picBudget is about how much of a picture a frame draws besides what
	// it needs, in the unit of drawCost.
	picBudget = 12000
	// picMuch is how much of what it needs a frame draws at most, over which
	// it makes do with a part, for up to picLate frames in a row.
	picMuch = 2 * picBudget
	picLate = 12
	// picSpare is the width of a picture in views, and picMost the pixels
	// that no side exceeds (but the view's own).
	picSpare = 1.5
	picMost  = 4096
	// picRoom bounds the boxes that have pictures at a time: the sum of the
	// parts of the window they are in, in windows.
	picRoom = 2
	// picCoord bounds the coordinates of the content.
	picCoord = 1 << 20
)

// picRules are what differs between the renderers. The GPU fills pixels for next
// to nothing; for the CPU they are most of the work, so it makes fewer and
// smaller pictures, which are softer.
type picRules struct {
	// sharp is how much a picture is enlarged before a finer one is made, and
	// soft that while what it shows gets smaller.
	sharp, soft float64
	// spare is the width of a picture in views, picSpare at most.
	spare float64
	// fine: a finer picture is made for the scale to go on growing.
	fine bool
	// fill is what the pixels of a tile cost, in the unit of drawCost.
	fill int
}

var (
	picGPU = picRules{sharp: 1.2, soft: 1.5, spare: picSpare, fine: true}
	picCPU = picRules{sharp: 2, soft: 2, spare: 1.25, fill: 300}
)

func (L *layerState) picRules() *picRules {
	if L.rasGPU {
		return &picGPU
	}
	return &picCPU
}

// boxPicture is what a box with will-change-transform keeps.
type boxPicture struct {
	// x is the transform of the box in the last frame, c with those around
	// it, and scale that of the display; seen says that there was one, and
	// seq which one.
	x, c  gfx.Affine
	scale float32
	seen  bool
	seq   uint64
	// sig is what the content was made of in the last frame, spare a buffer
	// for the next.
	sig, spare []picSig

	// room is how many pixels of the window the box is in, while it has
	// pictures.
	room int
	// moving: the transform changed, in a frame that ended at the time at,
	// and has not come to rest; fresh: that frame is still being drawn. The
	// rest is only for as long.
	moving, fresh bool
	at            time.Duration
	// away: the last change made it smaller.
	away bool
	// flat is the content as one list, in the space inside the transform.
	flat *frame
	// cur is the picture shown and next the one that follows it, which is
	// shown where cur does not reach. atRest: next is for the renderer.
	cur, next *picture
	atRest    bool
	// late counts the frames in a row that lacked some of what they needed.
	late int
	// shown: the last frame showed the pictures.
	shown bool
}

// picSig is a layer of the content: what it draws, and its place or its box's
// style in the layer around it.
type picSig struct {
	dl *gfx.DisplayList
	d  gfx.Point
	cs *style.ComputedStyle
}

// drop gives up the pictures.
func (st *boxPicture) drop() {
	st.cur.release()
	st.next.release()
	st.cur, st.next, st.atRest, st.shown = nil, nil, false, false
}

// end is the end of a movement.
func (st *boxPicture) end() {
	st.drop()
	st.flat, st.moving = nil, false
}

// signature appends what the content of layer l is made of. The style of its
// own box is not in it: its effects are around the picture.
func (t *Tree) signature(l *layer, sig []picSig) []picSig {
	sig = append(sig, picSig{dl: l.dl})
	for _, k := range l.kids {
		if k == nil {
			continue
		}
		at := len(sig)
		sig = t.signature(k, sig)
		switch k.kind {
		case layerChunk:
			sig[at].d = shiftOf(k.parent).Sub(shiftOf(k.space))
		case layerDeferred:
			sig[at].cs = k.box.pcs
		}
	}
	return sig
}

// flatten composes the content of layer l in its own space.
func (t *Tree) flatten(l *layer) *frame {
	L := &t.lay
	comp, compF, cur := L.comp, L.compF, L.compCur
	f := &frame{scale: 1, inst: []instance{{layer: l, dl: l.dl, parent: -1}}}
	L.comp, L.compF, L.compCur = L.builder(), f, 0
	L.flat++
	L.comp.AppendList(l.dl, L.marker)
	f.dl = L.comp.Finish()
	L.free = append(L.free, L.comp)
	L.flat--
	L.comp, L.compF, L.compCur = comp, compF, cur
	compF.uses = append(compF.uses, f.uses...)
	return f
}

// composePicture composes layer l from pictures of its content, if it is a box
// with will-change-transform that moves and can be; it returns false when l is
// to be composed as any other.
func (t *Tree) composePicture(l *layer) bool {
	L := &t.lay
	bx := l.box
	cs := bx.pcs
	if !cs.WillChange || t.pr != nil || L.flat > 0 || L.comp.Hidden() {
		return false
	}
	p := painter{t: t, b: L.comp, scale: float64(t.scale)}
	x := cs.Transform.Matrix(p.rect(bx))
	before := L.comp.CTM()
	st := bx.pic
	if L.ref {
		// The frame composed from scratch shows what the last one did.
		return st != nil && st.shown && t.drawPictures(l, st, before, x)
	}
	if st == nil {
		st = &boxPicture{}
		bx.pic = st
	}
	if st.scale != t.scale {
		st.end()
		st.seen = false
	}
	c := before.Mul(x)
	seen, moved, last := st.seen, st.seen && x != st.x, st.c
	st.x, st.c, st.scale, st.seen, st.seq, st.shown = x, c, t.scale, true, L.paints, false
	st.spare = t.signature(l, st.spare[:0])
	changed := seen && !slices.Equal(st.sig, st.spare)
	st.sig, st.spare = st.spare, st.sig
	if moved {
		if !st.moving {
			L.pics = append(L.pics, st)
		}
		st.moving, st.fresh, st.at, st.atRest = true, true, t.scr.now, false
		if was, is := a64(last).factor(), a64(c).factor(); was != is {
			st.away = is < was
		}
	}
	if !st.moving {
		return false
	}
	rest := t.scr.now >= st.at+picSettle
	if rest && (st.cur == nil || !L.rasGPU) {
		st.end()
		return false
	}

	old := st.flat
	if old == nil || changed {
		st.flat = t.flatten(l)
	}
	s := scale64(float64(t.scale))
	dev := s.mul(a64(c)) // from the content to the pixels of the window
	if _, ok := dev.inv(); !ok || st.flat.dl.NumBackdrops() > 0 {
		st.drop()
		return false
	}
	view, content := t.picView(L.comp), rect64(st.flat.dl.Bounds())
	first := st.cur == nil
	if first {
		was := s.mul(a64(last))
		if _, ok := was.inv(); !ok || !moved || changed && old == nil {
			return false // nothing to go on from
		}
		r := irect64(view).intersect(was.box(content).grow(1, 1)).outer()
		if r.Empty() || !t.pictureRoom(st, view) {
			return false
		}
		st.cur = L.newPicture(st.flat.dl, was, t.scale, r, r)
	}
	if changed && old != nil {
		rects, kept := t.picChanges(old, st.flat)
		shows := st.cur.rect
		if !first {
			shows = st.cur.shows(dev, view)
		}
		if part, all := st.cur.touched(rects, shows); kept < 1./8 && 2*part >= all {
			st.drop()
			if rest {
				st.end()
			}
			return false
		}
		for _, p := range []*picture{st.cur, st.next} {
			if p != nil {
				p.renew(st.flat.dl, rects)
			}
		}
	}

	need := irect64(view).intersect(dev.box(content))
	if st.atRest = rest && (st.atRest || st.cur.covers(dev, need)); st.atRest {
		if st.next == nil || st.next.m != dev {
			st.next.release()
			r := irect64(view).intersect(dev.box(content).grow(1, 1)).outer()
			st.next = L.newPicture(st.flat.dl, dev, t.scale, r, r)
			if st.next.todo(r) <= picBudget {
				st.next.left = 0 // the last frame can do it all
			}
		}
		if st.next.left == 0 {
			st.end()
			return false
		}
	} else {
		st.plan(L, dev, view, content, need)
	}
	budget := picBudget
	if st.atRest {
		budget = picMuch // nothing moves
	}
	if first {
		// The renderer still has all of it from the last frame.
		st.cur.draw(L, math.MaxInt, st.cur.rect)
	}
	// What is seen: from the picture, and from the next one around it.
	must := []part{{st.cur, st.cur.shows(dev, view)}}
	if !st.atRest && st.next != nil && !st.cur.covers(dev, need) {
		for _, r := range ring(need.outer(), st.cur.on(dev)) {
			must = append(must, part{st.next, st.next.shows(dev, r)})
		}
	}
	all := 0
	for _, m := range must {
		all += m.p.todo(m.r)
	}
	if all <= picMuch || st.late >= picLate {
		for _, m := range must {
			budget -= m.p.draw(L, math.MaxInt, m.r)
		}
		st.late = 0
	} else {
		budget = picMuch
		for _, m := range slices.Backward(must) {
			budget -= m.p.draw(L, budget, m.r)
		}
		st.late++
	}
	if !first {
		for _, p := range []*picture{st.cur, st.next} {
			if p != nil {
				budget -= p.draw(L, budget, p.rect)
			}
		}
	}
	if p := st.next; p != nil && !st.atRest && p.covers(dev, need) && !p.lacks(p.shows(dev, need.outer())) {
		st.cur.release()
		st.cur, st.next = p, nil
	}
	for _, p := range []*picture{st.cur, st.next} {
		if p == nil {
			continue
		}
		if p.left > 0 || st.atRest {
			L.picWork = true
		}
		if p.img != nil {
			L.compF.pics = append(L.compF.pics, p.img)
		}
	}
	st.shown = t.drawPictures(l, st, before, x)
	return st.shown
}

// pictureRoom reports whether st, seen in the pixels view of the window, may
// have pictures besides those of the other boxes.
func (t *Tree) pictureRoom(st *boxPicture, view image.Rectangle) bool {
	st.room = view.Dx() * view.Dy()
	sum := 0
	for _, o := range t.lay.pics {
		if o == st || o.cur != nil {
			sum += o.room
		}
	}
	s := float64(t.scale)
	return float64(sum) <= picRoom*math.Ceil(float64(t.viewport.W)*s)*math.Ceil(float64(t.viewport.H)*s)
}

// picView returns the pixels of the window that show what is composed now.
func (t *Tree) picView(b *gfx.Builder) image.Rectangle {
	return scale64(float64(t.scale)).box(rect64(b.Clip().Intersect(gfx.Rect{X1: t.viewport.W, Y1: t.viewport.H}))).outer()
}

// plan begins the next picture when the one shown is not good enough. dev
// takes the content to the window's pixels, of which view shows it and need is
// where it is.
func (st *boxPicture) plan(L *layerState, dev aff64, view image.Rectangle, content, need box64) {
	if need.empty() {
		return
	}
	has := st.cur.covers(dev, need)
	if p := st.next; p != nil {
		r := dev.over(p.m).factor()
		if p.covers(dev, need) && r > .4 && r < 2.5 {
			return // it goes on
		}
		if has || !p.covers(dev, need) && p.left == len(p.tiles) {
			p.release()
		} else {
			// It has more of what is seen than the older one, once it has
			// what that one shows.
			p.draw(L, math.MaxInt, p.shows(dev, st.cur.on(dev)))
			st.cur.release()
			st.cur, has = p, p.covers(dev, need)
		}
		st.next = nil
	}
	q := dev.over(st.cur.m)
	r := q.factor()
	rules := L.picRules()
	sharp := rules.sharp
	if st.away {
		sharp = rules.soft
	}
	if has && r <= sharp && r >= .5 {
		return
	}
	m := st.cur.m
	if math.Abs(r-1) > 1e-4 || !q.upright() {
		f := dev.factor()
		n := math.Round(2 * math.Log2(f))
		switch {
		case has && r > 1 && rules.fine:
			n = math.Ceil(2 * math.Log2(f)) // it is going to be enlarged
		case !has && r < 1:
			n-- // the view is going away: a coarser one has more
		}
		if m = scale64(math.Exp2(n / 2)); dev.upright() {
			// On whole pixels, where the shapes at a scale come back to.
			m = scale64(math.Exp2(n/2) / f).mul(dev)
			m[4], m[5] = math.Round(m[4]), math.Round(m[5])
		}
	}
	v := m.over(dev).box(irect64(view))
	side := func(view int, v float64) float64 { return max(min(rules.spare*float64(view), picMost)-v, 0) / 2 }
	rect := v.grow(side(view.Dx(), v.x1-v.x0), side(view.Dy(), v.y1-v.y0)).intersect(m.box(content).grow(1, 1)).outer()
	if !rect.Empty() && rect.Dx() <= 2*picMost && rect.Dy() <= 2*picMost {
		st.next = L.newPicture(st.flat.dl, m, st.scale, rect, v.outer())
	}
}

// drawPictures composes layer l from its pictures, in the space of before,
// where the transform of its box is x. It returns false when they do not have
// all that is seen.
func (t *Tree) drawPictures(l *layer, st *boxPicture, before, x gfx.Affine) bool {
	b := t.lay.comp
	s := scale64(float64(t.scale))
	out := s.mul(a64(before))
	dev := out.mul(a64(x))
	need := irect64(t.picView(b)).intersect(dev.box(rect64(st.flat.dl.Bounds())))
	// The parts of the window that each picture shows; none when the first
	// has everything.
	var parts []part
	if !st.cur.covers(dev, need) {
		in := st.cur.on(dev).Intersect(need.outer())
		if st.next == nil || !st.next.covers(dev, need) || !out.upright() {
			return false
		}
		if !in.Empty() {
			parts = append(parts, part{st.cur, in})
		}
		for _, r := range ring(need.outer(), in) {
			parts = append(parts, part{st.next, r})
		}
	}
	p := painter{t: t, b: b, scale: float64(t.scale)}
	pops := p.pushEffects(l.box)
	inside := a64(before)
	if pops&^pushedTransform != 0 {
		inside = inside.mul(a64(x)) // the effects are in the space of the box
	} else {
		p.popEffects(pops)
		pops = 0
	}
	root, ok := inside.inv()
	if !ok {
		p.popEffects(pops)
		return false
	}
	draw := func(p *picture) {
		if p.img == nil {
			return // nothing of it is drawn yet (picMuch)
		}
		// From the pixels of the picture, in one step: they are far from the
		// origin of the content, more than float32 has room for.
		m := root.mul(a64(before)).mul(a64(x)).over(p.m).mul(move64(float64(p.rect.Min.X), float64(p.rect.Min.Y)))
		r := gfx.Rect{X1: float32(p.rect.Dx()), Y1: float32(p.rect.Dy())}
		b.PushTransform(m.f32())
		b.DrawImage(p.img, r, r, gfx.SampleLinear)
		b.PopTransform()
	}
	if parts == nil {
		draw(st.cur)
	}
	window := s.mul(inside)
	for _, q := range parts {
		c := scale64(1).over(window).box(irect64(q.r))
		b.PushClipRect(gfx.Rect{X0: float32(c.x0), Y0: float32(c.y0), X1: float32(c.x1), Y1: float32(c.y1)})
		draw(q.p)
		b.PopClip()
	}
	p.popEffects(pops)
	return true
}

// part is a rectangle of a picture, or of the window that it shows.
type part struct {
	p *picture
	r image.Rectangle
}

// ring returns what of out is not in in, a rectangle in it.
func ring(out, in image.Rectangle) []image.Rectangle {
	if in = in.Intersect(out); in.Empty() {
		if out.Empty() {
			return nil
		}
		return []image.Rectangle{out}
	}
	return slices.DeleteFunc([]image.Rectangle{
		{Min: out.Min, Max: image.Pt(out.Max.X, in.Min.Y)},
		{Min: image.Pt(out.Min.X, in.Min.Y), Max: image.Pt(in.Min.X, in.Max.Y)},
		{Min: image.Pt(in.Max.X, in.Min.Y), Max: image.Pt(out.Max.X, in.Max.Y)},
		{Min: image.Pt(out.Min.X, in.Max.Y), Max: out.Max},
	}, func(r image.Rectangle) bool { return r.Dx() <= 0 || r.Dy() <= 0 })
}

// endPictures ends the movements of boxes that the frame does not have.
func (t *Tree) endPictures() {
	L := &t.lay
	L.pics = slices.DeleteFunc(L.pics, func(st *boxPicture) bool {
		if st.seq != L.paints {
			st.end()
			st.seen = false
		}
		return !st.moving
	})
}

// dropPictures gives up the memory of the pictures, when the window is not
// drawn while they wait for their last frame: that one is drawn without them.
func (t *Tree) dropPictures() {
	if !t.hasPictures() {
		return
	}
	for _, st := range t.lay.pics {
		st.drop()
	}
	t.requestRepaint()
}

// hasPictures reports whether a box has a picture.
func (t *Tree) hasPictures() bool {
	return slices.ContainsFunc(t.lay.pics, func(st *boxPicture) bool { return st.cur != nil })
}

// PictureDeadline returns when the next box with will-change-transform that
// moved comes to rest, and its sharp frame is due.
func (t *Tree) PictureDeadline() (at time.Duration, ok bool) {
	for _, st := range t.lay.pics {
		if st.atRest {
			continue // its frames ask for one another
		}
		if d := st.at + picSettle; !ok || d < at {
			at, ok = d, true
		}
	}
	return at, ok
}

// picturesShown tells the boxes that moved in the frame just drawn when it
// ended: the wait for their rest starts there. Counted from its start, a frame
// longer than the wait would be the last of every movement, and on a slow
// machine each frame would begin anew.
func (t *Tree) picturesShown(now time.Duration) {
	for _, st := range t.lay.pics {
		if st.fresh {
			st.fresh, st.at = false, max(st.at, now)
		}
	}
}

// tickPictures asks for the frame after the movements that came to rest.
func (t *Tree) tickPictures(now time.Duration) {
	t.lay.pics = slices.DeleteFunc(t.lay.pics, func(st *boxPicture) bool {
		if st.atRest || now < st.at+picSettle {
			return false
		}
		if st.cur == nil { // the last frame was drawn without
			st.end()
			return true
		}
		t.requestRepaint()
		return false
	})
}

// A picture is one of the content of a box, or the beginning of one.
type picture struct {
	surf *raster.PictureSurface
	// m takes the content to the pixels of the picture, of which rect are
	// kept; list draws them, as a window of the display scale.
	m     aff64
	rect  image.Rectangle
	scale float32
	list  *gfx.DisplayList
	// tiles are what is drawn; left of them are stale, to be drawn in order.
	tiles []raster.PictureTile
	stale []bool
	order []int
	left  int
	img   *gfx.Image // of the tiles; nil before the first
	// Tile i has the commands in[off[i]:off[i+1]] of list. cost is what each
	// command costs the first time, until it is made; -1 before anyone asked.
	in, off []int32
	cost    []int
	// fill is what each tile costs besides.
	fill int
}

// newPicture returns a picture without tiles yet of the content flat; they are
// drawn from the middle of view on.
func (L *layerState) newPicture(flat *gfx.DisplayList, m aff64, scale float32, rect, view image.Rectangle) *picture {
	cols, rows := raster.PictureGrid(rect.Size())
	n := cols * rows
	p := &picture{surf: raster.NewPictureSurface(), m: m, rect: rect, scale: scale,
		tiles: make([]raster.PictureTile, n), stale: make([]bool, n), order: make([]int, n), left: n, fill: L.picRules().fill}
	far := make([]int, n)
	mid := view.Min.Add(view.Max)
	for i := range n {
		r := raster.PictureTileRect(rect, i)
		d := r.Min.Add(r.Max).Sub(mid)
		p.stale[i], p.order[i], far[i] = true, i, max(d.X, -d.X, d.Y, -d.Y)/(2*raster.PictureTileSize)
	}
	slices.SortStableFunc(p.order, func(a, b int) int { return cmp.Compare(far[a], far[b]) })
	p.take(flat)
	return p
}

func (p *picture) release() {
	if p != nil {
		p.surf.Release()
	}
}

// take makes flat what the tiles are drawn from.
func (p *picture) take(flat *gfx.DisplayList) {
	b := gfx.NewBuilder()
	b.PushTransform(scale64(1 / float64(p.scale)).mul(p.m).f32())
	b.AppendList(flat, nil)
	b.PopTransform()
	p.list = b.Finish()
	// Which commands each tile has: how many first, then which.
	s := scale64(float64(p.scale))
	n := make([]int32, len(p.tiles)+1)
	p.cost = make([]int, p.list.Len())
	where := func(i int) image.Rectangle { return s.box(rect64(p.list.BoundsAt(i))).outer() }
	for i := range p.cost {
		if draws(p.list.At(i)) {
			p.cost[i] = -1
			p.each(where(i), func(k int) { n[k+1]++ })
		}
	}
	for k := range p.tiles {
		n[k+1] += n[k]
	}
	p.off, p.in = n, make([]int32, n[len(p.tiles)])
	next := slices.Clone(n)
	for i, c := range p.cost {
		if c != 0 {
			p.each(where(i), func(k int) { p.in[next[k]] = int32(i); next[k]++ })
		}
	}
	for k := range p.tiles {
		if !p.stale[k] {
			p.tiles[k].List = p.list // which draws the same
			p.price(k, p.cost, true)
		}
	}
	if p.img != nil {
		p.show()
	}
}

// draws reports whether a command draws something.
func draws(c gfx.Command) bool {
	switch c.(type) {
	case gfx.FillRect, gfx.FillRRect, gfx.DrawImage, gfx.DrawShadow, gfx.DrawGlyphRun, gfx.FillPath, gfx.StrokePath:
		return true
	}
	return false
}

// drawCost returns about how long a command, which is in the pixels r, takes to
// draw at a new size, in halves of a microsecond of the GPU's encoder in a
// browser: most of it goes into the outline of a shape, along its pixels.
func drawCost(c gfx.Command, r image.Rectangle) int {
	switch c := c.(type) {
	case gfx.FillRect, gfx.FillRRect, gfx.DrawImage:
		return 10
	case gfx.DrawShadow:
		return 50
	case gfx.DrawGlyphRun:
		return 10 + 20*len(c.Glyphs)
	case gfx.FillPath:
		return 40 + 4*len(c.Path.Points()) + outline(c.Path, r)/2
	case gfx.StrokePath:
		n := outline(c.Path, r)
		if len(c.Style.Dashes) > 0 {
			n *= 5
		}
		return 180 + 2*len(c.Path.Points()) + n
	}
	return 0
}

// outline returns about how many pixels long a path in r is.
func outline(path gfx.Path, r image.Rectangle) int {
	long, b := 0., path.ControlBounds()
	pts := path.Points()
	for i := 1; i < len(pts); i++ {
		d := pts[i].Sub(pts[i-1])
		long += math.Hypot(float64(d.X), float64(d.Y))
	}
	if size := float64(b.Width()) + float64(b.Height()); size > 0 {
		return int(min(long*float64(r.Dx()+r.Dy())/size, 1e6))
	}
	return 0
}

// price returns what tile i costs, when the commands made cost nothing more:
// those with a cost of 0. With pay, its own are from now on.
func (p *picture) price(i int, cost []int, pay bool) int {
	sum := p.fill
	for _, c := range p.in[p.off[i]:p.off[i+1]] {
		if cost[c] < 0 {
			cost[c] = drawCost(p.list.At(int(c)), scale64(float64(p.scale)).box(rect64(p.list.BoundsAt(int(c)))).outer())
		}
		sum += 5 + cost[c]
		if pay {
			cost[c] = 0
		}
	}
	return sum
}

// todo returns the cost of the stale tiles of r.
func (p *picture) todo(r image.Rectangle) int {
	sum, cost := 0, slices.Clone(p.cost)
	p.each(r, func(i int) {
		if p.stale[i] {
			sum += p.price(i, cost, true)
		}
	})
	return sum
}

// cells returns the columns and rows of the tiles that pixels of the picture
// are in.
func (p *picture) cells(r image.Rectangle) image.Rectangle {
	const n = raster.PictureTileSize
	if r = r.Intersect(p.rect).Sub(p.rect.Min); r.Empty() {
		return image.Rectangle{}
	}
	return image.Rect(r.Min.X/n, r.Min.Y/n, (r.Max.X+n-1)/n, (r.Max.Y+n-1)/n)
}

// each calls f for the tiles that pixels of the picture are in.
func (p *picture) each(r image.Rectangle, f func(i int)) {
	cols, _ := raster.PictureGrid(p.rect.Size())
	c := p.cells(r)
	for y := c.Min.Y; y < c.Max.Y; y++ {
		for x := c.Min.X; x < c.Max.X; x++ {
			f(y*cols + x)
		}
	}
}

// draw draws the stale tiles of r while there is budget, one at least if there
// is any, and returns their cost.
func (p *picture) draw(L *layerState, budget int, r image.Rectangle) int {
	if p.left == 0 || budget <= 0 {
		return 0
	}
	spent, n, cells := 0, p.left, p.cells(r)
	cols, _ := raster.PictureGrid(p.rect.Size())
	for _, i := range p.order {
		if !p.stale[i] || !image.Pt(i%cols, i/cols).In(cells) {
			continue
		}
		if p.left < n && spent+p.price(i, p.cost, false) > budget {
			break
		}
		L.picVer++
		p.tiles[i] = raster.PictureTile{List: p.list, Ver: L.picVer}
		p.stale[i] = false
		p.left--
		spent += p.price(i, p.cost, true)
	}
	if p.left < n {
		p.show()
	}
	return spent
}

func (p *picture) show() {
	p.img = raster.NewPictureImage(&raster.Picture{Surface: p.surf, Scale: p.scale, Rect: p.rect, Tiles: slices.Clone(p.tiles)})
}

// shows returns the pixels of the picture that the pixels view of the window
// read, when dev takes the content there.
func (p *picture) shows(dev aff64, view image.Rectangle) image.Rectangle {
	return p.m.over(dev).box(irect64(view)).grow(1, 1).outer()
}

// on returns the pixels of the window that the picture has all of: none when it
// is turned there.
func (p *picture) on(dev aff64) image.Rectangle {
	if q := dev.over(p.m); q.upright() {
		return q.box(irect64(p.rect)).inner()
	}
	return image.Rectangle{}
}

// covers reports whether the picture has all that need of the window shows.
func (p *picture) covers(dev aff64, need box64) bool {
	if need.empty() {
		return true
	}
	const eps = .01
	n, r := p.m.over(dev).box(need), irect64(p.rect)
	return n.x0 >= r.x0-eps && n.y0 >= r.y0-eps && n.x1 <= r.x1+eps && n.y1 <= r.y1+eps
}

// lacks reports whether a tile of r is stale.
func (p *picture) lacks(r image.Rectangle) bool {
	lacks := false
	p.each(r, func(i int) { lacks = lacks || p.stale[i] })
	return lacks
}

// at returns the pixels of the picture that a rectangle of the content is in.
func (p *picture) at(r image.Rectangle) image.Rectangle {
	return p.m.box(irect64(r)).grow(2, 2).outer()
}

// renew makes the picture one of flat, which is not what it was in rects.
func (p *picture) renew(flat *gfx.DisplayList, rects []image.Rectangle) {
	// First, so that take does not count the new shapes there as drawn.
	p.touch(rects)
	p.take(flat)
}

// touch makes the tiles stale that rects of the content are in.
func (p *picture) touch(rects []image.Rectangle) {
	for _, r := range rects {
		p.each(p.at(r), func(i int) {
			if !p.stale[i] {
				p.stale[i] = true
				p.left++
			}
		})
	}
}

// touched returns how much is in the tiles of shows that rects of the content
// are in, and in all those of shows.
func (p *picture) touched(rects []image.Rectangle, shows image.Rectangle) (part, all int) {
	in := make([]bool, len(p.tiles))
	for _, r := range rects {
		p.each(p.at(r), func(i int) { in[i] = true })
	}
	p.each(shows, func(i int) {
		n := 1 + int(p.off[i+1]-p.off[i])
		all += n
		if in[i] {
			part += n
		}
	})
	return part, all
}

// picChanges returns where the content b is not a, in its own space, and which
// share of what it draws was in a at the same place.
func (t *Tree) picChanges(a, b *frame) (rects []image.Rectangle, kept float64) {
	s := &t.lay.picDmg
	s.finish = func(d *damager, shifts []Shift) Damage {
		n, all := 0, 0
		for k, j := range s.seqB {
			if draws(b.dl.At(j)) {
				all++
				if s.matchedB[k] {
					n++
				}
			}
		}
		kept = float64(n) / float64(max(all, 1))
		for _, sh := range shifts {
			d.rects = append(d.rects, sh.Rect) // a picture moves no pixels
		}
		return Damage{Rects: d.rects}
	}
	return frameDamage(a, b, image.Rect(-picCoord, -picCoord, picCoord, picCoord), s).Rects, kept
}

// aff64 is a gfx.Affine in float64: a drawing that is zoomed is far from its
// origin.
type aff64 [6]float64

func a64(m gfx.Affine) aff64 {
	return aff64{float64(m[0]), float64(m[1]), float64(m[2]), float64(m[3]), float64(m[4]), float64(m[5])}
}

func scale64(s float64) aff64 { return aff64{s, 0, 0, s} }

func move64(x, y float64) aff64 { return aff64{1, 0, 0, 1, x, y} }

func (a aff64) f32() gfx.Affine {
	return gfx.Affine{float32(a[0]), float32(a[1]), float32(a[2]), float32(a[3]), float32(a[4]), float32(a[5])}
}

func (a aff64) mul(b aff64) aff64 {
	return aff64{
		a[0]*b[0] + a[2]*b[1], a[1]*b[0] + a[3]*b[1],
		a[0]*b[2] + a[2]*b[3], a[1]*b[2] + a[3]*b[3],
		a[0]*b[4] + a[2]*b[5] + a[4], a[1]*b[4] + a[3]*b[5] + a[5],
	}
}

func (a aff64) inv() (aff64, bool) {
	d := a[0]*a[3] - a[1]*a[2]
	if d == 0 || math.IsNaN(d) || math.IsInf(d, 0) {
		return aff64{}, false
	}
	i := aff64{a[3] / d, -a[1] / d, -a[2] / d, a[0] / d}
	i[4], i[5] = -(i[0]*a[4] + i[2]*a[5]), -(i[1]*a[4] + i[3]*a[5])
	return i, true
}

// over returns what takes the space that b leads to into the one of a.
func (a aff64) over(b aff64) aff64 {
	i, _ := b.inv()
	return a.mul(i)
}

// factor returns how much a enlarges.
func (a aff64) factor() float64 { return math.Sqrt(math.Abs(a[0]*a[3] - a[1]*a[2])) }

// upright reports whether a only scales and moves, without a mirror.
func (a aff64) upright() bool { return a[1] == 0 && a[2] == 0 && a[0] > 0 && a[3] > 0 }

// box returns the bounds of r under a.
func (a aff64) box(r box64) box64 {
	o := box64{math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)}
	for _, p := range [4][2]float64{{r.x0, r.y0}, {r.x1, r.y0}, {r.x1, r.y1}, {r.x0, r.y1}} {
		x, y := a[0]*p[0]+a[2]*p[1]+a[4], a[1]*p[0]+a[3]*p[1]+a[5]
		o.x0, o.y0, o.x1, o.y1 = min(o.x0, x), min(o.y0, y), max(o.x1, x), max(o.y1, y)
	}
	return o
}

// box64 is a rectangle in float64.
type box64 struct{ x0, y0, x1, y1 float64 }

func rect64(r gfx.Rect) box64 {
	return box64{float64(r.X0), float64(r.Y0), float64(r.X1), float64(r.Y1)}
}

func irect64(r image.Rectangle) box64 {
	return box64{float64(r.Min.X), float64(r.Min.Y), float64(r.Max.X), float64(r.Max.Y)}
}

func (a box64) empty() bool { return !(a.x0 < a.x1 && a.y0 < a.y1) }

func (a box64) grow(x, y float64) box64 { return box64{a.x0 - x, a.y0 - y, a.x1 + x, a.y1 + y} }

func (a box64) intersect(b box64) box64 {
	return box64{max(a.x0, b.x0), max(a.y0, b.y0), min(a.x1, b.x1), min(a.y1, b.y1)}
}

// outer returns the pixels that a touches, inner those that it has whole, but
// for what float64 leaves out.
func (a box64) outer() image.Rectangle {
	return pixels(math.Floor(a.x0), math.Floor(a.y0), math.Ceil(a.x1), math.Ceil(a.y1))
}

func (a box64) inner() image.Rectangle {
	const eps = 1. / 256
	return pixels(math.Ceil(a.x0-eps), math.Ceil(a.y0-eps), math.Floor(a.x1+eps), math.Floor(a.y1+eps))
}

func pixels(x0, y0, x1, y1 float64) image.Rectangle {
	if !(x0 < x1 && y0 < y1) {
		return image.Rectangle{}
	}
	c := func(v float64) int { return int(min(max(v, -picCoord), picCoord)) }
	return image.Rectangle{Min: image.Pt(c(x0), c(y0)), Max: image.Pt(c(x1), c(y1))}
}
