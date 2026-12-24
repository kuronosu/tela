package main

import (
	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/examples/player/icons"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
)

// Theater is a video: its picture with kit.Video's controls (the player's
// own state drives them: its seek bar and time build nothing per tick, and
// the bar hides while it plays), and under it the title, the artist and the
// button that opens files. Previous and next are in the bar, in its Action
// slot. A narrow window gives it the whole width; the queue is beside it from
// the lg breakpoint.
type Theater struct{ Tr *Transport }

func (p Theater) Build() tela.Node {
	tr := p.Tr
	track := tr.Current()
	return Div(Class("flex w-full max-w-[860px] min-w-0 flex-1 flex-col gap-4"),
		kit.Video{
			Player: tr.Video, Title: track.Title, Action: TheaterSkips{Tr: tr},
			Class:        "rounded-2xl bg-black shadow-2xl ring-1 ring-white/10",
			PictureProps: TestID("picture"),
		},
		// A video that does not play has no bar, and so no previous and
		// next buttons: they go under it.
		If(tr.Video.Err.Get() != nil, Div(Class("flex gap-2"),
			kit.Button{Variant: kit.Outline, Size: kit.Sm, Icon: icons.SkipBack, AriaLabel: "Previous track", OnClick: tr.Prev, IconClass: "fill-current",
				Text: "Previous"},
			kit.Button{Variant: kit.Outline, Size: kit.Sm, IconEnd: icons.SkipForward, AriaLabel: "Next track", OnClick: tr.Next, IconClass: "fill-current",
				Text: "Next"})),
		Div(Class("flex flex-col gap-1"), Header{Tr: tr, Track: track}),
		Learn{Tr: tr},
	)
}

// TheaterSkips are the previous and next buttons, in the bar of the video.
type TheaterSkips struct{ Tr *Transport }

func (p TheaterSkips) Build() tela.Node {
	skip := func(label string, ic tela.Icon, on func()) tela.Component {
		return kit.Button{Variant: kit.Ghost, Size: kit.IconSm, Icon: ic, AriaLabel: label, OnClick: on,
			Class:     "shrink-0 text-white hover:bg-white/20 hover:text-white focus-visible:border-white focus-visible:ring-white/60 dark:hover:bg-white/20",
			IconClass: "size-[18px] fill-current"}
	}
	return Div(Class("flex items-center"),
		skip("Previous track", icons.SkipBack, p.Tr.Prev), skip("Next track", icons.SkipForward, p.Tr.Next))
}

// Learn gives a video that was opened its length, which it learns when it
// loads: the queue shows it from then on. It draws nothing.
//
// The player still has the length of the video before when the track
// changes: its own effect, which loads the new source, runs after this one.
// So the first length is learned only once the player's has changed since the
// track did (it goes to 0 and then to the new one).
type Learn struct{ Tr *Transport }

// learnSeen is what Learn knows of the track it looks at: the length the
// player had when it first looked, and whether it has changed since.
type learnSeen struct {
	track *Track
	stale float64
	fresh bool
}

func (p Learn) Build() tela.Node {
	tr := p.Tr
	track := tr.Current()
	d := tr.Video.Duration.Get()
	seen := tela.UseRef(learnSeen{})
	tela.UseEffect(func() func() {
		if seen.Current.track != track {
			seen.Current = learnSeen{track: track, stale: d}
		}
		if d != seen.Current.stale {
			seen.Current.fresh = true
		}
		if seen.Current.fresh && track.Video && track.Length == 0 && d > 0 && d < 1e9 {
			tr.LearnLength(track, d)
		}
		return nil
	}, d, track)
	return nil
}
