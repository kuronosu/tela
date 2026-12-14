package pdf

import (
	"fmt"
	"image"
	"math"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/gfx/raster"
)

// pdfBlend gives PDF's name of a blend mode; ok is false for the modes PDF
// does not have (plus-lighter and the Porter-Duff operators). The
// separable and non-separable formulas of PDF are W3C's, on the same
// encoded values (ADR-074).
func pdfBlend(m gfx.BlendMode) (name string, ok bool) {
	switch m {
	case gfx.SrcOver:
		return "Normal", true
	case gfx.Multiply:
		return "Multiply", true
	case gfx.Screen:
		return "Screen", true
	case gfx.Overlay:
		return "Overlay", true
	case gfx.Darken:
		return "Darken", true
	case gfx.Lighten:
		return "Lighten", true
	case gfx.ColorDodge:
		return "ColorDodge", true
	case gfx.ColorBurn:
		return "ColorBurn", true
	case gfx.HardLight:
		return "HardLight", true
	case gfx.SoftLight:
		return "SoftLight", true
	case gfx.Difference:
		return "Difference", true
	case gfx.Exclusion:
		return "Exclusion", true
	case gfx.Hue:
		return "Hue", true
	case gfx.Saturation:
		return "Saturation", true
	case gfx.ColorBlend:
		return "Color", true
	case gfx.Luminosity:
		return "Luminosity", true
	}
	return "", false
}

// layer paints the block of the PushLayer at i, whose PopLayer is at j:
// an isolated transparency group drawn with the layer's opacity, blend
// mode and soft mask; rasterized when it has filters or a blend mode PDF
// lacks. A plain group (opacity 1, normal blending, no mask) whose content
// does not blend with it is drawn in place.
func (p *painter) layer(i, j int) {
	c := p.dl.At(i).(gfx.PushLayer)
	if c.Mask.List != nil && c.Mask.List.Len() == 0 {
		return
	}
	bm, pdfOK := pdfBlend(c.Blend)
	if !(c.Opacity > 0) && pdfOK {
		return
	}
	if len(c.Filters) > 0 || !pdfOK || p.erases(i, j) {
		p.rasterLayer(i, j, bm, pdfOK)
		return
	}
	if c.Opacity >= 1 && c.Blend == gfx.SrcOver && c.Mask.List == nil && p.plain(i, j) {
		p.save()
		p.run(i+1, j)
		p.restore()
		return
	}
	lb, ok := p.localBounds(i)
	if !ok {
		return
	}
	sp := p.sub(p.dl)
	sp.base, sp.root, sp.rootCTM = p.base, i, p.ctm
	sp.run(i+1, j)
	form := p.w.o.alloc()
	p.w.o.stream(form, formDict(lb, "DeviceRGB", &sp.res), sp.b, false)

	var e []byte
	if c.Blend != gfx.SrcOver {
		e = append(e, "/BM/"...)
		e = append(e, bm...)
	}
	if c.Mask.List != nil {
		e = fmt.Appendf(e, "/SMask%s", p.softMask(c.Mask))
	}
	p.save()
	if len(e) > 0 {
		p.useGS(p.w.gstate(string(e)))
	}
	// A group is composited with the nonstroking alpha.
	p.setAlpha(c.Opacity, false)
	p.op("/" + p.res.use(resXObject, form) + " Do")
	p.restore()
}

// erases reports whether a layer directly in the block (i, j) composites
// with an operator that can remove some of the group's pixels (the
// Porter-Duff operators but destination-over): a fallback cannot undo
// vector content, so the whole group is rasterized.
func (p *painter) erases(i, j int) bool {
	for k := i + 1; k < j; k++ {
		c, ok := p.dl.At(k).(gfx.PushLayer)
		if !ok {
			continue
		}
		if c.Blend >= gfx.SrcIn && c.Blend != gfx.DstOver {
			return true
		}
		k = p.dl.Match(k)
	}
	return false
}

// plain reports whether nothing in the block (i, j) blends with the
// group it is in: no layer with another blend mode, no backdrop filter.
func (p *painter) plain(i, j int) bool {
	for k := i + 1; k < j; k++ {
		switch c := p.dl.At(k).(type) {
		case gfx.PushLayer:
			if c.Blend != gfx.SrcOver {
				return false
			}
		case gfx.BackdropFilter:
			return false
		}
	}
	return true
}

