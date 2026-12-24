package main

import (
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/examples/kit/icons"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
)

// The Card, Separator and Skeleton pages. What a page shows is written
// with tr: in English here, and in Spanish and Arabic in the catalogs.

func cardPage() tela.Node {
	tr := useTr()
	return grid(
		demo(tr("card.loginDemo", "Login"), tr("card.loginNote", "A header with an action, content and a footer."), "",
			kit.Card{
				Class:       "w-full max-w-sm",
				TitleLevel:  2,
				Title:       tr("card.loginTitle", "Login to your account"),
				Description: tr("card.loginText", "Enter your email below to login."),
				Action:      kit.Button{Variant: kit.Link, Text: tr("card.signUp", "Sign up")},
				Children: Div(Class("flex flex-col gap-4"),
					kit.Field{Label: tr("card.email", "Email"), Children: kit.Input{Type: "email", Placeholder: "m@telaui.dev"}},
					kit.Field{Label: tr("card.password", "Password"), Children: kit.Input{Type: "password"}},
				),
				Footer: Div(Class("flex w-full flex-col gap-2"),
					kit.Button{Class: "w-full", Text: tr("card.login", "Login")},
					kit.Button{Variant: kit.Outline, Class: "w-full", Text: tr("card.loginGoogle", "Login with Google")}),
			}),
		demo(tr("card.notificationsDemo", "Notifications"), tr("card.notificationsNote", "A list in the content slot."), "",
			kit.Card{
				Class:       "w-full max-w-sm",
				TitleLevel:  2,
				Title:       tr("card.notifications", "Notifications"),
				Description: tr("card.unread", "You have 3 unread messages."),
				Children: Div(Class("flex flex-col gap-4"),
					notification(tr("card.call", "Your call has been confirmed."), tr("card.hour1", "1 hour ago")),
					notification(tr("card.message", "You have a new message."), tr("card.hour1", "1 hour ago")),
					notification(tr("card.expiring", "Your subscription is expiring soon."), tr("card.hours2", "2 hours ago")),
				),
				Footer: kit.Button{Variant: kit.Outline, Class: "w-full", Icon: icons.Check, Text: tr("card.markRead", "Mark all as read")},
			}),
		demo(tr("card.plainSurfaceDemo", "Plain surface"), tr("card.plainSurfaceNote", "Only content, or only a footer: slots that are nil draw nothing."), "",
			kit.Card{Class: "w-64", Children: Div(Class("flex flex-col gap-1"),
				Span(Class("text-sm text-muted-foreground"), Text(tr("card.revenue", "Total revenue"))),
				Span(Class("text-3xl font-semibold tabular-nums"), Text("$45,231.89")),
				Span(Class("text-xs text-muted-foreground"), Text(tr("card.growth", "+20.1% from last month"))))},
			kit.Card{Class: "w-64", TitleLevel: 2, Title: tr("card.storage", "Storage"), Description: tr("card.storageUsed", "62% of 10 GB used"),
				Children: kit.Progress{Value: 62, AriaLabel: tr("card.storageLabel", "Storage used")}},
		),
	)
}

func notification(text, when string) tela.Node {
	return Div(Key(text), Class("flex items-start gap-3 text-sm"),
		Span(Class("mt-1.5 size-2 shrink-0 rounded-full bg-primary")),
		Div(Class("flex flex-col"), Span(Class("font-medium"), Text(text)), muted(when)))
}

