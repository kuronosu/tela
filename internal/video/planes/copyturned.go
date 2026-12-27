package planes

import "github.com/kuronosu/tela/internal/video/media"

// CopyTurned is Copy, turned clockwise by so many quarters, which makes the
// picture of a phone's sensor upright. The size that m has is that of the
// picture as it is in memory, and afterwards that of the turned one. It turns
// samples of 8 bits only, and reports false for others.
func (r Raw) CopyTurned(m *media.Frame, pool *Pool, quarters int) bool {
	quarters &= 3
	if quarters == 0 {
		return r.Copy(m, pool)
	}
	w, h := m.Width, m.Height
	cw, ch := (w+1)/2, (h+1)/2
	step := 2
	if r.V != nil {
		step = 1
	}
	y, ok := part(r.Y, r.YStride, r.left, r.top, w, h)
	u, ok2 := part(r.U, r.UStride, step*r.left/2, r.top/2, step*cw, ch)
	var v []byte
	ok3, vStride := true, r.UStride
	if r.V != nil {
		v, ok3 = part(r.V, r.VStride, r.left/2, r.top/2, cw, ch)
		vStride = r.VStride
	} else if ok2 {
		v = u[1:]
	}
	if !ok || !ok2 || !ok3 || r.Depth != 8 {
		return false
	}
	buf := pool.Get(w*h + 2*cw*ch)
	out := [3][]byte{buf[:w*h], buf[w*h : w*h+cw*ch], buf[w*h+cw*ch:]}
	turn(out[0], y, r.YStride, 1, w, h, quarters)
	turn(out[1], u, r.UStride, step, cw, ch, quarters)
	turn(out[2], v, vStride, step, cw, ch, quarters)
	if quarters&1 == 1 {
		w, h, cw = h, w, ch
	}
	m.Width, m.Height = w, h
	m.Chroma, m.BitDepth, m.Planes, m.Stride = media.Chroma420, 8, out, [3]int{w, cw, cw}
	m.Release = func() { pool.Put(buf) }
	return true
}

// turn copies w by h samples of src, which are step apart, to dst, whose rows
// are together, turned clockwise by 1, 2 or 3 quarters.
func turn(dst, src []byte, stride, step, w, h, quarters int) {
	// Where the first sample of dst is in src, and how far from it the next
	// one of the row and the first one of the next row are.
	var first, across, down int
	W, H := h, w
	switch quarters {
	case 1:
		first, across, down = stride*(h-1), -stride, step
	case 2:
		first, across, down = stride*(h-1)+step*(w-1), -step, -stride
		W, H = w, h
	default:
		first, across, down = step*(w-1), stride, -step
	}
	// In squares, or each sample would come from another line of the cache.
	const side = 32
	for top := 0; top < H; top += side {
		rows := min(side, H-top)
		for left := 0; left < W; left += side {
			n := min(side, W-left)
			for row := top; row < top+rows; row++ {
				at := first + row*down + left*across
				line := dst[row*W+left:][:n]
				for i := range line {
					line[i] = src[at]
					at += across
				}
			}
		}
	}
}
