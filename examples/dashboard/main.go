// Command dashboard is an analytics dashboard in the "Frosted graphite"
// style: dark first, a calm dune wallpaper and three fixed panes of real
// glass over it (the rail, the main pane and the Pulse pane), with one
// amber accent. Only the content inside a pane scrolls, so what each blur
// samples never moves. It is the target of the GPU backend (which draws
// it at 60 fps at scale 2; the CPU rasterizer does not), and its
// benchmarks (bench_test.go) measure the CPU path.
//
//   - Overview: a headline with metric tabs, a number and a spectrum of 48
//     bars, four figures with sparklines (all of them springs read by
//     deferred props, tela.UseSpring with h.TextFn and tela.HeightFn), the
//     latest orders, and the Pulse pane (the monthly goal, traffic,
//     activity and the weekly report).
//   - Tasks: one model shown as a sortable table (a finished task sinks,
//     with AnimateLayout) or as a board whose cards are dragged between
//     columns, with menus, a context menu and edit, new and delete dialogs.
//   - Orders: 240 orders in a table filtered by status.
//   - A command palette (Ctrl+K) and the tooltips, built directly on aria
//     hooks; everything else is package kit in a recipe of its own
//     (theme.go). LayoutID pills slide in the segmented controls, the rail
//     and the tabs; the theme button switches the color scheme.
//
// The tasks are the app's own data: model.go has their rules, state.go what
// the user can do with them, and the other files what shows on the screen.
//
// `tela snapshot ./examples/dashboard` renders it without a window; add
// --dark for the dark scheme and --preview to pick another state.
package main

import "github.com/kuronosu/tela"

// rootClass styles the box that fills the window, under the wallpaper.
const rootClass = "bg-background text-foreground"

// App is the window: main runs it, the tests mount it (telatest.MountApp)
// and `tela snapshot` renders it at the same size and with the same root
// class and theme.
var App = tela.App{
	Title:     "Tela - dashboard",
	AppID:     "dev.telaui.dashboard",
	Width:     1440,
	Height:    900,
	Root:      Dashboard(),
	RootClass: rootClass,
	Theme:     &theme,
}

// Previews are the states the README and the goldens show, each in App's
// window.
var Previews = tela.Previews{
	"1 Overview":        {Root: Page{View: "overview", Mode: "table", Range: 1, Status: "All", TipOpen: true}},
	"2 Board":           {Root: Page{View: "tasks", Mode: "board", Range: 1, Status: "All"}},
	"3 Tasks":           {Root: Page{View: "tasks", Mode: "table", Range: 1, Status: "All"}},
	"4 Command palette": {Root: Page{View: "overview", Mode: "table", Range: 1, Status: "All", Palette: true}},
	"5 Report dialog":   {Root: Page{View: "overview", Mode: "table", Range: 1, Status: "All", Report: "new"}},
	"6 Toast":           {Root: Page{View: "overview", Mode: "table", Range: 2, Status: "All", Toast: "Report queued: Q3 revenue summary"}},
	"7 Orders":          {Root: Page{View: "orders", Mode: "table", Range: 1, Status: "All"}},
}

func main() { tela.Main(App) }
