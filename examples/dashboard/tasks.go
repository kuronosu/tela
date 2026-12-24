package main

import (
	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/examples/dashboard/icons"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
)

// Sprint is the strip above the tasks: how many are done, as a kit.Progress
// whose ValueFn reads a spring (the bar moves and its value follows without
// building the strip), the team and the New task button.
type Sprint struct {
	Done, Total int
	Compose     tela.Setter[int]
	Full        bool // To do cannot take another card
}

func (p Sprint) Build() tela.Node {
	pct := float32(0)
	if p.Total > 0 {
		pct = float32(p.Done) / float32(p.Total)
	}
	w := tela.UseSpring(pct, tela.Stiffness(120), tela.Damping(20))
	// On a phone: the dates and the button, then the bar, then the team.
	return Div(Class("flex items-center gap-8 rounded-xl border border-border bg-card px-5 py-4 max-sm:flex-wrap max-sm:gap-3 max-sm:px-4"),
		Div(
			H2(Class(eyebrow), Text("Sprint 24")),
			Div(Class("mt-1 text-lg font-light tracking-tight"), Text("Oct 28 - Nov 8"))),
		Div(Class("flex-1 max-sm:order-1 max-sm:basis-full"),
			Div(Class("mb-2 flex justify-between text-xs text-muted-foreground"),
				Span(Textf("%d of %d done", p.Done, p.Total)),
				Span(Class("tabular-nums"), Textf("%.0f%%", pct*100))),
			kit.Progress{ValueFn: func() float64 { return float64(w.Get()) * 100 }, AriaLabel: "Sprint progress",
				Class: "h-1.5 bg-border", IndicatorClass: "rounded-full"}),
		Div(Class("flex -space-x-1.5 max-sm:order-2"), AriaHidden(true),
			Map([]string{"AL", "MK", "JS", "OM", "WK"}, func(i string) tela.Node {
				return Div(Key(i), Class("rounded-full ring-2 ring-background"), kit.Avatar{Fallback: i, Class: "size-8"})
			})),
		kit.Button{Icon: icons.Plus, Class: "max-sm:ml-auto", Disabled: p.Full, OnClick: func() { p.Compose.Set(todo) }, Children: Text("New task")})
}

// TasksTable is the tasks as a kit.Table: a checkbox that finishes a task
// (its card moves to Done, and back to To do), and columns that sort.
// The table's columns are Sortable: it shows and reports the sort, and the
// page orders the rows (rows), so that finished tasks stay last. Every
// cell has AnimateLayout: sorting, or finishing a task, lays the table out
// once and each cell slides to its new place, a transform that only
// composites.
type TasksTable struct {
	Board Board
	Tasks Tasks
	Set   tela.Setter[Board]
	// Compact is the table of a phone: the other columns are under each
	// task, and buttons over the table sort by them.
	Compact bool
}

func (p TasksTable) Build() tela.Node {
	sort, setSort := tela.UseState(kit.SortState{Column: "priority", Direction: kit.Ascending})
	slide := func(Row) tela.Child { return AnimateLayout() }
	finish := func(r Row) {
		p.Set.Update(func(b Board) Board {
			if r.Done {
				return b.Move(r.ID, Target{Col: todo, Valid: true})
			}
			return b.Move(r.ID, Target{Col: done, Valid: true})
		})
	}
	doneColumn := kit.Column[Row]{ID: "done", Header: "Done", HeaderContent: Span(Class("sr-only"), Text("Done")), Width: "2.75rem", CellProps: slide,
		Cell: func(r Row) tela.Node {
			d := r.Done
			return kit.Checkbox{Checked: &d, OnCheckedChange: func(bool) { finish(r) }, AriaLabel: r.Task.Title}
		}}
	table := kit.Table[Row]{
		Rows: rows(p.Board, p.Tasks, sort), RowKey: func(r Row) any { return r.ID }, AriaLabel: "Tasks",
		Sort: &sort, OnSortChange: setSort.Set,
		Columns: []kit.Column[Row]{
			doneColumn,
			{ID: "key", Header: "ID", Width: "6rem", CellProps: slide, Cell: func(r Row) tela.Node {
				return Span(Class("font-mono text-xs text-muted-foreground max-[900px]:text-sm"), Text(r.Task.Key))
			}},
			{ID: "title", Header: "Task", Width: "minmax(16rem,1fr)", Sortable: true, CellProps: slide, Cell: func(r Row) tela.Node {
				return Span(Class("text-[13px] font-medium transition-colors max-[900px]:text-sm", when(r.Done, "text-muted-foreground line-through")), Text(r.Task.Title))
			}},
			{ID: "tag", Header: "Team", Width: "8rem", Sortable: true, CellProps: slide, Cell: func(r Row) tela.Node {
				return Span(Class("text-[13px] text-muted-foreground max-[900px]:text-sm"), Text(r.Task.Tag))
			}},
			{ID: "priority", Header: "Priority", Width: "8.5rem", Sortable: true, CellProps: slide, Cell: func(r Row) tela.Node {
				t := r.Task
				return Span(Class("inline-flex items-center gap-2 text-[13px] max-[900px]:text-sm"),
					Icon(priorityIcon[t.Priority], Class("size-3.5", when(t.Priority == 1, "text-primary"))), Text(priorityNames[t.Priority]))
			}},
			{ID: "due", Header: "Due", Width: "6.5rem", Align: kit.AlignRight, Sortable: true, CellProps: slide, Cell: func(r Row) tela.Node {
				return Span(Class("text-[13px] text-muted-foreground max-[900px]:text-sm"), Text(r.Task.Due))
			}},
		},
	}
	var sorts tela.Child = Fragment()
	if p.Compact {
		// The checkbox is small for a finger: a label around it, which flips
		// it too, is 44 px.
		box := doneColumn.Cell
		doneColumn.Cell = func(r Row) tela.Node {
			return Label(Class("-mx-3 flex size-11 shrink-0 items-center justify-center"), box(r))
		}
		// The grid is as wide as the card, not as its longest line.
		table.TableClass = "w-full"
		table.Columns = []kit.Column[Row]{doneColumn,
			{ID: "title", Header: "Task", Width: "minmax(0,1fr)", Sortable: true, Class: "min-w-0", CellProps: slide, Cell: compactTask}}
		sorts = sortButtons(sort, setSort)
	}
	return Div(Class("overflow-hidden rounded-xl border border-border bg-card max-[900px]:shrink-0"), sorts, table)
}

