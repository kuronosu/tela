package kit_test

import (
	"bytes"
	"fmt"
	"image"
	"image/draw"
	"testing"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/kit"
	"github.com/kuronosu/tela/telatest"
)

// pinnedTable is a table with sticky columns at both ends, a footer with a
// span, a caption and a selected row, in a container of 380 by 200 px.
func pinnedTable(rows int, extra func(*kit.Table[trow])) kit.Table[trow] {
	s := stickySpec(rows)
	s.cols[4].sticky = true
	s.cols[5].sticky, s.cols[5].width = true, "80px"
	s.footer = []tfoot{{"Total", 3}, {"3 banks", 1}, {"USD", 1}, {"$12,500", 1}}
	t := s.component()
	t.RowHeight = 37
	t.Selected = func(r trow) bool { return r.i == 2 }
	t.Class = "h-[200px] w-[460px] rounded-md border border-border"
	if extra != nil {
		extra(&t)
	}
	return t
}

func mountPinned(t testing.TB, dir string, c tela.Component, opts ...telatest.Option) *telatest.App {
	t.Helper()
	opts = append([]telatest.Option{telatest.Size(500, 240), telatest.Theme(kit.Theme()), telatest.RootClass("bg-background text-foreground"),
		telatest.InstantScroll()}, opts...)
	return telatest.MountFunc(t, func() tela.Node { return h.Div(h.Class("p-5"), h.Dir(dir), c) }, opts...)
}

// With sticky columns a virtual table shows the pixels of a table that
// builds every row: at rest, scrolled both ways, with the pointer over a row
// and sorted. (At the end they are 1 px apart: the last row, without its
// border, is as tall as the others in a virtual table.)
func TestTableVirtualStickyAsPlain(t *testing.T) {
	t.Parallel()
	plain := func(tb *kit.Table[trow]) { tb.RowHeight = 0 }
	for _, tc := range []struct {
		name string
		dir  string
		opts []telatest.Option
	}{
		{"ltr", "ltr", nil},
		{"rtl dark", "rtl", []telatest.Option{telatest.Dark()}},
		{"classic bars", "ltr", []telatest.Option{telatest.ClassicScrollbars()}},
		{"classic bars rtl", "rtl", []telatest.Option{telatest.ClassicScrollbars()}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			pa := mountPinned(t, tc.dir, pinnedTable(60, plain), tc.opts...)
			va := mountPinned(t, tc.dir, pinnedTable(60, nil), tc.opts...)
			if p, v := pa.Count(telatest.ByRole("row", "")), va.Count(telatest.ByRole("row", "")); p != 62 || v > 25 {
				t.Fatalf("the plain table has %d rows and the virtual one %d, want 62 and the ones in view", p, v)
			}
			dx := float32(60)
			if tc.dir == "rtl" {
				dx = -dx
			}
			root := telatest.ByTestID("s-table")
			for _, step := range []struct {
				name string
				do   func(a *telatest.App)
			}{
				{"at rest", func(a *telatest.App) {}},
				{"scrolled sideways", func(a *telatest.App) { a.Scroll(root, dx, 0) }},
				{"scrolled both ways", func(a *telatest.App) { a.Scroll(root, dx, 130) }},
				{"hovered", func(a *telatest.App) { a.MouseMove(250, 120) }},
				{"sorted", func(a *telatest.App) { a.Click(telatest.ByRole("button", "Amount")) }},
			} {
				for _, a := range []*telatest.App{pa, va} {
					step.do(a)
					a.Advance(2 * time.Second) // the bars and the colors' transitions
				}
				if !bytes.Equal(pa.Screenshot().Pix, va.Screenshot().Pix) {
					t.Errorf("%s: the virtual table does not have the pixels of the plain one", step.name)
				}
			}
		})
	}
}

