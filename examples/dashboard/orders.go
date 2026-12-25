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
	return Div(Class("overflow-hidden rounded-xl border border-border bg-card", when(p.Fill, "min-h-0 flex-1")),
		kit.Table[Order]{
			Rows: rows, RowKey: func(o Order) any { return o.ID }, AriaLabel: "Orders", Class: class,
			Columns: []kit.Column[Order]{
				{ID: "id", Header: "Order", Width: "5.5rem", Cell: func(o Order) tela.Node {
					return Span(Class("font-mono text-xs text-muted-foreground"), Text(o.ID))
				}},
				{ID: "customer", Header: "Customer", Width: "minmax(12rem,1fr)", Cell: func(o Order) tela.Node {
					return Div(Class("flex items-center gap-2.5"), kit.Avatar{Fallback: o.Initials, Class: "size-6"},
						Span(Class("text-[0.8125rem] font-medium"), Text(o.Customer)),
						Span(Class("text-xs text-muted-foreground"), Text(o.Email)))
				}},
				{ID: "plan", Header: "Plan", Width: "6.5rem", Cell: func(o Order) tela.Node {
					return Span(Class("text-[0.8125rem] text-muted-foreground"), Text(o.Plan))
				}},
				{ID: "status", Header: "Status", Width: "7.5rem", Cell: func(o Order) tela.Node {
					return Span(Class("inline-flex items-center gap-2 text-[0.8125rem]"), Span(Class("size-1.5 rounded-full", statusTone[o.Status])), Text(o.Status))
				}},
				{ID: "date", Header: "Date", Width: "5.5rem", Cell: func(o Order) tela.Node {
					return Span(Class("text-[0.8125rem] text-muted-foreground"), Text(o.Date))
				}},
				{ID: "amount", Header: "Amount", Width: "7rem", Align: kit.AlignRight, Cell: func(o Order) tela.Node {
					return Span(Class("font-mono text-[0.8125rem] tabular-nums"), Text(dollars(o.Amount)))
				}},
			},
		})
}
