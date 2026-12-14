package pdf

import (
	"encoding/binary"
	"math"
	"sort"

	"github.com/kuronosu/tela/internal/gfx"
)

// A TrueType font program made from outlines: glyph 0 is an empty
// .notdef and glyph k the k-th path. Paths are in em space (y down) as
// gfx.Font gives them: lines and quadratic Béziers map to TrueType points
// exactly (up to the rounding to font units); cubics are split into
// quadratics within cubicTolerance. The program has no hinting
// instructions, no names and a cmap that maps nothing: PDF selects glyphs
// by index, and Tela draws text unhinted.

// cubicTolerance is the largest distance, in em, between a cubic and the
// quadratics that replace it: 1/16 of a unit of a 1000-unit em.
const cubicTolerance = 1.0 / 16000

type ttFont struct {
	data                   []byte
	xMin, yMin, xMax, yMax int16
}

type ttPoint struct {
	x, y float64 // em, y up
	on   bool
}

// ttContours turns a path into TrueType contours in em space, y up.
func ttContours(p gfx.Path) [][]ttPoint {
	var out [][]ttPoint
	var cur []ttPoint
	var last gfx.Point
	flush := func() {
		// The closing point repeats the first one: TrueType closes
		// contours itself.
		if n := len(cur); n > 1 && cur[n-1].on && cur[n-1].x == cur[0].x && cur[n-1].y == cur[0].y {
			cur = cur[:n-1]
		}
		if len(cur) > 1 {
			out = append(out, cur)
		}
		cur = nil
	}
	pt := func(q gfx.Point, on bool) ttPoint { return ttPoint{f(q.X), -f(q.Y), on} }
	for s := range p.Segments() {
		switch s.Verb {
		case gfx.MoveTo:
			flush()
			cur = append(cur, pt(s.P[0], true))
			last = s.P[0]
		case gfx.LineTo:
			cur = append(cur, pt(s.P[1], true))
			last = s.P[1]
		case gfx.QuadTo:
			cur = append(cur, pt(s.P[1], false), pt(s.P[2], true))
			last = s.P[2]
		case gfx.CubicTo:
			cur = appendCubic(cur, s.P)
			last = s.P[3]
		case gfx.Close:
			flush()
		}
	}
	_ = last
	flush()
	return out
}

// appendCubic appends quadratics that follow the cubic c within
// cubicTolerance: the cubic is split into n equal pieces, each replaced by
// the quadratic whose control point is (3(c1 + c2) - (p0 + p3)) / 4, whose
// distance to the piece is at most √3/36 |p3 - 3c2 + 3c1 - p0| / n³.
func appendCubic(dst []ttPoint, c [4]gfx.Point) []ttPoint {
	var x, y [4]float64
	for i, q := range c {
		x[i], y[i] = f(q.X), -f(q.Y)
	}
	dx := x[3] - float64(3*x[2]) + float64(3*x[1]) - x[0]
	dy := y[3] - float64(3*y[2]) + float64(3*y[1]) - y[0]
	e := math.Sqrt(float64(dx*dx)+float64(dy*dy)) * math.Sqrt(3) / 36
	n := 1
	for n < 64 && e/float64(n*n*n) > cubicTolerance {
		n++
	}
	eval := func(v [4]float64, t float64) float64 {
		u := 1 - t
		b0, b1 := float64(float64(u*u)*u), float64(float64(3*u*u)*t)
		b2, b3 := float64(float64(3*u*t)*t), float64(float64(t*t)*t)
		return float64(b0*v[0]) + float64(b1*v[1]) + float64(b2*v[2]) + float64(b3*v[3])
	}
	deriv := func(v [4]float64, t float64) float64 {
		u := 1 - t
		return float64(float64(3*u*u)*(v[1]-v[0])) + float64(float64(6*u*t)*(v[2]-v[1])) + float64(float64(3*t*t)*(v[3]-v[2]))
	}
	for k := 0; k < n; k++ {
		t0, t1 := float64(k)/float64(n), float64(k+1)/float64(n)
		h := (t1 - t0) / 3
		// The piece as a cubic: its ends and the controls from the
		// derivatives.
		p0x, p0y := eval(x, t0), eval(y, t0)
		p3x, p3y := eval(x, t1), eval(y, t1)
		c1x, c1y := p0x+float64(h*deriv(x, t0)), p0y+float64(h*deriv(y, t0))
		c2x, c2y := p3x-float64(h*deriv(x, t1)), p3y-float64(h*deriv(y, t1))
		qx := (float64(3*(c1x+c2x)) - (p0x + p3x)) / 4
		qy := (float64(3*(c1y+c2y)) - (p0y + p3y)) / 4
		if k == n-1 {
			p3x, p3y = x[3], y[3]
		}
		dst = append(dst, ttPoint{qx, qy, false}, ttPoint{p3x, p3y, true})
	}
	return dst
}

