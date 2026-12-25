package core

import (
	"fmt"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/gfx"
)

// The cost of a one-node change of the semantics in a tree of about
// 10,000 elements (ADR-277): a checkbox's label (AriaLabel), its checked
// state (AriaChecked) or a text, in one row component of many, after the
// frame that applies it. BenchmarkSemanticsChange10k builds the semantics
// tree; BenchmarkAccessChange10k also converts it into the accessibility
// update a bridge receives.

// semBenchRow is the state of a row of semBenchList.
type semBenchRow struct {
	label, text string
	checked     bool
}

// semBenchList returns 1,428 rows (7 elements each: the component, the
// row, a checkbox, two spans and their texts) in groups of 20; set
// receives each row's state setter.
func semBenchList(set []func(semBenchRow)) Node {
	row := func(i int) Node {
		st, s := UseStateSet(semBenchRow{label: fmt.Sprintf("Row %d", i), text: fmt.Sprintf("Item number %d", i)})
		set[i] = s
		return div(Class("flex items-center gap-2 px-2 py-1"),
			div(Class("size-4"), Role("checkbox"), AriaChecked(st.checked), AriaLabel(st.label)),
			span(Class("grow"), Text(st.text)),
			span(Class("w-10 text-slate-500"), Textf("%d", i)))
	}
	groups := make([]Child, 0, len(set)/20+1)
	for g := 0; g < len(set); g += 20 {
		rows := make([]Child, 0, 20)
		for i := g; i < min(g+20, len(set)); i++ {
			rows = append(rows, WithKey(ComponentProps(row, i), i))
		}
		groups = append(groups, div(Role("group"), Class("flex flex-col"), Fragment(rows...)))
	}
	return div(Class("flex flex-col"), Fragment(groups...))
}

// semBenchChanges are the changes of the benchmarks, each with its undo.
var semBenchChanges = []struct {
	name string
	f    func(i int, r semBenchRow) semBenchRow
}{
	{"label", func(i int, r semBenchRow) semBenchRow { r.label = fmt.Sprintf("Row %d (%d)", 714, i&1); return r }},
	{"checked", func(i int, r semBenchRow) semBenchRow { r.checked = i&1 == 0; return r }},
	{"text", func(i int, r semBenchRow) semBenchRow { r.text = fmt.Sprintf("Item number 714 (%d)", i&1); return r }},
}

// benchSemanticsChange runs the change named change in a loop, timing
// what measure does after each frame.
func benchSemanticsChange(b *testing.B, f func(i int, r semBenchRow) semBenchRow, measure func(tr *Tree)) {
	set := make([]func(semBenchRow), 1428)
	tr := newTestTree(b, 800, 600, semBenchList(set), nil)
	tr.Frame()
	measure(tr)
	r := semBenchRow{label: "Row 714", text: "Item number 714"}
	b.ReportAllocs()
	i := 0
	for b.Loop() {
		b.StopTimer()
		r = f(i, r)
		i++
		set[714](r)
		tr.Frame()
		b.StartTimer()
		measure(tr)
	}
}

func BenchmarkSemanticsChange10k(b *testing.B) {
	for _, c := range semBenchChanges {
		b.Run(c.name, func(b *testing.B) {
			benchSemanticsChange(b, c.f, func(tr *Tree) { tr.Semantics() })
		})
	}
}

func BenchmarkAccessChange10k(b *testing.B) {
	for _, c := range semBenchChanges {
		b.Run(c.name, func(b *testing.B) {
			a := &accessView{first: true}
			benchSemanticsChange(b, c.f, func(tr *Tree) {
				tr.semTexts(true) // as setAccessActive
				if _, ok := a.update(tr.Semantics()); !ok && !a.first {
					b.Fatal("no update")
				}
			})
		})
	}
}

// The changes that touch many nodes, or a node with many children, in trees
// of about 10,000 nodes, in a window with an active bridge. "sem-ms" is the
// semantics tree, "access-ms" its conversion into the update; ns/op is both.
// The frame before them is not in it.

// benchAccessCost runs change and a frame in a loop, timing what
// Host.pushAccess does after it. nodes is the least size of the tree.
func benchAccessCost(b *testing.B, root Node, nodes int, change func(tr *Tree, i int)) {
	b.Helper()
	tr := newTestTree(b, 800, 600, root, nil)
	tr.semTexts(true) // as setAccessActive
	tr.Frame()
	a := &accessView{first: true}
	a.sem = tr.accessSemantics()
	a.update(a.sem)
	if len(a.sent) < nodes {
		b.Fatalf("a tree of %d nodes, want %d", len(a.sent), nodes)
	}
	var sem, acc time.Duration
	sent, n := 0, 0
	b.ReportAllocs()
	for b.Loop() {
		b.StopTimer()
		change(tr, n)
		tr.Frame()
		b.StartTimer()
		t0 := time.Now()
		root := tr.accessSemantics()
		t1 := time.Now()
		if root != a.sem {
			a.sem = root
			u, _ := a.update(root)
			sent += len(u.Nodes)
		}
		sem += t1.Sub(t0)
		acc += time.Since(t1)
		n++
	}
	ms := func(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 / float64(n) }
	b.ReportMetric(ms(sem), "sem-ms")
	b.ReportMetric(ms(acc), "access-ms")
	b.ReportMetric(float64(sent)/float64(n), "nodes/op")
}

