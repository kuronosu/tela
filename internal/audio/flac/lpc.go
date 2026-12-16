package flac

import (
	"math"
	"math/bits"
)

// Subframe kinds.
const (
	kindConstant = iota
	kindVerbatim
	kindFixed
	kindLPC
)

// subframe is the plan of how a channel is written.
type subframe struct {
	kind     uint8
	bps      int // bits of a sample once the wasted ones are dropped
	wasted   int
	order    int
	prec     int
	shift    int
	coefs    [maxLPCOrder]int32
	constant int32
	pOrder   int
	method   int // 0: 4-bit Rice parameters, 1: 5-bit
	params   []uint8
	bits     int // size of the subframe
	x        []int32
	res      []int32
}

// chanEnc holds the buffers of the search for the best subframe of a channel.
type chanEnc struct {
	xs   []int32
	resA []int32
	resB []int32
	sums [1 << maxPartitionOrder]uint64
	plan subframe
}

func grow(b []int32, n int) []int32 {
	if cap(b) < n {
		return make([]int32, n)
	}
	return b[:n]
}

// wastedBits is the size of the unary code of the wasted bits flag.
func wastedBits(w int) int { return w }

// encode finds the smallest way to write the samples x of bps bits.
func (c *chanEnc) encode(e *encoder, x []int32, bps int) *subframe {
	n := len(x)
	p := &c.plan
	params := p.params
	*p = subframe{params: params[:0]}
	var or int32
	allEq := true
	for _, v := range x {
		or |= v
		if v != x[0] {
			allEq = false
		}
	}
	if or == 0 {
		p.kind, p.bps, p.bits = kindConstant, bps, 8+bps
		return p
	}
	if w := bits.TrailingZeros32(uint32(or)); w > 0 {
		c.xs = grow(c.xs, n)
		for i, v := range x {
			c.xs[i] = v >> uint(w)
		}
		x, bps, p.wasted = c.xs, bps-w, w
	}
	wb := wastedBits(p.wasted)
	p.x = x
	p.bps = bps
	if allEq {
		p.kind, p.constant, p.bits = kindConstant, x[0], 8+wb+bps
		return p
	}
	p.kind = kindVerbatim
	p.bits = 8 + wb + n*bps
	c.resA = grow(c.resA, n)
	c.resB = grow(c.resB, n)
	p.res = c.resA

	// Fixed predictors.
	for order := 0; order <= 4 && order < n; order++ {
		res := c.resB
		fixedResidual(res, x, order)
		bits, po, m := c.riceCost(res, order)
		total := 8 + wb + order*bps + bits
		if total < p.bits {
			p.kind, p.order, p.pOrder, p.method, p.bits = kindFixed, order, po, m, total
			c.resA, c.resB = c.resB, c.resA
			p.res = c.resA
		}
	}

	// Linear predictors.
	maxOrder := min(maxLPCOrder, n-1)
	if maxOrder >= 1 && n >= 32 {
		c.lpcSearch(e, x, bps, wb, maxOrder)
	}

	if p.kind == kindFixed || p.kind == kindLPC {
		c.refine(p, n)
	}
	return p
}

func fixedResidual(res, x []int32, order int) {
	copy(res[:order], x[:order])
	switch order {
	case 0:
		copy(res, x)
	case 1:
		for i := 1; i < len(x); i++ {
			res[i] = x[i] - x[i-1]
		}
	case 2:
		for i := 2; i < len(x); i++ {
			res[i] = x[i] - 2*x[i-1] + x[i-2]
		}
	case 3:
		for i := 3; i < len(x); i++ {
			res[i] = x[i] - 3*x[i-1] + 3*x[i-2] - x[i-3]
		}
	case 4:
		for i := 4; i < len(x); i++ {
			res[i] = x[i] - 4*x[i-1] + 6*x[i-2] - 4*x[i-3] + x[i-4]
		}
	}
}

