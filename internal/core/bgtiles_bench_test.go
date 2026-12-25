package core

import (
	"fmt"
	"testing"

	"github.com/kuronosu/tela/internal/gfx"
)

// dots is a page of dots under a scroll container that fills the window: a
// background of size px tiles, 60 px taller than the window.
func dots(size int) Node {
	return div(Key("list"), Class("h-screen overflow-y-auto bg-white"),
		div(Class(fmt.Sprintf("h-[calc(100vh+60px)] bg-[radial-gradient(#000_1px,transparent_1px)] bg-[size:%dpx_%dpx]", size, size))))
}

// eachDots runs f for the pages of dots the benchmarks measure.
func eachDots(b *testing.B, f func(b *testing.B, size int, w, h float32)) {
	for _, win := range [][2]float32{{1920, 1080}, {3840, 2160}} {
		for _, size := range []int{8, 20} {
			b.Run(fmt.Sprintf("%dpx/%gx%g", size, win[0], win[1]), func(b *testing.B) { f(b, size, win[0], win[1]) })
		}
	}
}

// BenchmarkDotsWhole rasterizes the whole window of a page of dots.
func BenchmarkDotsWhole(b *testing.B) {
	eachDots(b, func(b *testing.B, size int, w, h float32) {
		tr := newTestTree(b, w, h, dots(size), nil)
		rasterBench(b, tr, w, h, 1, true, scrollDots(tr))
	})
}

// BenchmarkDotsScroll brings the window to a page of dots scrolled by 5 px.
func BenchmarkDotsScroll(b *testing.B) {
	eachDots(b, func(b *testing.B, size int, w, h float32) {
		tr := newTestTree(b, w, h, dots(size), nil)
		rasterBench(b, tr, w, h, 1, false, scrollDots(tr))
	})
}

// scrollDots moves the page of tr by 5 px, down and up.
func scrollDots(tr *Tree) func() {
	tr.Frame()
	s, dir := keyed(tr, "list").box.scr, float32(5)
	return func() {
		if y := s.pos.Y + dir; y > s.max.Y || y < 0 {
			dir = -dir
		}
		tr.setScroll(s, s.pos.Add(gfx.Point{Y: dir}))
	}
}

// BenchmarkDotsRecord records the page of dots again, as when its box
// changes.
func BenchmarkDotsRecord(b *testing.B) {
	eachDots(b, func(b *testing.B, size int, w, h float32) {
		tr := newTestTree(b, w, h, dots(size), nil)
		tr.Frame()
		b.ReportAllocs()
		for b.Loop() {
			tr.ReferenceFrame(false)
		}
	})
}
