package main

import (
	"slices"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/examples/player/icons"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
)

// Queue is the list of tracks, a kit.Card with a header. It reads Track and
// the player's Paused in its body to mark the current row, and Queue, which
// grows when files are added.
type Queue struct{ Tr *Transport }

func (p Queue) Build() tela.Node {
	queue := p.Tr.Queue.Get()
	current, playing := p.Tr.Track.Get(), p.Tr.playing()
	return kit.Card{
		Class:        "hidden max-h-[calc(100vh-24px)] w-[420px] shrink-0 gap-2 rounded-3xl bg-card/60 py-4 lg:flex",
		TitleLevel:   2,
		TitleClass:   "text-lg leading-7 tracking-tight",
		Title:        "Up next",
		Action:       Span(Class("text-xs text-muted-foreground"), Textf("%d tracks", len(queue))),
		HeaderClass:  "items-baseline px-6 pb-1",
		ContentClass: "flex min-h-0 flex-col gap-1 overflow-y-auto px-3",
		Children: MapKeyed(queue, func(t *Track) int { return t.ID }, func(t *Track) tela.Component {
			i := slices.Index(queue, t)
			return QueueRow{Tr: p.Tr, Track: t, Index: i, Current: i == current, Playing: playing && i == current, Length: t.Length}
		}),
	}
}

// QueueRow is one track: a small cover, title, artist and length, in a ghost
// kit.Button. The current row is highlighted; clicking a row plays it.
type QueueRow struct {
	Tr               *Transport
	Track            *Track
	Index            int
	Current, Playing bool
	// Length is the track's, so that a row builds again when a video learns it.
	Length float64
}

func (p QueueRow) Build() tela.Node {
	t := p.Track
	cls := ""
	if p.Current {
		cls = "bg-accent"
	}
	length := ""
	if t.Length > 0 {
		length = clock(int(t.Length))
	}
	return kit.Button{
		Variant: kit.Ghost,
		Class:   "h-auto w-full justify-start gap-3 rounded-2xl p-2 pr-4 text-left font-normal " + cls,
		OnClick: func() { p.Tr.Select(p.Index) },
		Children: Fragment(
			Div(Class("flex w-5 shrink-0 justify-center text-sm text-muted-foreground tabular-nums"),
				If(!p.Playing, Textf("%d", p.Index+1)),
				If(p.Playing, Icon(icons.AudioLines, Class("size-4 text-violet-400"))),
			),
			Cover{Track: t, Small: true, Class: "size-11 rounded-xl"},
			Div(Class("flex min-w-0 flex-1 flex-col"),
				Span(Class("truncate text-sm font-medium"), Text(t.Title)),
				Span(Class("truncate text-sm text-muted-foreground"), Text(t.Artist)),
			),
			Span(Class("text-sm text-muted-foreground tabular-nums"), Text(length)),
		),
	}
}
