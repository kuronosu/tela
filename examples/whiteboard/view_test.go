//go:build !js

package main

import (
	"math"
	"testing"
)

func same(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

// What is under the pointer stays there when the zoom changes, at its limits
// too.
func TestZoomKeepsThePlace(t *testing.T) {
	p := pt{311, 207}
	for _, v := range []View{{0, 0, 1}, {-830, 412, .37}, {20, -99, minZoom}, {5, 5, maxZoom}} {
		at := v.board(p)
		for _, zoom := range []float64{.001, .1, .5, 1, 2.7, 4, 99} {
			next := v.zoom(zoom, p)
			if next.Zoom < minZoom || next.Zoom > maxZoom {
				t.Errorf("a zoom of %v", next.Zoom)
			}
			if on := next.screen(at); !same(on.X, p.X) || !same(on.Y, p.Y) {
				t.Errorf("%v to %v: %v moved to %v", v, zoom, p, on)
			}
		}
	}
	v := View{10, 20, 2}.pan(pt{5, -5})
	if v != (View{15, 15, 2}) {
		t.Error(v)
	}
}

func TestFitShowsAll(t *testing.T) {
	for _, b := range []Box{{0, 0, 100, 100}, {-4000, 900, 9000, 200}, {70, 90, 10, 6000}, {5, 5, 0, 0}} {
		for _, size := range [][2]float64{{1280, 800}, {390, 780}} {
			v := fit(b, size[0], size[1])
			room := free(size[0], size[1])
			if on := v.box(b); v.Zoom > minZoom && !room.grow(1e-6).holds(on) || v.Zoom > 1 {
				t.Errorf("%v on %v is at %v with %v", b, size, on, v.Zoom)
			}
		}
	}
}

// At no zoom are there thousands of lines, or numbers over each other.
func TestStepsOfPaper(t *testing.T) {
	for zoom := minZoom; zoom <= maxZoom; zoom *= 1.03 {
		if grid := gridStep(zoom) * zoom; grid < 12 {
			t.Errorf("at %v the lines of the grid are %v pixels apart", zoom, grid)
		}
		if ruler := rulerStep(zoom) * zoom; ruler < 70 || ruler > 200 {
			t.Errorf("at %v the numbers of the rulers are %v pixels apart", zoom, ruler)
		}
	}
}
