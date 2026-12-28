package core

import (
	"image"
	"math"
	"slices"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/gfx/raster"
)

// Damage between two frames (layer.go).
//
// # Matching
//
// The commands of the old frame A and the new frame B are matched in
// order (a common prefix and suffix, then a greedy search for the nearest
// equal pair after each difference): two commands match when they have
// equal values (gfx.Equal) and, for draw commands, equal bounds (the
// bounds of a push or a pop are those of its block, which follow its
// content; the content is matched on its own). A pixel that no unmatched
// command can touch has the same value in both frames: the draw commands
// whose bounds contain it are matched one to one, in the same order, and
// so are the pushes around them (a push's bounds contain its block, so an
// unmatched one, or one whose pop is not matched with it, would damage the
// pixel); they nest the same way and paint the same thing in the same
// state, and a block whose content does not touch the pixel leaves it alone
// (a group composites transparent pixels
// there; one whose operator changes the pixel all the same,
// gfx.BlendMode.Unbounded, has the bounds of its clip, which differ only
// where an unmatched push around it does). The damage is therefore the device bounds of
// the unmatched commands of both frames, with three corrections for what
// reads pixels away from where it writes:
//
//   - inside a layer with filters, a command reaches as far as the
//     filters' reach (gfx.DisplayList.LayerReach of every enclosing layer);
//   - a backdrop filter reads the pixels under its whole shape painted
//     before it: when they meet the damage of what is painted before it,
//     its output within its reach is damaged too (until nothing changes);
//     the damage of its element's content, painted after it, is not
//     grown (ADR-200); the damage that a later opaque cover hides is
//     dropped first (occlude.go, ADR-275);
//   - rasterizing a damage rectangle as a region renders, on a scratch
//     image, the pixels that the backdrop filters reaching it read
//     (raster.BackdropRegion), so that its pixels are those of a full
//     rasterization, except for the filters whose output is in the
//     framebuffer's cache of filtered backdrops (raster.BackdropCache,
//     carried from frame to frame for the filters whose input did not
//     change); the cost of the fallback below counts them.
//
// # Scrolling
//
// When the offset of a scroll container changed by whole device pixels,
// the commands of its chunks (a unit: a run of consecutive commands of
// chunks of its scroll space) moved together by that amount Δ. Δ is the
// difference of the device positions the rasterizer gives the unit in the
// two frames (origin), composing the enclosing translations and the
// chunks' attachments with raster.GridMul: at a fractional scale a
// whole-pixel offset is only approximately a float32 logical value, and
// the rasterizer places such translations on the device pixel grid, so
// the shift is exact there too (ADR-075). If
//
//   - the unit is inside clips and integer translations only (no opacity
//     group, filter or other transform), the same in both frames, and R,
//     the device pixels that these clips cover fully, is not empty;
//   - everything painted before the unit that touches R is a solid fill
//     covering R, the same in both frames (the backdrop is uniform), or is
//     painted from an earlier run of the space on that is in one frame only
//     (a box that left the view, or came into it), which is damaged like
//     what is painted between two runs (below);
//
// then the pixels of R are shifted by Δ instead of rasterized, and the
// commands of the unit are matched by their values, their bounds in their
// own lists and, where the shift keeps pixels, their bounds on screen moved
// by Δ (moved). The damage then also holds: the pixels
// of R whose source is outside R (the exposed strips); the unit's pixels
// outside R (anti-aliased clip edges, rounded corners); the old commands
// of the unit that are unmatched, moved by Δ; everything painted after the
// unit that touches R (scrollbars, fixed and hoisted boxes), at both its
// old position moved by Δ and its new one; the backdrop filters after the
// unit that read R; and every command of the unit whose pixels are not
// provably the same under a whole-pixel translation: images, gradients,
// backdrop filters, glyphs drawn without the glyph cache, transforms other
// than integer translations (the rasterizer maps their pixels back through
// a float inverse). Shifts of different scroll containers never overlap.
//
// The later runs of the same space under the same pushes (the hoisted
// boxes of the container: positioned day cells, painted after its content)
// form a group with the unit and shift with it; what is painted between two
// runs of a group that touches R (a box from elsewhere between them by its
// z-index, classic scrollbars) is damaged like what is painted after the
// group (the overlay scrollbars of the container, barorder.go), at both
// positions (ADR-161).
//
// # Fallbacks
//
// A full rasterization when rasterizing the damage costs most of a full
// one (damagebase.go counts what each rectangle reads, and less for one
// rendered from a base). When more than matchLookahead commands differ in
// a row, the matching resumes at the next equal draw command (anchor); if
// there is none, the rest of the middle is damaged command by command.

// matchLookahead bounds the search for the next matching pair.
const matchLookahead = 48

// fullFraction is the share of the frame above which the damage becomes a
// full rasterization.
const fullFraction = 0.7

// maxDamageRects bounds the number of rasterized rectangles: beyond it,
// rectangles are merged.
const maxDamageRects = 48

// unit is a run of commands of chunks of one scroll space in a frame.
type unit struct {
	chunkID    // of its first chunk: what identifies the run in the other frame
	start, end int
	// from is, for the first unit of a group, the start of the first run
	// of its space under the same pushes: the runs from there to start
	// have no pair (boxes that came into view or left it).
	from int
	// ok reports a valid shift; id numbers it among the valid ones, and
	// group is the id of the first unit of its group (findUnits).
	ok    bool
	id    int
	group int
	dx    int // device shift
	dy    int
	r     image.Rectangle
	enc   []int // the pushes open at start
}

// damager computes the damage between two frames.
type damager struct {
	a, b   *frame
	scale  float64
	bounds image.Rectangle
	// Per command of each frame: the valid unit it is in (-1: none), and
	// the enclosing filters' reach in device pixels.
	unitA, unitB   []int32
	reachA, reachB []int
	// Per push and pop of each frame: the first valid unit inside its
	// block (-1: none), so that the pushes around the chunks of hoisted
	// boxes, all equal, match those around the same box (blockUnits).
	blockA, blockB []int32
	// The valid units: old and new runs.
	ua, ub []unit
	rects  []image.Rectangle
	// rpos is, for each rectangle of rects, where in the new frame's list
	// the pixels it damages start to differ, in half steps: 2j for new
	// command j, 2j-1 for an old command that lies between the new
	// commands j-1 and j, and -1 for what may differ from the start (the
	// damage of shifts). A backdrop filter at new command i reads pixels
	// that differ only where the rectangles with rpos < 2i are: what is
	// painted after it, its content above all, does not change what it
	// reads. pos is the position add records.
	rpos []int
	pos  int
	// rkind is the kind of each rectangle of rects (rectNew...), kind the
	// kind add records.
	rkind []uint8
	kind  uint8
	// scratch holds the buffers reused between frames.
	scratch *damageScratch
}