// BenchmarkAccessRebuild10k builds again a component with everything in it,
// which changes nothing (none) or a text at the top (one).
func BenchmarkAccessRebuild10k(b *testing.B) {
	for _, one := range []bool{false, true} {
		name := "none"
		if one {
			name = "one"
		}
		b.Run(name, func(b *testing.B) {
			var set func(int)
			root := Component(func() Node {
				n, s := UseStateSet(0)
				set = s
				title := "Items"
				if one {
					title = fmt.Sprintf("Items %d", n&1)
				}
				rows := make([]Child, 1250)
				for i := range rows {
					rows[i] = WithKey(div(Class("flex items-center gap-2 px-2 py-1"),
						button(AriaLabel("Open"), On("click", func(MouseEvent) { set(-1) }), Text("...")),
						span(Class("grow"), Textf("Item number %d", i)),
						div(Class("size-4"), Role("checkbox"), AriaChecked(i&1 == 0), AriaLabel("Done")),
						span(Class("w-10 text-slate-500"), Textf("%d", i))), i)
				}
				return div(Class("flex flex-col"), h2(Text(title)), Fragment(rows...))
			})
			benchAccessCost(b, root, 10000, func(_ *Tree, i int) { set(i + 1) })
		})
	}
}

// BenchmarkAccessFlat10k changes a text in one of the 10,000 children of an
// element: plain ones, or the items of a list, which are numbered; insert
// adds an item at the start of the list, or takes it.
func BenchmarkAccessFlat10k(b *testing.B) {
	const items = 10000
	for _, name := range []string{"plain", "list", "insert"} {
		b.Run(name, func(b *testing.B) {
			var set func(string)
			var show func(bool)
			item := func(i int) Node {
				text, s := UseStateSet(fmt.Sprintf("Item %d", i))
				if i == items/2 {
					set = s
				}
				if name == "plain" {
					return div(Class("h-6"), Text(text))
				}
				return div(Class("h-6"), Role("listitem"), Text(text))
			}
			root := Component(func() Node {
				on, s := UseStateSet(false)
				show = s
				rows := make([]Child, items)
				for i := range rows {
					rows[i] = WithKey(ComponentProps(item, i), i)
				}
				props := []Child{If(on, div(Key("first"), Class("h-6"), Role("listitem"), Text("First")))}
				if name != "plain" {
					props = append(props, Role("list"))
				}
				return div(append(props, Fragment(rows...))...)
			})
			benchAccessCost(b, root, 2*items, func(_ *Tree, i int) {
				if name == "insert" {
					show(i&1 == 0)
				} else {
					set(fmt.Sprintf("Changed %d", i&1))
				}
			})
		})
	}
}

// BenchmarkAccessScroll10k scrolls a container with 10,000 nodes by a wheel
// notch.
func BenchmarkAccessScroll10k(b *testing.B) {
	setters := make([]func(semBenchRow), 1428)
	root := div(Key("list"), Class("h-screen overflow-y-auto"), semBenchList(setters))
	dir := float32(wheelNotch)
	benchAccessCost(b, root, 8000, func(tr *Tree, _ int) {
		s := keyed(tr, "list").box.scr
		if s.pos.Y+dir > s.max.Y || s.pos.Y+dir < 0 {
			dir = -dir
		}
		tr.setScroll(s, s.pos.Add(gfx.Point{Y: dir}))
	})
}

// BenchmarkAccessIDs10k gives and takes an ID that nothing uses, in a form
// with 2,000 fields and buttons that Labels name.
func BenchmarkAccessIDs10k(b *testing.B) {
	var set func(bool)
	rows := make([]Child, 1000)
	for i := range rows {
		id := fmt.Sprintf("field-%d", i)
		rows[i] = div(Class("flex gap-2"),
			label(For(id), Textf("Field %d", i)), input(ID(id), Class("w-40")),
			label(span(Textf("Remove %d", i)), button(Text("x"))))
	}
	root := div(
		Component(func() Node {
			on, s := UseStateSet(false)
			set = s
			if on {
				return div(ID("other"), Text("Other"))
			}
			return div(Text("Other"))
		}),
		div(Fragment(rows...)))
	benchAccessCost(b, root, 9000, func(_ *Tree, i int) { set(i&1 == 0) })
}
