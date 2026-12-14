package gfx

import (
	"strings"
	"testing"
)

func floodGraph(r Rect) *FilterGraph {
	return &FilterGraph{Region: r, Prims: []FilterPrim{{Op: FeFlood{Color: Color{R: 1, A: 1}}, Subregion: r}}}
}

// A graph layer paints its region without content, and bounds its content
// by the region.
func TestFilterGraphBounds(t *testing.T) {
	b := NewBuilder()
	b.PushTransform(Translate(5, 0))
	b.PushLayer(1, SrcOver, floodGraph(RectXYWH(10, 10, 20, 20)))
	b.PopLayer()
	b.PopTransform()
	dl := b.Finish()
	if got, want := dl.Bounds(), RectXYWH(15, 10, 20, 20); got != want {
		t.Errorf("bounds %v, want %v", got, want)
	}
	var sb strings.Builder
	if err := dl.Dump(&sb); err != nil || !strings.Contains(sb.String(), "graph(") {
		t.Errorf("dump without the graph (%v):\n%s", err, sb.String())
	}
}

// An invalid graph (an input that is not an earlier primitive, a value
// that is not finite) drops the layer.
func TestFilterGraphInvalid(t *testing.T) {
	for _, g := range []*FilterGraph{
		{Region: RectXYWH(0, 0, 10, 10), Prims: []FilterPrim{{Op: FeOffset{}, In: []FilterInput{0}}}},
		{Region: RectXYWH(0, 0, 10, 10), Prims: []FilterPrim{{Op: FeOffset{DX: inf32()}, In: []FilterInput{SourceGraphic}}}},
		{Region: RectXYWH(0, 0, 10, 10), Prims: []FilterPrim{{}}},
	} {
		b := NewBuilder()
		b.PushLayer(1, SrcOver, g)
		b.FillRect(RectXYWH(0, 0, 10, 10), Black)
		b.PopLayer()
		if dl := b.Finish(); dl.Len() != 0 {
			t.Errorf("%+v: recorded %d commands", g.Prims[0], dl.Len())
		}
	}
}

func inf32() float32 {
	var z float32
	return 1 / z
}

func TestFilterGraphMixedPanics(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("no panic for a graph mixed with a Blur")
		}
	}()
	b := NewBuilder()
	b.PushLayer(1, SrcOver, floodGraph(RectXYWH(0, 0, 1, 1)), Blur{StdDev: 1})
}
