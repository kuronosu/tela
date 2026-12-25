// Portions of this file follow shadcn/ui, badge.tsx (apps/v4/registry/new-york-v4/ui) at the commit
// kit.ShadcnCommit (https://github.com/shadcn-ui/ui), Copyright (c) 2023 shadcn,
// licensed under the MIT License.
// See THIRD_PARTY.md.

package kit

import (
	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/h"
)

// The tones: variants for a status, shared by [Badge] and [Alert]. shadcn/ui
// has none (its colors are tokens, and the neutral theme has no green,
// yellow or blue), so the recipes use Tailwind's emerald, amber and sky at a
// low opacity, with a dark-scheme text of their own.
const (
	Success Variant = "success"
	Warning Variant = "warning"
	Info    Variant = "info"
)

// BadgeStyle is the recipe of [Badge] (shadcn/ui's badgeVariants).
type BadgeStyle struct {
	// Root is what every badge has.
	Root string
	// Variants are the looks: Default, Secondary, Destructive, Outline,
	// Ghost and Link, and the tones Success, Warning and Info.
	Variants map[Variant]string
	// Icon is what the Icon slot has.
	Icon string
	// Dot is the status dot of a badge with Dot: a disc in the badge's
	// text color, level with the label.
	Dot string
}

func init() {
	defaultStyle.Badge = BadgeStyle{
		Root: "inline-flex w-fit shrink-0 items-center justify-center gap-1 overflow-hidden rounded-full border border-transparent px-2 py-0.5 text-xs font-medium whitespace-nowrap " +
			"transition-[color,box-shadow] focus-visible:border-ring focus-visible:ring-[3px] focus-visible:ring-ring/50 aria-invalid:border-destructive aria-invalid:ring-destructive/20 dark:aria-invalid:ring-destructive/40",
		Variants: map[Variant]string{
			Default:     "bg-primary text-primary-foreground",
			Secondary:   "bg-secondary text-secondary-foreground",
			Destructive: "bg-destructive text-white focus-visible:ring-destructive/20 dark:bg-destructive/60 dark:focus-visible:ring-destructive/40",
			Outline:     "border-border text-foreground",
			Ghost:       "",
			Link:        "text-primary underline-offset-4",
			Success:     "bg-emerald-500/15 text-emerald-700 focus-visible:ring-emerald-500/20 dark:bg-emerald-500/20 dark:text-emerald-400 dark:focus-visible:ring-emerald-500/40",
			Warning:     "bg-amber-500/13 text-amber-700 focus-visible:ring-amber-500/20 dark:bg-amber-500/20 dark:text-amber-400 dark:focus-visible:ring-amber-500/40",
			Info:        "bg-sky-500/15 text-sky-700 focus-visible:ring-sky-500/20 dark:bg-sky-500/20 dark:text-sky-400 dark:focus-visible:ring-sky-500/40",
		},
		Icon: "pointer-events-none size-3",
		Dot:  "size-1.5 shrink-0 rounded-full bg-current",
	}
}

// Badge is a small label, shadcn/ui's Badge: a status, a count, a tag.
//
//	kit.Badge{Variant: kit.Secondary, Text: "Draft"}
//	kit.Badge{Variant: kit.Destructive, Icon: lucide.CircleAlert, Text: "Failed"}
//
// The tones [Success], [Warning] and [Info] are for a status, and Dot puts
// a small disc before the label, as a status badge in a table does:
//
//	kit.Badge{Variant: kit.Success, Dot: true, Text: "Active"}
//	kit.Badge{Variant: kit.Outline, Dot: true, DotClass: "bg-amber-500", Text: "Pending"}
//
// shadcn's hover styles for a badge that is a link ([a&]:hover:) are not
// part of the recipe: a Badge is not a link here; put it in an h.A or give
// it Props with an OnClick and a Class with hover: classes.
type Badge struct {
	// Variant is Default, Secondary, Destructive, Outline, Ghost, Link,
	// Success, Warning or Info.
	Variant Variant
	// Icon is drawn before the children.
	Icon tela.Icon
	// Dot draws a status dot before the children (after the Icon, if any),
	// in the color of the text. It is hidden from assistive technologies:
	// say the status in the label.
	Dot bool
	// DotClass is added after the recipe's classes of the dot, such as
	// "bg-emerald-500" to color it apart from the text.
	DotClass string
	// Text is the label. Children is drawn in its place, for a label that is
	// not plain text.
	Text     string
	Children tela.Component
	// Class is added after the recipe's classes.
	Class string
	// Props are more props for the badge element.
	Props tela.Child
}

// Build returns the badge element.
func (b Badge) Build() tela.Node {
	s := &UseStyle().Badge
	var dot tela.Child
	if b.Dot {
		dot = h.Span(cls(s.Dot, b.DotClass), h.AriaHidden(true))
	}
	return h.Span(cls(s.Root, pick("Badge", "Variant", s.Variants, b.Variant), b.Class),
		b.Props, icon(b.Icon, s.Icon), dot, textOr(b.Children, b.Text))
}