// damageScratch holds buffers that frameDamage reuses from frame to frame
// (layerState.dmg), so that a scroll frame allocates none for them.
type damageScratch struct {
	// seen is origin's set of chunk instances already looked at.
	seen map[uint32]bool
	// The per-command buffers of the damager (reaches, findUnits,
	// blockUnits, sequence, run's matched commands), resliced to each
	// frame's length; open is the stack of reaches and blockUnits.
	reachA, reachB               []int
	unitA, unitB, blockA, blockB []int32
	seqA, seqB, open             []int
	matchedA, matchedB           []bool
	// findUnits' scroll spaces: those of each frame's chunks with their
	// offsets, the candidates (the spaces that moved) and their order.
	// They are emptied after each use, so they keep no scroller alive.
	spacesA, spacesB map[*scroller]gfx.Point
	cand             map[*scroller]bool
	order            []*scroller
	// findUnits' runs of each frame, by command the instance of the chunk
	// they are in, and the indices that unit.enc has; and the valid units.
	// The units are cleared after each use too.
	runsA, runsB, ua, ub []unit
	top                  []int32
	enc                  []int
	// pairB is the old partner of each new command, pairA the new partner
	// of each old one (run).
	pairB, pairA []int
	// carry is, for each backdrop filter of the new frame, the backdrop
	// filter of the old frame (its index among the old frame's backdrop
	// filters) whose input is the same pixels, or -1. bdc, when not nil, is the cache of filtered
	// backdrops of the framebuffer this damage is rasterized into: it is
	// carried to the new frame (raster.BackdropCache.Retain), and its hits
	// count in the cost of the damage.
	carry, carryBuf []int
	bdc             *raster.BackdropCache
	// patch is, for each backdrop filter of the new frame, the backdrop
	// filter of the old frame it is (an equal command with equal bounds,
	// under equal pushes, outside the shifted units and every layer with
	// filters) when its input changed only inside damaged rectangles
	// painted before it, or -1: its output differs from the old one only
	// inside the frame's damage (backdropClosure adds it), so a cache that
	// holds the old output whole is brought up to date by the frame's own
	// renders (the GPU path's, gpu.BackdropCache.Retain).
	patch, patchBuf []int
	// anchors indexes the new commands of the middle by their bounds for
	// anchor, once the frame's matching needs it (anchored).
	anchors  map[gfx.Rect][]int
	anchored bool
	// snaps are the snapshots of the old frame (damagebase.go), and devA
	// and devB the device bounds of the commands of the frames, computed
	// when a base is checked.
	snaps      []snapEntry
	devA, devB []image.Rectangle
	// canvas is the color the framebuffer is cleared to, and opaque
	// whether the images seen are opaque (occlude.go).
	canvas gfx.Color
	opaque map[uint64]bool
	// finish, when set, takes the place of damager.finish: the GPU path's
	// (gpuframe.go), whose renderer has neither bases nor a cache of
	// filtered backdrops, and pays for the pixels it reads back.
	finish func(d *damager, shifts []Shift) Damage
}

// resized returns buf with length n, reallocated when it is too short;
// its elements are unspecified.
func resized[T any](buf []T, n int) []T {
	if cap(buf) < n {
		return make([]T, n)
	}
	return buf[:n]
}

// frameDamage returns how to bring the pixels of frame a to frame b in a
// framebuffer of the given bounds. s holds reused buffers (nil: new ones).
func frameDamage(a, b *frame, bounds image.Rectangle, s *damageScratch) Damage {
	if s == nil {
		s = new(damageScratch)
	}
	d := damager{a: a, b: b, scale: float64(b.scale), bounds: bounds, ua: s.ua[:0], ub: s.ub[:0], scratch: s}
	s.carry, s.patch, s.anchored = nil, nil, false
	s.devA, s.devB = s.devA[:0], s.devB[:0]
	dm := d.run()
	clear(d.ua)
	clear(d.ub)
	s.ua, s.ub = d.ua, d.ub
	return dm
}

func (d *damager) run() Damage {
	A, B := d.a.dl, d.b.dl
	s := d.scratch
	s.reachA, s.reachB = d.reaches(A, s.reachA), d.reaches(B, s.reachB)
	d.reachA, d.reachB = s.reachA, s.reachB
	d.findUnits()
	s.blockA, s.open = blockUnits(A, d.unitA, s.blockA, s.open)
	s.blockB, s.open = blockUnits(B, d.unitB, s.blockB, s.open)
	d.blockA, d.blockB = s.blockA, s.blockB
	// The sequences to match: without the attachments of the units'
	// top-level chunks, which the shift accounts for.
	s.seqA, s.seqB = d.sequence(d.a, d.unitA, d.ua, s.seqA), d.sequence(d.b, d.unitB, d.ub, s.seqB)
	seqA, seqB := s.seqA, s.seqB
	s.matchedA, s.matchedB = resized(s.matchedA, len(seqA)), resized(s.matchedB, len(seqB))
	matchedA, matchedB := s.matchedA, s.matchedB
	clear(matchedA)
	clear(matchedB)
	// Even when the frame is rasterized fully, the pairs tell which
	// backdrop filters kept their input, so that the full frame draws them
	// from the cache.
	d.match(seqA, seqB, matchedA, matchedB)
	// The matched pairs are in order: the k-th matched command of seqA
	// pairs with the k-th of seqB. pairB is the old partner of each new
	// command (-1: unmatched or not in seqB).
	s.pairB = resized(s.pairB, B.Len())
	pairB := s.pairB
	for i := range pairB {
		pairB[i] = -1
	}
	kb := 0 // the next matched command of seqB
	for k, i := range seqA {
		if matchedA[k] {
			for !matchedB[kb] {
				kb++
			}
			pairB[seqB[kb]] = i
			kb++
		}
	}
	// A push whose pop has another partner than its own holds other
	// commands: both blocks are damaged, as those of unmatched ones.
	for j, i := range pairB {
		if m := B.Match(j); i >= 0 && m >= 0 && pairB[m] != A.Match(i) {
			pairB[j] = -1
		}
	}
	d.kind = rectNew
	for _, j := range seqB {
		if pairB[j] < 0 {
			d.pos = 2 * j
			d.add(d.devB(j))
		}
	}
	d.kind = rectOld
	kb = 0
	for _, i := range seqA {
		for kb < len(seqB) && pairB[seqB[kb]] < 0 {
			kb++
		}
		if kb < len(seqB) && pairB[seqB[kb]] == i {
			j := seqB[kb]
			kb++
			if d.unitA[i] < 0 && A.LayerReach(i) > 0 && A.BoundsAt(i) != B.BoundsAt(j) {
				d.recut(i, j)
			}
			continue
		}
		// An old command lies before every new command whose partner
		// follows it: before the next matched command of seqB.
		d.pos = 2*B.Len() - 1
		if kb < len(seqB) {
			d.pos = 2*seqB[kb] - 1
		}
		if u := d.unitA[i]; u >= 0 {
			un := &d.ua[u]
			d.kind = rectOther
			d.add(d.devA(i).Add(image.Pt(un.dx, un.dy)).Intersect(un.r))
			d.kind = rectOld
		} else {
			d.add(d.devA(i))
		}
	}
	// What an opaque command paints over is not seen (occlude).
	d.occlude()
	// The damage of shifted units counts as painted before everything.
	d.pos, d.kind = -1, rectOther
	var shifts []Shift
	for k := range d.ub {
		if d.ub[k].group == k {
			shifts = append(shifts, d.unitDamage(k)...)
		}
	}
	d.backdropClosure(shifts)
	s.bdc.Retain(B, d.b.scale, s.carry)
	// The filters whose input changed find their output if that input is
	// one they had before (a theme switched back).
	s.bdc.Revive(s.canvas)
	// pairA is the new partner of each old command (-1: unmatched or not
	// in seqA), for the bases of the rectangles (damagebase.go).
	s.pairA = resized(s.pairA, A.Len())
	for i := range s.pairA {
		s.pairA[i] = -1
	}
	for j, i := range pairB {
		if i >= 0 {
			s.pairA[i] = j
		}
	}
	if s.finish != nil {
		return s.finish(d, shifts)
	}
	return d.finish(shifts)
}

// recut damages what a layer with filters, matched old command i and new
// command j, shows in one frame only: a clip around it came, went or moved.
// The content of the layer matches, and what the filters paint around it is
// no command.
func (d *damager) recut(i, j int) {
	pos, kind := d.pos, d.kind
	d.pos, d.kind = 2*j, rectOther
	a, b := d.devRect(d.a.dl.BoundsAt(i)), d.devRect(d.b.dl.BoundsAt(j))
	var buf [4]image.Rectangle
	for _, r := range subtract(buf[:0], a, b) {
		d.add(grow(r, d.reachA[i]))
	}
	for _, r := range subtract(buf[:0], b, a) {
		d.add(grow(r, d.reachB[j]))
	}
	d.pos, d.kind = pos, kind
}

