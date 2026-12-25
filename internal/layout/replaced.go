package layout

// Replaced elements (Style.Replaced: images, SVGs, textures and canvases).
//
// An image has a natural size and with it a ratio, and what limits one of
// its axes reaches the other through the ratio. The containers do not
// transfer it themselves, as they do for other boxes with an aspect ratio:
// they ask replacedSize for the whole box and say only what they set of it,
// so that an image has the same size in a block, a flex row, a grid or
// absolutely positioned. The rules are those of Blink's ComputeReplacedSize
// (CSS 2.1 section 10.4 and css-sizing-4 section 5):
//
//   - The height comes first: the height style, or else the height that the
//     width gives through the ratio, within the min and max height.
//   - The width is the width style, or else the one that this height gives,
//     within the min and max width. When both limits bind the ratio is lost.
//   - The natural ratio is that of the content box, so padding and border
//     are added around it. One of the aspect-ratio property is the border
//     box's (box-sizing: border-box).

// replacedAxis is what a container sets of an axis of a replaced element.
type replacedAxis struct {
	// fixed is the size of the border box, such as the used main size of a
	// flex item.
	fixed opt
	// avail is the space for the border box, which the size stretch fills,
	// and an auto one if stretch is set.
	avail   opt
	stretch bool
	// ignore leaves the size, min size and max size of the axis out.
	ignore bool
}

// replacedBox is a replaced element to size.
type replacedBox struct {
	st     *Style
	parent optSize // the basis of percentages
	pb     size    // padding and border
	w, h   float32 // the natural size, with pb
	ratio  float32 // 0 without one
	around size    // what the ratio does not count: pb, or nothing
}

// replacedSize returns the border box of n, a replaced element of style st
// with pb of padding and border.
func (e *Engine) replacedSize(n Node, st *Style, pb size, parent optSize, x, y replacedAxis) size {
	if x.fixed.ok && y.fixed.ok {
		return size{x.fixed.v, y.fixed.v}
	}
	m := e.measure(n, optSize{}, availSize{MaxContentConstraint, MaxContentConstraint}, false)
	r := replacedBox{st: st, parent: parent, pb: pb, w: m.w + pb.w, h: m.h + pb.h}
	if a := st.aspectRatio(); a.ok {
		r.ratio = a.v
	} else if m.w > 0 && m.h > 0 {
		r.ratio, r.around = m.w/m.h, pb
	}
	if st.NoNaturalSize && r.ratio > 0 {
		// Without a natural size it takes the width there is, and none
		// where that is what is asked for (a contribution), except with a
		// width in percent: its max-content width is then the default one
		// of CSS (css-images-3 section 5.1; compressedWidth has the
		// min-content one).
		w := x.avail
		if !w.ok && st.Width.hasPercent() && !parent.w.ok {
			w = some(300 + pb.w)
		}
		r.w = fmax(pb.w, w.or0())
	}
	if r.ratio > 0 {
		r.h = r.heightOf(r.w)
	}
	return r.size(x, y)
}

func (r *replacedBox) widthOf(h float32) float32 {
	return fmax(r.pb.w, float32((h-r.around.h)*r.ratio)+r.around.w)
}

func (r *replacedBox) heightOf(w float32) float32 {
	return fmax(r.pb.h, (w-r.around.w)/r.ratio+r.around.h)
}

func (r *replacedBox) size(x, y replacedAxis) size {
	x.ignore = x.ignore && !x.fixed.ok
	h := y.fixed
	if !h.ok && !y.ignore {
		content := r.h
		if !x.ignore {
			content = r.size(x, replacedAxis{ignore: true}).h
		}
		h = some(replacedLength(r.st.Height, r.st.MinHeight, r.st.MaxHeight, r.parent.h, y, r.pb.h, content))
	}
	w := r.w
	if r.ratio > 0 && h.ok {
		w = r.widthOf(h.v)
	}
	switch {
	case x.fixed.ok:
		w = x.fixed.v
	case !x.ignore:
		w = replacedLength(r.st.Width, r.st.MinWidth, r.st.MaxWidth, r.parent.w, x, r.pb.w, w)
	}
	switch {
	case h.ok:
		return size{w, h.v}
	case r.ratio > 0:
		return size{w, r.heightOf(w)}
	}
	return size{w, r.h}
}

// replacedLength resolves the size d of an axis within mn and mx: content is
// the size of an auto one, and of the other sizing keywords. A percentage of
// an indefinite basis is auto, 0 as a min size and no max size.
func replacedLength(d, mn, mx Dim, basis opt, a replacedAxis, pb, content float32) float32 {
	resolve := func(d Dim, basis opt) opt {
		switch {
		case d.isStretch():
			return a.avail
		case d.isSizingKeyword():
			return some(content)
		}
		return d.resolveSize(basis)
	}
	v := resolve(d, basis)
	if !v.ok && a.stretch && d.IsAuto() {
		v = a.avail
	}
	lo := fmax(pb, resolve(mn, some(basis.or0())).or0())
	return fmax(lo, fminOpt(v.unwrapOr(content), resolve(mx, basis)))
}

// leafReplaced computes the layout of a replaced element. The containers
// know its size already (replacedSize) except in their first size queries.
func (e *Engine) leafReplaced(n Node, st *Style, in input) output {
	margin := st.Margin.resolveOrZero(in.parent.w)
	padding := st.Padding.resolveOrZero(in.parent.w)
	pb := padding.add(st.Border.resolveOrZero(in.parent.w)).sum()
	ignore := in.sizing == contentSize
	sz := e.replacedSize(n, st, pb, in.parent,
		replacedAxis{fixed: in.known.w, avail: in.avail.w.opt().subF(margin.hsum()), ignore: ignore},
		replacedAxis{fixed: in.known.h, avail: in.avail.h.opt().subF(margin.vsum()), ignore: ignore}).maybeMax(pb.opts())
	start := padding.l
	if st.Direction == RTL {
		start = padding.r
	}
	return output{size: sz, overflow: rect{r: start + sz.w - pb.w, b: padding.t + sz.h - pb.h}}
}