// tukey returns the window of the length n that the reference encoder uses by
// default: a Tukey window with a taper of half its length.
func (e *encoder) window(n int) []float64 {
	if w, ok := e.win[n]; ok {
		return w
	}
	w := make([]float64, n)
	taper := n / 4 // Tukey(0.5): a quarter of the window at each end
	for i := range w {
		w[i] = 1
	}
	if taper > 0 {
		for i := 0; i < taper; i++ {
			v := 0.5 - 0.5*math.Cos(math.Pi*float64(i)/float64(taper))
			w[i], w[n-1-i] = v, v
		}
	}
	e.win[n] = w
	return w
}

// lpcSearch tries the linear predictors of the orders 1 to maxOrder.
func (c *chanEnc) lpcSearch(e *encoder, x []int32, bps, wb, maxOrder int) {
	n := len(x)
	p := &c.plan
	w := e.window(n)
	if cap(e.wbuf) < n {
		e.wbuf = make([]float64, n)
	}
	d := e.wbuf[:n]
	for i, v := range x {
		d[i] = float64(float64(v) * w[i])
	}
	ac := e.autoc[:maxOrder+1]
	for lag := range ac {
		var s float64
		for i := lag; i < n; i++ {
			s += float64(d[i] * d[i-lag])
		}
		ac[lag] = s
	}
	if ac[0] == 0 {
		return
	}
	ac[0] += float64(ac[0] * 1e-9)
	orders := levinson(&e.lpc, ac, maxOrder)
	prec := precisionFor(n)
	for order := 1; order <= orders; order++ {
		var q [maxLPCOrder]int32
		shift, ok := quantizeCoefs(e.lpc[order-1][:order], prec, q[:order])
		if !ok {
			continue
		}
		res := c.resB
		if !lpcResidual(res, x, q[:order], uint(shift)) {
			continue
		}
		bits, po, m := c.riceCost(res, order)
		total := 8 + wb + order*bps + 4 + 5 + order*prec + bits
		if total < p.bits {
			p.kind, p.order, p.pOrder, p.method, p.bits = kindLPC, order, po, m, total
			p.prec, p.shift = prec, shift
			p.coefs = [maxLPCOrder]int32{}
			copy(p.coefs[:], q[:order])
			c.resA, c.resB = c.resB, c.resA
			p.res = c.resA
		}
	}
}

// precisionFor is the precision of the coefficients, in bits, the reference
// encoder chooses for a block of n samples.
func precisionFor(n int) int {
	switch {
	case n <= 192:
		return 7
	case n <= 384:
		return 8
	case n <= 576:
		return 9
	case n <= 1152:
		return 10
	case n <= 2304:
		return 11
	case n <= 4608:
		return 12
	}
	return 13
}

// levinson computes by Levinson-Durbin recursion the predictors of the orders
// 1 to max from the autocorrelation ac; row i of lp has those of order i+1,
// ready to multiply the samples before the predicted one, nearest first. It
// returns the number of orders it computed.
func levinson(lp *[maxLPCOrder][maxLPCOrder]float64, ac []float64, max int) int {
	var a [maxLPCOrder]float64
	err := ac[0]
	for i := 0; i < max; i++ {
		r := -ac[i+1]
		for j := 0; j < i; j++ {
			r -= float64(a[j] * ac[i-j])
		}
		r /= err
		a[i] = r
		for j := 0; j < i>>1; j++ {
			t := a[j]
			a[j] += float64(r * a[i-1-j])
			a[i-1-j] += float64(r * t)
		}
		if i&1 != 0 {
			j := i >> 1
			a[j] += float64(a[j] * r)
		}
		err *= 1 - float64(r*r)
		for j := 0; j <= i; j++ {
			lp[i][j] = -a[j]
		}
		if err <= 0 {
			return i + 1
		}
	}
	return max
}

