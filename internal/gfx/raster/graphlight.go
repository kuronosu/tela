// Ported from filtra 0.1.1 (https://github.com/LaurenzV/filtra, crates
// filtra and filtra_kernels: lighting.rs, turbulence.rs), resvg's filter
// engine. Copyright 2026 the filtra Authors. Licensed under Apache-2.0 OR
// MIT. See THIRD_PARTY.md.

package raster

import (
	"image"
	"math"

	"github.com/kuronosu/tela/internal/fmath"
	"github.com/kuronosu/tela/internal/gfx"
)

// lightPow is filtra's pow: 0^0 = 1.
func lightPow(base, exp float64) float64 {
	if exp == 0 {
		return 1
	}
	return fmath.Pow(base, exp)
}

// lighting is feDiffuseLighting and feSpecularLighting: the alpha of in
// (over rect) is a height map, its slopes from the Sobel kernels of Filter
// Effects 1 §9.10 (one-sided at the edges), lit at the corner of each
// pixel with the smallest user-space coordinates. space is the result's
// color space (the light's color is converted to it).
func (e *graphRun) lighting(out []uint8, rect image.Rectangle, in []uint8, op *gfx.FeLighting, space bool) {
	w, h := rect.Dx(), rect.Dy()
	alphaRow := func(y int, row []float64) {
		for x := range w {
			row[x+1] = float64(in[4*(y*w+x)+3]) / 255
		}
		if w > 1 {
			row[0] = 2*row[1] - row[2]
			row[w+1] = 2*row[w] - row[w-1]
		} else {
			row[0], row[2] = row[1], row[1]
		}
	}
	sx, sy := e.sx, e.sy
	ox, oy := float64(e.gl.f[4]), float64(e.gl.f[5])
	ss := float64(op.SurfaceScale)
	normX, normY := float64(-ss*sx), float64(-ss*sy)
	c := op.Color.Clamp()
	color := [3]float64{float64(c.R), float64(c.G), float64(c.B)}
	if space {
		for i := range color {
			color[i] = srgbToLinear(color[i])
		}
	}
	l := op.Light
	var dir [3]float64 // distant: to the light; spot: the axis
	pos := [3]float64{float64(l.X), float64(l.Y), float64(l.Z)}
	var cone float64
	hasCone := false
	switch l.Kind {
	case gfx.LightDistant:
		as, ac := fmath.Sincos(float64(l.Azimuth) * math.Pi / 180)
		es, ec := fmath.Sincos(float64(l.Elevation) * math.Pi / 180)
		dir = [3]float64{float64(ac * ec), float64(as * ec), es}
	case gfx.LightSpot:
		axis := [3]float64{float64(l.PointsAtX) - pos[0], float64(l.PointsAtY) - pos[1], float64(l.PointsAtZ) - pos[2]}
		n := math.Sqrt(float64(axis[0]*axis[0]) + float64(axis[1]*axis[1]) + float64(axis[2]*axis[2]))
		if n != 0 {
			dir = [3]float64{axis[0] / n, axis[1] / n, axis[2] / n}
		}
		if l.HasCone {
			_, cone = fmath.Sincos(float64(l.LimitingConeAngle) * math.Pi / 180)
			hasCone = true
		}
	}
	dot := func(a, b [3]float64) float64 {
		return float64(a[0]*b[0]) + float64(a[1]*b[1]) + float64(a[2]*b[2])
	}
	// Rows lo to hi: every pixel depends on the input alone, so that
	// chunks of rows run on the pool's goroutines.
	work := func(_ *blurScratch, lo, hi int) {
		// The rows above, at and below the current one, padded by a pixel on
		// each side, extrapolated linearly.
		rows := [3][]float64{make([]float64, w+2), make([]float64, w+2), make([]float64, w+2)}
		slopeX, slopeY := make([]float64, w), make([]float64, w)
		if lo > 0 {
			alphaRow(lo-1, rows[0])
		}
		alphaRow(lo, rows[1])
		if lo+1 < h {
			alphaRow(lo+1, rows[2])
		}
		for y := lo; y < hi; y++ {
			if y > lo {
				rows[0], rows[1], rows[2] = rows[1], rows[2], rows[0]
				if y+1 < h {
					alphaRow(y+1, rows[2])
				}
			}
			center := rows[1]
			above, below := rows[0], rows[2]
			aw, bw := 1.0, 1.0
			if y == 0 {
				above, aw = center, 0
			}
			if y+1 >= h {
				below, bw = center, 0
			}
			rowsScale := 1 / (aw + 2 + bw)
			diffScale := 0.0
			if aw+bw > 0 {
				diffScale = 2 / (aw + bw)
			}
			for x := range w {
				hz := func(row []float64) float64 { return row[x+2] - row[x] }
				vt := func(o int) float64 { return float64((below[x+o] - above[x+o]) * diffScale) }
				sumX := float64(hz(above)*aw) + float64(hz(center)*2) + float64(hz(below)*bw)
				slopeX[x] = float64(sumX * rowsScale)
				slopeY[x] = float64((vt(0) + float64(vt(1)*2) + vt(2)) * 0.25)
			}
			colDiff := func(x int) float64 { return float64(diffScale * (below[x+1] - above[x+1])) }
			if w == 1 {
				slopeY[0] = colDiff(0)
			} else {
				slopeY[0] = (float64(2*colDiff(0)) + colDiff(1)) / 3
				slopeY[w-1] = (float64(2*colDiff(w-1)) + colDiff(w-2)) / 3
			}
			uy := (float64(rect.Min.Y+y) - oy) / sy
			for x := range w {
				nx, ny := float64(slopeX[x]*normX), float64(slopeY[x]*normY)
				ln := 1 / math.Sqrt(float64(nx*nx)+float64(ny*ny)+1)
				nrm := [3]float64{float64(nx * ln), float64(ny * ln), ln}
				ux := (float64(rect.Min.X+x) - ox) / sx
				pt := [3]float64{ux, uy, float64(center[x+1] * ss)}
				var toL [3]float64
				intensity := 1.0
				switch l.Kind {
				case gfx.LightDistant:
					toL = dir
				default:
					d := [3]float64{pos[0] - pt[0], pos[1] - pt[1], pos[2] - pt[2]}
					dist := math.Sqrt(dot(d, d))
					inv := 1 / dist
					toL = [3]float64{float64(d[0] * inv), float64(d[1] * inv), float64(d[2] * inv)}
					if l.Kind == gfx.LightSpot {
						cosine := -dot(toL, dir)
						lit := 0.0
						if cosine > 0 {
							lit = lightPow(cosine, float64(l.SpecularExponent))
						}
						intensity = lit
						if hasCone {
							// The edge of the cone anti-aliased over a pixel.
							ddx := float64(float64(float64(cosine*toL[0])+dir[0])*inv) / sx
							ddy := float64(float64(float64(cosine*toL[1])+dir[1])*inv) / sy
							change := math.Sqrt(float64(ddx*ddx) + float64(ddy*ddy))
							intensity = float64(lit * clamp01((cosine-cone)/change+0.5))
						}
					}
				}
				o := out[4*(y*w+x) : 4*(y*w+x)+4]
				if !op.Specular {
					f := float64(float64(dot(nrm, toL)*intensity) * float64(op.Constant))
					for ch := range 3 {
						o[ch] = pack8(float64(clamp01(float64(f*color[ch])) * 255))
					}
					o[3] = 255
					continue
				}
				hv := [3]float64{toL[0], toL[1], toL[2] + 1}
				hl := 1 / math.Sqrt(dot(hv, hv))
				cosine := float64(dot(nrm, hv) * hl)
				f := float64(float64(lightPow(max(cosine, 0), float64(op.Exponent))*intensity) * float64(op.Constant))
				var v [3]float64
				for ch := range 3 {
					v[ch] = clamp01(float64(f * color[ch]))
				}
				a := max(v[0], v[1], v[2])
				o[0], o[1], o[2], o[3] = pack8(float64(v[0]*255)), pack8(float64(v[1]*255)), pack8(float64(v[2]*255)), pack8(float64(a*255))
			}
		}
	}
	e.r.blurS.par.run(&e.r.blurS, h, pixelRows(w), work)
}