// devRect returns the device pixels of root-space rectangle r.
func (d *damager) devRect(r gfx.Rect) image.Rectangle {
	if r.Empty() {
		return image.Rectangle{}
	}
	s := d.scale
	x0, y0 := math.Floor(float64(r.X0)*s)-1, math.Floor(float64(r.Y0)*s)-1
	x1, y1 := math.Ceil(float64(r.X1)*s)+1, math.Ceil(float64(r.Y1)*s)+1
	b := d.bounds
	lim := math.Abs(float64(b.Min.X)) + math.Abs(float64(b.Min.Y)) + math.Abs(float64(b.Max.X)) + math.Abs(float64(b.Max.Y)) + 1
	clampf := func(v float64) int { return int(min(max(v, -lim), lim)) }
	return image.Rect(clampf(x0), clampf(y0), clampf(x1), clampf(y1))
}

func (d *damager) devA(i int) image.Rectangle {
	return grow(d.devRect(d.a.dl.BoundsAt(i)), d.reachA[i])
}

func (d *damager) devB(i int) image.Rectangle {
	return grow(d.devRect(d.b.dl.BoundsAt(i)), d.reachB[i])
}

func grow(r image.Rectangle, n int) image.Rectangle {
	if n == 0 || r.Empty() {
		return r
	}
	return image.Rect(r.Min.X-n, r.Min.Y-n, r.Max.X+n, r.Max.Y+n)
}

// add adds a damaged rectangle, at the list position d.pos, of the kind
// d.kind.
func (d *damager) add(r image.Rectangle) {
	if r = r.Intersect(d.bounds); !r.Empty() {
		d.rects = append(d.rects, r)
		d.rpos = append(d.rpos, d.pos)
		d.rkind = append(d.rkind, d.kind)
	}
}

// The kinds of damaged rectangles (damager.rkind).
const (
	rectNew   = iota // the device bounds of an unmatched new command
	rectOld          // the device bounds of an unmatched old command
	rectOther        // a shift's damage, a backdrop filter's grown output, a cut layer's
)

// reaches returns, for every command of dl, the device reach of the
// filters of the layers around it (pushes and pops count as inside their
// own layer), in out resliced.
func (d *damager) reaches(dl *gfx.DisplayList, out []int) []int {
	out = resized(out, dl.Len())
	stack := d.scratch.open[:0]
	cur := 0
	for i := range dl.Len() {
		switch m := dl.Match(i); {
		case m > i: // a push
			stack = append(stack, cur)
			if r := dl.LayerReach(i); r > 0 {
				cur += int(math.Ceil(float64(r)*d.scale)) + 1
			}
			out[i] = cur
		case m >= 0: // a pop
			out[i] = cur
			cur = stack[len(stack)-1]
			stack = stack[:len(stack)-1]
		default:
			out[i] = cur
		}
	}
	d.scratch.open = stack
	return out
}

// ---------------------------------------------------------------------
// Scroll units.

// chunkSpaces adds the scroll spaces of the chunks of f with their
// offsets to m (a new map when nil) and returns it.
func chunkSpaces(f *frame, m map[*scroller]gfx.Point) map[*scroller]gfx.Point {
	if m == nil {
		m = map[*scroller]gfx.Point{}
	}
	for k := range f.inst {
		if in := &f.inst[k]; in.layer.kind == layerChunk && in.layer.space != nil {
			m[in.layer.space] = in.soff
		}
	}
	return m
}

// shiftable reports whether layer l is a chunk of a scroll space whose
// pixels may be shifted. A sticky or floating space's offset is not how
// far its pixels move on screen (its container moves them too): it is
// matched command by command, never shifted.
func shiftable(l *layer) bool {
	return l.kind == layerChunk && l.space != nil && !l.space.own()
}

// findUnits finds the scroll units of both frames and validates them.
func (d *damager) findUnits() {
	A, B := d.a.dl, d.b.dl
	sc := d.scratch
	sc.unitA, sc.unitB = resized(sc.unitA, A.Len()), resized(sc.unitB, B.Len())
	d.unitA, d.unitB = sc.unitA, sc.unitB
	for i := range d.unitA {
		d.unitA[i] = -1
	}
	for i := range d.unitB {
		d.unitB[i] = -1
	}
	if sc.cand == nil {
		sc.cand = map[*scroller]bool{}
	}
	// The spaces that moved, in the order of the new frame. The offsets of
	// the spaces are collected at the first one that can have moved.
	var sa, sb map[*scroller]gfx.Point
	cand, order := sc.cand, sc.order[:0]
	defer func() {
		if sa != nil {
			clear(sa)
			clear(sb)
			sc.spacesA, sc.spacesB = sa, sb
		}
		clear(cand)
		clear(order)
		sc.order = order[:0]
		clear(sc.runsA)
		clear(sc.runsB)
		sc.runsA, sc.runsB = sc.runsA[:0], sc.runsB[:0]
	}()
	for k := range d.b.inst {
		l := d.b.inst[k].layer
		s := l.space
		if !shiftable(l) || cand[s] {
			continue
		}
		if sa == nil {
			sa, sb = chunkSpaces(d.a, sc.spacesA), chunkSpaces(d.b, sc.spacesB)
		}
		if oa, ok := sa[s]; ok && oa != sb[s] {
			cand[s] = true
			order = append(order, s)
		}
	}
	if len(cand) == 0 {
		return
	}
	sc.enc = sc.enc[:0]
	sc.runsA, sc.runsB = d.runs(d.a, cand, sc.runsA), d.runs(d.b, cand, sc.runsB)
	runsA, runsB := sc.runsA, sc.runsB
	// Pair the runs of each space in order. A run that follows a shifted
	// run of its space under the same pushes shifts with it (a group: the
	// hoisted boxes painted after a container's content, under its clip
	// pushed again); what is painted between them is damaged where it meets
	// the shift (continues, unitDamage).
	var used []image.Rectangle
	for _, s := range order {
		// Runs pair by what their first chunk paints (the chunks of
		// hoisted boxes come and go with the interest rects). They are
		// mostly in the same order: the search goes on after the last pair.
		next := 0
		prev := -1 // the previous valid unit of s
		for kb := range runsB {
			if runsB[kb].space != s {
				continue
			}
			ka := indexRun(runsA, runsB[kb].chunkID, next)
			if ka < 0 {
				continue
			}
			next = ka + 1
			ua, ub := runsA[ka], runsB[kb]
			id := len(d.ub)
			if prev >= 0 && prev == id-1 && continues(&d.ua[prev], &ua, d.a.dl) && continues(&d.ub[prev], &ub, d.b.dl) {
				pa, pb := &d.ua[prev], &d.ub[prev]
				ua.dx, ua.dy, ua.r, ua.group, ua.ok = pa.dx, pa.dy, pa.r, pa.group, true
				ub.dx, ub.dy, ub.r, ub.group, ub.ok = pb.dx, pb.dy, pb.r, pb.group, true
			} else {
				ua.from, ub.from = firstRun(runsA, &ua, d.a.dl), firstRun(runsB, &ub, d.b.dl)
				if !d.validate(&ua, &ub) {
					prev = -1
					continue
				}
				overlap := false
				for _, r := range used {
					if r.Overlaps(ub.r) {
						overlap = true
					}
				}
				if overlap {
					prev = -1
					continue
				}
				used = append(used, ub.r)
				ua.group, ub.group = id, id
			}
			ua.id, ub.id = id, id
			d.ua, d.ub = append(d.ua, ua), append(d.ub, ub)
			for i := ua.start; i < ua.end; i++ {
				d.unitA[i] = int32(id)
			}
			for i := ub.start; i < ub.end; i++ {
				d.unitB[i] = int32(id)
			}
			prev = id
		}
	}
}

// indexRun returns the index of the run of runs that paints id, looking from
// index from on and then before it, or -1.
func indexRun(runs []unit, id chunkID, from int) int {
	for n := range runs {
		k := from + n
		if k >= len(runs) {
			k -= len(runs)
		}
		if runs[k].chunkID == id {
			return k
		}
	}
	return -1
}

// firstRun returns the start of the first of runs, those of dl, that is of the
// space of u and that u continues, or that of u.
func firstRun(runs []unit, u *unit, dl *gfx.DisplayList) int {
	for k := range runs {
		if p := &runs[k]; p.space == u.space && continues(p, u, dl) {
			return p.start
		}
	}
	return u.start
}