// buildTrueType builds the program of the glyphs (paths[k] is glyph k+1)
// with the advance widths in 1/1000 em, at upem units per em or fewer
// when an outline would not fit the 16-bit coordinates.
func buildTrueType(paths []gfx.Path, widths []int32, upem int, info sfntInfo) ttFont {
	contours := make([][][]ttPoint, len(paths))
	maxAbs := 0.0
	for k, p := range paths {
		if p.IsEmpty() {
			continue
		}
		contours[k] = ttContours(p)
		for _, c := range contours[k] {
			for _, q := range c {
				maxAbs = max(maxAbs, math.Abs(q.x), math.Abs(q.y))
			}
		}
	}
	// Within ±16000 units, the deltas between points fit 16 bits too.
	if maxAbs > 0 && float64(maxAbs*float64(upem)) > 16000 {
		upem = max(16, int(16000/maxAbs))
	}
	u := float64(upem)
	toFU := func(v float64) int16 { return int16(min(max(math.Round(float64(v*u)), -32768), 32767)) }

	n := len(paths) + 1
	var glyf []byte
	loca := make([]uint32, 0, n+1)
	hmtx := make([]byte, 0, 4*n)
	var fnt ttFont
	first := true
	maxPts, maxCont := 0, 0
	advMax := uint16(0)
	minLSB, minRSB, maxExt := int16(math.MaxInt16), int16(math.MaxInt16), int16(math.MinInt16)
	for g := 0; g < n; g++ {
		loca = append(loca, uint32(len(glyf)))
		adv := uint16(0)
		if g > 0 {
			adv = uint16(min(max(math.Round(float64(widths[g-1])*u/1000), 0), 65535))
		}
		advMax = max(advMax, adv)
		var cs [][]ttPoint
		if g > 0 {
			cs = contours[g-1]
		}
		data, x0, y0, x1, y1, npts := encodeGlyph(cs, toFU)
		lsb := int16(0)
		if npts > 0 {
			glyf = append(glyf, data...)
			for len(glyf)%4 != 0 {
				glyf = append(glyf, 0)
			}
			if first {
				fnt.xMin, fnt.yMin, fnt.xMax, fnt.yMax = x0, y0, x1, y1
				first = false
			} else {
				fnt.xMin, fnt.yMin = min(fnt.xMin, x0), min(fnt.yMin, y0)
				fnt.xMax, fnt.yMax = max(fnt.xMax, x1), max(fnt.yMax, y1)
			}
			lsb = x0
			minLSB = min(minLSB, x0)
			minRSB = min(minRSB, int16(min(max(int32(adv)-int32(x1), -32768), 32767)))
			maxExt = max(maxExt, x1)
			maxPts, maxCont = max(maxPts, npts), max(maxCont, len(cs))
		}
		hmtx = binary.BigEndian.AppendUint16(hmtx, adv)
		hmtx = binary.BigEndian.AppendUint16(hmtx, uint16(lsb))
	}
	loca = append(loca, uint32(len(glyf)))
	if first {
		minLSB, minRSB, maxExt = 0, 0, 0
	}

	be16 := binary.BigEndian.AppendUint16
	be32 := binary.BigEndian.AppendUint32
	var head []byte
	head = be32(head, 0x00010000)
	head = be32(head, 0x00010000)
	head = be32(head, 0) // checkSumAdjustment, set below
	head = be32(head, 0x5F0F3CF5)
	head = be16(head, 0x0003)
	head = be16(head, uint16(upem))
	head = append(head, make([]byte, 16)...) // created, modified: none
	head = be16(head, uint16(fnt.xMin))
	head = be16(head, uint16(fnt.yMin))
	head = be16(head, uint16(fnt.xMax))
	head = be16(head, uint16(fnt.yMax))
	head = be16(head, 0) // macStyle
	head = be16(head, 8) // lowestRecPPEM
	head = be16(head, 2) // fontDirectionHint
	head = be16(head, 1) // indexToLocFormat: long
	head = be16(head, 0)

	asc, dsc := fnt.yMax, fnt.yMin
	if info.ok {
		asc = toFU(float64(info.ascent) / float64(info.upem))
		dsc = toFU(float64(info.descent) / float64(info.upem))
	}
	var hhea []byte
	hhea = be32(hhea, 0x00010000)
	hhea = be16(hhea, uint16(asc))
	hhea = be16(hhea, uint16(dsc))
	hhea = be16(hhea, 0) // lineGap
	hhea = be16(hhea, advMax)
	hhea = be16(hhea, uint16(minLSB))
	hhea = be16(hhea, uint16(minRSB))
	hhea = be16(hhea, uint16(maxExt))
	hhea = be16(hhea, 1) // caretSlopeRise
	hhea = be16(hhea, 0)
	hhea = append(hhea, make([]byte, 12)...) // caretOffset, reserved, metricDataFormat
	hhea = be16(hhea, uint16(n))

	var maxp []byte
	maxp = be32(maxp, 0x00010000)
	maxp = be16(maxp, uint16(n))
	maxp = be16(maxp, uint16(min(maxPts, 65535)))
	maxp = be16(maxp, uint16(min(maxCont, 65535)))
	maxp = be16(maxp, 0)
	maxp = be16(maxp, 0)
	maxp = be16(maxp, 2) // maxZones
	maxp = append(maxp, make([]byte, 18)...)

	var locaB []byte
	for _, o := range loca {
		locaB = be32(locaB, o)
	}
	// A cmap with only the final segment of format 4: no characters.
	cmap := []byte{0, 0, 0, 1, 0, 3, 0, 1, 0, 0, 0, 12,
		0, 4, 0, 24, 0, 0, 0, 2, 0, 2, 0, 0, 0, 0,
		0xFF, 0xFF, 0, 0, 0xFF, 0xFF, 0, 1, 0, 0}
	post := make([]byte, 32)
	binary.BigEndian.PutUint32(post, 0x00030000)

	tables := []struct {
		tag  string
		data []byte
	}{
		{"cmap", cmap}, {"glyf", glyf}, {"head", head}, {"hhea", hhea},
		{"hmtx", hmtx}, {"loca", locaB}, {"maxp", maxp}, {"post", post},
	}
	sort.Slice(tables, func(i, j int) bool { return tables[i].tag < tables[j].tag })
	nt := len(tables)
	sr, es := 1, 0
	for sr*2 <= nt {
		sr *= 2
		es++
	}
	var out []byte
	out = be32(out, 0x00010000)
	out = be16(out, uint16(nt))
	out = be16(out, uint16(sr*16))
	out = be16(out, uint16(es))
	out = be16(out, uint16(nt*16-sr*16))
	off := 12 + 16*nt
	headOff := 0
	for _, t := range tables {
		out = append(out, t.tag...)
		out = be32(out, checksum(t.data))
		out = be32(out, uint32(off))
		out = be32(out, uint32(len(t.data)))
		if t.tag == "head" {
			headOff = off
		}
		off += (len(t.data) + 3) &^ 3
	}
	for _, t := range tables {
		out = append(out, t.data...)
		for len(out)%4 != 0 {
			out = append(out, 0)
		}
	}
	binary.BigEndian.PutUint32(out[headOff+8:], 0xB1B0AFBA-checksum(out))
	fnt.data = out
	return fnt
}

