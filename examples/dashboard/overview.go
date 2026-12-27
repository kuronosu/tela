package main

import (
	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/examples/dashboard/icons"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
)

// Overview is the content of the overview: the headline, four figures and the
// latest orders.
type Overview struct {
	Range   int // index into periods
	TipOpen bool
	Nav     navigation
	Compact bool // a phone's table
}

func (p Overview) Build() tela.Node {
	return Fragment(
		Hero{Range: p.Range, TipOpen: p.TipOpen},
		Div(Class("grid grid-cols-4 max-md:grid-cols-2 max-md:gap-y-5"),
			MapKeyed(upto(len(stats)), func(i int) int { return i }, func(i int) tela.Component { return StatCell{Index: i, Range: p.Range} })),
		LatestOrders{Nav: p.Nav, Compact: p.Compact},
	)
}

// Hero is the headline: tabs for the metric (a kit.Tabs whose amber line
// slides between them, a LayoutID), the number and the spectrum. The number
// follows its target through a spring (tela.UseSpring) printed by a deferred
// text (h.TextFn), and every bar's height is a spring read by a layout closure
// (tela.HeightFn): switching the period or the metric moves all of them
// without building anything per frame.
type Hero struct {
	Range   int
	TipOpen bool // the peak's tooltip starts open (a preview's seed)
}

func (p Hero) Build() tela.Node {
	tab, setTab := tela.UseState(metrics[0].ID)
	m := metricOf(tab)
	per := periods[p.Range]
	v := tela.UseSpring(m.Value(per), tela.Initial(float32(0)), tela.Stiffness(90), tela.Damping(18))
	tabs := make([]kit.Tab[string], len(metrics))
	for i, mm := range metrics {
		tabs[i] = kit.Tab[string]{Value: mm.ID, Label: mm.Label}
	}
	return Div(Class("flex flex-col gap-5"),
		Div(Class("flex items-end justify-between max-xl:flex-wrap max-xl:gap-3"),
			Div(
				Div(Class("flex items-center gap-4 max-xl:flex-wrap max-xl:gap-y-1"),
					kit.Tabs[string]{Tabs: tabs, Variant: kit.TabsLine, Value: &tab, OnValueChange: setTab.Set, AriaLabel: "Metric",
						Indicator: Div(Key("line"), LayoutID("metric-line"), Class("absolute inset-x-0 bottom-0 h-0.5 rounded-full bg-primary"))},
					Span(Class("pb-1.5 opacity-70", eyebrow), Textf("· last %s", per.Caption))),
				Div(Class("mt-3 flex items-baseline gap-4 max-xl:flex-wrap max-sm:gap-x-3 max-sm:gap-y-2"),
					// The long amounts do not fit a phone's width at this size.
					Div(Class("text-7xl leading-none font-extralight tracking-tight tabular-nums max-sm:text-5xl"),
						TextFn(func() string { return m.Format(v.Get()) })),
					Span(Class("inline-flex items-center gap-1 rounded-md bg-primary/15 px-1.5 py-0.5 text-xs font-semibold text-accent-text"),
						Icon(icons.ArrowUpRight, Class("size-3.5")), Text(m.Deltas[p.Range])))),
			Div(Class("flex items-center gap-4 pb-1 text-xs text-muted-foreground"), AriaHidden(true),
				Span(Class("flex items-center gap-1.5"), Span(Class("size-2 rounded-sm bg-primary")), Text("Peak day")),
				Span(Class("flex items-center gap-1.5"), Span(Class("size-2 rounded-sm bg-foreground/25")), Text("Daily")))),
		Spectrum{Metric: tab, Range: p.Range, TipOpen: p.TipOpen},
	)
}

// Spectrum is the 48 thin bars of a metric over a period, on a grid, with
// the labels of the axis.
type Spectrum struct {
	Metric  string
	Range   int
	TipOpen bool // the peak's tooltip starts open
}

func (p Spectrum) Build() tela.Node {
	m := metricOf(p.Metric)
	data := series(48, m.Seed, p.Range)
	peak := 0
	for i, x := range data {
		if x > data[peak] {
			peak = i
		}
	}
	return Fragment(
		Div(Class("relative mt-6 h-44"),
			Div(Class("absolute inset-0 flex flex-col justify-between"), AriaHidden(true),
				Map([]int{0, 1, 2, 3}, func(i int) tela.Node { return Div(Key(i), Class("h-px border-t border-dashed border-border")) })),
			Div(Class("absolute inset-0 flex items-end gap-[5px] max-sm:gap-[2px]"),
				MapKeyed(upto(len(data)), func(i int) int { return i }, func(i int) tela.Component {
					label := tickLabel(m, data[i])
					if i == peak {
						label += " · peak"
					}
					return Tick{Pct: data[i], Peak: i == peak, Label: label, TipOpen: p.TipOpen && i == peak}
				}))),
		Div(Class("flex justify-between text-xs text-muted-foreground tabular-nums"), AriaHidden(true),
			MapIndex(periods[p.Range].XLabels[:], func(i int, l string) tela.Node { return Span(Key(i), Text(l)) })),
	)
}

