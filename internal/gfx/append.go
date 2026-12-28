package gfx

// Composition of display lists: markers, tags and AppendList. A layer
// tree (package core) records each layer into a list of its own, with a
// Marker where a child layer goes, and composes a frame by appending the
// lists into one Builder.

// Marker records a placeholder with the given ID: it paints nothing, and
// AppendList hands it to its callback, which usually appends the list it
// stands for. Its bounds are the clip active here (the whole plane outside
// any clip), so the blocks around it are kept.
func (b *Builder) Marker(id uint32) {
	b.begin()
	if b.suppressed() {
		return
	}
	b.record(Marker{ID: id}, b.clip)
}

// BracketMarker records a Bracket, a marker that AppendList hands to its
// callback even inside a hidden block, where what the callback records is
// dropped: a pair of them at the same depth, an opening and a closing one,
// can open blocks around what is between them and close them, which stays
// balanced when the blocks are hidden (their callback can ask Hidden).
// Like Marker, it is not recorded inside a hidden block.
func (b *Builder) BracketMarker(id uint32) {
	b.begin()
	if b.suppressed() {
		return
	}
	b.record(Bracket{ID: id}, b.clip)
}

// Hidden reports whether what is recorded now is dropped: the innermost
// open block is hidden (a clip that leaves nothing, a layer that shows
// nothing, or a block inside one).
func (b *Builder) Hidden() bool { return b.suppressed() }

// SetTag sets the tag of the commands recorded from now on (see
// DisplayList.Tag; push and pop pairs carry the tag of their push) and
// returns the previous one. Finish resets it to 0.
func (b *Builder) SetTag(tag uint32) uint32 {
	old := b.tag
	b.tag = tag
	return old
}

// AppendList records the commands of dl here, under the current transform
// and clip, as if they had been recorded by the methods that recorded dl:
// the root space of dl becomes the current local space. The commands keep
// their values and share their slices (lists are immutable); each one's
// bounds are its bounds in dl mapped by the current transform and cut by
// the current clip, so a command or block that the clip hides is dropped,
// like the Builder methods do. Every recorded command gets the current tag
// and, as its source (DisplayList.Source), its index in dl.
//
// For each Marker of dl that is not hidden, and each Bracket (as the
// Marker with its ID), marker is called with the marker, at its place: what it records (usually
// another AppendList, possibly inside pushes it opens and closes) stands for
// the marker. While it runs, commands recorded directly have source -1. A
// nil marker drops the markers.
func (b *Builder) AppendList(dl *DisplayList, marker func(Marker)) {
	if dl == nil {
		return
	}
	saved := b.src
	defer func() { b.src = saved }()
	// The bounds of dl are in its root space: the local space here, mapped
	// by the transform current now, not by the transforms of dl that are
	// replayed on the way.
	base := b.ctm
	for i, cmd := range dl.cmds {
		b.src = int32(i)
		switch c := cmd.(type) { // a struct made a Command again (c) is allocated again
		case FillRect, FillRRect, FillPath, StrokePath, DrawImage, DrawShadow, DrawGlyphRun:
			b.begin()
			if b.suppressed() {
				continue
			}
			if bb, ok := b.appendBounds(base, dl.bounds[i]); ok {
				b.record(c, bb)
			}
		case BackdropFilter:
			b.begin()
			if b.suppressed() {
				continue
			}
			if bb, ok := b.appendBounds(base, dl.bounds[i]); ok {
				b.recordBackdrop(cmd, c.Filters, bb, base.TransformRect(dl.backdropRead(i)))
			}
		case PushClipRect:
			b.pushClip("PushClipRect", cmd, c.Rect, true)
		case PushClipRRect:
			b.pushClip("PushClipRRect", cmd, c.RRect.Rect, true)
		case PushClipPath:
			b.pushClip("PushClipPath", cmd, c.Path.ControlBounds(), true)
		case PushTransform:
			b.pushTransform(cmd, c.Affine)
		case PushLayer:
			b.appendLayer(c)
		case PopClip:
			b.PopClip()
		case PopTransform:
			b.PopTransform()
		case PopLayer:
			b.PopLayer()
		case Marker:
			b.begin()
			if marker == nil || b.suppressed() {
				continue
			}
			b.src = -1
			marker(c)
		case Bracket:
			b.begin()
			if marker == nil {
				continue
			}
			b.src = -1
			marker(Marker(c))
		}
	}
}