// pixelRows is the fewest rows of width w a goroutine of the pool takes in
// the per-pixel primitives (lighting, turbulence).
func pixelRows(w int) int { return max(4, (1<<14)/max(w, 1)) }

// Turbulence (SVG 1.1's reference code, as filtra keeps it).
const (
	turbBSize  = 0x100
	turbPerlin = 4096.0
	randM      = 2147483647
	randA      = 16807
	randQ      = 127773
	randR      = 2836
)

type turbLattice struct {
	sel  [turbBSize]uint8
	grad [turbBSize][8]float64 // x of the four channels, then y
}

func turbRandom(seed int64) int64 {
	r := randA*(seed%randQ) - randR*(seed/randQ)
	if r <= 0 {
		r += randM
	}
	return r
}

func newTurbLattice(seed int64) *turbLattice {
	if seed <= 0 {
		seed = -(seed % (randM - 1)) + 1
	}
	seed = min(seed, randM-1)
	next := func() int64 {
		seed = turbRandom(seed)
		return seed
	}
	comp := func() float64 { return float64((next()%(2*turbBSize))-turbBSize) / turbBSize }
	t := new(turbLattice)
	for ch := range 4 {
		for i := range turbBSize {
			x := comp()
			y := comp()
			n := math.Sqrt(float64(x*x) + float64(y*y))
			if n > 0 {
				x, y = x/n, y/n
			}
			t.grad[i][ch], t.grad[i][ch+4] = x, y
		}
	}
	for i := range turbBSize {
		t.sel[i] = uint8(i)
	}
	for i := turbBSize - 1; i > 0; i-- {
		j := next() % turbBSize
		t.sel[i], t.sel[j] = t.sel[j], t.sel[i]
	}
	return t
}

