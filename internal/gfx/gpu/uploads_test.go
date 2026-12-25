package gpu

import (
	"image"
	"reflect"
	"testing"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/gfx/gfxtest"
)

// regions applies the uploads of a pass as a device does, gathered. The bytes
// that no upload writes are not zero, as in a staging buffer used before.
func (s *atlasSim) regions(f *Frame, p *Pass) {
	s.t.Helper()
	const off = 20 // what is staged before them
	staged := make([]byte, s.gather.plan(f, off))
	for i := range staged {
		staged[i] = 0xa5
	}
	s.gather.stage(staged, f)
	next := off
	for i := range f.Passes {
		for _, r := range s.gather.pass(i) {
			size, bpp := s.info[r.atlas].PageSize, bppOf(r.atlas)
			if r.off != next || r.off%4 != 0 || !r.rect.In(image.Rect(0, 0, size, size)) {
				s.t.Fatalf("the region %+v after %d bytes, in a page of %d", r, next, size)
			}
			row := r.rect.Dx() * bpp
			next += (row*r.rect.Dy() + 3) &^ 3
			if &f.Passes[i] != p {
				continue
			}
			for y := range r.rect.Dy() {
				copy(s.pages[r.atlas][r.page][((r.rect.Min.Y+y)*size+r.rect.Min.X)*bpp:], staged[r.off+y*row:][:row])
			}
		}
	}
	if next != len(staged) {
		s.t.Fatalf("%d bytes staged, the regions end at %d", len(staged), next)
	}
}

// TestUploadPlan draws frames whose pictures come and go, in atlases small
// enough to evict and to flush, with their uploads one by one and gathered:
// every instance reads the same pixels.
func TestUploadPlan(t *testing.T) {
	e := Encoder{Limits: Limits{CoveragePage: 256, CoveragePages: 2, ColorPage: 128, ColorPages: 2}}
	one, all := &atlasSim{t: t}, &atlasSim{t: t, gather: new(uploadPlan)}
	pictures, regions, passes := 0, 0, 0
	for i := range 60 {
		dl := gfxtest.Build(func(b *gfx.Builder) {
			for k := range 14 {
				size := float32(9 + (i*5+k*7)%40)
				text(b, "SolA il*%", size, 3.3+float32(k), 20+float32(k)*22, slate)
			}
			b.FillPath(gfxtest.StarPath(60, 90, float32(20+i)), gfx.NonZero, indigo)
		})
		f := e.Encode(dl, image.Pt(400, 340), Options{})
		if a, b := one.draw(f), all.draw(f); !reflect.DeepEqual(a, b) {
			t.Fatalf("frame %d: an instance reads other pixels", i)
		}
		all.gather.plan(f, 0)
		pictures, regions, passes = pictures+uploads(f), regions+len(all.gather.regions), passes+len(f.Passes)
		e.EndFrame()
	}
	t.Logf("%d pictures in %d regions, %d passes", pictures, regions, passes)
	if passes <= 60 || regions*10 > pictures*6 {
		t.Errorf("%d pictures in %d regions, %d passes: want several flushes, and about half as many regions", pictures, regions, passes)
	}
}