// The tree of a virtual table with sticky columns is that of a plain one
// when its rows are few enough to be all in it.
func TestTableVirtualStickyAria(t *testing.T) {
	t.Parallel()
	pa := mountPinned(t, "ltr", pinnedTable(6, func(tb *kit.Table[trow]) { tb.RowHeight = 0 }))
	va := mountPinned(t, "ltr", pinnedTable(6, nil))
	if p, v := pa.AriaSnapshot(), va.AriaSnapshot(); p != v {
		t.Errorf("the plain table:\n%s\nthe virtual one:\n%s", p, v)
	}
	empty := func(tb *kit.Table[trow]) { tb.Rows, tb.Empty = nil, h.Text("No results.") }
	pa = mountPinned(t, "ltr", pinnedTable(0, func(tb *kit.Table[trow]) { empty(tb); tb.RowHeight = 0 }))
	va = mountPinned(t, "ltr", pinnedTable(0, empty))
	if p, v := pa.AriaSnapshot(), va.AriaSnapshot(); p != v {
		t.Errorf("empty, the plain table:\n%s\nthe virtual one:\n%s", p, v)
	}
	if !bytes.Equal(pa.Screenshot().Pix, va.Screenshot().Pix) {
		t.Errorf("an empty virtual table does not have the pixels of the plain one")
	}
}

// The last columns stick to the end edge, each before the ones after it, in
// the header, the rows and the footer.
func TestTableStickyEndColumns(t *testing.T) {
	t.Parallel()
	for _, dir := range []string{"ltr", "rtl"} {
		for _, height := range []float32{0, 37} {
			t.Run(fmt.Sprintf("%s RowHeight %v", dir, height), func(t *testing.T) {
				t.Parallel()
				app := mountPinned(t, dir, pinnedTable(20, func(tb *kit.Table[trow]) { tb.RowHeight = height }))
				root := app.Bounds(telatest.ByTestID("s-table"))
				// edge is the distance from the end of a box to the end edge.
				edge := func(id string) float32 {
					b := app.Bounds(telatest.ByTestID(id))
					if dir == "rtl" {
						return b.X - (root.X + 1)
					}
					return root.X + root.Width - 1 - (b.X + b.Width)
				}
				check := func(when string, row int) {
					t.Helper()
					for _, id := range []string{"s-h", fmt.Sprintf("s-r%dc", row)} {
						if e4, e5 := edge(id+"4"), edge(id+"5"); e4 != 80 || e5 != 0 {
							t.Errorf("%s: %s4 and %s5 are %v and %v px from the end edge, want 80 and 0", when, id, id, e4, e5)
						}
					}
				}
				check("at rest", 1)
				method := edge("s-h2")
				dx := float32(50)
				if dir == "rtl" {
					dx = -dx
				}
				app.Scroll(telatest.ByTestID("s-table"), dx, 111)
				check("scrolled", 4)
				if e := edge("s-h2"); e != method+50 {
					t.Errorf("a column that does not stick is %v px from the end edge after scrolling 50, was %v", e, method)
				}
				app.Scroll(telatest.ByTestID("s-table"), 0, 1e6)
				if e4, e5 := edge("s-f4"), edge("s-f5"); e4 != 80 || e5 != 0 {
					t.Errorf("the footer cells are %v and %v px from the end edge, want 80 and 0", e4, e5)
				}
			})
		}
	}
}

