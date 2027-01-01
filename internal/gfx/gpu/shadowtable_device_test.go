//go:build js || (!telacpu && (amd64 || arm64) && (linux || windows || ios))

package gpu

import (
	"fmt"
	"testing"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/gfx/gfxtest"
)

// TestShadowTable draws black shadows with radii and blurs of every
// proportion, on both sides of what the tables take, straight and turned: no
// pixel is more than two levels from the rasterizer's. The box of the shadow,
// which it is not painted under, is far away: the whole of it is seen.
func TestShadowTable(t *testing.T) {
	eachDevice(t, func(t *testing.T, dev Device) {
		const w, h = 420, 360
		for _, turn := range []float32{0, 0.05} {
			for _, blur := range []float32{7, 9, 16, 40, 90} {
				for _, r := range []float32{0, 1, 8, 30, 70} {
					for _, spread := range []float32{0, -14} {
						dl := gfxtest.Build(func(b *gfx.Builder) {
							b.PushTransform(gfx.Translate(110, 105))
							b.PushTransform(gfx.Rotate(turn))
							b.DrawShadow(gfx.DrawShadow{RRect: gfx.NewRRect(gfx.RectXYWH(0.3, -999.4, 200, 150), r), Offset: gfx.Pt(0, 1000), Blur: blur, Spread: spread, Color: gfx.Black})
							b.PopTransform()
							b.PopTransform()
						})
						name := fmt.Sprintf("blur %g, radius %g, spread %g, turned %g", blur, r, spread, turn)
						got, res := renderGPU(t, dev, w, h, dl, Options{Clear: &gfx.White})
						if res.Unsupported != nil {
							t.Fatalf("%s: not drawn: %v", name, res.Unsupported)
						}
						if got.RGBAAt(w/2, h/2).R > 128 {
							t.Fatalf("%s: no shadow in the middle", name)
						}
						cpu := renderCPU(w, h, dl, 1, gfx.White)
						if m := compare(got, cpu); m.Max > 2 {
							dump(t, fmt.Sprintf("shadow_%g_%g_%g_%g_%s", blur, r, spread, turn, deviceLabel(dev.Name())), got, cpu)
							t.Errorf("%s: %d levels at %v, %.3f%% of the pixels over 2", name, m.Max, m.Worst, 100*m.Over2)
						}
					}
				}
			}
		}
	})
}
