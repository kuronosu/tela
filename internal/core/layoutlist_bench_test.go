package core

import (
	"image"
	"strings"
	"testing"

	"github.com/kuronosu/tela/internal/gfx"
)

// BenchmarkListContent is a frame that changes the content of one row of a
// list of 3000: what the layout checks of the row, of the list and of the
// other rows (layout.Engine.MarkContent).
func BenchmarkListContent(b *testing.B) {
	pics := [2]*gfx.Image{gfx.NewImage(image.NewRGBA(image.Rect(0, 0, 8, 6))), gfx.NewImage(image.NewRGBA(image.Rect(0, 0, 5, 9)))}
	words := [2]string{"short", "somewhat longer"}
	long := strings.Repeat("words that take more than a line ", 6)
	for _, c := range []struct {
		name, list string
		at         int // the row that changes
		row        func(i int) Node
	}{
		{"text", "flex flex-col", 1500, func(i int) Node { return div(Class("flex gap-2 p-1"), div(Class("size-8")), div(Text(words[i]))) }},
		{"image", "flex flex-col", 1500, func(i int) Node {
			return div(Class("flex gap-2 p-1"), img(Class("size-8"), SrcImage(pics[i])), div(Text("a")))
		}},
		{"image-block", "flex flex-col", 1500, func(i int) Node { return div(Class("p-1 h-10"), img(Class("max-h-8"), SrcImage(pics[i]))) }},
		{"badge", "flex flex-col", 1500, func(i int) Node {
			return div(Class("p-1"), Text(words[i]), span(Class("inline-block px-1"), Text("new")))
		}},
		{"badge-text", "flex flex-col", 1500, func(i int) Node {
			return div(Class("p-1"), Text("a"), span(Class("inline-block px-1"), Text(words[i])))
		}},
		{"anchored", "flex flex-col", 1500, func(i int) Node {
			return div(Class("relative p-1"), Text(words[i]), span(Class("absolute size-2")))
		}},
		{"wider", "flex flex-col items-start", 1500, func(i int) Node { return div(Text(words[i])) }},
		{"wider-block", "w-max", 1500, func(i int) Node { return div(Text(words[i])) }},
		{"taller-middle", "flex flex-col", 1500, func(i int) Node { return div(Class("p-1"), Text(long[:len(long)-100*i])) }},
		{"taller-last", "flex flex-col", 2999, func(i int) Node { return div(Class("p-1"), Text(long[:len(long)-100*i])) }},
		{"taller-last-block", "", 2999, func(i int) Node { return div(Class("p-1"), Text(long[:len(long)-100*i])) }},
		{"baseline-grid", "grid grid-cols-3 items-baseline", 151, func(i int) Node { return div(Text(words[i])) }},
	} {
		b.Run(c.name, func(b *testing.B) {
			var set func(int)
			rows := 3000
			if c.name == "baseline-grid" {
				rows = 300
			}
			kids := []Child{Class(c.list)}
			for i := range rows {
				if i == c.at {
					kids = append(kids, WithKey(Component(func() Node {
						n, s := UseStateSet(0)
						set = s
						return c.row(n)
					}), i))
					continue
				}
				kids = append(kids, WithKey(c.row(0), i))
			}
			tr := newTestTree(b, 800, 600, div(Class("h-screen overflow-y-auto"), div(kids...)), nil)
			tr.Frame()
			s0 := tr.Stats()
			i := 0
			for b.Loop() {
				i++
				set(i % 2)
				tr.Frame()
			}
			s1 := tr.Stats()
			b.ReportMetric(float64(s1.LaidOut-s0.LaidOut)/float64(i), "laidout")
			b.ReportMetric(float64(s1.Placed-s0.Placed)/float64(i), "placed")
		})
	}
}
