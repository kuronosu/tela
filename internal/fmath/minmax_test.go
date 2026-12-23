package fmath

import (
	"math"
	"testing"
)

func TestMinMax(t *testing.T) {
	vs := []float64{0, math.Copysign(0, -1), 1, -1, 1.5, math.Inf(1), math.Inf(-1), math.NaN(), math.SmallestNonzeroFloat32}
	same := func(a, b float64) bool {
		return math.Float64bits(a) == math.Float64bits(b) || a != a && b != b
	}
	for _, a := range vs {
		for _, b := range vs {
			a32, b32 := float32(a), float32(b)
			if !same(Min(a, b), min(a, b)) || !same(Max(a, b), max(a, b)) ||
				!same(float64(Min32(a32, b32)), float64(min(a32, b32))) || !same(float64(Max32(a32, b32)), float64(max(a32, b32))) {
				t.Errorf("%v, %v: %v %v %v %v", a, b, Min(a, b), Max(a, b), Min32(a32, b32), Max32(a32, b32))
			}
		}
	}
}

var sink float32

func BenchmarkMinMax(b *testing.B) {
	vs := [8]float32{0, 3, 0, 7.5, -2, 0, 12, 1}
	b.Run("builtin", func(b *testing.B) {
		for i := range b.N {
			sink += min(vs[i&7], vs[(i+1)&7]) + max(vs[i&7], vs[(i+3)&7])
		}
	})
	b.Run("fmath", func(b *testing.B) {
		for i := range b.N {
			sink += Min32(vs[i&7], vs[(i+1)&7]) + Max32(vs[i&7], vs[(i+3)&7])
		}
	})
}