// continues reports whether run u follows run p in dl under equal pushes,
// whatever is painted between them (ADR-161, unitDamage).
func continues(p, u *unit, dl *gfx.DisplayList) bool {
	return p.end <= u.start && sameCommands(dl, p.enc, dl, u.enc)
}

// runs appends to out the runs of commands of f in the chunks of candidate
// spaces (but for the backgrounds in the bands, insets.go): for each command, its outermost enclosing chunk instance of a
// candidate space; consecutive commands of the same space form a run.
func (d *damager) runs(f *frame, cand map[*scroller]bool, out []unit) []unit {
	d.scratch.top = resized(d.scratch.top, len(f.inst))
	top := d.scratch.top
	for k := range f.inst {
		in := &f.inst[k]
		top[k] = -1
		if in.parent >= 0 {
			top[k] = top[in.parent]
		}
		if top[k] < 0 && in.layer.kind == layerChunk && in.layer.piece > pieceBand && cand[in.layer.space] {
			top[k] = int32(k)
		}
	}
	dl := f.dl
	for i := 0; i < dl.Len(); {
		t := top[dl.Tag(i)]
		if t < 0 {
			i++
			continue
		}
		s := f.inst[t].layer.space
		j := i + 1
		for j < dl.Len() {
			if tj := top[dl.Tag(j)]; tj < 0 || f.inst[tj].layer.space != s {
				break
			}
			j++
		}
		out = append(out, unit{chunkID: f.inst[t].layer.chunkID(), start: i, end: j})
		i = j
	}
	d.enclose(out, dl)
	return out
}

// enclose sets the pushes around each of runs, those of dl in order
// (enclosingAll, for all of them in one pass).
func (d *damager) enclose(runs []unit, dl *gfx.DisplayList) {
	open, enc := d.scratch.open[:0], d.scratch.enc
	i := 0
	for k := range runs {
		at := runs[k].start
		for n := len(open); n > 0 && dl.Match(open[n-1]) < at; n-- {
			open = open[:n-1]
		}
		for ; i < at; i++ {
			if m := dl.Match(i); m >= at {
				open = append(open, i)
			} else if m > i {
				i = m // closed before at
			}
		}
		n := len(enc)
		enc = append(enc, open...)
		runs[k].enc = enc[n:len(enc):len(enc)]
	}
	d.scratch.open, d.scratch.enc = open, enc
}

// sameCommands reports whether the commands ia of a equal the commands ib
// of b.
func sameCommands(a *gfx.DisplayList, ia []int, b *gfx.DisplayList, ib []int) bool {
	return slices.EqualFunc(ia, ib, func(i, j int) bool { return gfx.Equal(a.At(i), b.At(j)) })
}

// validate checks that the pair of runs ua (old) and ub (new) can be
// shifted, and computes the shift and its rectangle.
//
// The shift is the difference of the device positions the rasterizer gives
// the runs' chunks (origin), not the scroll offsets times the scale: at a
// fractional scale a whole-pixel offset is not exact in float32 logical
// pixels, and the rasterizer places it on the grid (raster.GridMul).
func (d *damager) validate(ua, ub *unit) bool {
	if len(ua.enc) != len(ub.enc) || !shiftablePushes(d.a.dl, ua.enc) || !shiftablePushes(d.b.dl, ub.enc) {
		return false
	}
	pa, okA := d.origin(d.a, ua, ua.enc)
	pb, okB := d.origin(d.b, ub, ub.enc)
	if !okA || !okB {
		return false
	}
	dx, dy := float64(pb.X)-float64(pa.X), float64(pb.Y)-float64(pa.Y)
	if math.Abs(dx) > 1<<20 || math.Abs(dy) > 1<<20 {
		return false
	}
	ua.dx, ua.dy = int(dx), int(dy)
	ub.dx, ub.dy = ua.dx, ua.dy
	if !sameCommands(d.a.dl, ua.enc, d.b.dl, ub.enc) {
		return false
	}
	r, ok := d.clipRect(d.b.dl, ub.enc)
	// One pixel less on each side: command bounds are rounded out with a
	// pixel of margin (devRect), so a box that ends at an edge of R would
	// seem to touch it.
	r = r.Inset(1)
	if !ok || r.Empty() {
		return false
	}
	ua.r, ub.r = r, r
	// (The runs without a pair that come first are damaged like what is
	// between two units, unitDamage.)
	fa, okA := d.backdrop(d.a.dl, ua.from, r)
	fb, okB := d.backdrop(d.b.dl, ub.from, r)
	if !okA || !okB || !sameCommands(d.a.dl, fa, d.b.dl, fb) {
		return false
	}
	ua.ok, ub.ok = true, true
	return true
}

// origin returns the device translation at which the rasterizer draws the
// top-level chunks of run u of frame f, whose enclosing pushes are enc
// (rectangular clips and translations): the chunks' attachments (their
// translations, which the compositor pushes) composed with the enclosing
// translations as the rasterizer composes them (raster.GridMul), or the
// enclosing translation alone for chunks drawn without one. ok is false
// unless it is the same whole number of device pixels for every chunk:
// only then do the run's pixels move by exactly the difference of two
// origins.
func (d *damager) origin(f *frame, u *unit, enc []int) (o gfx.Point, ok bool) {
	dl := f.dl
	s := float32(d.scale)
	m := gfx.Scale(s, s)
	for _, i := range enc {
		if c, isT := dl.At(i).(gfx.PushTransform); isT {
			m = raster.GridMul(m, c.Affine)
		}
	}
	o = gfx.Point{X: m[4], Y: m[5]}
	seen := d.scratch.seen
	if seen == nil {
		seen = map[uint32]bool{}
		d.scratch.seen = seen
	}
	clear(seen)
	first := true
	for i := u.start; i < u.end; i++ {
		k := dl.Tag(i)
		if seen[k] {
			continue
		}
		seen[k] = true
		if in := &f.inst[k]; in.layer.kind != layerChunk || in.layer.space != u.space || (in.parent >= 0 && d.inUnit(f, in.parent, u.space)) {
			continue // not a top-level chunk of the run's space
		}
		// The first command of a chunk instance is its attachment, if
		// the compositor pushed one (a command of no layer list).
		p := gfx.Point{X: m[4], Y: m[5]}
		if c, isT := dl.At(i).(gfx.PushTransform); isT && dl.Source(i) < 0 {
			a := raster.GridMul(m, c.Affine)
			p = gfx.Point{X: a[4], Y: a[5]}
		}
		if !first && p != o {
			return gfx.Point{}, false
		}
		o, first = p, false
	}
	whole := func(v float32) bool { return float64(v) == math.Round(float64(v)) }
	return o, whole(o.X) && whole(o.Y)
}

// enclosingAll returns the pushes open at command at of dl, outermost
// first.
func enclosingAll(dl *gfx.DisplayList, at int) (enc []int) {
	for i := 0; i < at; i++ {
		if m := dl.Match(i); m > i {
			if m < at {
				i = m // closed before at
				continue
			}
			enc = append(enc, i)
		}
	}
	return enc
}