// quantizeCoefs turns the coefficients into integers of prec bits and a shift,
// carrying the rounding error from one to the next.
func quantizeCoefs(lp []float64, prec int, q []int32) (shift int, ok bool) {
	cmax := 0.0
	for _, v := range lp {
		cmax = math.Max(cmax, math.Abs(v))
	}
	if !(cmax > 0) || math.IsInf(cmax, 0) {
		return 0, false
	}
	_, exp := math.Frexp(cmax)
	shift = prec - exp - 1
	if shift > 15 {
		shift = 15
	}
	if shift < 0 {
		return 0, false
	}
	qmax := int32(1)<<(prec-1) - 1
	qmin := -qmax - 1
	scale := float64(int64(1) << uint(shift))
	var carry float64
	for i, v := range lp {
		carry += float64(v * scale)
		r := int32(math.Round(carry))
		if r > qmax {
			r = qmax
		} else if r < qmin {
			r = qmin
		}
		carry -= float64(r)
		q[i] = r
	}
	return shift, true
}

// lpcResidual fills res with the warm-up samples and the prediction errors,
// and returns false if one does not fit in 32 bits.
func lpcResidual(res, x []int32, q []int32, shift uint) bool {
	order := len(q)
	copy(res[:order], x[:order])
	var rev [maxLPCOrder]int64
	for j, c := range q {
		rev[order-1-j] = int64(c)
	}
	r := rev[:order]
	for i := order; i < len(x); i++ {
		w := x[i-order : i]
		w = w[:len(r)]
		var s0, s1 int64
		j := 0
		for ; j+1 < len(r); j += 2 {
			s0 += r[j] * int64(w[j])
			s1 += r[j+1] * int64(w[j+1])
		}
		if j < len(r) {
			s0 += r[j] * int64(w[j])
		}
		v := int64(x[i]) - (s0+s1)>>shift
		if v != int64(int32(v)) || v == math.MinInt32 {
			return false
		}
		res[i] = int32(v)
	}
	return true
}

// Rice coding of the residual.

func zigzag(r int32) uint32 { return uint32(r<<1) ^ uint32(r>>31) }

// partitionLimit is the highest partition order that the n samples allow
// after a predictor of the given order.
func partitionLimit(n, order int) int {
	p := maxPartitionOrder
	for p > 0 && (n%(1<<uint(p)) != 0 || n>>uint(p) <= order) {
		p--
	}
	return p
}

// riceCost estimates the bits of the residual res[order:] with the best
// partition order and method.
func (c *chanEnc) riceCost(res []int32, order int) (bitsN, pOrder, method int) {
	n := len(res)
	maxP := partitionLimit(n, order)
	parts := 1 << uint(maxP)
	size := n >> uint(maxP)
	for i := 0; i < parts; i++ {
		lo, hi := i*size, (i+1)*size
		if i == 0 {
			lo = order
		}
		var s uint64
		for _, r := range res[lo:hi] {
			s += uint64(zigzag(r))
		}
		c.sums[i] = s
	}
	best := math.MaxInt
	for p := maxP; ; p-- {
		parts := 1 << uint(p)
		size := n >> uint(p)
		for m := 0; m < 2; m++ {
			kmax, pb := 14, 4
			if m == 1 {
				kmax, pb = 30, 5
			}
			total := 6
			for i := 0; i < parts; i++ {
				cnt := size
				if i == 0 {
					cnt -= order
				}
				total += pb + partitionBits(c.sums[i], cnt, kmax)
			}
			if total < best {
				best, pOrder, method = total, p, m
			}
		}
		if p == 0 {
			break
		}
		for i := 0; i < parts/2; i++ {
			c.sums[i] = c.sums[2*i] + c.sums[2*i+1]
		}
	}
	return best, pOrder, method
}

// partitionBits estimates the size of a partition of cnt residuals whose
// zigzag values add up to sum, with the best Rice parameter up to kmax.
func partitionBits(sum uint64, cnt, kmax int) int {
	if cnt <= 0 {
		return 0
	}
	k0 := 0
	if mean := sum / uint64(cnt); mean > 0 {
		k0 = bits.Len64(mean) - 1
	}
	best := math.MaxInt
	for k := max(0, k0-1); k <= k0+1 && k <= kmax; k++ {
		if b := cnt*(k+1) + int(sum>>uint(k)); b < best {
			best = b
		}
	}
	if best == math.MaxInt { // k0 is beyond kmax
		best = cnt*(kmax+1) + int(sum>>uint(kmax))
	}
	return best
}

