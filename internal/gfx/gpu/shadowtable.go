package gpu

import "math"

// The rounded corners of soft shadows.
//
// The shadow of a rectangle is the product of a function of x and one of y.
// What a rounded corner takes from it, the blurred region between the corner
// of the rectangle and its ellipse, is an integral that the shader works out
// at each pixel (piece in shaders/quad.frag): with a wide blur, most of the
// cost of a page's shadows. But in standard deviations it is a function of
// the corner's radii alone, smooth and small. So where the blur is wide
// (tableSigma) it is tabulated, once for all the shadows and sizes that have
// the radii in the same proportion, and the shader interpolates it
// (FlagShadowTable): a dialog that opens growing keeps its table.
//
// The table is read at the pixel's center, where the rasterizer has the
// average over the pixel: a third of a level apart at most, for the
// narrowest blur tabulated.
const (
	// tableSigma is the least standard deviation, in device pixels.
	tableSigma = 4
	// tableRadius is the largest radius tabulated, in standard deviations.
	tableRadius = 4
	// tableSteps is the number of samples in a standard deviation.
	tableSteps = 6
	// tableBefore is how far the table begins before the corner: an outer
	// shadow is painted up to 3 standard deviations away. tableAfter is how
	// far it goes on after the corner's ellipse, where what is left is a
	// twentieth of a level.
	tableBefore = 3.5
	tableAfter  = 3.5
	// maxTables is the number of tables an Encoder keeps, or as many as one
	// frame reads.
	maxTables = 16
)

// cornerTable is what a corner of radii rx, ry, in standard deviations, takes
// from a shadow: for each cell of w x h, the values at its four corners.
type cornerTable struct {
	rx, ry float64
	w, h   int
	cells  []float32

	serial uint64 // the frame that holds it, from edge first on
	first  int
	used   uint64 // Encoder.tick of its last use
}

// glNodes are the points and the weights of Gauss-Legendre's quadrature with
// four points.
var glNodes = [4][2]float64{
	{-0.8611363115940526, 0.3478548451374538},
	{-0.3399810435848563, 0.6521451548625461},
	{0.3399810435848563, 0.6521451548625461},
	{0.8611363115940526, 0.3478548451374538},
}

func normalCDF(t float64) float64 { return 0.5 * math.Erfc(-t/math.Sqrt2) }

// build computes the table: the integral, over the region that the corner
// loses, of a Gaussian centered at each sample. The region is a corner of a
// box at the origin that goes on to the right and down, cut by the ellipse
// x = rx(1-cos t), y = ry(1-sin t), t from 0 to a quarter turn; with t as the
// variable the integrand is smooth, and a sum of products of a function of x
// and one of y.
func (c *cornerTable) build() {
	c.w = int(math.Ceil((tableBefore + c.rx + tableAfter) * tableSteps))
	c.h = int(math.Ceil((tableBefore + c.ry + tableAfter) * tableSteps))
	const panels, nodes = 6, 6 * len(glNodes)
	xs := make([]float64, (c.w+1)*nodes) // the density at each node, times its weight
	ys := make([]float64, (c.h+1)*nodes) // the interval from the box's edge to the arc
	for k := range nodes {
		n := glNodes[k%len(glNodes)]
		half := math.Pi / 4 / panels
		sin, cos := math.Sincos(half * (2*float64(k/len(glNodes)) + 1 + n[0]))
		u, arc, weight := c.rx*(1-cos), c.ry*(1-sin), n[1]*half*c.rx*sin
		for i := range c.w + 1 {
			t := float64(i)/tableSteps - tableBefore - u
			xs[i*nodes+k] = weight * math.Exp(-t*t/2) / math.Sqrt(2*math.Pi)
		}
		for j := range c.h + 1 {
			y := float64(j)/tableSteps - tableBefore
			ys[j*nodes+k] = normalCDF(y) - normalCDF(y-arc)
		}
	}
	c.cells = make([]float32, 4*c.w*c.h)
	for j := range c.h + 1 {
		for i := range c.w + 1 {
			v := 0.0
			for k, x := range xs[i*nodes : (i+1)*nodes] {
				v += x * ys[j*nodes+k]
			}
			// The sample is a corner of up to four cells.
			for q := range 4 {
				if x, y := i-q&1, j-q>>1; x >= 0 && x < c.w && y >= 0 && y < c.h {
					c.cells[4*(y*c.w+x)+q] = float32(v)
				}
			}
		}
	}
}

// useCornerTable puts in the instance where the table that serves the shadow
// of s is, and reports whether there is one: for a wide blur, and four corners
// alike. The standard deviations sx and sy, and the size wx and wy of a pixel
// along them, are in the frame of the Gaussian, as in SlotSigma.
func (e *Encoder) useCornerTable(in *instance, s *shape, sx, sy, wx, wy float64) bool {
	if !(sx >= tableSigma*wx && sy >= tableSigma*wy) || s.radX != [4]float64{s.radX[0], s.radX[0], s.radX[0], s.radX[0]} || s.radY != [4]float64{s.radY[0], s.radY[0], s.radY[0], s.radY[0]} {
		return false
	}
	if !(s.radX[0] > 0 && s.radY[0] > 0) {
		in[SlotTex][0], in[SlotTex][1] = 0, 0 // square corners take nothing
		return true
	}
	// Rounded so that a shadow that grows or shrinks finds its table: by a
	// thousandth of a deviation, which no pixel shows.
	round := func(r float64) float64 { return max(math.Round(r*512), 1) / 512 }
	rx, ry := round(s.radX[0]/sx), round(s.radY[0]/sy)
	if max(rx, ry) > tableRadius {
		return false
	}
	e.tick++
	var t *cornerTable
	for _, c := range e.corners {
		if c.rx == rx && c.ry == ry {
			t = c
			break
		}
	}
	if t == nil {
		t = &cornerTable{rx: rx, ry: ry}
		t.build()
		// It takes the place of the one used longest ago, but not of one
		// that this frame holds: the next one would make them all again.
		old := -1
		for i, c := range e.corners {
			if c.serial != e.serial && (old < 0 || c.used < e.corners[old].used) {
				old = i
			}
		}
		if old < 0 || len(e.corners) < maxTables {
			e.corners = append(e.corners, t)
		} else {
			e.corners[old] = t
		}
	}
	t.used = e.tick
	if f := &e.frame; t.serial != e.serial {
		t.serial, t.first = e.serial, len(f.Edges)/EdgeSize
		f.Edges = append(f.Edges, t.cells...)
	}
	in[SlotTex][0], in[SlotTex][1] = uint32(t.first), uint32(t.w|t.h<<16)
	return true
}
