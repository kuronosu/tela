// Command player is a music and video player built on package kit that plays
// real sound with package audio and video with package video: a card with cover art, title, artist, a seek bar
// (kit.Slider), previous/play/next buttons (kit.Button with kit.Tooltip), a mute
// kit.Toggle with a volume kit.Slider, and a queue of tracks (kit.Card, a
// kit.Button per row). It plays six short pieces of its own, in Opus, Ogg
// Vorbis, MP3 and FLAC, and the files of the user's, which join the queue from
// the "Open files" button or dropped on the window; audio.UseMediaSession puts
// it in the system's media controls and answers the media keys. A video (one
// of its own, clips/golden-hour.webm, made by gen/video.sh, and the ones of the
// user's) shows its picture in the main area, with the controls of kit.Video;
// the media session is the music's only, because it takes an *audio.Player.
//
// The progress is the audio.Player's CurrentTime, a tela.Value: the seek bar is
// a kit.Slider whose ValueSource is that Value, so every tick of the sound
// repaints its knob and range without building a single component (see
// Transport). Dragging the bar seeks the player.
//
// It starts paused, and never plays by itself. The look is kit's default style
// with the dark color scheme forced (a player is a dark app: App.ColorScheme)
// and the theme's tokens, so the colors are bg-card, text-muted-foreground and
// the like; the cover art and the violet accents are the example's own. The
// icons are Lucide's (examples/player/icons).
//
// `tela snapshot ./examples/player` renders it without a window.
package main

import (
	"github.com/kuronosu/tela"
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
	over, setOver := tela.UseState(0) // drags over the window, which enter and leave in pairs
	accepts := func(dt *tela.DataTransfer) bool { return dt.Has("Files") }
	ring := ""
	if over > 0 {
		ring = "ring-4 ring-inset ring-violet-400/50"
	}
	return Div(
		Class("flex min-h-screen items-center justify-center gap-6 overflow-hidden",
			"bg-background bg-radial-[at_25%_15%] from-violet-950/70 to-background to-70% px-6 py-3 text-foreground", ring),
		OnDragEnter(func(e tela.DragEvent) {
			if accepts(e.DataTransfer) {
				setOver.Update(func(n int) int { return n + 1 })
			}
		}),
		OnDragOver(func(e tela.DragEvent) {
			if accepts(e.DataTransfer) {
				e.PreventDefault() // accept: the drop comes here
			}
		}),
		OnDragLeave(func(e tela.DragEvent) {
			if accepts(e.DataTransfer) {
				setOver.Update(func(n int) int { return max(n-1, 0) })
			}
		}),
		OnDrop(func(e tela.DragEvent) {
			setOver.Set(0)
			if files := e.DataTransfer.Files(); len(files) > 0 {
				tr.Add(files)
			}
		}),
		Stage{Tr: tr},
		Queue{Tr: tr},
	)
}

// Previews are the screens of `tela snapshot` and `tela inspect`: the player
// fourteen seconds into the first track, paused (the example never plays by
// itself), and the same four seconds into the video.
var Previews = tela.Previews{
	"Music": {Root: Player{StartAt: 14}},
	"Video": {Root: Player{Track: 6, StartAt: 4}},
}

// Preview is the music: the screen that the tests and `tela snapshot` without
// --preview start from.
func Preview() tela.Component { return Player{StartAt: 14} }

var theme = kit.Theme()

// App is the window: kit's theme, always dark.
var App = tela.App{
	Title:       "Tela — player",
	AppID:       "dev.telaui.player",
	Width:       1280,
	Height:      800,
	Theme:       &theme,
	ColorScheme: tela.Dark,
	RootClass:   "bg-background text-foreground",
	Root:        Player{},
}

func main() { tela.Main(App) }
