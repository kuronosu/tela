package main

import (
	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
)

var statusTone = map[string]string{"Paid": "bg-foreground/70", "Pending": "bg-primary", "Refunded": "bg-foreground/30", "Failed": "bg-negative"}

// OrdersTable is the orders in a kit.Table: a scroller of its own (Class
// gives it a height), with a sticky head.
type OrdersTable struct {
	Status string // the filter: "All" or a status
	Limit  int    // at most this many rows, the newest; 0 for all
	Class  string // of the table, such as its height
	Fill   bool   // the table fills the height of its parent
	// Compact is the table of a phone: two columns, each with the others'
	// values under its own.
	Compact bool
}

func (p OrdersTable) Build() tela.Node {
	rows := ordersWith(p.Status)
	if p.Limit > 0 {
		rows = rows[:min(p.Limit, len(rows))]
	}
	class := p.Class
	if p.Fill {
		class = "h-full"
	}
	// The compact grid is as wide as the card, not as its longest line.
	columns, grid := orderColumns, ""
	if p.Compact {
		columns, grid = compactOrderColumns, "w-full"
	}
	return Div(Class("overflow-hidden rounded-xl border border-border bg-card", when(p.Fill, "min-h-0 flex-1")),
		kit.Table[Order]{
			Rows: rows, RowKey: func(o Order) any { return o.ID }, AriaLabel: "Orders", Class: class,
			Columns: columns, TableClass: grid,
		})
}

var orderColumns = []kit.Column[Order]{
	{ID: "id", Header: "Order", Width: "5.5rem", Cell: func(o Order) tela.Node {
		return Span(Class("font-mono text-xs text-muted-foreground max-[900px]:text-sm"), Text(o.ID))
	}},
	{ID: "customer", Header: "Customer", Width: "minmax(12rem,1fr)", Cell: func(o Order) tela.Node {
		return Div(Class("flex items-center gap-2.5"), kit.Avatar{Fallback: o.Initials, Class: "size-6"},
			Span(Class("text-[0.8125rem] font-medium max-[900px]:text-sm"), Text(o.Customer)),
			Span(Class("text-xs text-muted-foreground"), Text(o.Email)))
	}},
	{ID: "plan", Header: "Plan", Width: "6.5rem", Cell: func(o Order) tela.Node {
		return Span(Class("text-[0.8125rem] text-muted-foreground max-[900px]:text-sm"), Text(o.Plan))
	}},
	{ID: "status", Header: "Status", Width: "7.5rem", Cell: func(o Order) tela.Node {
		return Span(Class("inline-flex items-center gap-2 text-[0.8125rem] max-[900px]:text-sm"), Span(Class("size-1.5 rounded-full", statusTone[o.Status])), Text(o.Status))
	}},
	{ID: "date", Header: "Date", Width: "5.5rem", Cell: func(o Order) tela.Node {
		return Span(Class("text-[0.8125rem] text-muted-foreground max-[900px]:text-sm"), Text(o.Date))
	}},
	{ID: "amount", Header: "Amount", Width: "7rem", Align: kit.AlignRight, Cell: func(o Order) tela.Node {
		return Span(Class("font-mono text-[0.8125rem] tabular-nums max-[900px]:text-sm"), Text(dollars(o.Amount)))
	}},
}

// compactOrderColumns fit a phone: who and what on the left, how much and
// how it stands on the right.
var compactOrderColumns = []kit.Column[Order]{
	{ID: "customer", Header: "Customer", Width: "minmax(0,1fr)", Class: "min-w-0", Cell: func(o Order) tela.Node {
		return Div(Class("flex w-full min-w-0 items-center gap-2.5"), kit.Avatar{Fallback: o.Initials, Class: "size-8 max-[380px]:hidden"},
			Div(Class("flex min-w-0 flex-col"),
				Span(Class("truncate text-sm font-medium"), Text(o.Customer)),
				Span(Class("truncate text-sm text-muted-foreground"), Text(o.Email)),
				Span(Class("truncate text-xs text-muted-foreground"), Textf("%s · %s · %s", o.ID, o.Plan, o.Date))))
	}},
	{ID: "amount", Header: "Amount", Width: "auto", Align: kit.AlignRight, Cell: func(o Order) tela.Node {
		return Div(Class("flex flex-col items-end"),
			Span(Class("font-mono text-sm tabular-nums"), Text(dollars(o.Amount))),
			Span(Class("inline-flex items-center gap-2 text-sm text-muted-foreground"), Span(Class("size-1.5 rounded-full", statusTone[o.Status])), Text(o.Status)))
	}},
}
