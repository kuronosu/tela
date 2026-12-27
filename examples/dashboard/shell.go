package main

import (
	"embed"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/examples/dashboard/icons"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
)

//go:embed img/*.jpg
var images embed.FS

func init() { tela.Assets(images) }

// Wallpaper is what the glass is over: a fixed layer behind the panes. The
// picture is made for the scheme (tela.UseColorScheme) and covers the
// window; img/gen.go draws both.
func Wallpaper() tela.Node { return tela.C(wallpaper) }

func wallpaper() tela.Node {
	img := "bg-[url(img/dunes-light.jpg)]"
	if tela.UseColorScheme() == tela.Dark {
		img = "bg-[url(img/dunes-dark.jpg)]"
	}
	return Div(Class("pointer-events-none fixed inset-0 -z-10 bg-cover bg-bottom", img), AriaHidden(true))
}

// View is a page of the rail.
type View struct {
	ID, Label string
	Icon      tela.Icon
}

var views = []View{
	{"overview", "Overview", icons.LayoutDashboard},
	{"tasks", "Tasks", icons.ListChecks},
	{"orders", "Orders", icons.Receipt},
}

// Rail is the pane of icons on the left (on top in a narrow window, and below
// 900 px a bar at the bottom, over whatever the page scrolls to): one
// button per view, each with a tooltip (Tip, on aria hooks), and an amber bar
// by the active one.
type Rail struct{ Nav navigation }

func (p Rail) Build() tela.Node {
	active := p.Nav.View()
	return Div(Role("navigation"), AriaLabel("Views"), Class("flex w-16 shrink-0 flex-col items-center gap-2 py-4 max-lg:w-full max-lg:flex-row max-lg:px-3 max-lg:py-2", pane,
		"max-[900px]:fixed max-[900px]:inset-x-0 max-[900px]:bottom-0 max-[900px]:z-30 max-[900px]:w-auto max-[900px]:justify-around max-[900px]:rounded-b-none max-[900px]:px-0",
		"max-[900px]:bg-menu max-[900px]:backdrop-blur-none"),
		Div(Class("mb-3 flex size-9 items-center justify-center rounded-xl bg-primary text-primary-foreground max-lg:mb-0 max-lg:me-auto max-[900px]:hidden"), AriaHidden(true),
			Icon(icons.Grid3x3, Class("size-5"))),
		MapKeyed(views, func(v View) string { return v.ID }, func(v View) tela.Component {
			return RailButton{View: v, Active: v.ID == active, Nav: p.Nav}
		}),
		Div(Class("mt-auto max-lg:mt-0 max-lg:ms-auto max-[900px]:ms-0"), kit.Avatar{Fallback: "OM", Alt: "Olivia Martin", Class: "size-8"}),
	)
}

// RailButton is one view of the rail. Its fields are comparable, so a
// button builds only when it gains or loses the selection.
type RailButton struct {
	View   View
	Active bool
	Nav    navigation
}

func (p RailButton) Build() tela.Node {
	return Tip{Text: p.View.Label, Placement: "right", Render: func(tp tela.Prop) tela.Node {
		return Button(tp, AriaLabel(p.View.Label), AriaCurrent(when(p.Active, "page")), OnClick(func() { p.Nav.Go(p.View.ID) }),
			Class("relative flex size-10 items-center justify-center rounded-xl text-muted-foreground transition-colors outline-none",
				"hover:bg-accent hover:text-foreground focus-visible:ring-[3px] focus-visible:ring-ring aria-[current=page]:bg-accent aria-[current=page]:text-foreground",
				"pointer-coarse:size-11"),
			If(p.Active, Span(Key("bar"), LayoutID("rail-bar"), Class("absolute top-1/2 -left-[13px] h-5 w-[3px] -translate-y-1/2 rounded-r-full bg-primary",
				// Under the button in the rail of a narrow window.
				"max-lg:top-auto max-lg:-bottom-2 max-lg:left-1/2 max-lg:h-[3px] max-lg:w-5 max-lg:-translate-x-1/2 max-lg:translate-y-0 max-lg:rounded-t-full max-lg:rounded-r-none", "max-[900px]:rounded-full"))),
			Icon(p.View.Icon, Class("size-[18px]")))
	}}
}