// softMask returns the soft mask dictionary of a layer's mask: its list
// drawn whole (not culled) as a transparency group in the current local
// space, as alpha or luminosity. PDF computes luminosity from DeviceRGB
// as its viewers do (most with 0.3, 0.59, 0.11), where Tela takes
// Rec. 709's 0.2126, 0.7152, 0.0722: gray masks agree, colored ones
// differ slightly.
func (p *painter) softMask(m gfx.Mask) string {
	sp := p.sub(m.List)
	sp.cull = false
	sp.run(0, m.List.Len())
	form := p.w.o.alloc()
	p.w.o.stream(form, formDict(m.List.Bounds(), "DeviceRGB", &sp.res), sp.b, false)
	s := "Alpha"
	if m.Mode == gfx.MaskLuminance {
		s = "Luminosity"
	}
	return fmt.Sprintf("<</Type/Mask/S/%s/G %d 0 R>>", s, form)
}

// rasterLayer rasterizes the block of a PushLayer. A layer whose blend
// mode PDF has (it has filters) is rendered alone, at opacity 1, and
// placed with its opacity and blend mode. Otherwise the layer's result
// depends on its backdrop: the backdrop root is rendered up to the layer
// and through it, and what the layer added over the backdrop is placed
// (see unover).
func (p *painter) rasterLayer(i, j int, bm string, pdfOK bool) {
	region := p.rootBounds(i)
	if pdfOK {
		c := p.dl.At(i).(gfx.PushLayer)
		img := p.render(region, func(b *gfx.Builder) {
			b.PushTransform(p.ctm)
			replay(b, p.dl, i, j+1, func(k int, l gfx.PushLayer) gfx.PushLayer {
				if k == i {
					l.Opacity, l.Blend = 1, gfx.SrcOver
				}
				return l
			})
			b.PopTransform()
		}, nil)
		p.save()
		if c.Blend != gfx.SrcOver {
			p.useGS(p.w.gstate("/BM/" + bm))
		}
		p.place(img, c.Opacity)
		p.restore()
		return
	}
	img := p.render(region, p.rootUpTo(j+1), p.rootUpTo(i))
	p.place(img, 1)
}

// backdrop paints a BackdropFilter: the backdrop root rendered through it
// over the bounds of its shape, less the backdrop (unover).
func (p *painter) backdrop(i int) {
	img := p.render(p.rootBounds(i), p.rootUpTo(i+1), p.rootUpTo(i))
	p.place(img, 1)
}

// rootUpTo returns a function recording the content of the painter's
// backdrop root, the group it paints, up to command end (excluded), in the
// page's root space.
func (p *painter) rootUpTo(end int) func(b *gfx.Builder) {
	return func(b *gfx.Builder) {
		b.PushTransform(p.rootCTM)
		replay(b, p.dl, p.root+1, end, nil)
		b.PopTransform()
	}
}

// rasterCommand rasterizes command i alone, under the current transform.
func (p *painter) rasterCommand(i int) {
	img := p.render(p.rootBounds(i), func(b *gfx.Builder) {
		b.PushTransform(p.ctm)
		replay(b, p.dl, i, i+1, nil)
		b.PopTransform()
	}, nil)
	p.place(img, 1)
}

// rasterImage is a rendered fallback: premultiplied pixels over the device
// rectangle Rect, at Scale device pixels per root logical pixel.
type rasterImage struct {
	img   *image.RGBA
	scale float64
}

// maxRasterPixels bounds a rasterized fallback; a larger region is
// rendered at a lower resolution.
const maxRasterPixels = 1 << 24

// render renders what build records (in the page's root space) over region
// (root space, cut to the page) at the fallback resolution. With a
// backdrop, it also renders what backdrop records and keeps what the first
// adds over it (unover).
func (p *painter) render(region gfx.Rect, build, backdrop func(b *gfx.Builder)) rasterImage {
	region = region.Intersect(p.pg.area)
	if region.Empty() {
		return rasterImage{}
	}
	s := p.pg.scale
	if a := float64(f(region.Width())*s) * float64(f(region.Height())*s); a > maxRasterPixels {
		s = float64(s * math.Sqrt(maxRasterPixels/a))
	}
	dev := image.Rect(
		int(math.Floor(float64(f(region.X0)*s))), int(math.Floor(float64(f(region.Y0)*s))),
		int(math.Ceil(float64(f(region.X1)*s))), int(math.Ceil(float64(f(region.Y1)*s))),
	)
	if dev.Empty() {
		return rasterImage{}
	}
	draw := func(rec func(b *gfx.Builder)) *image.RGBA {
		b := gfx.NewBuilder()
		rec(b)
		dl := b.Finish()
		img := image.NewRGBA(dev)
		raster.Render(img, dl, raster.Options{Scale: float32(s)})
		return img
	}
	img := draw(build)
	if backdrop != nil {
		unover(img, draw(backdrop))
	}
	return rasterImage{img, s}
}

