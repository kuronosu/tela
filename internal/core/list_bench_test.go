package core

import (
	"fmt"
	"testing"

	"github.com/kuronosu/tela/internal/gfx"
)

// taskList is a list of rows as an app has: a border, a box, two texts and
// a badge each, in a scroll container that fills the window. The tasks are
// numbered from first.
func taskList(rows, first int) Node {
	kids := []Child{Class("flex flex-col p-4 gap-2")}
	for i := range rows {
		kids = append(kids, div(Key(i), Class("flex items-center gap-3 rounded-lg border border-slate-200 bg-white px-3 py-2 shadow-sm"),
			div(Class("size-4 rounded border border-slate-400")),
			div(Class("flex-1 flex flex-col"),
				div(Class("text-sm font-medium text-slate-900"), Text(fmt.Sprintf("Task number %d", first+i))),
				div(Class("text-xs text-slate-500"), Text(fmt.Sprintf("Due in %d days, with a note", first+i%30)))),
			div(Class("rounded-full bg-indigo-100 px-2 text-xs text-indigo-700"), Text("open"))))
	}
	return div(Key("list"), Class("h-screen overflow-y-auto"), div(kids...))
}

// BenchmarkListFirstFrame is the first frame of a list of 300 rows: build,
// styles, layout and record. Each has tasks no frame before it had, as a
// page that opens: what the text layer keeps of shaped text only helps
// within the frame.
func BenchmarkListFirstFrame(b *testing.B) {
	b.ReportAllocs()
	first := 10000
	for b.Loop() {
		tr := newTestTree(b, 800, 600, taskList(300, first), nil)
		tr.Frame()
		first += 300
	}
}

// BenchmarkListScroll scrolls it by a wheel notch a frame: some of the
// frames record more of the list.
func BenchmarkListScroll(b *testing.B) {
	tr := newTestTree(b, 800, 600, taskList(300, 0), nil)
	tr.Frame()
	s := keyed(tr, "list").box.scr
	dir := float32(wheelNotch)
	b.ReportAllocs()
	for b.Loop() {
		if s.pos.Y+dir > s.max.Y || s.pos.Y+dir < 0 {
			dir = -dir
		}
		tr.setScroll(s, s.pos.Add(gfx.Point{Y: dir}))
		tr.Frame()
	}
}

// BenchmarkListRecord places and records it again, with nothing else to do.
func BenchmarkListRecord(b *testing.B) {
	tr := newTestTree(b, 800, 600, taskList(300, 0), nil)
	tr.Frame()
	b.ReportAllocs()
	for b.Loop() {
		tr.lay.needFull = true
		tr.paintPhase(true)
	}
}
