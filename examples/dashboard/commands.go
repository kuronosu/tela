package main

import (
	"fmt"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/examples/dashboard/icons"
	"github.com/kuronosu/tela/kit"
)

// commands is the palette with what the app can do. It is mounted while the
// palette is open.
type commands struct {
	Nav     navigation
	Sprint  sprintState
	Compose composer
	Reports reports
	Query   string // the text it starts with (a preview's seed)
}

func (p commands) Build() tela.Node {
	toast := kit.UseToast()
	dark := tela.UseColorScheme() == tela.Dark
	board := p.Sprint.Get().Board

	other := "Dark"
	if dark {
		other = "Light"
	}
	list := []Command{
		{Key: "go-overview", Label: "Go to Overview", Group: "Navigate", Icon: icons.LayoutDashboard, Shortcut: "Ctrl 1",
			Run: func() { p.Nav.Go("overview") }},
		{Key: "go-tasks", Label: "Go to Tasks", Group: "Navigate", Icon: icons.ListChecks, Shortcut: "Ctrl 2",
			Hint: fmt.Sprintf("%d open", board.Count()-board[done].Len()),
			Run:  func() { p.Nav.Go("tasks") }},
		{Key: "go-orders", Label: "Go to Orders", Group: "Navigate", Icon: icons.Receipt, Shortcut: "Ctrl 3",
			Run: func() { p.Nav.Go("orders") }},
		{Key: "new-report", Label: "New report", Group: "Actions", Icon: icons.FileText,
			Run: p.Reports.New},
		{Key: "new-task", Label: "New task", Group: "Actions", Icon: icons.Plus,
			Run: func() {
				p.Nav.Go("tasks")
				p.Compose.Open(todo)
			}},
		{Key: "export", Label: "Export orders as CSV", Group: "Actions", Icon: icons.Download,
			Run: func() {
				toast.Success("Export started", kit.ToastDescription(fmt.Sprintf("orders.csv, %d rows", len(orders))))
			}},
		{Key: "theme", Label: "Switch theme", Group: "Actions", Icon: icons.Palette, Hint: other,
			Run: toggleTheme(dark)},
	}
	return Palette{Commands: list, Query: p.Query, Close: p.Nav.CloseSearch}
}
