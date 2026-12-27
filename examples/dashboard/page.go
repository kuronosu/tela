package main

import (
	"fmt"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
)

// Page is the page in a given state: the previews set its fields, and the
// app starts from Dashboard. They are where each piece of state starts.
type Page struct {
	View    string // "overview", "tasks" or "orders"
	Mode    string // the tasks' layout: "table" or "board"
	Range   int    // index into periods
	Status  string // the orders' filter
	Palette bool   // the command palette is open
	Query   string // the palette's text
	Report  string // the report dialog is open: "new" or "weekly"
	Toast   string // the page starts with this toast, pinned
	TipOpen bool   // the peak bar's tooltip is open
}

// Dashboard is the root of the app: the page as the user opens it.
func Dashboard() tela.Node {
	return Page{View: "overview", Mode: "table", Range: 1, Status: "All"}
}

// Build puts the page under the style and the toaster.
func (p Page) Build() tela.Node {
	return kit.StyleProvider{Style: &style, Children: kit.Toaster{
		Position: kit.ToastBottomCenter, Children: body{p},
	}}
}

// body makes the states that several parts of the page use, and lays out the
// panes and what opens over them. A window narrower than lg: has them one
// over the other, the rail on top, and the overview scrolls as a whole. Below
// 900 px the rail is a bar over the bottom of the window.
type body struct{ Page }

func (p body) Build() tela.Node {
	sprint := useSprint()
	nav := useNavigation(p.View, p.Palette)
	compose := useComposer()
	report := useReports(p.Report)
	return Div(Class("relative isolate flex h-screen gap-3 overflow-hidden p-3 max-lg:flex-col max-lg:overflow-y-auto",
		"max-[900px]:gap-2 max-[900px]:p-2 max-[900px]:pb-[70px]"), OnKeyDown(nav.Shortcut),
		Wallpaper(),
		Rail{Nav: nav},
		mainPane{Page: p.Page, Nav: nav, Sprint: sprint, Compose: compose},
		If(nav.View() == "overview", Pulse{Reports: report}),
		Portal(If(nav.Searching(), commands{Nav: nav, Sprint: sprint, Compose: compose, Reports: report, Query: p.Query})),
		ReportDialog{Reports: report},
		NewTask{Compose: compose, Actions: sprint},
		If(p.Toast != "", ShowToast{Message: p.Toast, Pinned: true}),
	)
}

// mainPane is the pane in the middle: the top bar of the view that shows, and
// its content. The choice of each view's control is kept here, so it stays
// while the user is in another view.
type mainPane struct {
	Page    Page // where the controls start
	Nav     navigation
	Sprint  sprintState
	Compose composer
}

func (p mainPane) Build() tela.Node {
	period := tela.UseValue(p.Page.Range)
	layout := tela.UseValue(p.Page.Mode)
	status := tela.UseValue(p.Page.Status)
	view := p.Nav.View()
	// Below 900 px the tables have two columns. A table's columns are its
	// component's, not classes', so an element that only has a size there
	// tells: in a wider window the size stays zero and nothing builds.
	narrow := tela.UseElementRef()
	compact := tela.UseSize(narrow).Get().Width > 0

	var title, sub string
	var control tela.Component
	var content tela.Child
	// The orders table scrolls itself; the other views scroll as a whole.
	scroll := "overflow-y-auto"
	// In a narrow window the overview is as tall as its content, over the
	// Pulse pane: the page is what scrolls.
	var tall, flow string
	switch view {
	case "tasks":
		title, sub = "Tasks", fmt.Sprintf("%d tasks", p.Sprint.Get().Board.Count())
		control = Modes{Bind: layout}
		content = TasksView{Mode: layout.Get(), Sprint: p.Sprint, Compose: p.Compose, Compact: compact}
	case "orders":
		title, sub = "Orders", fmt.Sprintf("%d orders", len(ordersWith(status.Get())))
		control = Statuses{Bind: status}
		content = OrdersTable{Status: status.Get(), Fill: true, Compact: compact}
		scroll = "overflow-hidden"
	default:
		title, sub = "Overview", "Acme workspace"
		control = Periods{Bind: period}
		content = Overview{Range: period.Get(), TipOpen: p.Page.TipOpen, Nav: p.Nav, Compact: compact}
		tall, flow = "max-lg:flex-none "+stacked, "max-lg:flex-none max-lg:overflow-visible"
	}
	return Div(Role("main"), Class("flex min-w-0 flex-1 flex-col overflow-hidden", pane, tall),
		Div(Ref(narrow), Class("absolute hidden size-px max-[900px]:block"), AriaHidden(true)),
		TopBar{Title: title, Sub: sub, Right: control, Nav: p.Nav},
		Div(Key(view), TestID("content"), Class("flex min-h-0 flex-1 flex-col gap-6 px-6 py-6 max-sm:gap-5 max-sm:px-4 max-sm:py-4", scroll, flow), content))
}

// ShowToast shows a toast when it mounts: the Toast preview starts the
// page with one. A pinned toast stays until it is dismissed (a snapshot
// has no clock to count down).
type ShowToast struct {
	Message string
	Pinned  bool
}

func (p ShowToast) Build() tela.Node {
	toast := kit.UseToast()
	tela.UseMount(func() func() {
		var opts []kit.ToastOption
		if p.Pinned {
			opts = append(opts, kit.ToastDuration(kit.ToastForever))
		}
		toast.Success(p.Message, opts...)
		return nil
	})
	return Fragment()
}
