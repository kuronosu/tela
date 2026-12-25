package gpu

import "image"

// The uploads of a frame, as a device copies them.
//
// A device copies each region of a buffer into a texture at a cost of its
// own, over that of its pixels when they are a glyph's: 7 µs on the UHD 630,
// 0.5 on the RTX 3060 Ti, and a page of new text has over 200. But new
// pictures are placed one after the other in the
// shelves of a page (atlas.go), so they are gathered in the regions they
// make together. A region is as high as its highest picture: what is below
// the others is of no picture, since each column of a shelf holds one.

// uploadRegion is a rectangle of an atlas page that a device replaces at once.
type uploadRegion struct {
	atlas, page int
	rect        image.Rectangle
	off         int // where its pixels start, row by row, among those staged
}

// uploadPlan is the regions of a frame.
type uploadPlan struct {
	regions []uploadRegion
	of      []int // the region of each upload, pass after pass
	ends    []int // where the regions of each pass end
}

// uploadReach is how many regions back a picture looks for its neighbor: more
// than the shelves that are filled at a time.
const uploadReach = 16

// bytesPerPixel returns the size of a pixel of an atlas.
func bytesPerPixel(atlas int) int {
	if atlas == AtlasColor {
		return 4
	}
	return 1
}

// plan gathers the uploads of f, whose pixels are staged from off on, and
// returns where they end. Every offset is a multiple of 4, as off is.
func (p *uploadPlan) plan(f *Frame, off int) int {
	p.regions, p.of, p.ends = p.regions[:0], p.of[:0], p.ends[:0]
	for i := range f.Passes {
		first := len(p.regions)
		for _, u := range f.Passes[i].Uploads {
			at := len(p.regions)
			for j := at - 1; j >= max(first, at-uploadReach); j-- {
				if r := &p.regions[j]; r.atlas == u.Atlas && r.page == u.Page && r.rect.Min.Y == u.Rect.Min.Y && r.rect.Max.X == u.Rect.Min.X {
					r.rect.Max = image.Pt(u.Rect.Max.X, max(r.rect.Max.Y, u.Rect.Max.Y))
					at = j
					break
				}
			}
			if at == len(p.regions) {
				p.regions = append(p.regions, uploadRegion{atlas: u.Atlas, page: u.Page, rect: u.Rect})
			}
			p.of = append(p.of, at)
		}
		p.ends = append(p.ends, len(p.regions))
	}
	for i := range p.regions {
		r := &p.regions[i]
		r.off = off
		off += (r.rect.Dx()*r.rect.Dy()*bytesPerPixel(r.atlas) + 3) &^ 3
	}
	return off
}

// stage writes the pixels of the uploads of f into dst, which the offsets of
// the plan are in.
func (p *uploadPlan) stage(dst []byte, f *Frame) {
	k := 0
	for i := range f.Passes {
		for _, u := range f.Passes[i].Uploads {
			r := &p.regions[p.of[k]]
			k++
			n := bytesPerPixel(u.Atlas)
			row, stride := n*u.Rect.Dx(), n*r.rect.Dx()
			at := r.off + n*(u.Rect.Min.X-r.rect.Min.X)
			for y := range u.Rect.Dy() {
				copy(dst[at+y*stride:], f.Data[u.Offset+y*row:][:row])
			}
		}
	}
}

// pass returns the regions of pass i.
func (p *uploadPlan) pass(i int) []uploadRegion {
	first := 0
	if i > 0 {
		first = p.ends[i-1]
	}
	return p.regions[first:p.ends[i]]
}