type turbStitch struct{ w, h, wx, wy int64 }

// toInt64 truncates v toward zero, saturated to ±2^62: Go's conversion of
// an out-of-range float is not the same on every architecture.
func toInt64(v float64) int64 {
	const lim = 1 << 62
	switch {
	case v >= lim:
		return lim
	case v <= -lim:
		return -lim
	case v != v:
		return 0
	}
	return int64(v)
}

// turbulence is feTurbulence, sampled at the corner of each pixel with the
// smallest noise coordinates. cell is the primitive's subregion, which
// stitchTiles tiles.
func (e *graphRun) turbulence(out []uint8, rect, cell image.Rectangle, op *gfx.FeTurbulence) {
	lat := newTurbLattice(toInt64(float64(op.Seed)))
	freq := [2]float64{0, 0}
	if op.BaseFreqX >= 0 && op.BaseFreqY >= 0 {
		freq = [2]float64{float64(op.BaseFreqX) / e.sx, float64(op.BaseFreqY) / e.sy}
	}
	origin := [2]float64{float64(e.gl.f[4]), float64(e.gl.f[5])}
	octaves := op.Octaves
	if octaves < 0 {
		octaves = 1
	}
	octaves = min(octaves, maxOctaves)
	stitches := make([]*turbStitch, octaves)
	if op.Stitch && !cell.Empty() {
		edges := [2][2]float64{{float64(cell.Min.X), float64(cell.Max.X)}, {float64(cell.Min.Y), float64(cell.Max.Y)}}
		var size, start [2]float64
		for a := range 2 {
			size[a] = edges[a][1] - edges[a][0]
			f := freq[a]
			if f != 0 {
				lo := math.Floor(float64(size[a]*f)) / size[a]
				hi := math.Ceil(float64(size[a]*f)) / size[a]
				if f/lo < hi/f {
					f = lo
				} else {
					f = hi
				}
			}
			freq[a] = f
			start[a] = min(float64((edges[a][0]-origin[a])*f), float64((edges[a][1]-origin[a])*f))
		}
		w := toInt64(float64(size[0]*freq[0]) + 0.5)
		h := toInt64(float64(size[1]*freq[1]) + 0.5)
		s := turbStitch{w: w, h: h, wx: toInt64(start[0] + turbPerlin + float64(w)), wy: toInt64(start[1] + turbPerlin + float64(h))}
		for o := range stitches {
			c := s
			stitches[o] = &c
			s = turbStitch{w: s.w * 2, h: s.h * 2, wx: s.wx*2 - turbPerlin, wy: s.wy*2 - turbPerlin}
		}
	}
	cellOf := func(t float64) (int64, float64) {
		c := math.Trunc(t)
		if math.IsInf(t, 0) || math.IsNaN(t) {
			return 0, 0
		}
		return toInt64(c), t - c
	}
	sCurve := func(t float64) float64 { return float64(float64(t*t) * (3 - float64(2*t))) }
	wrap := func(b, wr, n int64) int64 {
		if b >= wr {
			return b - n
		}
		return b
	}
	w := rect.Dx()
	// Rows lo to hi (from rect.Min.Y), on the pool's goroutines.
	work := func(_ *blurScratch, lo, hi int) {
		sums := make([]float64, 4*w)
		for y := rect.Min.Y + lo; y < rect.Min.Y+hi; y++ {
			clear(sums)
			py := float64((float64(y) - origin[1]) * freq[1])
			factor := 1.0
			for o := range octaves {
				st := stitches[o]
				by0, ry0 := cellOf(float64(py*factor) + turbPerlin)
				by1 := by0 + 1
				if st != nil {
					by0, by1 = wrap(by0, st.wy, st.h), wrap(by1, st.wy, st.h)
				}
				sy := sCurve(ry0)
				ry1 := ry0 - 1
				weight := 1 / factor
				for xi := range w {
					px := float64((float64(rect.Min.X+xi) - origin[0]) * freq[0])
					bx0, rx0 := cellOf(float64(px*factor) + turbPerlin)
					bx1 := bx0 + 1
					if st != nil {
						bx0, bx1 = wrap(bx0, st.wx, st.w), wrap(bx1, st.wx, st.w)
					}
					i, j := lat.sel[uint8(bx0)], lat.sel[uint8(bx1)]
					sx := sCurve(rx0)
					rx1 := rx0 - 1
					g00 := &lat.grad[lat.sel[i+uint8(by0)]]
					g10 := &lat.grad[lat.sel[j+uint8(by0)]]
					g01 := &lat.grad[lat.sel[i+uint8(by1)]]
					g11 := &lat.grad[lat.sel[j+uint8(by1)]]
					for ch := range 4 {
						d00 := float64(g00[ch]*rx0) + float64(g00[ch+4]*ry0)
						d10 := float64(g10[ch]*rx1) + float64(g10[ch+4]*ry0)
						d01 := float64(g01[ch]*rx0) + float64(g01[ch+4]*ry1)
						d11 := float64(g11[ch]*rx1) + float64(g11[ch+4]*ry1)
						a := d00 + float64((d10-d00)*sx)
						b := d01 + float64((d11-d01)*sx)
						v := a + float64((b-a)*sy)
						if !op.Fractal {
							v = math.Abs(v)
						}
						sums[4*xi+ch] += float64(v * weight)
					}
				}
				factor *= 2
			}
			row := out[4*(y-rect.Min.Y)*w:]
			for xi := range w {
				var v [4]float64
				for ch := range 4 {
					s := sums[4*xi+ch]
					if op.Fractal {
						s = (s + 1) * 0.5
					}
					v[ch] = s
				}
				premulPack(row[4*xi:4*xi+4], v)
			}
		}
	}
	e.r.blurS.par.run(&e.r.blurS, rect.Dy(), pixelRows(w), work)
}
