package main

import (
	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/examples/kit/icons"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/i18n"
	"github.com/kuronosu/tela/kit"
)

// The Badge page. What a page shows is written with tr: in English here,
// and in Spanish and Arabic in the catalogs.

func badgePage() tela.Node {
	f := i18n.UseFormatter()
	tr := trFor(f)
	name := func(id, en string) tela.Node { return Text(tr(id, en)) }
	count := func(v kit.Variant, n string) tela.Node {
		return kit.Badge{Variant: v, Class: "h-5 min-w-5 rounded-full px-1 font-mono tabular-nums", Text: n}
	}
	return grid(
		demo(tr("badge.variantsDemo", "Variants"), tr("badge.variantsNote", "Default, Secondary, Destructive, Outline and Ghost."), "",
			kit.Badge{Children: name("badge.default", "Badge")},
			kit.Badge{Variant: kit.Secondary, Children: name("badge.secondary", "Secondary")},
			kit.Badge{Variant: kit.Destructive, Children: name("badge.destructive", "Destructive")},
			kit.Badge{Variant: kit.Outline, Children: name("badge.outline", "Outline")},
			kit.Badge{Variant: kit.Ghost, Children: name("badge.ghost", "Ghost")},
		),
		demo(tr("badge.tonesDemo", "Tones"), tr("badge.tonesNote", "Success, Warning and Info: tones of a status, with and without an icon."), col,
			Div(Class(row),
				kit.Badge{Variant: kit.Success, Children: name("badge.success", "Success")},
				kit.Badge{Variant: kit.Warning, Children: name("badge.warning", "Warning")},
				kit.Badge{Variant: kit.Info, Children: name("badge.info", "Info")}),
			Div(Class(row),
				kit.Badge{Variant: kit.Success, Icon: icons.CircleCheck, Children: name("badge.success", "Success")},
				kit.Badge{Variant: kit.Warning, Icon: icons.TriangleAlert, Children: name("badge.warning", "Warning")},
				kit.Badge{Variant: kit.Info, Icon: icons.Info, Children: name("badge.info", "Info")}),
		),
		demo(tr("badge.dotDemo", "Dot"), tr("badge.dotNote", "Dot draws a status dot in the color of the text, in every variant and tone; it is hidden from screen readers, so say the status in the label."), col,
			Div(Class(row),
				kit.Badge{Dot: true, Children: name("badge.default", "Badge")},
				kit.Badge{Variant: kit.Secondary, Dot: true, Children: name("badge.secondary", "Secondary")},
				kit.Badge{Variant: kit.Destructive, Dot: true, Children: name("badge.destructive", "Destructive")},
				kit.Badge{Variant: kit.Outline, Dot: true, Children: name("badge.outline", "Outline")},
				kit.Badge{Variant: kit.Ghost, Dot: true, Children: name("badge.ghost", "Ghost")}),
			Div(Class(row),
				kit.Badge{Variant: kit.Success, Dot: true, Children: name("badge.active", "Active")},
				kit.Badge{Variant: kit.Warning, Dot: true, Children: name("badge.pending", "Pending")},
				kit.Badge{Variant: kit.Info, Dot: true, Children: name("badge.syncing", "Syncing")}),
		),
		demo(tr("badge.dotColorDemo", "Dot color"), tr("badge.dotColorNote", "DotClass colors the dot apart from the text: the Outline badge with a green, amber, red or gray dot."), "",
			kit.Badge{Variant: kit.Outline, Dot: true, DotClass: "bg-emerald-500", Children: name("badge.online", "Online")},
			kit.Badge{Variant: kit.Outline, Dot: true, DotClass: "bg-amber-500", Children: name("badge.away", "Away")},
			kit.Badge{Variant: kit.Outline, Dot: true, DotClass: "bg-red-500", Children: name("badge.busy", "Busy")},
			kit.Badge{Variant: kit.Outline, Dot: true, DotClass: "bg-muted-foreground", Children: name("badge.offline", "Offline")},
		),
		demo(tr("badge.withIconsAndColorsDemo", "With icons and colors"), tr("badge.withIconsAndColorsNote", "The Icon slot; a color is a Class."), "",
			kit.Badge{Variant: kit.Secondary, Icon: icons.Check, Class: "bg-[oklch(0.57_0.214_259.8)] text-white dark:bg-blue-600", Children: name("badge.verified", "Verified")},
			kit.Badge{Variant: kit.Destructive, Icon: icons.CircleAlert, Children: name("badge.failed", "Failed")},
			kit.Badge{Variant: kit.Outline, Icon: icons.Star, Children: name("badge.starred", "Starred")},
		),
		demo(tr("badge.countsDemo", "Counts"), tr("badge.countsNote", "A round badge with tabular digits."), "",
			count(kit.Default, f.Number(8)),
			count(kit.Destructive, f.Number(99)),
			count(kit.Outline, f.Number(20)+"+"),
		),
		demo(tr("badge.inContextDemo", "In context"), tr("badge.inContextNote", "Badges next to the text they describe."), col,
			Div(Class("flex items-center justify-between gap-6 text-sm"),
				Div(Class("flex flex-col"), Span(Class("font-medium"), Text(tr("badge.invoice1", "Invoice INV-4021"))), muted(tr("badge.due1", "Due 12 November"))),
				kit.Badge{Variant: kit.Success, Children: name("badge.paid", "Paid")}),
			kit.Separator{},
			Div(Class("flex items-center justify-between gap-6 text-sm"),
				Div(Class("flex flex-col"), Span(Class("font-medium"), Text(tr("badge.invoice2", "Invoice INV-4022"))), muted(tr("badge.due2", "Due 3 November"))),
				kit.Badge{Variant: kit.Destructive, Icon: icons.CircleAlert, Children: name("badge.overdue", "Overdue")}),
		),
	)
}
