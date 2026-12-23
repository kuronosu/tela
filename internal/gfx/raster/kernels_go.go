//go:build !(goexperiment.simd && wasm && !go1.28)

package raster

func blendSolid(row []uint8, c [4]uint8, mask []uint8)           { blendSolidGo(row, c, mask) }
func blendPixels(row, src []uint8, op uint8, mask []uint8)       { blendPixelsGo(row, src, op, mask) }
func (b *blitter) blendColor(row []uint8, c [4]uint8, cov uint8) { b.blendColorGo(row, c, cov) }
func mulCov(out, a, b []uint8)                                   { mulCovGo(out, a, b) }
func scaleCov(out, a []uint8, k uint8)                           { scaleCovGo(out, a, k) }
func reversePixels(dst, src []uint8)                             { reversePixelsGo(dst, src) }

func fracLine4(src, dst []uint16, n, p, m int, a, b uint64) { fracLine4Go(src, dst, n, p, m, a, b) }
func boxLine(src, dst []uint16, n, nch, p, l, r int)        { boxLineGo(src, dst, n, nch, p, l, r) }
func fracRow(out []uint16, acc []uint32, lo, hi, top []uint16, a, b uint64) {
	fracRowGo(out, acc, lo, hi, top, a, b)
}
func boxRow(out []uint16, acc []uint32, add, sub []uint16, m uint64, half uint32) {
	boxRowGo(out, acc, add, sub, m, half)
}
func tapsRow(out, src []uint16, stride int, ws []int64) { tapsRowGo(out, src, stride, ws) }
func widen8(dst []uint16, src []uint8)                  { widen8Go(dst, src) }
func narrow8(dst []uint8, src []uint16)                 { narrow8Go(dst, src) }
func addRow(sums []uint64, row []uint8)                 { addRowGo(sums, row) }
func lerpBlocks(dst []uint64, row []uint16, ux, wx []uint32, f2 uint32) {
	lerpBlocksGo(dst, row, ux, wx, f2)
}
func lerpRows(dst []uint8, a, b []uint64, w0, w1 uint32, shift uint) {
	lerpRowsGo(dst, a, b, w0, w1, shift)
}

func blendTaps(dst []uint64, row []uint8, taps []imageTap) { blendTapsGo(dst, row, taps) }
func lerpSource(dst []uint8, h0, h1 []uint64, wy uint64)   { lerpSourceGo(dst, h0, h1, wy) }

func scaleRow(dst, a []float64, k float64)                 { scaleRowGo(dst, a, k) }
func addRowTimes(dst, a []float64, k float64)              { addRowTimesGo(dst, a, k) }
func addRowDiff(dst, a, b []float64, k float64)            { addRowDiffGo(dst, a, b, k) }
func addRowMinus(dst, a []float64, c, k float64)           { addRowMinusGo(dst, a, c, k) }
func subRow(dst, a []float64)                              { subRowGo(dst, a) }
func shadowCov(cov, want []uint8, v []float64, inset bool) { shadowCovGo(cov, want, v, inset) }
