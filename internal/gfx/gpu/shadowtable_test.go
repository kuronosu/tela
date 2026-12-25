package gpu

import (
	"image"
	"math"
	"slices"
	"testing"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/gfx/gfxtest"
)

// TestCornerTable compares the tables, interpolated as the shader does, with
// the integral worked out by brute force: within half a level of 255
// everywhere (the interpolation is off by up to an eighth of a step squared
// times the second derivative, 0.24 at most along each axis: 0.43 levels),
// and next to nothing where a table ends.
func TestCornerTable(t *testing.T) {
	const level = 1.0 / 255
	for _, r := range [][2]float64{{0.1, 0.1}, {1, 1}, {0.5, 2}, {4, 4}} {
		c := cornerTable{rx: r[0], ry: r[1]}
		c.build()
		at := func(x, y float64) float64 {
			x, y = (x+tableBefore)*tableSteps, (y+tableBefore)*tableSteps
			i, j := int(x), int(y)
			x, y = x-float64(i), y-float64(j)
			v := c.cells[4*(j*c.w+i):]
			return (float64(v[0])*(1-x)+float64(v[1])*x)*(1-y) + (float64(v[2])*(1-x)+float64(v[3])*x)*y
		}
		want := func(x, y float64) float64 {
			const n = 2000 // strips of the corner
			sum := 0.0
			for k := range n {
				u := (float64(k) + 0.5) / n
				arc := r[1] * (1 - math.Sqrt(1-(1-u)*(1-u)))
				d := x - u*r[0]
				sum += math.Exp(-d*d/2) * (normalCDF(y) - normalCDF(y-arc))
			}
			return sum * r[0] / n / math.Sqrt(2*math.Pi)
		}
		for y := -tableBefore + 0.05; y < r[1]+tableAfter; y += 0.37 {
			for x := -tableBefore + 0.05; x < r[0]+tableAfter; x += 0.37 {
				if got, want := at(x, y), want(x, y); math.Abs(got-want) > level/2 {
					t.Errorf("radii %v: at (%.2f, %.2f) %.3f levels, want %.3f", r, x, y, got/level, want/level)
				}
			}
		}
		for _, p := range [][2]float64{{-tableBefore, r[1]}, {r[0], -tableBefore}, {r[0] + tableAfter - 0.01, 0}, {0, r[1] + tableAfter - 0.01}} {
			if v := at(p[0], p[1]); v > level/4 {
				t.Errorf("radii %v: %.3f levels at the table's end %v", r, v/level, p)
			}
		}
	}
}

// TestEncodeShadowTable checks which shadows read a table, and that shadows
// whose corners are alike in standard deviations share one: in a frame, and
// from a frame to the next.
func TestEncodeShadowTable(t *testing.T) {
	shadow := func(b *gfx.Builder, x, size, r, blur float32) {
		b.DrawShadow(gfx.DrawShadow{RRect: gfx.NewRRect(gfx.RectXYWH(x, 60, size, size), r), Offset: gfx.Pt(0, 4), Blur: blur, Color: gfx.Black})
	}
	var e Encoder
	encode := func(scale float32, draw func(b *gfx.Builder)) (tables, floats int) {
		f := e.Encode(gfxtest.Build(draw), image.Pt(800, 400), Options{Scale: scale})
		checkFrame(t, "shadows", f)
		for i := range len(f.Instances) / InstanceSize {
			if h := head(f, i); h[0]&FlagKindMask == FlagOuterShadow && h[0]&FlagShadowTable != 0 {
				tables++
			}
		}
		return tables, len(f.Edges)
	}
	for _, c := range []struct {
		name  string
		draw  func(b *gfx.Builder)
		table bool
	}{
		{"a wide blur", func(b *gfx.Builder) { shadow(b, 60, 200, 12, 20) }, true},
		{"square corners", func(b *gfx.Builder) { shadow(b, 60, 200, 0, 20) }, true},
		{"a narrow blur", func(b *gfx.Builder) { shadow(b, 60, 200, 12, 6) }, false},
		{"radii large against the blur", func(b *gfx.Builder) { shadow(b, 60, 200, 80, 20) }, false},
		{"corners of two radii", func(b *gfx.Builder) {
			rr := gfx.NewRRect(gfx.RectXYWH(60, 60, 200, 200), 12)
			rr.Radii[2] = gfx.Pt(3, 3)
			b.DrawShadow(gfx.DrawShadow{RRect: rr, Offset: gfx.Pt(0, 4), Blur: 20, Color: gfx.Black})
		}, false},
		{"a turned shadow", func(b *gfx.Builder) {
			b.PushTransform(gfx.Rotate(0.2))
			shadow(b, 60, 200, 12, 20)
			b.PopTransform()
		}, true},
	} {
		if n, _ := encode(1, c.draw); (n > 0) != c.table {
			t.Errorf("%s: %d instances with a table", c.name, n)
		}
	}
	e.Trim()
	_, one := encode(1, func(b *gfx.Builder) { shadow(b, 60, 200, 12, 20) })
	_, two := encode(1, func(b *gfx.Builder) { shadow(b, 60, 200, 12, 20); shadow(b, 400, 100, 24, 40) })
	if one == 0 || two != one || len(e.corners) != 1 {
		t.Errorf("one shadow reads %d values, two alike %d, from %d tables", one, two, len(e.corners))
	}
	table := &e.corners[0].cells[0]
	if _, n := encode(1.37, func(b *gfx.Builder) { shadow(b, 60, 200, 12, 20) }); n != one || len(e.corners) != 1 || &e.corners[0].cells[0] != table {
		t.Errorf("at another scale: %d values, want the table there was", n)
	}
	for r := range 3 * maxTables {
		encode(1, func(b *gfx.Builder) { shadow(b, 60, 200, float32(1+r), 40) })
	}
	if len(e.corners) != maxTables {
		t.Errorf("%d tables kept, want %d", len(e.corners), maxTables)
	}
	// A frame that reads more of them makes none again for the next.
	many := func(b *gfx.Builder) {
		for r := range maxTables + 1 {
			shadow(b, 60, 200, float32(1+r), 40)
		}
	}
	encode(1, many)
	made := slices.Clone(e.corners)
	if encode(1, many); len(made) != maxTables+1 || !slices.Equal(e.corners, made) {
		t.Errorf("a frame of %d tables keeps %d, and the next one makes them again", maxTables+1, len(made))
	}
}
