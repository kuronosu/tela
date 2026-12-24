package main

import (
	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/examples/player/icons"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
)

// Player is the page: the player card and, from the lg breakpoint, the
// queue next to it, over a soft radial glow. StartAt is how many seconds into
// the first track the player starts, paused (a prop that seeds its state, as
// in the preview below).
type Player struct {
	StartAt float64
	// Track is the track to start at (the first without it): a preview of the
	// video starts at the last.
	Track int
}

func (p Player) Build() tela.Node { return page(useTransport(p.Track, p.StartAt)) }

// page is the content of the player for a transport.
func page(tr *Transport) tela.Node {
	return kit.StyleProvider{Style: playerStyle, Children: DropZone{Tr: tr}}
}

// DropZone is the whole window, which takes the files that are dropped on it
// and adds them to the queue; the ring says that a drag of files is over it.
type DropZone struct{ Tr *Transport }

func (z DropZone) Build() tela.Node {
	tr := z.Tr
	over, drop := useFileDrop(tr.Add)
	ring := ""
	if over {
		ring = "ring-4 ring-inset ring-violet-400/50"
	}
	return Div(
		Class("flex min-h-screen items-center justify-center gap-6 overflow-hidden",
			"bg-background bg-radial-[at_25%_15%] from-violet-950/70 to-background to-70% px-6 py-3 text-foreground", ring),
		drop,
		Stage{Tr: tr},
		Queue{Tr: tr},
	)
}

// useFileDrop makes the element that gets drop a target of files, which go to
// add. over is true while a drag of files is over it. The drags that enter and
// leave its children come in pairs, so it counts them.
func useFileDrop(add func(paths []string)) (over bool, drop tela.Prop) {
	depth, setDepth := tela.UseState(0)
	accepts := func(dt *tela.DataTransfer) bool { return dt.Has("Files") }
	return depth > 0, tela.MergeProps(
		OnDragEnter(func(e tela.DragEvent) {
			if accepts(e.DataTransfer) {
				setDepth.Update(func(n int) int { return n + 1 })
			}
		}),
		OnDragOver(func(e tela.DragEvent) {
			if accepts(e.DataTransfer) {
				e.PreventDefault() // accept: the drop comes here
			}
		}),
		OnDragLeave(func(e tela.DragEvent) {
			if accepts(e.DataTransfer) {
				setDepth.Update(func(n int) int { return max(n-1, 0) })
			}
		}),
		OnDrop(func(e tela.DragEvent) {
			setDepth.Set(0)
			if files := e.DataTransfer.Files(); len(files) > 0 {
				add(files)
			}
		}),
	)
}

// Stage is the main area: the player card for music, the theater for a
// video. It reads Track in its body, so a new track of the other kind
// swaps one for the other.
type Stage struct{ Tr *Transport }

func (p Stage) Build() tela.Node {
	tr := p.Tr
	if tr.Current().Video {
		return Theater{Tr: tr}
	}
	return NowPlaying{Tr: tr}
}

// Header is the "Now playing" line with the button that opens files, the
// title, the artist and a problem that is not the player's (a dialog that
// cannot open), under the card's cover or the video.
type Header struct {
	Tr    *Transport
	Track *Track
}

func (p Header) Build() tela.Node {
	tr, track := p.Tr, p.Track
	return Fragment(
		Div(Class("flex items-center justify-between"),
			Div(Class("text-xs font-medium tracking-widest text-violet-300 uppercase"), Text("Now playing")),
			kit.Tooltip{
				Trigger: kit.Button{Variant: kit.Ghost, Size: kit.IconSm, Icon: icons.FolderOpen, AriaLabel: "Open files",
					OnClick: tr.Open, IconClass: "fill-none", Class: "-my-2 -mr-2 text-muted-foreground hover:text-foreground"},
				Text: "Open files",
			},
		),
		H2(Class("truncate text-2xl font-semibold tracking-tight"), Text(track.Title)),
		P(Class("truncate text-sm text-muted-foreground"), Text(track.Artist)),
		If(tr.Notice.Get() != "", P(Role("alert"), Class("line-clamp-2 text-xs break-words text-destructive"), Text(tr.Notice.Get()))),
	)
}