// when returns s if c is true, else "".
func when(c bool, s string) string {
	if c {
		return s
	}
	return ""
}

// TopBar sits at the top of the main pane: the title of the view, the
// view's own control (Right), the search button that opens the palette,
// the theme button and the notifications.
type TopBar struct {
	Title, Sub string
	Right      tela.Component
	Nav        navigation
}

func (p TopBar) Build() tela.Node {
	// On a phone the view's own control takes a line of its own, and below
	// 900 px the search is its icon.
	return Div(Class("flex h-14 shrink-0 items-center gap-3 border-b border-border px-6",
		"max-xl:h-auto max-xl:min-h-14 max-xl:flex-wrap max-xl:gap-y-2 max-xl:py-2 max-[900px]:py-1.5 max-sm:gap-2 max-sm:px-3"),
		Div(Class("flex items-baseline gap-2.5 max-sm:flex-col max-sm:gap-0"),
			H1(Class("text-[0.9375rem] font-semibold tracking-tight"), Text(p.Title)),
			Span(Class("text-sm text-muted-foreground"), Text(p.Sub))),
		Div(Class("ml-auto flex items-center gap-2 max-xl:flex-wrap max-xl:justify-end max-sm:contents"),
			If(p.Right != nil, Div(Class("contents max-sm:order-last max-sm:flex max-sm:w-full"), p.Right)),
			Button(Class("flex h-8 w-60 items-center gap-2 rounded-lg border border-border bg-white/[0.03] px-2.5 text-[0.8125rem] text-muted-foreground transition-colors outline-none",
				"hover:bg-accent focus-visible:ring-[3px] focus-visible:ring-ring",
				"max-[900px]:size-8 max-[900px]:justify-center max-[900px]:px-0 max-[900px]:pointer-coarse:size-11 max-sm:ml-auto"),
				AriaLabel("Search"), OnClick(p.Nav.Search),
				Icon(icons.Search, Class("size-3.5 max-[900px]:size-4")),
				Span(Class("flex-1 text-left max-[900px]:hidden"), Text("Search…")),
				Span(Class("rounded border border-border px-1 py-px text-[0.625rem] font-medium max-[900px]:hidden"), AriaHidden(true), Text("Ctrl K"))),
			ThemeButton(),
			Bell(),
		),
	)
}

// ThemeButton switches the color scheme: tela.UseColorScheme is the scheme
// in effect and tela.SetColorScheme changes it.
func ThemeButton() tela.Node { return tela.C(themeButton) }

func themeButton() tela.Node {
	dark := tela.UseColorScheme() == tela.Dark
	return Tip{Text: "Switch theme", Render: func(tp tela.Prop) tela.Node {
		return Button(tp, AriaLabel("Switch theme"), Class(iconBtn), OnClick(toggleTheme(dark)),
			IfElse(dark, Icon(icons.Sun, Class("size-4")), Icon(icons.Moon, Class("size-4"))))
	}}
}

// toggleTheme returns the action that leaves the scheme dark is in.
func toggleTheme(dark bool) func() {
	return func() {
		if dark {
			tela.SetColorScheme(tela.Light)
		} else {
			tela.SetColorScheme(tela.Dark)
		}
	}
}

// Notice is an entry of the notifications.
type Notice struct{ Title, Detail string }

var notices = []Notice{
	{"Invoice #4881 paid", "Isabella Nguyen, $299.00"},
	{"TEL-101 is due today", "Fix failed invoice retries"},
	{"Weekly report sent", "To 4 people, Monday 9:00"},
}

// Bell is the notifications: a kit.Popover with the latest notices, and an
// amber dot while some are unread; Mark all as read takes the dot away.
func Bell() tela.Node { return tela.C(bell) }