// refine chooses the Rice parameters of the plan with the real sizes and
// sets its exact size.
func (c *chanEnc) refine(p *subframe, n int) {
	res := p.res
	order := p.order
	parts := 1 << uint(p.pOrder)
	size := n >> uint(p.pOrder)
	kmax, pb := 14, 4
	if p.method == 1 {
		kmax, pb = 30, 5
	}
	p.params = p.params[:0]
	total := 6
	for i := 0; i < parts; i++ {
		lo, hi := i*size, (i+1)*size
		if i == 0 {
			lo = order
		}
		part := res[lo:hi]
		var sum uint64
		for _, r := range part {
			sum += uint64(zigzag(r))
		}
		k0 := 0
		if len(part) > 0 {
			if mean := sum / uint64(len(part)); mean > 0 {
				k0 = bits.Len64(mean) - 1
			}
		}
		k0 = min(k0, kmax)
		kLo := max(0, k0-1)
		kHi := min(kmax, k0+1)
		var cost [3]int
		for _, r := range part {
			u := zigzag(r)
			for j := 0; j <= kHi-kLo; j++ {
				cost[j] += int(u >> uint(kLo+j))
			}
		}
		bestK, bestB := kLo, math.MaxInt
		for j := 0; j <= kHi-kLo; j++ {
			if b := len(part)*(kLo+j+1) + cost[j]; b < bestB {
				bestK, bestB = kLo+j, b
			}
		}
		p.params = append(p.params, uint8(bestK))
		total += pb + bestB
	}
	wb := wastedBits(p.wasted)
	base := 8 + wb + order*p.bps + total
	if p.kind == kindLPC {
		base += 4 + 5 + order*p.prec
	}
	p.bits = base
}

// write writes the subframe of n samples.
func (p *subframe) write(w *bitWriter, n int) {
	typ := uint64(0)
	switch p.kind {
	case kindVerbatim:
		typ = 1
	case kindFixed:
		typ = 8 + uint64(p.order)
	case kindLPC:
		typ = 32 + uint64(p.order-1)
	}
	w.write(typ<<1|b2u(p.wasted > 0), 8) // padding bit, type, wasted flag
	if p.wasted > 0 {
		w.unary(uint(p.wasted - 1))
	}
	ub := uint(p.bps)
	switch p.kind {
	case kindConstant:
		w.writeSigned(int64(p.constant), ub)
		return
	case kindVerbatim:
		for _, v := range p.x[:n] {
			w.writeSigned(int64(v), ub)
		}
		return
	}
	for _, v := range p.x[:p.order] {
		w.writeSigned(int64(v), ub)
	}
	if p.kind == kindLPC {
		w.write(uint64(p.prec-1), 4)
		w.write(uint64(p.shift), 5)
		for _, c := range p.coefs[:p.order] {
			w.writeSigned(int64(c), uint(p.prec))
		}
	}
	w.write(uint64(p.method), 2)
	w.write(uint64(p.pOrder), 4)
	pb := uint(4)
	if p.method == 1 {
		pb = 5
	}
	size := n >> uint(p.pOrder)
	for i, k := range p.params {
		w.write(uint64(k), pb)
		lo, hi := i*size, (i+1)*size
		if i == 0 {
			lo = p.order
		}
		ku := uint(k)
		mask := uint32(1)<<ku - 1
		for _, r := range p.res[lo:hi] {
			u := zigzag(r)
			q := uint(u >> ku)
			if q+1+ku <= 32 {
				w.write(uint64(1)<<ku|uint64(u&mask), q+1+ku)
			} else {
				w.unary(q)
				w.write(uint64(u&mask), ku)
			}
		}
	}
}

func b2u(b bool) uint64 {
	if b {
		return 1
	}
	return 0
}
