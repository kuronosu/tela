// Command player is a music and video player built on package kit that plays
// real sound with package audio and video with package video: a card with cover
// art, title, artist, a seek bar (kit.Slider), previous/play/next buttons
// (kit.Button with kit.Tooltip), a mute kit.Toggle with a volume kit.Slider,
// and a queue of tracks (kit.Card, a kit.Button per row). It plays six short pieces of its own, in Opus, Ogg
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
// Where things are:
//
//   - The state, and what can be done with it: transport.go. A track of the
//     queue, and how a file becomes one: track.go.
//   - The views, which read the state and call it: player.go (the window and
//     what music and video share), card.go (the music), video.go and queue.go.
//     The cover art: cover.go. The kit style: theme.go.
//
// `tela snapshot ./examples/player` renders it without a window.
package main

import "github.com/kuronosu/tela"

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