func bell() tela.Node {
	unread, setUnread := tela.UseState(true)
	label := "Notifications"
	if unread {
		label = "Notifications, 3 unread"
	}
	return kit.Popover{
		Align: "end", Offset: 8, AriaLabel: "Notifications",
		Trigger: kit.TriggerFunc(func(tp tela.Prop) tela.Node {
			return Button(tp, AriaLabel(label), Class(iconBtn, "relative"),
				Icon(icons.Bell, Class("size-4")),
				If(unread, Span(Class("absolute top-1.5 right-1.5 size-1.5 rounded-full bg-primary"))))
		}),
		Children: Div(Class("flex flex-col"),
			Div(Class("flex items-center justify-between border-b border-border px-4 py-3"),
				Span(Class("text-sm font-semibold"), Text("Notifications")),
				kit.Button{Variant: kit.Ghost, Size: kit.Sm, Icon: icons.CheckCheck, Disabled: !unread,
					OnClick: func() { setUnread.Set(false) }, Text: "Mark all as read"}),
			Div(Class("flex flex-col p-1.5"),
				Map(notices, func(n Notice) tela.Node {
					return Div(Key(n.Title), Class("flex items-start gap-3 rounded-lg px-2.5 py-2"),
						Span(Class("mt-1.5 size-1.5 shrink-0 rounded-full", when(unread, "bg-primary"), when(!unread, "bg-border"))),
						Div(Class("min-w-0"),
							Div(Class("text-[0.8125rem] font-medium max-[900px]:text-sm"), Text(n.Title)),
							Div(Class("text-xs text-muted-foreground max-[900px]:text-sm"), Text(n.Detail))))
				})),
		),
	}
}

// segmentPill is the pill under the selected item of a segmented control:
// ToggleGroup.Indicator draws it in every item that is on, and its LayoutID
// (one per control) makes the new pill grow from where the old one was and
// slide when the selection moves.
func segmentPill(id string) tela.Component {
	return Div(LayoutID(id), Class("absolute inset-0 -z-10 rounded-md bg-white shadow-sm ring-1 ring-black/5 dark:bg-white/10 dark:ring-white/10"))
}

// segmented is a kit.ToggleGroup of icon and label items, with a sliding
// pill, that always has a selection.
func segmented[K comparable](label, pill string, bind tela.Binding[K], keys []K, text func(K) string, icon func(K) tela.Icon) tela.Component {
	items := make([]kit.ToggleGroupItem[K], len(keys))
	for i, k := range keys {
		var ic tela.Icon
		if icon != nil {
			ic = icon(k)
		}
		items[i] = kit.ToggleGroupItem[K]{Value: k, Icon: ic, Label: text(k)}
	}
	return kit.ToggleGroup[K]{Items: items, Bind: bind, DisallowEmptySelection: true, AriaLabel: label,
		Indicator: segmentPill(pill), Class: "max-sm:w-full max-sm:flex-wrap max-sm:justify-center", ItemClass: "max-sm:flex-auto max-sm:px-1"}
}

// Periods is the 7D / 30D / 90D switch of the overview.
type Periods struct{ Bind *tela.Value[int] }

func (p Periods) Build() tela.Node {
	return segmented("Period", "period-pill", p.Bind, upto(len(periods)),
		func(i int) string { return periods[i].Label }, nil)
}

// Modes is the Table / Board switch of the tasks.
type Modes struct{ Bind *tela.Value[string] }

func (p Modes) Build() tela.Node {
	return segmented("Layout", "mode-pill", p.Bind, []string{"table", "board"},
		func(m string) string { return map[string]string{"table": "Table", "board": "Board"}[m] },
		func(m string) tela.Icon {
			if m == "board" {
				return icons.SquareKanban
			}
			return icons.Table
		})
}

// Statuses is the filter of the orders view.
type Statuses struct{ Bind *tela.Value[string] }

func (p Statuses) Build() tela.Node {
	return segmented("Status", "status-pill", p.Bind, statuses,
		func(s string) string { return s }, nil)
}