func separatorPage() tela.Node {
	tr := useTr()
	panel := func(text string) tela.Node {
		return Div(Class("flex flex-1 items-center justify-center rounded-lg border border-border bg-card px-4 text-sm"), Text(text))
	}
	return grid(
		demo(tr("separator.horizontalDemo", "Horizontal"), tr("separator.horizontalNote", "Between the parts of a block of text."), col,
			Div(Class("flex flex-col gap-1"),
				H3(Class("text-sm leading-none font-medium"), Text(tr("separator.title", "Tela kit"))),
				muted(tr("separator.text", "Styled components for Tela apps, in the look of shadcn/ui."))),
			kit.Separator{},
			Div(Class("flex h-5 items-center gap-4 text-sm"),
				Span(Text(tr("separator.blog", "Blog"))), kit.Separator{Orientation: kit.Vertical}, Span(Text(tr("separator.docs", "Docs"))),
				kit.Separator{Orientation: kit.Vertical}, Span(Text(tr("separator.source", "Source")))),
		),
		demo(tr("separator.withACaptionDemo", "With a caption"), tr("separator.withACaptionNote", "Caption draws a label between two lines: the \"Or continue with\" of a login form."), col,
			Div(Class("flex w-full max-w-xs flex-col gap-4"),
				kit.Field{Label: tr("separator.email", "Email"), Children: kit.Input{Type: "email", Placeholder: "m@telaui.dev"}},
				kit.Button{Text: tr("separator.login", "Login")},
				kit.Separator{Caption: tr("separator.or", "Or continue with")},
				Div(Class("grid grid-cols-2 gap-2"),
					kit.Button{Variant: kit.Outline, Text: "GitHub"},
					kit.Button{Variant: kit.Outline, Text: "Google"}))),
		demo(tr("separator.verticalWithACaptionDemo", "Vertical with a caption"), tr("separator.verticalWithACaptionNote", "A vertical separator takes the height of its row and puts the caption in the middle."), "",
			Div(Class("flex h-40 w-full max-w-md items-stretch gap-3"),
				panel(tr("separator.left", "Sign in")),
				kit.Separator{Orientation: kit.Vertical, Caption: tr("separator.orShort", "or")},
				panel(tr("separator.right", "Create an account")))),
		demo(tr("separator.styledCaptionDemo", "Styled caption"), tr("separator.styledCaptionNote", "CaptionClass restyles the caption: here a pill with an uppercase label."), col,
			kit.Separator{CaptionClass: "rounded-full border border-border bg-card px-3 py-1 text-xs font-semibold tracking-wider uppercase", Caption: tr("separator.today", "Today")},
			kit.Separator{CaptionClass: "text-primary", CaptionContent: Div(Class("flex items-center gap-1.5"), ic(icons.Star, "size-3.5"), Text(tr("separator.featured", "Featured")))}),
		demo(tr("separator.captionAtTheStartOrTheEndDemo", "Caption at the start or the end"), tr("separator.captionAtTheStartOrTheEndNote", "CaptionAlign puts the caption at the start (CaptionStart) or the end (CaptionEnd) of the line, with a short line on the near side, as the date headings of a feed. The sides are logical: they swap under right-to-left."), col,
			Div(Class("flex w-full max-w-sm flex-col gap-3 text-sm"),
				kit.Separator{CaptionAlign: kit.CaptionStart, Caption: tr("separator.yesterday", "Yesterday")},
				Span(Text(tr("separator.joined", "Ana joined the team."))),
				Span(Text(tr("separator.notes", "Standup notes were posted."))),
				kit.Separator{CaptionAlign: kit.CaptionEnd, Caption: tr("separator.lastWeek", "Last week")},
				Span(Text(tr("separator.report", "The quarterly report was shared."))))),
		demo(tr("separator.inAMenuDemo", "In a menu"), tr("separator.inAMenuNote", "A separator groups the rows of a list."), col,
			Div(Class("flex w-64 flex-col gap-2 text-sm"),
				Span(Text(tr("separator.profile", "Profile"))), Span(Text(tr("separator.billing", "Billing"))),
				kit.Separator{Class: "my-1"},
				Span(Text(tr("separator.team", "Team"))), Span(Text(tr("separator.subscription", "Subscription"))),
				kit.Separator{Class: "my-1"},
				Span(Class("text-destructive"), Text(tr("separator.delete", "Delete account")))),
		),
	)
}

// Replay is a button that plays an animation on an icon for a while: while it
// plays the icon has Classes (animate-* with repeat-*, direction-* and
// fill-mode-*), and when the animation is over (For, a little more than its
// repeats take) the classes are taken off, so nothing runs while the page
// waits.
type Replay struct {
	Label   string
	Icon    tela.Icon
	Classes string
	For     time.Duration
}

func (r Replay) Build() tela.Node {
	playing, play := usePlay(r.For)
	classes := ""
	if playing {
		classes = r.Classes
	}
	return Div(Class("flex items-center gap-3"),
		kit.Button{Variant: kit.Outline, Size: kit.Sm, OnClick: play, Text: r.Label},
		Span(Class("flex size-8 items-center justify-center rounded-full bg-accent text-accent-foreground"),
			Span(Class("flex", classes), Icon(r.Icon, Class("size-4")))))
}

