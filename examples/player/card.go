package main

import (
	"fmt"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/examples/player/icons"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
)

// NowPlaying is the player card: cover, title, progress and controls. It
// reads Track in its body, so a new track rebuilds it; the progress bar
// below it does not. *Transport is a pointer, comparable and stable, so
// the components that show or drive the player take it as a field and are
// skipped when nothing they read changed.
type NowPlaying struct{ Tr *Transport }

func (p NowPlaying) Build() tela.Node {
	tr := p.Tr
	track := tr.Current()
	var problem string
	if err := tr.Player.Err.Get(); err != nil {
		problem = "This file does not play: " + err.Error()
	}
	return kit.Card{
		Class: "w-[380px] shrink-0 max-sm:w-full gap-5 rounded-3xl bg-card/80 py-6 shadow-2xl",
		Children: Div(Class("flex flex-col gap-5"),
			Cover{Track: track, Class: "mx-auto size-[clamp(96px,calc(100vh-356px),332px)] rounded-2xl max-sm:size-auto max-sm:w-full shadow-lg"},
			Div(Class("flex flex-col gap-1"),
				Header{Tr: tr, Track: track},
				If(problem != "", P(Role("alert"), Class("line-clamp-2 text-xs break-words text-destructive"), Text(problem))),
			),
			SeekBar{Tr: tr},
			Controls{Tr: tr},
			VolumeRow{Tr: tr},
		),
	}
}

// SeekBar is the seek bar with the elapsed and total time: a kit.Slider whose
// ValueSource is the player's CurrentTime. The knob and the range read it in
// paint-phase closures, so a tick of the sound repaints them and nothing builds
// nor lays out; dragging stores each position in it through OnValueChange,
// which costs a repaint too. The elapsed time is a TextFn of CurrentTime: it
// builds nothing, and its small paragraph is laid out when the text changes.
//
// The component builds when the track or its duration changes (the slider's
// maximum) and once a second while it plays, on Beat, so that aria-valuenow
// follows the music; a drag does not move Beat.
type SeekBar struct{ Tr *Transport }

func (p SeekBar) Build() tela.Node {
	tr := p.Tr
	tr.Beat.Get() // subscribe: see the type's comment
	total := tr.Player.Duration.Get()
	if total == 0 { // not known yet
		total = tr.Current().Length
	}

	return Div(Class("flex flex-col gap-2"),
		kit.Slider{
			AriaLabel: "Seek", ValueSource: tr.Player.CurrentTime, Max: total, Step: 1,
			OnValueChange: tr.SeekMusic,
			FormatValue:   func(v float64) string { return clock(int(v)) },
			// The root is the target of the press: taller than the 6 px
			// track, so it is easy to hit.
			Class: "h-4 cursor-pointer",
			Props: TestID("seek"),
		},
		Div(Class("flex justify-between text-xs text-muted-foreground tabular-nums"),
			Span(TextFn(func() string { return clock(int(tr.Player.CurrentTime.Get())) })),
			Span(Text(clock(int(total)))),
		),
		// The beat of the seconds, while it plays: a paused player has no timer.
		If(!tr.Player.Paused.Get(), Pulse{Tr: tr}),
	)
}

// Pulse counts the seconds of sound that are heard while it is mounted. It
// draws nothing.
type Pulse struct{ Tr *Transport }

func (p Pulse) Build() tela.Node {
	tela.UseInterval(time.Second, p.Tr.CountSecond)
	return nil
}

// clock formats seconds as m:ss.
func clock(s int) string { return fmt.Sprintf("%d:%02d", s/60, s%60) }

// Controls are the previous, play/pause and next buttons, each a
// kit.Button with an icon and a tooltip. It reads Playing, so a toggle
// rebuilds only the controls.
type Controls struct{ Tr *Transport }

func (p Controls) Build() tela.Node {
	tr := p.Tr
	playing := !tr.Player.Paused.Get()
	toggle, toggleIcon := "Pause", icons.Pause
	if !playing {
		toggle, toggleIcon = "Play", icons.Play
	}
	return Div(Class("flex items-center justify-center gap-6"),
		kit.Tooltip{
			Trigger: kit.Button{Variant: kit.Ghost, Size: transport, Icon: icons.SkipBack, AriaLabel: "Previous track",
				OnClick: tr.Prev, Class: "text-muted-foreground hover:text-foreground"},
			Text: "Previous",
		},
		kit.Tooltip{
			Trigger: kit.Button{Size: play, Icon: toggleIcon, AriaLabel: toggle, OnClick: tr.Toggle,
				Class: "shadow-lg hover:scale-105 active:scale-95"},
			Text: toggle,
		},
		kit.Tooltip{
			Trigger: kit.Button{Variant: kit.Ghost, Size: transport, Icon: icons.SkipForward, AriaLabel: "Next track",
				OnClick: tr.Next, Class: "text-muted-foreground hover:text-foreground"},
			Text: "Next",
		},
	)
}

// VolumeRow is a mute kit.Toggle and a volume kit.Slider: the player's
// volume, in percent, and its Muted.
type VolumeRow struct{ Tr *Transport }

func (p VolumeRow) Build() tela.Node {
	player := p.Tr.Player
	volume := player.Volume.Get() * 100
	muted := player.Muted.Get()
	ic := icons.Volume2
	if muted {
		ic = icons.VolumeX
	}
	return Div(Class("flex items-center gap-3"),
		kit.Toggle{
			AriaLabel: "Mute", Icon: ic, Pressed: &muted, OnPressedChange: player.SetMuted,
			Class: "shrink-0 text-muted-foreground",
		},
		kit.Slider{
			AriaLabel: "Volume", Value: &volume, OnValueChange: func(v float64) { player.SetVolume(v / 100) },
			Step: 5, Disabled: muted,
			FormatValue: func(v float64) string { return fmt.Sprintf("%.0f%%", v) },
			Class:       "h-4",
		},
	)
}
