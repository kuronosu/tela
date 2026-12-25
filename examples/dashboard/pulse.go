package main

import (
	"fmt"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/examples/dashboard/icons"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
)

// Pulse is the right-hand pane: the monthly goal as a ring, the traffic as
// thin meters, the activity feed and the weekly report.
type Pulse struct{ Reports reports }

func (p Pulse) Build() tela.Node {
	reports := p.Reports
	return Div(Role("complementary"), AriaLabel("Pulse"), Class("flex w-80 shrink-0 flex-col gap-6 overflow-hidden p-5 max-lg:w-full max-sm:p-4", pane, stacked),
		Goal{},
		Traffic{},
		Activity{},
		WeeklyReport{Reports: reports},
	)
}

// Goal is the monthly goal: a ring, and the number that counts up to it.
type Goal struct{}

func (Goal) Build() tela.Node {
	pct := tela.UseSpring(float32(72), tela.Initial(float32(0)), tela.Stiffness(60), tela.Damping(16))
	return Div(
		H2(Class(eyebrow), Text("Monthly goal")),
		Div(Class("mt-4 flex items-center gap-5"),
			Div(Class("relative size-24 shrink-0"), Role("meter"), AriaLabel("Monthly goal"), AriaValueNow(72),
				// The ring is a conic gradient of the accent (the primary
				// token, amber) over a faint track; the token follows the scheme.
				Div(Class("absolute inset-0 rounded-full bg-[conic-gradient(var(--color-primary)_72%,rgb(128_128_128/0.25)_0)]")),
				Div(Class("absolute inset-[7px] flex items-center justify-center rounded-full bg-background/80"),
					Span(Class("text-2xl font-light tabular-nums"), TextFn(func() string { return fmt.Sprintf("%.0f%%", pct.Get()) })))),
			Div(Class("text-sm leading-relaxed text-muted-foreground"),
				Span(Class("font-medium text-foreground"), Text("$32.6k")), Text(" of $45k, with 9 days left."))),
	)
}

// Traffic is where the visitors come from, as thin meters.
type Traffic struct{}

func (Traffic) Build() tela.Node {
	return Div(
		H2(Class(eyebrow), Text("Traffic")),
		Div(Class("mt-3 flex flex-col gap-3"),
			MapIndex(sources, func(i int, s Source) tela.Node {
				return Div(Key(s.Name), Class("flex flex-col gap-1.5"),
					Div(Class("flex justify-between text-[0.8125rem] max-[900px]:text-sm"), Span(Text(s.Name)), Span(Class("text-muted-foreground tabular-nums"), Textf("%d%%", s.Pct))),
					Div(Class("h-1 overflow-hidden rounded-full bg-border"), AriaHidden(true),
						Div(Class("h-full rounded-full", when(i == 0, "bg-primary"), when(i != 0, "bg-foreground/40"), fmt.Sprintf("w-[%d%%]", s.Pct*2)))))
			})))
}

// Activity is the latest things that the customers did.
type Activity struct{}

func (Activity) Build() tela.Node {
	return Div(Class("flex min-h-0 flex-1 flex-col max-lg:flex-none"),
		H2(Class(eyebrow), Text("Activity")),
		Div(Class("mt-3 flex flex-col"),
			Map(feed, func(e Event) tela.Node {
				return Div(Key(e.Who), Class("flex items-center gap-3 border-t border-border py-2.5 first:border-t-0"),
					kit.Avatar{Fallback: e.Initials, Class: "size-7"},
					Div(Class("min-w-0 flex-1"),
						Div(Class("truncate text-[0.8125rem] font-medium max-[900px]:text-sm"), Text(e.Who)),
						Div(Class("truncate text-xs text-muted-foreground max-[900px]:text-sm"), Text(e.What))),
					Span(Class("text-xs text-muted-foreground tabular-nums"), Text(e.Ago)))
			})))
}

// WeeklyReport says when the weekly report goes out, and opens its dialog.
type WeeklyReport struct{ Reports reports }

func (p WeeklyReport) Build() tela.Node {
	next := "Not scheduled"
	if p.Reports.Weekly() {
		next = "Next: Monday, 9:00"
	}
	return Div(Class("mt-auto flex items-center gap-3 rounded-xl border border-primary/25 bg-primary/10 p-3"),
		Div(Class("flex size-8 shrink-0 items-center justify-center rounded-lg bg-primary text-primary-foreground"), AriaHidden(true),
			Icon(icons.Calendar, Class("size-4"))),
		Div(Class("min-w-0 flex-1"),
			Div(Class("text-[0.8125rem] font-medium max-[900px]:text-sm"), Text("Weekly report")),
			Div(Class("text-xs text-muted-foreground max-[900px]:text-sm"), Text(next))),
		kit.Button{Variant: kit.Outline, Size: kit.Sm, AriaLabel: "Edit the weekly report", OnClick: p.Reports.EditWeekly,
			Text: "Edit"})
}
