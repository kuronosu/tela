package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
)

// screen is the window: how it goes, the stage where the checks show what they
// try, and the report. While checks run the stage has the whole window under the
// header; the report comes back at the end.
func screen() tela.Node {
	m, set := tela.UseState(model{})
	coarse.Store(tela.UseCoarsePointer())
	tela.UseMount(func() func() {
		setModel.Store(&set)
		return nil
	})
	var counts [3]int
	for _, r := range m.results {
		counts[r.how]++
	}
	return Div(Class("flex flex-col h-full"),
		Div(Class("flex items-center gap-3 px-4 py-3 border-b border-border"),
			Div(Class("flex-1 min-w-0"),
				Div(Class("font-semibold"), Text("Tela selftest")),
				Div(Class("text-sm text-muted-foreground truncate"), Text(status(m, counts))),
			),
			If(!m.running, button("Run all", func() { start(func(c check) bool { return !c.hand }) })),
		),
		If(m.running, Div(Class("relative flex-1 min-h-0 overflow-hidden bg-white text-black"), Role("region"), AriaLabel("Stage"),
			Fragment(Key(m.stageID), m.stage))),
		If(m.running && m.ask != "", Div(Class("p-4 flex flex-col gap-3 border-t border-border"),
			Div(Text(m.ask)),
			Div(Class("flex gap-3"), button("Yes", func() { reply(m.answer, true) }), button("No", func() { reply(m.answer, false) })))),
		If(!m.running, tela.CP(report, reportProps{n: len(m.results), results: resultsOf(m)})),
	)
}

func status(m model, counts [3]int) string {
	if m.running {
		return fmt.Sprintf("%d of %d, %s", m.done+1, m.total, m.now)
	}
	if len(m.results) == 0 {
		return fmt.Sprintf("%d checks", len(checks))
	}
	return fmt.Sprintf("%d ok, %d failed, %d skipped", counts[passed], counts[failed], counts[skipped])
}

func start(want func(check) bool) { go theRunner.run(want) }

func reply(to chan bool, yes bool) {
	select {
	case to <- yes:
	default:
	}
}

func button(label string, do func()) tela.Node {
	return Button(Class("px-4 py-2 rounded-md bg-primary text-primary-foreground font-medium active:opacity-70"),
		OnClick(do), Text(label))
}

// results is the report behind a pointer, which tells one from the next.
type results struct{ of map[string]result }

func resultsOf(m model) *results {
	r := &results{of: map[string]result{}}
	for _, x := range m.results {
		r.of[x.String()] = x
	}
	return r
}

type reportProps struct {
	n       int
	results *results
}

// report lists every check with how it ended, what failed first; a touch runs
// one again.
func report(p reportProps) tela.Node {
	var bad, rest []tela.Node
	for _, c := range checks {
		r, done := p.results.of[c.String()]
		n := row(c, r, done)
		if done && r.how == failed {
			bad = append(bad, n)
		} else {
			rest = append(rest, n)
		}
	}
	return Div(Class("flex-1 min-h-0 overflow-y-auto pb-8"), Role("list"), AriaLabel("Checks"), Nodes(bad), Nodes(rest))
}

func row(c check, r result, done bool) tela.Node {
	mark, color := "·", "text-muted-foreground"
	switch {
	case !done && c.hand:
		mark = "?"
	case !done:
	case r.how == passed:
		mark, color = "✓", "text-green-600"
	case r.how == failed:
		mark, color = "✗", "text-red-600"
	default:
		mark = "–"
	}
	return Div(Key(c.String()), Role("listitem"),
		Button(Class("w-full flex gap-3 px-4 py-2 text-left border-b border-border active:bg-accent"),
			OnClick(func() { start(func(o check) bool { return o.String() == c.String() }) }),
			Span(Class("w-4 font-bold", color), Text(mark)),
			Div(Class("flex-1 min-w-0"),
				Div(Text(c.String())),
				If(len(r.lines) > 0, Div(Class("text-sm wrap-anywhere", color), Text(strings.Join(r.lines, "\n"))))),
			If(done, Span(Class("text-xs text-muted-foreground"), Text(r.took.Round(time.Millisecond).String()))),
		))
}
