package main

import (
	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/examples/dashboard/icons"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
)

// TasksView is the tasks page: the sprint strip and the table or the board.
type TasksView struct {
	Mode    string // "table" or "board"
	Sprint  sprintState
	Compose composer
}

func (p TasksView) Build() tela.Node {
	s := p.Sprint.Get()
	return Fragment(
		SprintStrip{Done: s.Board[done].Len(), Total: s.Board.Count(), Full: s.Board.Full()[todo], Compose: p.Compose},
		IfElse(p.Mode == "board",
			BoardView{Sprint: s, Actions: p.Sprint, Compose: p.Compose},
			TasksTable{Sprint: s, Actions: p.Sprint}),
	)
}

// SprintStrip is the strip above the tasks: how many are done, as a
// kit.Progress whose ValueFn reads a spring (the bar moves and its value
// follows without building the strip), the team and the New task button.
type SprintStrip struct {
	Done, Total int
	Full        bool // To do cannot take another card
	Compose     composer
}

func (p SprintStrip) Build() tela.Node {
	pct := float32(0)
	if p.Total > 0 {
		pct = float32(p.Done) / float32(p.Total)
	}
	w := tela.UseSpring(pct, tela.Stiffness(120), tela.Damping(20))
	return Div(Class("flex items-center gap-8 rounded-xl border border-border bg-card px-5 py-4 max-md:flex-wrap max-md:gap-4"),
		Div(
			H2(Class(eyebrow), Text("Sprint 24")),
			Div(Class("mt-1 text-lg font-light tracking-tight"), Text("Oct 28 - Nov 8"))),
		Div(Class("flex-1 max-md:min-w-48"),
			Div(Class("mb-2 flex justify-between text-xs text-muted-foreground"),
				Span(Textf("%d of %d done", p.Done, p.Total)),
				Span(Class("tabular-nums"), Textf("%.0f%%", pct*100))),
			kit.Progress{ValueFn: func() float64 { return float64(w.Get()) * 100 }, AriaLabel: "Sprint progress",
				Class: "h-1.5 bg-border", IndicatorClass: "rounded-full"}),
		Div(Class("flex -space-x-1.5"), AriaHidden(true),
			Map([]string{"AL", "MK", "JS", "OM", "WK"}, func(i string) tela.Node {
				return Div(Key(i), Class("rounded-full ring-2 ring-background"), kit.Avatar{Fallback: i, Class: "size-8"})
			})),
		kit.Button{Icon: icons.Plus, Disabled: p.Full, OnClick: func() { p.Compose.Open(todo) }, Text: "New task"})
}

// TasksTable is the tasks as a kit.Table: a checkbox that finishes a task
// (its card moves to Done, and back to To do), and columns that sort.
// The table's columns are Sortable: it shows and reports the sort, and the
// page orders the rows (rows), so that finished tasks stay last. Every
// cell has AnimateLayout: sorting, or finishing a task, lays the table out
// once and each cell slides to its new place, a transform that only
// composites.
type TasksTable struct {
	Sprint  Sprint      // what it shows
	Actions sprintState // what its checkboxes call
}

func (p TasksTable) Build() tela.Node {
	sort, setSort := tela.UseState(kit.SortState{Column: "priority", Direction: kit.Ascending})
	slide := func(Row) tela.Child { return AnimateLayout() }
	return Div(Class("overflow-hidden rounded-xl border border-border bg-card"),
		kit.Table[Row]{
			Rows: rows(p.Sprint, sort), RowKey: func(r Row) any { return r.ID }, AriaLabel: "Tasks",
			Sort: &sort, OnSortChange: setSort.Set,
			Columns: []kit.Column[Row]{
				{ID: "done", Header: "Done", HeaderContent: Span(Class("sr-only"), Text("Done")), Width: "2.75rem", CellProps: slide,
					Cell: func(r Row) tela.Node {
						d := r.Done
						return kit.Checkbox{Checked: &d, OnCheckedChange: func(on bool) { p.Actions.SetDone(r.ID, on) }, AriaLabel: r.Task.Title}
					}},
				{ID: "key", Header: "ID", Width: "6rem", CellProps: slide, Cell: func(r Row) tela.Node {
					return Span(Class("font-mono text-xs text-muted-foreground"), Text(r.Task.Key))
				}},
				{ID: "title", Header: "Task", Width: "minmax(16rem,1fr)", Sortable: true, CellProps: slide, Cell: func(r Row) tela.Node {
					return Span(Class("text-[0.8125rem] font-medium transition-colors", when(r.Done, "text-muted-foreground line-through")), Text(r.Task.Title))
				}},
				{ID: "tag", Header: "Team", Width: "8rem", Sortable: true, CellProps: slide, Cell: func(r Row) tela.Node {
					return Span(Class("text-[0.8125rem] text-muted-foreground"), Text(r.Task.Tag))
				}},
				{ID: "priority", Header: "Priority", Width: "8.5rem", Sortable: true, CellProps: slide, Cell: func(r Row) tela.Node {
					t := r.Task
					return Span(Class("inline-flex items-center gap-2 text-[0.8125rem]"),
						Icon(priorityIcon[t.Priority], Class("size-3.5", when(t.Priority == 1, "text-primary"))), Text(priorityNames[t.Priority]))
				}},
				{ID: "due", Header: "Due", Width: "6.5rem", Align: kit.AlignRight, Sortable: true, CellProps: slide, Cell: func(r Row) tela.Node {
					return Span(Class("text-[0.8125rem] text-muted-foreground"), Text(r.Task.Due))
				}},
			},
		})
}
