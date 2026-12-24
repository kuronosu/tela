package main

import (
	"fmt"
	"math"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
	"github.com/kuronosu/tela/video"
	_ "github.com/kuronosu/tela/video/codecs" // VP9, which assets/clip.webm is
)

// The page of Video. The clip is assets/clip.webm, made for this page with
// ffmpeg from a synthetic source (moving gradients and a sine tone), no
// third-party footage: 320x180, 24 frames a second, 8 seconds, VP9 and Opus,
// 40 KB.
//
//	ffmpeg -f lavfi -i "gradients=s=320x180:r=24:d=8:speed=0.03:n=4:c0=0x4f46e5:c1=0xdb2777:c2=0x0ea5e9:c3=0x10b981:seed=7,format=yuv420p" \
//	  -f lavfi -i "sine=f=220:d=8,volume=0.15" -c:v libvpx-vp9 -crf 40 -b:v 0 -g 48 -row-mt 1 \
//	  -c:a libopus -b:a 24k -shortest -map_metadata -1 -fflags +bitexact assets/clip.webm
//
// Every player starts paused: the gallery makes no sound by itself, and an
// idle page runs nothing.

// GalleryVideo is a kit.Video over a player of one of the page's files, with
// the labels of the window's language.
type GalleryVideo struct {
	Src, Title, Class string
	Loop              bool
}

func (g GalleryVideo) Build() tela.Node {
	tr := useTr()
	p := video.UsePlayer(video.FS(assets, g.Src), video.InitialVolume(0.5), video.Loop(g.Loop))
	return kit.Video{
		Player: p, Title: g.Title, Class: g.Class,
		Labels: kit.VideoLabels{
			Play: tr("video.play", "Play"), Pause: tr("video.pause", "Pause"), Replay: tr("video.replay", "Replay"),
			Mute: tr("video.mute", "Mute"), Unmute: tr("video.unmute", "Unmute"), Volume: tr("video.volume", "Volume"),
			Seek: tr("video.seek", "Seek"), Fullscreen: tr("video.fullscreen", "Enter fullscreen"),
			ExitFullscreen: tr("video.exitFullscreen", "Exit fullscreen"), Buffering: tr("video.buffering", "Buffering"),
			Error: tr("video.error", "This video does not play"), Retry: tr("video.retry", "Try again"),
			Position: func(elapsed, total float64) string {
				if total <= 0 { // the length is not known: a stream
					return gallerySeconds(elapsed)
				}
				return tr("video.position", "{elapsed} of {total}", "elapsed", gallerySeconds(elapsed), "total", gallerySeconds(total))
			},
		},
	}
}

// gallerySeconds is seconds as m:ss; a time that is not a number, not finite
// or negative is 0:00.
func gallerySeconds(s float64) string {
	if math.IsNaN(s) || math.IsInf(s, 0) || s < 0 {
		s = 0
	}
	return fmt.Sprintf("%d:%02d", int(s)/60, int(s)%60)
}

func videoPage() tela.Node {
	tr := useTr()
	// The keys are as the web's players have them; their names are those of
	// the keyboard of the window's language.
	shortcut := func(keys, does string) tela.Node {
		return Div(Class("flex items-baseline justify-between gap-6 border-b border-border py-1.5 text-sm last:border-b-0"),
			Span(Class("font-mono text-xs"), Text(keys)), Span(Class("text-muted-foreground"), Text(does)))
	}
	keys := Div(Class("flex w-full max-w-sm flex-col"),
		shortcut(tr("video.keysPlay", "Space, K"), tr("video.keyPlay", "Play and pause")),
		shortcut(tr("video.keysSeek", "Left, Right"), tr("video.keySeek", "Seek 5 seconds back or forward")),
		shortcut("J, L", tr("video.keySeekMore", "Seek 10 seconds back or forward")),
		shortcut(tr("video.keysVolume", "Up, Down"), tr("video.keyVolume", "Volume")),
		shortcut("M", tr("video.keyMute", "Mute")),
		shortcut(tr("video.keysFullscreen", "F, Escape"), tr("video.keyFullscreen", "Fullscreen")),
		shortcut(tr("video.keysEnds", "Home, End"), tr("video.keyEnds", "Start and end")),
		shortcut("0 - 9", tr("video.keyTenths", "Jump to that tenth of the video")))
	return grid(
		demo(tr("video.aPlayerDemo", "A player"), tr("video.aPlayerNote", "The picture, a control bar that hides while the video plays and nobody moves, a seek bar, the time, the volume and fullscreen. The seek bar and the time follow the player without building a component on each tick; dragging the knob shows the dragged time and seeks on release."), col,
			GalleryVideo{Src: "assets/clip.webm", Title: tr("video.title", "Moving gradients"), Class: "w-full max-w-xl", Loop: true}),
		demo(tr("video.aNarrowPlayerDemo", "A narrow player"), tr("video.aNarrowPlayerNote", "Under 420 px the volume slider is left out and the mute button stays."), col,
			GalleryVideo{Src: "assets/clip.webm", Title: tr("video.title", "Moving gradients"), Class: "w-72"}),
		demo(tr("video.keyboardDemo", "Keyboard"), tr("video.keyboardNote", "As the web's players: anywhere inside the player, and a press on the picture focuses it. A press on the picture plays and pauses, and a double press goes fullscreen."), col, keys),
		demo(tr("video.aVideoThatDoesNotPlayDemo", "A video that does not play"), tr("video.aVideoThatDoesNotPlayNote", "The reason and a button that tries again."), col,
			GalleryVideo{Src: "assets/missing.webm", Title: tr("video.titleMissing", "A missing file"), Class: "w-full max-w-md"}),
	)
}