// tickLabel is the value of a bar of the spectrum, in the metric's unit.
func tickLabel(m Metric, pct float32) string {
	v := count(pct * m.Scale)
	if m.ID == "revenue" {
		return "$" + v
	}
	return v
}

// Tick is one thin bar of the spectrum, with its value in a tooltip (Tip).
// The peak is amber; the others brighten under the pointer (group-hover:,
// no build).
type Tick struct {
	Pct     float32
	Peak    bool
	Label   string
	TipOpen bool
}

func (p Tick) Build() tela.Node {
	h := tela.UseSpring(p.Pct, tela.Initial(float32(0)), tela.Stiffness(150), tela.Damping(18))
	fill := "bg-foreground/20 transition-colors duration-150 group-hover:bg-foreground/60"
	if p.Peak {
		fill = "bg-primary"
	}
	return Tip{Text: p.Label, Placement: "top", Open: p.TipOpen, Render: func(tp tela.Prop) tela.Node {
		return Div(tp, Class("group flex h-full flex-1 items-end"),
			Div(Class("w-full rounded-t-[3px]", fill), Style(tela.HeightFn(Scale(h, 176)))))
	}}
}

// StatCell is one of the four figures under the headline: its number and
// its 24-bar sparkline follow springs as the period changes.
type StatCell struct{ Index, Range int }

func (p StatCell) Build() tela.Node {
	st := stats[p.Index]
	v := tela.UseSpring(st.Value(periods[p.Range]), tela.Initial(float32(0)), tela.Stiffness(90), tela.Damping(18))
	tone, icon := "text-muted-foreground", icons.ArrowUpRight
	if !st.Up[p.Range] {
		tone, icon = "text-negative", icons.ArrowDownRight
	}
	data := series(24, float64(p.Index)*1.7+0.3, p.Range)
	return Div(Class("flex flex-col gap-2 border-l border-border px-5 first:border-l-0 first:pl-0 last:pr-0",
		"max-md:odd:border-l-0 max-md:odd:pl-0 max-md:even:pr-0"),
		H2(Class(eyebrow), Text(st.Label)),
		Div(Class("flex items-baseline gap-2 max-xl:flex-wrap"),
			Span(Class("text-2xl font-light tracking-tight tabular-nums"), TextFn(func() string { return st.Format(v.Get()) })),
			Span(Class("inline-flex items-center text-xs", tone), Icon(icon, Class("size-3")), Text(st.Deltas[p.Range]))),
		Div(Class("flex h-6 items-end gap-[2px]"), AriaHidden(true),
			MapKeyed(upto(len(data)), func(i int) int { return i }, func(i int) tela.Component { return Spark{Pct: data[i]} })))
}

// Spark is one bar of a sparkline.
type Spark struct{ Pct float32 }

func (p Spark) Build() tela.Node {
	h := tela.UseSpring(p.Pct, tela.Initial(float32(0.1)), tela.Stiffness(170), tela.Damping(20))
	return Div(Class("w-[3px] rounded-full bg-foreground/25"), Style(tela.HeightFn(Scale(h, 24))))
}

// LatestOrders is the overview's table: the 30 newest orders in a short
// scroller, and a link to the orders view, which has all of them. (A
// kit.Table builds and lays out every row: 240 rows here would cost every
// frame that lays out the overview, such as those of the springs.)
type LatestOrders struct {
	Nav     navigation
	Compact bool // a phone: the newest 5, in the page's own scroll
}

func (p LatestOrders) Build() tela.Node {
	table := OrdersTable{Status: "All", Limit: 30, Class: "max-h-[17rem]"}
	if p.Compact {
		table = OrdersTable{Status: "All", Limit: 5, Compact: true}
	}
	return Div(Class("flex flex-col"),
		Div(Class("mb-3 flex items-center justify-between"),
			H2(Class(eyebrow), Text("Latest orders")),
			Div(Class("flex items-center gap-3 text-xs text-muted-foreground tabular-nums"),
				Textf("%d total", len(orders)),
				kit.Button{Variant: kit.Link, Size: kit.Sm, Class: "h-auto px-0 text-xs max-[900px]:text-sm pointer-coarse:h-11", OnClick: func() { p.Nav.Go("orders") },
					Text: "View all"})),
		table,
	)
}