// shiftablePushes reports whether the pushes enc of dl are all rectangular
// clips and translations (a unit inside a group, a filter or a transform is
// not shifted).
func shiftablePushes(dl *gfx.DisplayList, enc []int) bool {
	for _, i := range enc {
		switch c := dl.At(i).(type) {
		case gfx.PushClipRect, gfx.PushClipRRect:
		case gfx.PushTransform:
			if !isTranslation(c.Affine) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func isTranslation(m gfx.Affine) bool { return m[0] == 1 && m[1] == 0 && m[2] == 0 && m[3] == 1 }

// intTranslation reports a translation by whole device pixels: one the
// rasterizer places on the device pixel grid when the current transform is
// on it (raster.GridMul), which at a fractional scale includes the float32
// approximations of whole-pixel offsets.
func (d *damager) intTranslation(m gfx.Affine) bool {
	if !isTranslation(m) {
		return false
	}
	s := float32(d.scale)
	_, okX := raster.GridStep(s, m[4])
	_, okY := raster.GridStep(s, m[5])
	return okX && okY
}

// clipRect returns the device pixels fully inside the clips of enc (and
// the frame), and whether every translation among them moves by whole
// device pixels.
func (d *damager) clipRect(dl *gfx.DisplayList, enc []int) (image.Rectangle, bool) {
	r := d.bounds
	var t gfx.Point
	for _, i := range enc {
		switch c := dl.At(i).(type) {
		case gfx.PushTransform:
			if !d.intTranslation(c.Affine) {
				return image.Rectangle{}, false
			}
			t = t.Add(gfx.Point{X: c.Affine[4], Y: c.Affine[5]})
		case gfx.PushClipRect:
			r = r.Intersect(d.inner(gfx.RRect{Rect: c.Rect}, t))
		case gfx.PushClipRRect:
			r = r.Intersect(d.inner(c.RRect, t))
		}
	}
	return r, true
}

// inner returns the device pixels fully inside rr translated by t: its
// rectangle without the corners.
func (d *damager) inner(rr gfx.RRect, t gfx.Point) image.Rectangle {
	rd := rr.Radii
	x0 := float64(rr.Rect.X0+t.X+max(rd[0].X, rd[3].X)) * d.scale
	x1 := float64(rr.Rect.X1+t.X-max(rd[1].X, rd[2].X)) * d.scale
	y0 := float64(rr.Rect.Y0+t.Y+max(rd[0].Y, rd[1].Y)) * d.scale
	y1 := float64(rr.Rect.Y1+t.Y-max(rd[2].Y, rd[3].Y)) * d.scale
	lim := float64(1 << 24)
	cl := func(v float64) int { return int(min(max(v, -lim), lim)) }
	r := image.Rect(cl(math.Ceil(x0)), cl(math.Ceil(y0)), cl(math.Floor(x1)), cl(math.Floor(y1)))
	if r.Dx() <= 0 || r.Dy() <= 0 {
		return image.Rectangle{}
	}
	return r
}

// backdrop returns the commands before index at (but for the pushes open
// there) that touch device rectangle r, and whether they make r
// uniform: solid fills covering r, inside clips covering r and integer
// translations.
func (d *damager) backdrop(dl *gfx.DisplayList, at int, r image.Rectangle) ([]int, bool) {
	var fills []int
	type open struct {
		end int
		t   gfx.Point
	}
	var stack []open
	var t gfx.Point
	for i := 0; i < at; i++ {
		for len(stack) > 0 && stack[len(stack)-1].end == i {
			t = stack[len(stack)-1].t
			stack = stack[:len(stack)-1]
		}
		c := dl.At(i)
		if dl.Match(i) >= at { // open there
			if tr, ok := c.(gfx.PushTransform); ok {
				t = t.Add(gfx.Point{X: tr.Affine[4], Y: tr.Affine[5]})
			}
			continue
		}
		switch m := dl.Match(i); {
		case 0 <= m && m < i: // a pop
			continue
		case m > i: // a push
			if !d.devRect(dl.BoundsAt(i)).Overlaps(r) {
				i = m
				continue
			}
			switch c := c.(type) {
			case gfx.PushClipRect:
				if !r.In(d.inner(gfx.RRect{Rect: c.Rect}, t)) {
					return nil, false
				}
				stack = append(stack, open{m, t})
			case gfx.PushClipRRect:
				if !r.In(d.inner(c.RRect, t)) {
					return nil, false
				}
				stack = append(stack, open{m, t})
			case gfx.PushTransform:
				if !d.intTranslation(c.Affine) {
					return nil, false
				}
				stack = append(stack, open{m, t})
				t = t.Add(gfx.Point{X: c.Affine[4], Y: c.Affine[5]})
			default:
				return nil, false
			}
		default:
			if !d.paintsIn(c, d.devRect(dl.BoundsAt(i)), r, t) {
				continue
			}
			var rr gfx.RRect
			var paint gfx.Paint
			switch c := c.(type) {
			case gfx.FillRect:
				rr, paint = gfx.RRect{Rect: c.Rect}, c.Paint
			case gfx.FillRRect:
				rr, paint = c.RRect, c.Paint
			default:
				return nil, false
			}
			if _, solid := paint.(gfx.Color); !solid || !r.In(d.inner(rr, t)) {
				return nil, false
			}
			fills = append(fills, i)
		}
	}
	return fills, true
}

// sequence returns the indices of f's commands to match, in out resliced:
// all but the attachments (translations) of the top-level chunks of its
// valid units.
func (d *damager) sequence(f *frame, unitOf []int32, units []unit, out []int) []int {
	out = out[:0]
	for i := range f.dl.Len() {
		if unitOf[i] >= 0 && f.dl.Source(i) < 0 {
			switch f.dl.At(i).(type) {
			case gfx.PushTransform, gfx.PopTransform:
				in := &f.inst[f.dl.Tag(i)]
				if in.layer.kind == layerChunk && in.layer.space == units[unitOf[i]].space &&
					(in.parent < 0 || !d.inUnit(f, in.parent, units[unitOf[i]].space)) {
					continue
				}
			}
		}
		out = append(out, i)
	}
	return out
}

// inUnit reports whether instance k of f is inside a chunk of space s.
func (d *damager) inUnit(f *frame, k int32, s *scroller) bool {
	for ; k >= 0; k = f.inst[k].parent {
		if l := f.inst[k].layer; l.kind == layerChunk && l.space == s {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------------
// Matching.

// eq reports whether old command i and new command j match.
func (d *damager) eq(i, j int) bool {
	ui, uj := d.unitA[i], d.unitB[j]
	if ui != uj {
		return false
	}
	A, B := d.a.dl, d.b.dl
	ca, cb := A.At(i), B.At(j)
	si, sj := A.Source(i), B.Source(j)
	same := si >= 0 && si == sj && d.a.inst[A.Tag(i)].dl == d.b.inst[B.Tag(j)].dl
	if ui < 0 {
		// The bounds of a push or a pop are those of its block, which
		// follow its content: the content's own matching accounts for
		// them. A block that holds a shifted unit matches only the block
		// that holds the same unit: the equal clips pushed around each
		// hoisted box's chunk would otherwise pair with those of another
		// box once one scrolls out of view, and every box after it would
		// be damaged (ADR-161).
		if A.Match(i) >= 0 { // a push or a pop
			return d.blockA[i] == d.blockB[j] && (same || gfx.Equal(ca, cb))
		}
		return A.BoundsAt(i) == B.BoundsAt(j) && (same || gfx.Equal(ca, cb))
	}
	// Inside a shifted unit: bounds in their own lists.
	if !d.shiftExact(ca) || !d.shiftExact(cb) {
		return false
	}
	if si >= 0 && sj >= 0 {
		own := d.a.inst[A.Tag(i)].dl.BoundsAt(si)
		if own != d.b.inst[B.Tag(j)].dl.BoundsAt(sj) || !d.moved(&d.ub[ui], own, A.BoundsAt(i), B.BoundsAt(j)) {
			return false
		}
	} else {
		if si >= 0 || sj >= 0 {
			return false
		}
		u := &d.ub[ui]
		dx, dy := float32(float64(u.dx)/d.scale), float32(float64(u.dy)/d.scale)
		if A.BoundsAt(i).Translate(dx, dy) != B.BoundsAt(j) {
			return false
		}
	}
	return same || gfx.Equal(ca, cb)
}

// moved reports whether what a command of unit u shows moved with the unit,
// where the shift keeps pixels: a and b are its bounds on screen in the two
// frames, own those in its own list. A list inside the unit may have a new
// clip around it, or not scroll with the unit.
func (d *damager) moved(u *unit, own, a, b gfx.Rect) bool {
	r := u.r.Intersect(u.r.Add(image.Pt(u.dx, u.dy)))
	s := float32(d.scale)
	kept := gfx.Rect{X0: float32(r.Min.X) / s, Y0: float32(r.Min.Y) / s, X1: float32(r.Max.X) / s, Y1: float32(r.Max.Y) / s}
	a, b = a.Translate(float32(u.dx)/s, float32(u.dy)/s).Intersect(kept), b.Intersect(kept)
	if a.Empty() || b.Empty() {
		return a.Empty() && b.Empty()
	}
	// The coordinates of a long content are rounded.
	eps := 1.0/64 + max(-own.X0, -own.Y0, own.X1, own.Y1)/(1<<22)
	near := func(x, y float32) bool { return x-y <= eps && y-x <= eps }
	return near(a.X0, b.X0) && near(a.Y0, b.Y0) && near(a.X1, b.X1) && near(a.Y1, b.Y1)
}

// shiftExact reports whether a command paints the same pixels moved by a
// whole number of device pixels when its coordinates move by them (the
// rasterizer maps device coordinates exactly, but gradients, images and
// transformed content go through a float inverse). A pattern of whole device
// pixels is copied, not resampled (raster.TileImage).
func (d *damager) shiftExact(c gfx.Command) bool {
	solid := func(p gfx.Paint) bool {
		if p, ok := p.(gfx.ListPattern); ok {
			return d.wholePattern(p)
		}
		_, ok := p.(gfx.Color)
		return ok
	}
	switch c := c.(type) {
	case gfx.FillRect:
		return solid(c.Paint)
	case gfx.FillRRect:
		return solid(c.Paint)
	case gfx.FillPath:
		return solid(c.Paint)
	case gfx.StrokePath:
		return solid(c.Paint)
	case gfx.DrawGlyphRun:
		// The glyph cache's masks and sprites are a function of their key
		// (raster.GlyphCache); larger glyphs are filled directly.
		return solid(c.Paint) && float64(c.Size)*d.scale <= 256
	case gfx.DrawShadow:
		return true
	case gfx.PushTransform:
		return d.intTranslation(c.Affine)
	case gfx.PushLayer:
		// Blend modes combine the shifted source and backdrop pixel by
		// pixel; a mask's list is not checked, so a masked layer is not
		// shifted.
		return c.Mask.List == nil
	case gfx.PushClipRect, gfx.PushClipRRect, gfx.PushClipPath,
		gfx.PopClip, gfx.PopTransform, gfx.PopLayer:
		return true
	}
	return false
}

// wholePattern reports whether the tiles of p start on device pixels and
// span whole ones, as the blocks of a background do (bgtiles.go).
func (d *damager) wholePattern(p gfx.ListPattern) bool {
	if p.Tile == nil || !d.intTranslation(p.Transform) {
		return false
	}
	w, h := p.Tile.Size()
	whole := func(v float64) bool { return v >= 1 && math.Abs(v-math.Round(v)) <= v/(1<<21) }
	return whole(float64(w)*d.scale) && whole(float64(h)*d.scale)
}

// match marks the matched elements of the two sequences.
func (d *damager) match(sa, sb []int, ma, mb []bool) {
	n, m := len(sa), len(sb)
	p := 0
	for p < n && p < m && d.eq(sa[p], sb[p]) {
		ma[p], mb[p] = true, true
		p++
	}
	q := 0
	for q < n-p && q < m-p && d.eq(sa[n-1-q], sb[m-1-q]) {
		ma[n-1-q], mb[m-1-q] = true, true
		q++
	}
	i, j, ei, ej := p, p, n-q, m-q
	for i < ei && j < ej {
		if d.eq(sa[i], sb[j]) {
			ma[i], mb[j] = true, true
			i++
			j++
			continue
		}
		found := false
		for s := 1; s <= matchLookahead && !found; s++ {
			for x := 0; x <= s; x++ {
				y := s - x
				if i+x < ei && j+y < ej && d.eq(sa[i+x], sb[j+y]) {
					i, j = i+x, j+y
					found = true
					break
				}
			}
			if i+s >= ei && j+s >= ej {
				break
			}
		}
		if !found {
			// More than matchLookahead commands differ in a row (the rows
			// of a table that scrolled over glass): resume on the next
			// equal draw command, if any.
			if ni, nj, ok := d.anchor(sa, sb, i, j, ei, ej); ok {
				i, j = ni, nj
				continue
			}
			// Everything left in the middle differs: it is damaged
			// command by command.
			return
		}
	}
}

// anchor finds where the matching resumes after a run of more than
// matchLookahead differing commands: the first old draw command from sa[i]
// on (outside the shifted units) that matches a new one from sb[j] on, the
// nearest of its candidates, which are the new draw commands with its
// bounds (draw commands match only with equal bounds). The new commands of
// the middle, sb[j:ej], are indexed by their bounds once per frame (the
// first resynchronization's middle holds every later one), and at most
// anchorTries candidates are tried per old command, so a resynchronization costs a pass over the
// middle. Any pairs in order are a valid matching (see the type's
// documentation): the commands skipped are damaged.
func (d *damager) anchor(sa, sb []int, i, j, ei, ej int) (int, int, bool) {
	s := d.scratch
	A, B := d.a.dl, d.b.dl
	if s.anchors == nil {
		s.anchors = map[gfx.Rect][]int{}
	}
	if !s.anchored {
		s.anchored = true
		// The slices of the last frames are reused (a scroll needs the
		// index every frame), unless the keys pile up.
		if len(s.anchors) > 4*len(sb) {
			clear(s.anchors)
		}
		for b, ys := range s.anchors {
			s.anchors[b] = ys[:0]
		}
		for y := j; y < ej; y++ {
			if k := sb[y]; B.Match(k) < 0 && d.unitB[k] < 0 {
				b := B.BoundsAt(k)
				s.anchors[b] = append(s.anchors[b], y)
			}
		}
	}
	for x := i; x < ei; x++ {
		k := sa[x]
		if A.Match(k) >= 0 || d.unitA[k] >= 0 {
			continue
		}
		tries := 0
		for _, y := range s.anchors[A.BoundsAt(k)] {
			if y < j || y >= ej {
				continue
			}
			if d.eq(k, sb[y]) {
				return x, y, true
			}
			if tries++; tries == anchorTries {
				break
			}
		}
	}
	return 0, 0, false
}

// anchorTries bounds the candidates anchor tries for one old command.
const anchorTries = 8

// ---------------------------------------------------------------------
// Unit damage.

// unitDamage adds the damage of the group of valid units that starts at
// unit k and returns its shift.
func (d *damager) unitDamage(k int) []Shift {
	last := k
	for last+1 < len(d.ub) && d.ub[last+1].group == k {
		last++
	}
	r := d.ub[k].r
	delta := image.Pt(d.ub[k].dx, d.ub[k].dy)
	// The units' pixels outside R, in both frames, and what is painted
	// between two units of the group, or in the runs without a pair before
	// the first, and touches R.
	ea, eb := d.ua[k].from, d.ub[k].from
	for u := k; u <= last; u++ {
		ua, ub := &d.ua[u], &d.ub[u]
		d.outside(d.a.dl, ua, d.devA, r)
		d.outside(d.b.dl, ub, d.devB, r)
		d.between(d.b.dl, eb, ub.start, r, d.devB, image.Point{})
		d.between(d.a.dl, ea, ua.start, r, d.devA, delta)
		ea, eb = ua.end, ub.end
	}
	// The exposed strips.
	moved := r.Add(delta).Intersect(r)
	var buf [4]image.Rectangle
	for _, p := range subtract(buf[:0], r, moved) {
		d.add(p)
	}
	// What is painted after the group and touches R.
	d.after(d.b.dl, d.ub[last].end, d.ub[k].enc, r, d.devB, image.Point{})
	d.after(d.a.dl, d.ua[last].end, d.ua[k].enc, r, d.devA, delta)
	if moved.Empty() {
		return nil
	}
	return []Shift{{Rect: moved, DX: delta.X, DY: delta.Y}}
}

// outside damages the pixels of unit u of dl outside r.
func (d *damager) outside(dl *gfx.DisplayList, u *unit, dev func(int) image.Rectangle, r image.Rectangle) {
	var b image.Rectangle
	for i := u.start; i < u.end; i++ {
		b = b.Union(dev(i))
		if m := dl.Match(i); m > i {
			i = m
		}
	}
	var buf [4]image.Rectangle
	for _, p := range subtract(buf[:0], b, r) {
		d.add(p)
	}
}

// after damages the commands of dl from index from on that can paint in
// r, moved by off: their pixels in r (and, for backdrop filters that read
// r, their whole output). enc are the pushes open at the end of the unit
// (their translations place the commands that follow at their level).
func (d *damager) after(dl *gfx.DisplayList, from int, enc []int, r image.Rectangle, dev func(int) image.Rectangle, off image.Point) {
	// The translations of the open pushes, to test the shapes of the
	// commands at their level.
	ts := make([]gfx.Point, len(enc)+1)
	for k, i := range enc {
		ts[k+1] = ts[k]
		if c, ok := dl.At(i).(gfx.PushTransform); ok {
			ts[k+1] = ts[k].Add(gfx.Point{X: c.Affine[4], Y: c.Affine[5]})
		}
	}
	depth := len(enc)
	rl := r.Sub(off) // r where the frame painted it
	for i := from; i < dl.Len(); i++ {
		m := dl.Match(i)
		if 0 <= m && m < i { // a pop
			if depth > 0 && m == enc[depth-1] {
				depth--
			}
			continue
		}
		b := dev(i)
		if d.paintsIn(dl.At(i), b, rl, ts[depth]) {
			d.add(b.Add(off).Intersect(r))
		}
		if m > i {
			i = m // the push's bounds hold its block
		}
	}
	for k := range dl.NumBackdrops() {
		i, read, _, _ := dl.Backdrop(k)
		if i >= from && d.devRect(read).Overlaps(rl) {
			d.add(dev(i).Add(off))
		}
	}
}

// between damages the commands of dl in [from, to), painted between two
// units of a group, that can paint in r, moved by off: their pixels in r
// (and, for backdrop filters that read r, their whole output). Pushes and
// pops paint nothing themselves; the commands inside them are tested one
// by one with their bounds (no shape refinement, unlike after: the
// translations of the blocks they are in are not followed here).
func (d *damager) between(dl *gfx.DisplayList, from, to int, r image.Rectangle, dev func(int) image.Rectangle, off image.Point) {
	rl := r.Sub(off) // r where the frame painted it
	for i := from; i < to; i++ {
		if dl.Match(i) >= 0 { // a push or a pop
			continue
		}
		if b := dev(i); b.Overlaps(rl) {
			d.add(b.Add(off).Intersect(r))
		}
	}
	for k := range dl.NumBackdrops() {
		i, read, _, _ := dl.Backdrop(k)
		if i >= from && i < to && d.devRect(read).Overlaps(rl) {
			d.add(dev(i).Add(off))
		}
	}
}

// paintsIn reports whether command c, with device bounds b and drawn
// under translation t, can change pixels of device rectangle r: its bounds
// meet r, unless it is an outer shadow of a box that contains r (CSS
// clips outer shadows to the outside of their box) or a ring (a border,
// an outline: a nonzero path made of two convex contours of opposite
// directions) whose hole contains r.
func (d *damager) paintsIn(c gfx.Command, b, r image.Rectangle, t gfx.Point) bool {
	if !b.Overlaps(r) {
		return false
	}
	switch c := c.(type) {
	case gfx.DrawShadow:
		return c.Inset || !r.In(d.inner(c.RRect, t))
	case gfx.FillPath:
		return c.Rule != gfx.NonZero || !d.inHole(c.Path, r, t)
	}
	return true
}

// inHole reports whether device rectangle r lies in the hole of a ring
// path under translation t: the path is two closed convex contours of
// opposite directions, and the corners of r are inside the polygons of
// the points on both (a convex curve contains its chords, and the
// rasterizer's flattening only adds points on the curve), so the winding
// number in r is 1 - 1 = 0 and the path covers nothing there.
func (d *damager) inHole(path gfx.Path, r image.Rectangle, t gfx.Point) bool {
	var polys [2][]gfx.Point
	n := -1
	pts := path.Points()
	k := 0
	for _, v := range path.Verbs() {
		switch v {
		case gfx.MoveTo:
			n++
			if n > 1 {
				return false
			}
		case gfx.Close:
			continue
		}
		np := v.NumPoints()
		if n < 0 || np == 0 {
			return false
		}
		polys[n] = append(polys[n], pts[k+np-1])
		k += np
	}
	if n != 1 {
		return false
	}
	ax, bx := area2(polys[0]), area2(polys[1])
	if ax == 0 || bx == 0 || (ax > 0) == (bx > 0) {
		return false
	}
	s := d.scale
	corners := [4]gfx.Point{}
	for q, pt := range [4]image.Point{r.Min, {r.Max.X, r.Min.Y}, r.Max, {r.Min.X, r.Max.Y}} {
		corners[q] = gfx.Point{X: float32(float64(pt.X)/s) - t.X, Y: float32(float64(pt.Y)/s) - t.Y}
	}
	for _, poly := range polys {
		if !insideConvex(poly, corners[:]) {
			return false
		}
	}
	return true
}

// area2 returns twice the signed area of a polygon.
func area2(poly []gfx.Point) float64 {
	a := 0.0
	for i, p := range poly {
		q := poly[(i+1)%len(poly)]
		a += float64(p.X)*float64(q.Y) - float64(q.X)*float64(p.Y)
	}
	return a
}

// insideConvex reports whether every point of pts is inside polygon poly,
// which must be convex (it reports false otherwise), with a margin of
// 1/64 pixel.
func insideConvex(poly, pts []gfx.Point) bool {
	if len(poly) < 3 {
		return false
	}
	sign := 0.0
	for i, a := range poly {
		b := poly[(i+1)%len(poly)]
		ex, ey := float64(b.X)-float64(a.X), float64(b.Y)-float64(a.Y)
		l := math.Hypot(ex, ey)
		if l == 0 {
			continue
		}
		for _, p := range pts {
			cr := (ex*(float64(p.Y)-float64(a.Y)) - ey*(float64(p.X)-float64(a.X))) / l
			if sign == 0 {
				switch {
				case cr > 1.0/64:
					sign = 1
				case cr < -1.0/64:
					sign = -1
				default:
					return false
				}
			}
			if cr*sign < 1.0/64 {
				return false
			}
		}
		// Convexity: the next edge turns the same way.
		c := poly[(i+2)%len(poly)]
		fx, fy := float64(c.X)-float64(b.X), float64(c.Y)-float64(b.Y)
		if turn := ex*fy - ey*fx; turn*sign < 0 {
			return false
		}
	}
	return sign != 0
}

// subtract appends to out the parts of a outside b (at most four rectangles).
func subtract(out []image.Rectangle, a, b image.Rectangle) []image.Rectangle {
	if a.Empty() {
		return out
	}
	b = b.Intersect(a)
	if b.Empty() {
		return append(out, a)
	}
	if b.Min.Y > a.Min.Y {
		out = append(out, image.Rect(a.Min.X, a.Min.Y, a.Max.X, b.Min.Y))
	}
	if b.Max.Y < a.Max.Y {
		out = append(out, image.Rect(a.Min.X, b.Max.Y, a.Max.X, a.Max.Y))
	}
	if b.Min.X > a.Min.X {
		out = append(out, image.Rect(a.Min.X, b.Min.Y, b.Min.X, b.Max.Y))
	}
	if b.Max.X < a.Max.X {
		out = append(out, image.Rect(b.Max.X, b.Min.Y, a.Max.X, b.Max.Y))
	}
	return out
}

// ---------------------------------------------------------------------
// Backdrop filters and the final rectangles.

// backdropClosure damages the output of every backdrop filter of the new
// frame that reads damaged pixels: the part of its output within its reach
// of the damaged pixels it reads (raster.BackdropOutputRegion), or its
// whole output inside a layer with filters, which spreads it further, or
// when what it reads was cut elsewhere (groupRead). Only
// the damage of what is painted before the filter counts (rpos): a filter
// reads the pixels painted before it, so a change of its element's
// content, painted after it, changes no pixel it reads and its damage is
// not grown by the filter's reach. A filter's output is read only by the
// filters after it, so one pass in list order suffices.
//
// It also records, in the scratch's carry, the backdrop filters whose
// input is the same pixels in both frames: matched with an old filter
// (an equal command with equal bounds, under equal pushes, since an
// unmatched push damages its whole block before the filter), outside the
// shifted units, and reading no damaged or shifted pixel painted before
// it. Their filtered backdrop is the old one (raster.BackdropCache).
func (d *damager) backdropClosure(shifts []Shift) {
	A, B := d.a.dl, d.b.dl
	s := d.scratch
	n := B.NumBackdrops()
	s.carryBuf = resized(s.carryBuf, n)
	s.carry = s.carryBuf
	s.patchBuf = resized(s.patchBuf, n)
	s.patch = s.patchBuf
	ka, na := 0, A.NumBackdrops() // the old filters, in list order
	for k := range n {
		i, read, _, inFilter := B.Backdrop(k)
		rd := d.devRect(read)
		var o image.Rectangle
		changed, shifted := false, false
		old := -1 // the filter of the old frame it is matched with
		if p := s.pairB[i]; p >= 0 {
			for ; ka < na; ka++ {
				if j, _, _, _ := A.Backdrop(ka); j >= p {
					if j == p {
						old = ka
					}
					break
				}
			}
		}
		if old >= 0 {
			was := d.groupRead(A, old)
			if u := d.unitB[i]; u >= 0 {
				was = was.Add(image.Pt(d.ub[u].dx, d.ub[u].dy))
			}
			if was != d.groupRead(B, k) {
				changed, shifted, o = true, true, d.devB(i)
			}
		}
		for m, r := range d.rects {
			if d.rpos[m] >= 2*i || !r.Overlaps(rd) {
				continue
			}
			changed = true
			o = o.Union(d.refiltered(k, r))
			if inFilter {
				break
			}
		}
		for _, sh := range shifts {
			if sh.Rect.Overlaps(rd) || sh.Rect.Sub(image.Pt(sh.DX, sh.DY)).Overlaps(rd) {
				changed, shifted = true, true
			}
		}
		d.pos = 2 * i
		d.add(o)
		s.carry[k], s.patch[k] = -1, -1
		if d.unitB[i] < 0 && !changed {
			s.carry[k] = old
		} else if d.unitB[i] < 0 && !shifted && !inFilter {
			s.patch[k] = old
		}
	}
}

// groupRead returns the pixels that the k-th backdrop filter of dl, cut by a
// clip, reads in the layers around it, empty when there are none: their
// surfaces are as large as their content, and the filter mirrors the pixels
// at their edges, which move with content that the filter does not read.
func (d *damager) groupRead(dl *gfx.DisplayList, k int) (r image.Rectangle) {
	i, read, _, _ := dl.Backdrop(k)
	if dl.BoundsAt(i) == read {
		return r
	}
	enc := enclosingAll(dl, i)
	for _, j := range enc {
		if _, ok := dl.At(j).(gfx.PushLayer); ok {
			read = read.Intersect(dl.BoundsAt(j))
			r = d.devRect(read)
		}
	}
	return r
}

// refiltered returns the pixels of the k-th backdrop filter of the new frame
// that change when those of r, which it reads, do.
func (d *damager) refiltered(k int, r image.Rectangle) image.Rectangle {
	if i, _, _, inFilter := d.b.dl.Backdrop(k); inFilter {
		return d.devB(i)
	}
	return raster.BackdropOutputRegion(d.b.dl, float32(d.scale), k, r)
}

// mergeRects merges rectangles whose bounding box covers little more
// than they do, then the pairs that waste the least until there are at
// most maxDamageRects. Rectangles may overlap: rasterizing a pixel twice
// gives it the same value.
//
// Both steps compare pairs, and a merge starts the search again, so their
// cost grows with the cube of the number of rectangles: more than
// mergeGridAbove (the glyphs of hundreds of scattered cells, damaged at two
// positions by a scroll) are first gathered into the unions of a coarse
// grid (clusterRects), which keeps a frame's damage pass to a fraction of
// a millisecond where it took hundreds (ADR-161).
func mergeRects(in []image.Rectangle) []image.Rectangle {
	rs := make([]image.Rectangle, 0, len(in))
	for _, r := range in {
		if !r.Empty() {
			rs = append(rs, r)
		}
	}
	if len(rs) > mergeGridAbove {
		rs = clusterRects(rs)
	}
	area := func(r image.Rectangle) int { return r.Dx() * r.Dy() }
	// waste is how many pixels the bounding box of a and b adds.
	waste := func(a, b image.Rectangle) int {
		return area(a.Union(b)) - area(a) - area(b) + area(a.Intersect(b))
	}
	for {
		merged := false
		for i := 0; i < len(rs) && !merged; i++ {
			for j := i + 1; j < len(rs); j++ {
				if u := rs[i].Union(rs[j]); waste(rs[i], rs[j]) <= area(u)/8 {
					rs[i] = u
					rs = slices.Delete(rs, j, j+1)
					merged = true
					break
				}
			}
		}
		if merged {
			continue
		}
		if len(rs) <= maxDamageRects {
			return rs
		}
		bi, bj, best := 0, 1, -1
		for i := range rs {
			for j := i + 1; j < len(rs); j++ {
				if w := waste(rs[i], rs[j]); best < 0 || w < best {
					bi, bj, best = i, j, w
				}
			}
		}
		rs[bi] = rs[bi].Union(rs[bj])
		rs = slices.Delete(rs, bj, bj+1)
	}
}

// mergeGridAbove is how many damaged rectangles mergeRects merges pair by
// pair; above it they are gathered by clusterRects first, into at most
// mergeGrid × mergeGrid rectangles.
const (
	mergeGridAbove = 128
	mergeGrid      = 10
)

// clusterRects returns the unions of the rectangles of rs whose centers
// fall in the same cell of a mergeGrid × mergeGrid grid laid over their
// bounding box: every pixel of rs is in the result, which has at most
// mergeGrid² rectangles, in the order of their cells.
func clusterRects(rs []image.Rectangle) []image.Rectangle {
	var box image.Rectangle
	for _, r := range rs {
		box = box.Union(r)
	}
	w, h := max(box.Dx(), 1), max(box.Dy(), 1)
	var cells [mergeGrid * mergeGrid]image.Rectangle
	for _, r := range rs {
		cx, cy := (r.Min.X+r.Max.X)/2-box.Min.X, (r.Min.Y+r.Max.Y)/2-box.Min.Y
		gx, gy := min(cx*mergeGrid/w, mergeGrid-1), min(cy*mergeGrid/h, mergeGrid-1)
		c := &cells[gy*mergeGrid+gx]
		*c = c.Union(r)
	}
	out := rs[:0]
	for _, c := range cells {
		if !c.Empty() {
			out = append(out, c)
		}
	}
	return out
}

// blockUnits returns, for every push and pop of dl, the first valid unit
// (unitOf) of a command inside its block, or -1 when there is none; -1
// for the other commands. It fills out resliced, with open (returned for
// reuse) holding the pushes whose blocks are open.
func blockUnits(dl *gfx.DisplayList, unitOf, out []int32, open []int) ([]int32, []int) {
	out = resized(out, dl.Len())
	open = open[:0]
	for i := range dl.Len() {
		out[i] = -1
		switch m := dl.Match(i); {
		case 0 <= m && m < i: // a pop
			if n := len(open); n > 0 {
				out[i] = out[open[n-1]]
				open = open[:n-1]
			}
		case m > i: // a push
			open = append(open, i)
		case unitOf[i] >= 0:
			// The innermost open blocks without a unit yet get this one;
			// those around them already have one or get it now.
			for k := len(open) - 1; k >= 0 && out[open[k]] < 0; k-- {
				out[open[k]] = unitOf[i]
			}
		}
	}
	return out, open
}