func skeletonPage() tela.Node {
	tr := useTr()
	loading, setLoading := tela.UseState(true)
	dot := func(class string) tela.Node {
		return Span(Class("size-2.5 rounded-full bg-primary", class))
	}
	// Each row pulses a little after the one above it.
	delays := []string{"", "[animation-delay:150ms]", "[animation-delay:300ms]", "[animation-delay:450ms]"}
	widths := []string{"w-48", "w-40", "w-44", "w-32"}
	rowsOf := func() []tela.Child {
		var out []tela.Child
		for i := range delays {
			out = append(out, Div(Key(i), Class("flex items-center gap-3 animate-pulse", delays[i]),
				Span(Class("size-8 shrink-0 rounded-full bg-accent")),
				Div(Class("flex flex-1 flex-col gap-1.5"),
					Span(Class("h-3 rounded-md bg-accent", widths[i])),
					Span(Class("h-2.5 w-1/2 rounded-md bg-accent")))))
		}
		return out
	}
	return grid(
		demo(tr("skeleton.avatarAndTextDemo", "Avatar and text"), tr("skeleton.avatarAndTextNote", "Size a Skeleton with Class to the shape of what it stands for."), "",
			Div(Class("flex items-center gap-4"), AriaBusy(true),
				kit.Skeleton{Class: "size-12 rounded-full"},
				Div(Class("flex flex-col gap-2"),
					kit.Skeleton{Class: "h-4 w-[250px]"},
					kit.Skeleton{Class: "h-4 w-[200px]"}))),
		demo(tr("skeleton.cardDemo", "Card"), tr("skeleton.cardNote", "The placeholder of a card with a picture."), "",
			Div(Class("flex w-72 flex-col gap-3"), AriaBusy(true),
				kit.Skeleton{Class: "h-32 w-full rounded-xl"},
				kit.Skeleton{Class: "h-4 w-5/6"},
				kit.Skeleton{Class: "h-4 w-2/3"})),
		demo(tr("skeleton.staggeredRowsDemo", "Staggered rows"), tr("skeleton.staggeredRowsNote", "animate-pulse with an animation-delay on each row, [animation-delay:150ms], [animation-delay:300ms]...: the rows pulse one after the other."), col,
			Div(Class("flex w-full max-w-xs flex-col gap-4"), AriaBusy(true), Fragment(rowsOf()...))),
		demo(tr("skeleton.aThreeDotLoaderDemo", "A three-dot loader"), tr("skeleton.aThreeDotLoaderNote", "animate-bounce with a delay on each dot: the arbitrary [animation-delay:-0.3s] (a negative delay starts the dot part-way through its cycle) and delay-150, which sets the animation's delay as well as the transition's."), col,
			Div(Class("flex items-center gap-3"),
				Div(Class("flex items-center gap-1.5"), Role("status"), AriaLabel(tr("skeleton.loading", "Loading")),
					dot("animate-bounce [animation-delay:-0.3s]"), dot("animate-bounce [animation-delay:-0.15s]"), dot("animate-bounce")),
				Span(Class("text-sm text-muted-foreground"), Text(tr("skeleton.loadingText", "Loading..."))),
			),
			Div(Class("flex items-center gap-3"),
				Div(Class("flex items-center gap-1.5"), Role("status"), AriaLabel(tr("skeleton.thinking", "Thinking")),
					dot("animate-bounce"), dot("animate-bounce delay-150"), dot("animate-bounce delay-300")),
				Span(Class("text-sm text-muted-foreground"), Text(tr("skeleton.thinkingText", "Thinking..."))),
			)),
		demo(tr("skeleton.playsAFewTimesDemo", "Plays a few times"), tr("skeleton.playsAFewTimesNote", "duration-*, ease-*, repeat-*, direction-* and fill-mode-* set the longhands of an animate-* animation: the refresh icon turns three times (animate-spin repeat-3 duration-700), and the bell bounces three times, every other pass backwards, holding its first and last frames (animate-bounce repeat-3 direction-alternate fill-mode-both duration-500). Each plays when pressed and the classes come off after it, so the page rests."), col,
			Replay{Label: tr("skeleton.refresh", "Refresh"), Icon: icons.LoaderCircle, Classes: "animate-spin repeat-3 duration-700 ease-linear", For: 2200 * time.Millisecond},
			Replay{Label: tr("skeleton.ring", "Ring the bell"), Icon: icons.Bell, Classes: "animate-bounce repeat-3 direction-alternate fill-mode-both duration-500", For: 1600 * time.Millisecond}),
		demo(tr("skeleton.loadingThenLoadedDemo", "Loading, then loaded"), tr("skeleton.loadingThenLoadedNote", "The same slot shows the skeleton while loading is true."), colStart,
			kit.Button{Variant: kit.Outline, Size: kit.Sm, OnClick: func() { setLoading.Update(func(b bool) bool { return !b }) },
				Text: map[bool]string{true: tr("skeleton.showContent", "Show the content"), false: tr("skeleton.showSkeleton", "Show the skeleton")}[loading]},
			IfElse(loading,
				Div(Class("flex items-center gap-4"), AriaBusy(true),
					kit.Skeleton{Class: "size-10 rounded-full"},
					Div(Class("flex flex-col gap-2"), kit.Skeleton{Class: "h-4 w-40"}, kit.Skeleton{Class: "h-3 w-28"})),
				Div(Class("flex items-center gap-4"),
					kit.Avatar{Size: kit.Lg, Fallback: "MT"},
					Div(Class("flex flex-col"), Span(Class("text-sm font-medium"), Text("Mei Tanaka")), muted(tr("skeleton.role", "Product designer"))))),
		),
	)
}