// appendLayer opens a PushLayer taken from a list (already sanitized).
func (b *Builder) appendLayer(c PushLayer) {
	b.begin()
	b.openLayer("PushLayer", c)
}

// backdropRead returns the read bounds of the BackdropFilter at index i.
func (d *DisplayList) backdropRead(i int) Rect {
	lo, hi := 0, len(d.backdrops)
	for lo < hi {
		m := int(uint(lo+hi) >> 1)
		if int(d.backdrops[m].idx) < i {
			lo = m + 1
		} else {
			hi = m
		}
	}
	if lo < len(d.backdrops) && int(d.backdrops[lo].idx) == i {
		return d.backdrops[lo].read
	}
	return d.bounds[i]
}

// appendBounds maps root-space bounds r of an appended list by m, the
// transform at AppendList, and clips them.
func (b *Builder) appendBounds(m Affine, r Rect) (Rect, bool) {
	r = m.TransformRect(r).Intersect(b.clip)
	return r, !r.Empty()
}

// Replay records the commands [from, to) of dl with the Builder's methods,
// which compute their bounds, closing at the end the blocks left open;
// edit, when not nil, may change the PushLayers (k is their index in dl).
// Markers are dropped. A renderer that draws part of a list elsewhere (the
// PDF writer's fallbacks, the GPU's filter graphs) records it with Replay.
func (b *Builder) Replay(dl *DisplayList, from, to int, edit func(k int, l PushLayer) PushLayer) {
	depth := b.Depth()
	var open []uint8
	for k := max(from, 0); k < to && k < dl.Len(); k++ {
		switch c := dl.At(k).(type) {
		case FillRect:
			b.FillRect(c.Rect, c.Paint)
		case FillRRect:
			b.FillRRect(c.RRect, c.Paint)
		case FillPath:
			b.FillPath(c.Path, c.Rule, c.Paint)
		case StrokePath:
			b.StrokePath(c.Path, c.Style, c.Paint)
		case DrawImage:
			b.DrawImage(c.Image, c.Src, c.Dst, c.Sampling)
		case DrawShadow:
			b.DrawShadow(c)
		case DrawGlyphRun:
			b.DrawGlyphRun(c)
		case BackdropFilter:
			b.BackdropFilterOpacity(c.Shape, c.Opacity, c.Filters...)
		case PushClipRect:
			b.PushClipRect(c.Rect)
			open = append(open, 'c')
		case PushClipRRect:
			b.PushClipRRect(c.RRect)
			open = append(open, 'c')
		case PushClipPath:
			b.PushClipPath(c.Path, c.Rule)
			open = append(open, 'c')
		case PushTransform:
			b.PushTransform(c.Affine)
			open = append(open, 't')
		case PushLayer:
			if edit != nil {
				c = edit(k, c)
			}
			if c.Mask.List != nil {
				b.PushMaskLayer(c.Mask, c.Opacity, c.Blend, c.Filters...)
			} else {
				b.PushLayer(c.Opacity, c.Blend, c.Filters...)
			}
			open = append(open, 'l')
		case PopClip, PopTransform, PopLayer:
			if len(open) == 0 {
				continue // its push was before from
			}
			replayPop(b, open[len(open)-1])
			open = open[:len(open)-1]
		}
	}
	for len(open) > 0 && b.Depth() > depth {
		replayPop(b, open[len(open)-1])
		open = open[:len(open)-1]
	}
}

func replayPop(b *Builder, kind uint8) {
	switch kind {
	case 'c':
		b.PopClip()
	case 't':
		b.PopTransform()
	case 'l':
		b.PopLayer()
	}
}