// compactTask is a task in the one column a phone has for it.
func compactTask(r Row) tela.Node {
	t := r.Task
	return Div(Class("flex w-full min-w-0 flex-col gap-0.5"),
		Span(Class("text-sm font-medium whitespace-normal", when(r.Done, "text-muted-foreground line-through")), Text(t.Title)),
		Span(Class("flex items-center gap-1.5 text-xs text-muted-foreground"),
			Icon(priorityIcon[t.Priority], Class("size-3.5", when(t.Priority == 1, "text-primary"))),
			Textf("%s · %s · %s · %s", priorityNames[t.Priority], t.Due, t.Tag, t.Key)))
}

// sortButtons sort by the columns a compact table does not show, in the
// cycle of a column's header: ascending, descending and none.
func sortButtons(sort kit.SortState, set tela.Setter[kit.SortState]) tela.Node {
	return Div(Class("flex items-center gap-1 border-b border-border px-3 py-1"), Role("group"), AriaLabel("Sort by"),
		Span(Class("mr-auto", eyebrow), Text("Sort by")),
		Map([][2]string{{"tag", "Team"}, {"priority", "Priority"}, {"due", "Due"}}, func(c [2]string) tela.Node {
			on := sort.Column == c[0] && sort.Direction != ""
			next := kit.SortState{Column: c[0], Direction: kit.Ascending}
			var icon tela.Icon
			switch {
			case on && sort.Direction == kit.Ascending:
				icon, next.Direction = icons.ArrowUp, kit.Descending
			case on:
				icon, next = icons.ArrowDown, kit.SortState{}
			}
			return Div(Key(c[0]), Class("contents"), kit.Button{Variant: kit.Ghost, Size: kit.Sm, Icon: icon, Class: when(on, "text-foreground"),
				Props: AriaPressed(on), OnClick: func() { set.Set(next) }, Children: Text(c[1])})
		}))
}

// TasksView is the tasks page: the sprint strip and the table or the
// board. The board and the tasks are the page's state (Dashboard), so both
// layouts and the palette see the same tasks.
type TasksView struct {
	Mode     string
	Board    Board
	Tasks    Tasks
	Set      tela.Setter[Board]
	SetTasks tela.Setter[Tasks]
	Compose  tela.Setter[int]
	Compact  bool // a phone's table
}

func (p TasksView) Build() tela.Node {
	return Fragment(
		Sprint{Done: p.Board[done].Len(), Total: p.Board.Count(), Compose: p.Compose, Full: p.Board.Full()[todo]},
		IfElse(p.Mode == "board",
			BoardView{Board: p.Board, Tasks: p.Tasks, Set: p.Set, SetTasks: p.SetTasks, Compose: p.Compose},
			TasksTable{Board: p.Board, Tasks: p.Tasks, Set: p.Set, Compact: p.Compact}),
	)
}