// Tab reaches the rows of a virtual table with sticky columns in order, past
// the ones built at first, and a selection by the pointer names its row.
func TestTableVirtualStickyKeyboard(t *testing.T) {
	t.Parallel()
	clicked := -1
	app := mountPinned(t, "ltr", pinnedTable(100, func(tb *kit.Table[trow]) {
		tb.RowProps = func(r trow) tela.Child {
			return tela.MergeProps(h.OnClick(func() { clicked = r.i }), h.TabIndex(0), h.AriaLabel(fmt.Sprintf("order %d", r.i)))
		}
	}))
	app.Click(telatest.ByTestID("s-r1c5"))
	if clicked != 1 {
		t.Errorf("a click on a sticky cell of row 1 reached the handler of row %d", clicked)
	}
	app.Focus(telatest.ByRole("button", "Amount"))
	for i := range 30 {
		app.Press("Tab")
		app.ExpectFocused(telatest.ByRole("row", fmt.Sprintf("order %d", i)))
	}
	root, row := app.Bounds(telatest.ByTestID("s-table")), app.Bounds(telatest.ByTestID("s-r29c0"))
	if row.Y < root.Y+40 || row.Y+row.Height > root.Y+root.Height {
		t.Errorf("the focused row is at %v, out of the table's view %v", row, root)
	}
}

// Columns that share the space keep their width as rows come and go: a wide
// text far below does not widen them.
func TestTableVirtualStickyColumnsKeepTheirWidth(t *testing.T) {
	t.Parallel()
	app := mountPinned(t, "ltr", pinnedTable(200, func(tb *kit.Table[trow]) {
		tb.Columns[4].Width = "" // the inner sticky column of a side needs no px
		tb.Rows[150].v[4] = "A bank with a name that is much wider than the column it is in"
	}))
	w := app.Bounds(telatest.ByTestID("s-h4")).Width
	app.Scroll(telatest.ByTestID("s-table"), 0, 148*37)
	if g := app.Bounds(telatest.ByTestID("s-r150c4")).Width; g != w || app.Bounds(telatest.ByTestID("s-h4")).Width != w {
		t.Errorf("the column is %v px wide with the wide text in view, was %v", g, w)
	}
}

// FooterClass keeps the footer in view, over the rows.
func TestTableVirtualStickyFooterInView(t *testing.T) {
	t.Parallel()
	app := mountPinned(t, "ltr", pinnedTable(200, func(tb *kit.Table[trow]) {
		for i := range tb.Columns {
			tb.Columns[i].FooterClass = "sticky bottom-0 bg-background"
		}
	}))
	root := app.Bounds(telatest.ByTestID("s-table"))
	for _, x := range []float32{0, 60} {
		app.Scroll(telatest.ByTestID("s-table"), x, 500)
		for _, id := range []string{"s-f0", "s-f3", "s-f4", "s-f5"} {
			if b := app.Bounds(telatest.ByTestID(id)); b.Y+b.Height != root.Y+root.Height-1 {
				t.Errorf("the footer cell %s ends at y=%v, the table at %v", id, b.Y+b.Height, root.Y+root.Height-1)
			}
		}
		amount := app.Bounds(telatest.ByTestID("s-f5"))
		app.ExpectText("$12,500")
		if amount.X+amount.Width != root.X+root.Width-1 {
			t.Errorf("the last footer cell is at %v, not at the end edge", amount)
		}
	}
}

// What scrolls under the sticky cells of the footer does not show through them,
// with the pointer over the footer too.
func TestTableStickyFooterOpaque(t *testing.T) {
	t.Parallel()
	mount := func(under string) *telatest.App {
		app := mountPinned(t, "ltr", pinnedTable(1, func(tb *kit.Table[trow]) {
			tb.RowHeight = 0
			tb.Columns[3].Footer = h.Text(under)
		}))
		app.Scroll(telatest.ByTestID("s-table"), 60, 0)
		app.Hover(telatest.ByTestID("s-f5"))
		app.Advance(2 * time.Second)
		return app
	}
	with, without := mount("3 banks"), mount("")
	b := with.Bounds(telatest.ByTestID("s-f4"))
	clip := image.Rect(int(b.X), int(b.Y), int(b.X+b.Width), int(b.Y+b.Height))
	shot := func(a *telatest.App) []byte {
		m := image.NewRGBA(clip)
		draw.Draw(m, clip, a.Screenshot(), clip.Min, draw.Src)
		return m.Pix
	}
	if !bytes.Equal(shot(with), shot(without)) {
		t.Error("the text under a sticky footer cell shows through it")
	}
}