// checksum is the TrueType table checksum: the sum of the big-endian
// 32-bit words, the last one padded with zeros.
func checksum(b []byte) uint32 {
	var s uint32
	for i := 0; i < len(b); i += 4 {
		var w [4]byte
		copy(w[:], b[i:])
		s += binary.BigEndian.Uint32(w[:])
	}
	return s
}

// encodeGlyph encodes a simple glyph of the contours, with coordinates in
// font units by toFU. It returns the glyph data, its bounds and the number
// of points (0: an empty glyph, no data).
func encodeGlyph(cs [][]ttPoint, toFU func(float64) int16) (data []byte, x0, y0, x1, y1 int16, npts int) {
	type ip struct {
		x, y int16
		on   bool
	}
	var pts []ip
	var ends []uint16
	for _, c := range cs {
		start := len(pts)
		for _, q := range c {
			p := ip{toFU(q.x), toFU(q.y), q.on}
			// Rounding can make neighbors coincide: drop the repeats.
			if len(pts) > start && pts[len(pts)-1] == p {
				continue
			}
			pts = append(pts, p)
		}
		if len(pts)-start < 2 {
			pts = pts[:start]
			continue
		}
		ends = append(ends, uint16(len(pts)-1))
	}
	if len(pts) == 0 || len(pts) > 65535 {
		return nil, 0, 0, 0, 0, 0
	}
	x0, y0, x1, y1 = pts[0].x, pts[0].y, pts[0].x, pts[0].y
	for _, p := range pts {
		x0, y0, x1, y1 = min(x0, p.x), min(y0, p.y), max(x1, p.x), max(y1, p.y)
	}
	be16 := binary.BigEndian.AppendUint16
	data = be16(data, uint16(len(ends)))
	data = be16(data, uint16(x0))
	data = be16(data, uint16(y0))
	data = be16(data, uint16(x1))
	data = be16(data, uint16(y1))
	for _, e := range ends {
		data = be16(data, e)
	}
	data = be16(data, 0) // no instructions
	var flags, xs, ys []byte
	var px, py int16
	for _, p := range pts {
		fl := byte(0)
		if p.on {
			fl |= 0x01
		}
		dx, dy := int32(p.x)-int32(px), int32(p.y)-int32(py)
		switch {
		case dx == 0:
			fl |= 0x10
		case dx >= -255 && dx <= 255:
			fl |= 0x02
			if dx > 0 {
				fl |= 0x10
				xs = append(xs, byte(dx))
			} else {
				xs = append(xs, byte(-dx))
			}
		default:
			xs = be16(xs, uint16(int16(dx)))
		}
		switch {
		case dy == 0:
			fl |= 0x20
		case dy >= -255 && dy <= 255:
			fl |= 0x04
			if dy > 0 {
				fl |= 0x20
				ys = append(ys, byte(dy))
			} else {
				ys = append(ys, byte(-dy))
			}
		default:
			ys = be16(ys, uint16(int16(dy)))
		}
		flags = append(flags, fl)
		px, py = p.x, p.y
	}
	data = append(data, flags...)
	data = append(data, xs...)
	data = append(data, ys...)
	return data, x0, y0, x1, y1, len(pts)
}