// unover turns f, the backdrop b with something composited over it with
// source-over, into that something: where b is opaque, f itself (placed
// over b it gives f), elsewhere the x with f = x + b·(1 - αx). Effects
// that remove some of the backdrop (destination-out, a clearing
// operator) cannot be undone over vector content: they keep the backdrop.
func unover(f, b *image.RGBA) {
	for i := 0; i+3 < len(f.Pix); i += 4 {
		ab := int32(b.Pix[i+3])
		if ab == 255 {
			continue
		}
		af := int32(f.Pix[i+3])
		ax := (af - ab) * 255
		if ax <= 0 {
			f.Pix[i], f.Pix[i+1], f.Pix[i+2], f.Pix[i+3] = 0, 0, 0, 0
			continue
		}
		ax = (ax + (255-ab)/2) / (255 - ab)
		for c := 0; c < 3; c++ {
			v := int32(f.Pix[i+c]) - (int32(b.Pix[i+c])*(255-ax)+127)/255
			f.Pix[i+c] = byte(min(max(v, 0), ax))
		}
		f.Pix[i+3] = byte(ax)
	}
}

// place draws a rendered fallback at its place in the page's root space,
// under the clip current here, at the given alpha.
func (p *painter) place(r rasterImage, alpha float32) {
	if r.img == nil {
		return
	}
	xo := p.w.encodeImage(r.img.Pix, r.img.Stride, r.img.Rect.Sub(r.img.Rect.Min), true)
	if xo == 0 {
		return
	}
	inv, ok := p.ctm.Invert()
	if !ok {
		return
	}
	d := r.img.Rect
	p.save()
	p.setAlpha(alpha, false)
	p.b = appendCM(p.b, inv)
	x0, y0 := float64(d.Min.X)/r.scale, float64(d.Min.Y)/r.scale
	x1, y1 := float64(d.Max.X)/r.scale, float64(d.Max.Y)/r.scale
	p.nums(x1-x0, 0, 0, y0-y1, x0, y1)
	p.op("cm")
	p.op("/" + p.res.use(resXObject, xo) + " Do")
	p.restore()
}

// replay records the commands [from, to) of dl with the Builder's
// methods, closing at the end the blocks left open; edit, when not nil,
// may change the PushLayers (k is their index in dl). Markers are dropped.
func replay(b *gfx.Builder, dl *gfx.DisplayList, from, to int, edit func(k int, l gfx.PushLayer) gfx.PushLayer) {
	depth := b.Depth()
	var open []uint8
	for k := max(from, 0); k < to && k < dl.Len(); k++ {
		switch c := dl.At(k).(type) {
		case gfx.FillRect:
			b.FillRect(c.Rect, c.Paint)
		case gfx.FillRRect:
			b.FillRRect(c.RRect, c.Paint)
		case gfx.FillPath:
			b.FillPath(c.Path, c.Rule, c.Paint)
		case gfx.StrokePath:
			b.StrokePath(c.Path, c.Style, c.Paint)
		case gfx.DrawImage:
			b.DrawImage(c.Image, c.Src, c.Dst, c.Sampling)
		case gfx.DrawShadow:
			b.DrawShadow(c)
		case gfx.DrawGlyphRun:
			b.DrawGlyphRun(c)
		case gfx.BackdropFilter:
			b.BackdropFilterOpacity(c.Shape, c.Opacity, c.Filters...)
		case gfx.PushClipRect:
			b.PushClipRect(c.Rect)
			open = append(open, 'c')
		case gfx.PushClipRRect:
			b.PushClipRRect(c.RRect)
			open = append(open, 'c')
		case gfx.PushClipPath:
			b.PushClipPath(c.Path, c.Rule)
			open = append(open, 'c')
		case gfx.PushTransform:
			b.PushTransform(c.Affine)
			open = append(open, 't')
		case gfx.PushLayer:
			if edit != nil {
				c = edit(k, c)
			}
			if c.Mask.List != nil {
				b.PushMaskLayer(c.Mask, c.Opacity, c.Blend, c.Filters...)
			} else {
				b.PushLayer(c.Opacity, c.Blend, c.Filters...)
			}
			open = append(open, 'l')
		case gfx.PopClip, gfx.PopTransform, gfx.PopLayer:
			if len(open) == 0 {
				continue // its push was before from
			}
			pop(b, open[len(open)-1])
			open = open[:len(open)-1]
		}
	}
	for len(open) > 0 && b.Depth() > depth {
		pop(b, open[len(open)-1])
		open = open[:len(open)-1]
	}
}

func pop(b *gfx.Builder, kind uint8) {
	switch kind {
	case 'c':
		b.PopClip()
	case 't':
		b.PopTransform()
	case 'l':
		b.PopLayer()
	}
}