func TestTableVirtualStickyGolden(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, dir, scheme string
	}{{"light", "ltr", "light"}, {"dark", "ltr", "dark"}, {"rtl", "rtl", "light"}} {
		opts := []telatest.Option{}
		if tc.scheme == "dark" {
			opts = append(opts, telatest.Dark())
		}
		app := mountPinned(t, tc.dir, pinnedTable(5000, func(tb *kit.Table[trow]) {
			tb.Selected = func(r trow) bool { return r.i == 1002 }
		}), opts...)
		dx := float32(60)
		if tc.dir == "rtl" {
			dx = -dx
		}
		app.Scroll(telatest.ByTestID("s-table"), dx, 1000*37)
		app.MouseMove(250, 200)
		app.Advance(2 * time.Second)
		app.GoldenScales("table_virtual_sticky_"+tc.name, schemeScales(tc.scheme)...)
	}
}

// wideTable is a table of 20 columns of 120 px, the first two and the last
// one sticky.
func wideTable(rows int, height float32) kit.Table[trow] {
	data := make([]trow, rows)
	for i := range data {
		data[i] = trow{i: i}
	}
	cols := make([]kit.Column[trow], 20)
	for c := range cols {
		cols[c] = kit.Column[trow]{Header: fmt.Sprintf("Column %d", c), Width: "120px", Sticky: c < 2 || c == 19,
			Cell: func(r trow) tela.Node { return h.Text(fmt.Sprintf("Cell %d %d", r.i, c)) }}
	}
	return kit.Table[trow]{Rows: data, RowKey: func(r trow) any { return r.i }, Columns: cols, RowHeight: height,
		Class: "min-h-0 flex-1 rounded-md border border-border"}
}

func wideOps() map[string]func(r *perfRig, i int) {
	wheel := func(dx, dy float32, turn int) func(r *perfRig, i int) {
		return func(r *perfRig, i int) {
			d := platform.Point{X: dx, Y: dy}
			if i/turn%2 == 1 {
				d = platform.Point{X: -dx, Y: -dy}
			}
			r.tree.HandleScroll(platform.ScrollEvent{Pos: platform.Point{X: 500, Y: 300}, Delta: d, Phase: platform.ScrollPhaseUpdate, Time: r.now})
		}
	}
	return map[string]func(r *perfRig, i int){
		"sideways": wheel(12, 0, 60), "sideways-fast": wheel(100, 0, 12), "scroll": wheel(0, 12, 60), "fling": wheel(0, 100, 50),
	}
}

// A frame that scrolls a virtual table sideways only paints, however many
// rows it has. It is not parallel: a perfPage sets perfBump, which
// TestTableFrameWork uses.
func TestTableVirtualStickyScrollWork(t *testing.T) {
	r, _ := newPerfRig(t, perfPage{table: wideTable(100_000, 37)})
	for i := range 4 {
		before := r.tree.Stats()
		wideOps()["sideways"](r, i)
		r.frame()
		if w := statsOf(before, r.tree.Stats()); w.Paints != 1 || w.Builds+w.LaidOut+w.Remapped+w.Styles != 0 {
			t.Errorf("a frame of a sideways scroll did more than paint: %+v", w)
		}
	}
}

// BenchmarkTableWide scrolls a table of 20 columns, three of them sticky.
func BenchmarkTableWide(b *testing.B) {
	for _, tc := range []struct {
		rows   int
		height float32
	}{{240, 0}, {100_000, 37}} {
		for _, op := range []string{"sideways", "sideways-fast", "scroll", "fling"} {
			b.Run(fmt.Sprintf("rows=%d/%s", tc.rows, op), func(b *testing.B) {
				perfCase(b, perfPage{table: wideTable(tc.rows, tc.height)}, wideOps()[op])
			})
		}
	}
}
