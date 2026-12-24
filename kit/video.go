// Icons embedded in this file are copied unaltered from Lucide
// (https://lucide.dev, lucide-static 1.61.0), Copyright (c) 2026 Lucide Icons and
// Contributors, licensed under the ISC License (the icons derived from Feather are
// MIT, Copyright (c) 2013-present Cole Bemis).
// See THIRD_PARTY.md.

package kit

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/aria"
	"github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/i18n"
	"github.com/kuronosu/tela/internal/core"
)

// VideoStyle is the recipe of [Video]. The controls lie over the picture,
// which is dark whatever the color scheme, so their colors are white and
// black with an alpha, not tokens; change them here to give the player a
// look of your own (an accent color for the seek bar's range, say).
type VideoStyle struct {
	// Root is the player: the picture, clipped to its corners, with the
	// controls over it.
	Root string
	// Fullscreen is added to the root while the window shows the video
	// fullscreen: it covers the window.
	Fullscreen string
	// Picture is added to the picture (the h.Texture of Player.View).
	// PictureFullscreen is added instead of the ratio the video has, while
	// it is fullscreen: the picture is as large as the window, with bars.
	Picture, PictureFullscreen string
	// Surface is the layer over the picture that a press toggles playing
	// on, and a double press toggles fullscreen. IdleHidden is added to
	// the root while the controls are hidden during playback: the pointer
	// is hidden too.
	Surface, IdleHidden string
	// Center is the layer that centers the big play button, the spinner of
	// a video that waits and the picture of a failed one; the pointer goes
	// through it.
	Center string
	// PlayButton is the big play button, over the picture while the video
	// has not started, and the replay button when it ended. PlayIcon is
	// its icon's size; Filled is added to the play icon, which is drawn solid.
	PlayButton, PlayIcon string
	// Spinner is the buffering indicator.
	Spinner string
	// Bar is the control bar at the bottom: a gradient that makes the
	// controls readable over any picture, which fades away with
	// BarHidden, added to it while the controls are hidden.
	Bar, BarHidden string
	// Row is each row of the bar: the seek bar, then the buttons.
	Row string
	// Button is added to each button of the bar; Icon is its icon's size,
	// and Filled is added to the play and pause icons.
	Button, Icon, Filled string
	// Time is the elapsed and total time, in tabular numbers.
	Time string
	// Seek is the seek bar's root: its height is its target. SeekTrack,
	// SeekRange and SeekThumb are added to the slider's track, range and
	// knob (the active style's Slider is their base).
	Seek, SeekTrack, SeekRange, SeekThumb string
	// Volume is the volume slider's root (its width), VolumeTrack,
	// VolumeRange and VolumeThumb its parts.
	Volume, VolumeTrack, VolumeRange, VolumeThumb string
	// ErrorRoot is added to the root while the video does not play, so that
	// the message and the retry button fit a small picture. Error is the
	// layer over the video, with ErrorIcon, ErrorText and ErrorButton (a
	// retry) in it.
	ErrorRoot, Error, ErrorIcon, ErrorText, ErrorButton string
}

func init() {
	defaultStyle.Video = VideoStyle{
		Root:              "relative isolate block w-full overflow-hidden rounded-xl bg-black text-white outline-none",
		Fullscreen:        "fixed inset-0 z-50 flex items-center justify-center rounded-none",
		Picture:           "block w-full",
		PictureFullscreen: "size-full aspect-auto",
		Surface:           "absolute inset-0",
		IdleHidden:        "cursor-none",
		Center:            "pointer-events-none absolute inset-0 flex items-center justify-center",
		PlayButton: "pointer-events-auto size-16 rounded-full bg-black/60 text-white shadow-lg backdrop-blur-sm " +
			"hover:bg-black/75 hover:text-white focus-visible:border-white focus-visible:ring-white/60 dark:hover:bg-black/75",
		PlayIcon: "size-7",
		Spinner:  "size-10 animate-spin text-white/90 motion-reduce:animate-none",
		Bar: "absolute inset-x-0 bottom-0 flex flex-col gap-0.5 bg-linear-to-t from-black/80 via-black/40 to-transparent px-3 pt-12 pb-2 " +
			"transition-opacity duration-300 motion-reduce:transition-none",
		BarHidden: "pointer-events-none opacity-0",
		Row:       "flex items-center gap-1",
		Button: "shrink-0 text-white hover:bg-white/20 hover:text-white focus-visible:border-white focus-visible:ring-white/60 " +
			"dark:hover:bg-white/20",
		Icon:        "size-[18px]",
		Filled:      "fill-current",
		Time:        "px-2 text-sm whitespace-nowrap text-white tabular-nums",
		Seek:        "h-6 cursor-pointer",
		SeekTrack:   "bg-white/30",
		SeekRange:   "bg-white",
		SeekThumb:   "size-3.5 border-white ring-white/40",
		Volume:      "h-6 w-20 cursor-pointer",
		VolumeTrack: "bg-white/30",
		VolumeRange: "bg-white",
		VolumeThumb: "size-3.5 border-white ring-white/40",
		ErrorRoot:   "min-h-52",
		Error:       "absolute inset-0 flex flex-col items-center justify-center gap-3 bg-black/85 p-6 text-center",
		ErrorIcon:   "size-8 text-white/80",
		ErrorText:   "line-clamp-3 max-w-md text-sm break-words text-white",
		ErrorButton: "border-white/30 bg-white/10 text-white hover:bg-white/20 hover:text-white dark:bg-white/10 dark:hover:bg-white/20",
	}
}

// VideoLabels are the texts of [Video]. An empty field is the built-in label
// of the component's locale ("tela.video.play" and the others of
// [tela.Labels]): English unless the app's i18n catalogs translate them.
type VideoLabels struct {
	Play, Pause, Replay string
	Mute, Unmute        string
	// Volume names the volume slider; Seek the seek bar.
	Volume, Seek string
	// Fullscreen and ExitFullscreen name the fullscreen button.
	Fullscreen, ExitFullscreen string
	// Buffering is what assistive technologies are told while the video
	// waits for data.
	Buffering string
	// Error is said before the reason a video does not play, and Retry
	// names the button that tries again.
	Error, Retry string
	// Position is how the seek bar says where it is, as its
	// aria-valuetext; the default is "1 minute 5 seconds of 3 minutes", from
	// the labels "tela.video.position", ".hour", ".hours", ".minute",
	// ".minutes", ".second" and ".seconds" (their {n} is a number, so a
	// catalog message may choose a plural form with it).
	// total is 0 when the length is not known (a stream, or a video that is
	// not loaded yet).
	Position func(elapsed, total float64) string
}

// orDefault fills what is empty with the built-in labels of f's locale.
func (l VideoLabels) orDefault(f i18n.Formatter) VideoLabels {
	d := func(s *string, id string) {
		if *s == "" {
			*s = f.Label(id)
		}
	}
	d(&l.Play, "tela.video.play")
	d(&l.Pause, "tela.video.pause")
	d(&l.Replay, "tela.video.replay")
	d(&l.Mute, "tela.video.mute")
	d(&l.Unmute, "tela.video.unmute")
	d(&l.Volume, "tela.video.volume")
	d(&l.Seek, "tela.video.seek")
	d(&l.Fullscreen, "tela.video.fullscreen")
	d(&l.ExitFullscreen, "tela.video.exitFullscreen")
	d(&l.Buffering, "tela.video.buffering")
	d(&l.Error, "tela.video.error")
	d(&l.Retry, "tela.video.retry")
	if l.Position == nil {
		l.Position = func(elapsed, total float64) string {
			if total <= 0 || math.IsInf(total, 0) {
				return spokenTime(f, elapsed)
			}
			return f.Label("tela.video.position", "elapsed", spokenTime(f, elapsed), "total", spokenTime(f, total))
		}
	}
	return l
}

// VideoIcons are the icons of [Video]; an empty field keeps the Lucide
// icon.
type VideoIcons struct {
	Play, Pause, Replay           tela.Icon
	Volume, VolumeLow, VolumeMute tela.Icon
	Fullscreen, ExitFullscreen    tela.Icon
	Error, Spinner                tela.Icon
}

// VideoPlayer is what [Video] needs of a player: a *video.Player is one. It
// is an interface so that package kit does not import package video, which
// would link every audio and video decoder into every app that uses kit,
// whether it shows a video or not.
type VideoPlayer interface {
	// State returns the values the controls follow.
	State() VideoState
	// View shows the frames: the h.Texture of the player, with the ratio of
	// the video once it is known, and props after its own.
	View(props ...tela.Child) tela.Node
	// Play plays from where it is, or from the start after the end, and
	// tries again after an error; Toggle pauses what plays and plays what
	// is paused.
	Play()
	Toggle()
	// Seek goes to a time, in seconds from the start.
	Seek(seconds float64)
	// SetVolume sets the volume, from 0 to 1; SetMuted silences the sound
	// without changing it.
	SetVolume(v float64)
	SetMuted(muted bool)
}

// VideoState is the state of a [VideoPlayer], as Values that the player sets
// and [Video] reads. It is an alias of an unnamed struct type, which
// video.State is an alias of too: both are the same type, so that neither
// package imports the other. The fields are those of video.Player, whose
// documentation says what they mean.
type VideoState = struct {
	CurrentTime, Duration *tela.Value[float64]
	Paused, Ended         *tela.Value[bool]
	Waiting, Muted        *tela.Value[bool]
	Volume                *tela.Value[float64]
	VideoWidth            *tela.Value[int]
	Err                   *tela.Value[error]
}

// videoCtl is the player as the controls use it: its methods and its state.
type videoCtl struct {
	VideoPlayer
	VideoState
}

// Video is a video player with controls: the picture of a
// video.Player (anything that is a [VideoPlayer]), a control bar over it with play and pause, a seek bar,
// the time, the volume with a mute button and a fullscreen button, a big
// play button before it starts, a spinner while it waits for data, and a
// message with a retry button when it does not play. The application makes
// the player with video.UsePlayer (and imports the codecs it plays,
// video/codecs for the three) and gives it here; the player's own state
// drives the controls.
//
//	func Trailer() tela.Node {
//	    v := video.UsePlayer(video.Path("clips/trailer.webm"))
//	    return kit.Video{Player: v, Title: "Trailer", Class: "max-w-3xl"}
//	}
//
// The picture has the video's ratio and the width the Class gives it (w-full
// by default). The seek bar and the elapsed time follow the player's
// CurrentTime and Duration without the component being built on each tick,
// as kit.Slider's ValueSource does: only the knob, the range and the text
// repaint. Dragging the seek bar shows the dragged time and seeks when the
// pointer is released (while paused, also every one percent of the way, to
// show the frames); a key on the knob seeks at once.
//
// The control bar hides after about 2.5 seconds without the pointer moving or
// a key while the video plays (never while it is paused, the pointer is on
// the bar or a control is being pressed, or the keyboard focus is on a
// control: a shortcut's key, with the focus on the player itself, does not
// keep it), and shows again at any movement, press or key. It fades with a
// transition, which motion-reduce: turns off.
//
// The keyboard works as in the web's players, anywhere inside the player (a
// press on the picture focuses it): Space and K play and pause (Space on a button presses it, and on a
// slider's knob plays), Left and Right seek
// by 5 seconds, J and L by 10, Up and Down change the volume by 10%, M mutes,
// F toggles fullscreen, Escape leaves it, Home and End go to the start and the
// end, and 0 to 9 to that tenth of the video. A press on the picture plays
// and pauses, and a double press toggles fullscreen.
//
// Fullscreen is the window's: the button asks the OS to make the window
// fullscreen and the player covers it, whatever the Class says (it is not
// applied while fullscreen), and the keyboard focus stays in the player until
// Escape or the button leaves it. A player that goes away while it has the
// window fullscreen leaves it. The button is left out where the app has no
// window (tela snapshot), and with HideFullscreen.
//
// Every text and icon can be replaced (Labels, Icons), and the look is
// Style.Video.
type Video struct {
	// Player is the player to show and drive: the *videoCtl of
	// video.UsePlayer. Required: a nil one panics in dev mode.
	Player VideoPlayer
	// Title names the player for assistive technologies ("Video" by
	// default).
	Title string
	// HideDelay is how long the controls stay after the last movement or
	// key while the video plays: 2.5 seconds by default; a negative value
	// keeps them always.
	HideDelay time.Duration
	// HideFullscreen leaves the fullscreen button and its keys out.
	HideFullscreen bool
	// Action is more controls in the bar, before the fullscreen button.
	Action tela.Component
	// Labels and Icons replace the texts and the icons.
	Labels VideoLabels
	Icons  VideoIcons
	// Class is added after the recipe's classes to the player's root, except
	// while it is fullscreen; PictureClass to the picture, BarClass to the control bar.
	Class, PictureClass, BarClass string
	// Props are more props for the root element, PictureProps for the
	// picture: its test ID, an object-cover class, an AriaLabel that names
	// it for assistive technologies (it says nothing without one).
	Props, PictureProps tela.Child
}

// The icons Video draws, from Lucide (ISC, see THIRD_PARTY.md); each is
// replaceable with Video.Icons.
var (
	videoPlay           = tela.Icon{SVG: `<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M5 5a2 2 0 0 1 3.008-1.728l11.997 6.998a2 2 0 0 1 .003 3.458l-12 7A2 2 0 0 1 5 19z"/></svg>`}
	videoPause          = tela.Icon{SVG: `<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><rect x="14" y="3" width="5" height="18" rx="1"/><rect x="5" y="3" width="5" height="18" rx="1"/></svg>`}
	videoReplay         = tela.Icon{SVG: `<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M3 12a9 9 0 1 0 9-9 9.75 9.75 0 0 0-6.74 2.74L3 8"/><path d="M3 3v5h5"/></svg>`}
	videoVolume         = tela.Icon{SVG: `<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M11 4.702a.705.705 0 0 0-1.203-.498L6.413 7.587A1.4 1.4 0 0 1 5.416 8H3a1 1 0 0 0-1 1v6a1 1 0 0 0 1 1h2.416a1.4 1.4 0 0 1 .997.413l3.383 3.384A.705.705 0 0 0 11 19.298z"/><path d="M16 9a5 5 0 0 1 0 6"/><path d="M19.364 18.364a9 9 0 0 0 0-12.728"/></svg>`}
	videoVolumeLow      = tela.Icon{SVG: `<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M11 4.702a.705.705 0 0 0-1.203-.498L6.413 7.587A1.4 1.4 0 0 1 5.416 8H3a1 1 0 0 0-1 1v6a1 1 0 0 0 1 1h2.416a1.4 1.4 0 0 1 .997.413l3.383 3.384A.705.705 0 0 0 11 19.298z"/><path d="M16 9a5 5 0 0 1 0 6"/></svg>`}
	videoVolumeMute     = tela.Icon{SVG: `<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M11 4.702a.7.7 0 0 0-1.203-.498L6.413 7.587A1.4 1.4 0 0 1 5.416 8H3a1 1 0 0 0-1 1v6a1 1 0 0 0 1 1h2.416a1.4 1.4 0 0 1 .997.413l3.383 3.384A.7.7 0 0 0 11 19.298z"/><path d="m16.5 14.5 5-5"/><path d="m16.5 9.5 5 5"/></svg>`}
	videoFullscreen     = tela.Icon{SVG: `<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M8 3H5a2 2 0 0 0-2 2v3"/><path d="M21 8V5a2 2 0 0 0-2-2h-3"/><path d="M3 16v3a2 2 0 0 0 2 2h3"/><path d="M16 21h3a2 2 0 0 0 2-2v-3"/></svg>`}
	videoExitFullscreen = tela.Icon{SVG: `<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M8 3v3a2 2 0 0 1-2 2H3"/><path d="M21 8h-3a2 2 0 0 1-2-2V3"/><path d="M3 16h3a2 2 0 0 1 2 2v3"/><path d="M16 21v-3a2 2 0 0 1 2-2h3"/></svg>`}
	videoAlert          = tela.Icon{SVG: `<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m21.73 18-8-14a2 2 0 0 0-3.48 0l-8 14A2 2 0 0 0 4 21h16a2 2 0 0 0 1.73-3"/><path d="M12 9v4"/><path d="M12 17h.01"/></svg>`}
)

// The timing of the control bar. The player counts ticks of the frame clock,
// not wall time, so a test that advances the app's clock moves it.
const (
	videoTick      = 250 * time.Millisecond
	videoHideAfter = 2500 * time.Millisecond
	// videoNarrow is the width under which the volume slider is left out
	// and only the mute button stays.
	videoNarrow = 420
)

// videoActivity counts the ticks since the last movement or key.
type videoActivity struct{ idle int }

// Build returns the player.
func (v Video) Build() tela.Node {
	if v.Player == nil {
		if devMode() {
			panic("kit.Video: Player is nil; make one in a component with video.UsePlayer(src) and pass it: kit.Video{Player: p}")
		}
		return nil
	}
	return videoPlayer{v}
}

// videoPlayer is the player of a Video that has one: the component that
// holds its hooks.
type videoPlayer struct{ v Video }

func (vp videoPlayer) Build() tela.Node {
	v := vp.v
	s := &UseStyle().Video
	f := i18n.UseFormatter() // the labels follow the locale (ADR-251)
	lb, ic := v.Labels.orDefault(f), v.Icons
	p := &videoCtl{v.Player, v.Player.State()}
	title := v.Title
	if title == "" {
		title = f.Label("tela.video.title")
	}
	win := tela.UseWindow()
	onScreen := win.State().Fullscreen
	canFull := !v.HideFullscreen && !win.IsZero()
	asked, setAsked := tela.UseState(false) // this player asked the window for fullscreen
	full := canFull && asked && onScreen
	// While it is fullscreen the focus stays in the player: Tab wraps around
	// its controls, and nothing under it can take the focus (ADR-160).
	scope := aria.UseFocusScope(aria.FocusScopeOptions{Contain: full})
	rootRef := scope.Ref
	size := tela.UseSize(rootRef)
	// What the window has been asked, read when the player goes away.
	wants := tela.UseRef(false)
	// The OS can leave fullscreen by itself (F11, Escape): the player is then
	// not the one that asked for it any more.
	tela.UseEffect(func() func() {
		if !onScreen {
			setAsked.Set(false)
			wants.Current = false
		}
		return nil
	}, onScreen)
	// A player that goes away while it has the window fullscreen gives it back:
	// nothing else would leave it.
	tela.UseMount(func() func() {
		return func() {
			if wants.Current {
				win.SetFullscreen(false)
			}
		}
	})

	// The controls hide while it plays and nothing moves.
	shown, setShown := tela.UseState(true)
	over, setOver := tela.UseState(false)
	toggleFull := func() {
		if !canFull {
			return
		}
		setAsked.Set(!full)
		wants.Current = !full
		// The layout changes under the pointer, which gets no leave from it.
		setOver.Set(false)
		win.SetFullscreen(!full)
	}
	// The keyboard focus is on a control of the player (not on the player
	// itself, where a key shortcut leaves it) and shows: the controls stay.
	onControl, setOnControl := tela.UseState(false)
	updateFocus := func() {
		setOnControl.Set(core.FocusVisibleWithin(rootRef) && !rootRef.Focused())
	}
	pressing, setPressing := tela.UseState(false)
	act := tela.UseOnce(func() *videoActivity { return &videoActivity{} })
	scrub := tela.UseValue(-1.0) // the time of a seek bar that is dragged, -1 when it is not
	paused, ended, waiting, failure := p.Paused.Get(), p.Ended.Get(), p.Waiting.Get(), p.Err.Get()
	playing := !paused && failure == nil
	delay := v.HideDelay
	if delay == 0 {
		delay = videoHideAfter
	}
	hold := delay < 0 || !playing || over || pressing || onControl
	wake := func() {
		act.idle = 0
		setShown.Set(true)
	}
	tela.UseEffect(func() func() {
		if hold {
			wake()
		}
		return nil
	}, hold)
	visible := hold || shown

	seekBy := func(d float64) {
		total := p.Duration.Latest()
		if total <= 0 || math.IsInf(total, 1) {
			return
		}
		p.Seek(min(max(p.CurrentTime.Latest()+d, 0), total))
	}
	seekTo := func(f float64) {
		total := p.Duration.Latest()
		if total <= 0 || math.IsInf(total, 1) {
			return
		}
		p.Seek(f * total)
	}
	volumeBy := func(d float64) {
		p.SetVolume(math.Round(min(max(p.Volume.Latest()+d, 0), 1)*100) / 100)
		if d > 0 && p.Muted.Latest() {
			p.SetMuted(false)
		}
	}
	toggleMute := func() {
		if p.Muted.Latest() || p.Volume.Latest() == 0 {
			p.SetMuted(false)
			if p.Volume.Latest() == 0 {
				p.SetVolume(0.5)
			}
			return
		}
		p.SetMuted(true)
	}
	onKey := func(e tela.KeyboardEvent) {
		wake()
		updateFocus()
		if e.DefaultPrevented() || e.Ctrl || e.Alt || e.Meta {
			return
		}
		handled := true
		switch e.Key {
		case " ":
			// A control that has the focus presses itself on Space (a slider's
			// knob plays: videoSpace); the player itself plays.
			if !rootRef.Focused() {
				return
			}
			if !e.Repeat {
				p.Toggle()
			}
		case "k", "K":
			if !e.Repeat {
				p.Toggle()
			}
		case tela.KeyArrowLeft:
			seekBy(-5)
		case tela.KeyArrowRight:
			seekBy(5)
		case "j", "J":
			seekBy(-10)
		case "l", "L":
			seekBy(10)
		case tela.KeyArrowUp:
			volumeBy(0.1)
		case tela.KeyArrowDown:
			volumeBy(-0.1)
		case "m", "M":
			if !e.Repeat {
				toggleMute()
			}
		case "f", "F":
			if !canFull {
				return
			}
			if !e.Repeat {
				toggleFull()
			}
		case tela.KeyEscape:
			if !full {
				return
			}
			toggleFull()
		case tela.KeyHome:
			seekTo(0)
		case tela.KeyEnd:
			seekTo(1)
		default:
			if len(e.Key) != 1 || e.Key[0] < '0' || e.Key[0] > '9' || e.Shift {
				return
			}
			seekTo(float64(e.Key[0]-'0') / 10)
		}
		if handled {
			e.PreventDefault()
		}
	}

	// Not started: paused at its start, or ended. The time is read with Get
	// while it is paused, so that a seek by keys (or by the seek bar) shows or
	// hides the big button; while it plays it is not read, and nothing builds
	// on each tick.
	idleStart := paused && failure == nil && (ended || p.CurrentTime.Get() < 0.05)
	hasPicture := p.VideoWidth.Get() > 0
	pic := []tela.Child{cls(s.Picture, when(full, s.PictureFullscreen), when(!hasPicture, "aspect-video"), v.PictureClass)}
	pic = append(pic, v.PictureProps)

	kids := []tela.Child{
		// The app's classes size and decorate the inline player; the fullscreen
		// one covers the window whatever they say.
		cls(s.Root, when(!full, v.Class), when(full, s.Fullscreen), when(playing && !visible, s.IdleHidden), when(failure != nil, s.ErrorRoot)),
		tela.MergeProps(scope.Props, h.TabIndex(-1), h.Role("group"), h.AriaLabel(title),
			h.OnKeyDown(onKey), h.OnPointerMove(wake), h.OnPointerDown(func() { wake(); updateFocus() }),
			h.OnFocus(updateFocus), h.OnBlur(func() { setOnControl.Set(false) })),
		v.Props,
		p.View(pic...),
		h.Div(cls(s.Surface), h.OnClick(p.Toggle), h.OnDoubleClick(toggleFull)),
	}

	// The layers over the picture. Each has a place of its own in the list,
	// empty when it is not shown, so that the others are not remounted (and
	// the pointer's hover with them) when one comes or goes.
	var layer, errLayer, bar, hider tela.Child
	buffering := failure == nil && waiting && playing
	switch {
	case failure != nil:
	case buffering:
		layer = h.Div(cls(s.Center), h.Icon(iconOr(ic.Spinner, toastLoader), cls(s.Spinner), h.AriaHidden(true)))
	case idleStart:
		big, label, solid := iconOr(ic.Play, videoPlay), lb.Play, s.Filled
		if ended {
			big, label, solid = iconOr(ic.Replay, videoReplay), lb.Replay, ""
		}
		layer = h.Div(cls(s.Center),
			Button{Variant: Ghost, Icon: big, IconClass: joinClass(s.PlayIcon, solid), AriaLabel: label, Class: s.PlayButton,
				// The button goes away when it plays: the keys stay with the player.
				OnClick: func() { rootRef.Focus(); p.Play() },
				Props:   tela.MergeProps(h.AriaHidden(true), h.TabIndex(-1))})
	}
	if failure != nil {
		errLayer = videoError{p: p, err: failure, s: s, lb: lb, ic: ic}
	} else {
		bar = videoBar{
			p: p, s: s, lb: lb, ic: ic, scrub: scrub, visible: visible, playing: playing, ended: ended,
			narrow: size.Get().Width < videoNarrow && size.Get().Width > 0,
			full:   full, canFull: canFull, toggleFull: toggleFull, toggleMute: toggleMute, setOver: setOver, setPressing: setPressing,
			action: v.Action, class: v.BarClass,
		}
	}
	if playing && !hold && shown {
		hider = videoAutoHide{act: act, delay: delay, hide: func() { setShown.Set(false) }}
	}
	// What assistive technologies are told while it waits: the region is there
	// before the text, which is what a live region announces.
	status := h.Div(cls("sr-only"), h.Role("status"), h.If(buffering, h.Text(lb.Buffering)))
	kids = append(kids, status, layer, errLayer, bar, hider)
	return h.Div(kids...)
}

// videoAutoHide hides the controls after delay of ticks without activity. It
// is mounted only while the video plays and the controls are shown and free,
// so a paused player runs no timer.
type videoAutoHide struct {
	act   *videoActivity
	delay time.Duration
	hide  func()
}

func (a videoAutoHide) Build() tela.Node {
	tela.UseMount(func() func() {
		a.act.idle = 0
		return nil
	})
	tela.UseInterval(videoTick, func() {
		a.act.idle++
		if time.Duration(a.act.idle)*videoTick >= a.delay {
			a.hide()
		}
	})
	return nil
}

// videoBar holds what the control bar needs from the player.
type videoBar struct {
	p                      *videoCtl
	s                      *VideoStyle
	lb                     VideoLabels
	ic                     VideoIcons
	scrub                  *tela.Value[float64]
	visible, playing       bool
	ended, narrow          bool
	full, canFull          bool
	toggleFull, toggleMute func()
	setOver, setPressing   tela.Setter[bool]
	action                 tela.Component
	class                  string
}

func (b videoBar) Build() tela.Node {
	p, s, lb, ic := b.p, b.s, b.lb, b.ic
	// Reading Volume and Muted here builds the bar when they change; the
	// time does not, it is read in closures.
	vol, muted := p.Volume.Get(), p.Muted.Get()
	silent := muted || vol == 0
	playLabel, playIcon, solid := lb.Pause, iconOr(ic.Pause, videoPause), true
	if !b.playing {
		playLabel, playIcon = lb.Play, iconOr(ic.Play, videoPlay)
		if b.ended {
			playLabel, playIcon, solid = lb.Replay, iconOr(ic.Replay, videoReplay), false
		}
	}
	btn := func(label string, icn tela.Icon, on func(), filled bool) tela.Component {
		return Button{Variant: Ghost, Size: IconSm, Icon: icn, AriaLabel: label, OnClick: on,
			IconClass: joinClass(s.Icon, when(filled, s.Filled)), Class: s.Button}
	}
	muteIcon, muteLabel := iconOr(ic.Volume, videoVolume), lb.Mute
	switch {
	case silent:
		muteIcon, muteLabel = iconOr(ic.VolumeMute, videoVolumeMute), lb.Unmute
	case vol < 0.5:
		muteIcon = iconOr(ic.VolumeLow, videoVolumeLow)
	}
	shown := vol * 100
	if muted {
		shown = 0
	}
	row := []tela.Child{
		cls(s.Row),
		btn(playLabel, playIcon, p.Toggle, solid),
		btn(muteLabel, muteIcon, b.toggleMute, false),
	}
	if !b.narrow {
		row = append(row, Slider{
			AriaLabel: lb.Volume, Value: &shown, Step: 5, Class: s.Volume,
			TrackClass: s.VolumeTrack, RangeClass: s.VolumeRange, ThumbClass: s.VolumeThumb,
			FormatValue: func(v float64) string { return fmt.Sprintf("%.0f%%", v) },
			Props:       h.OnKeyDown(videoSpace(p)),
			OnValueChange: func(v float64) {
				p.SetVolume(v / 100)
				if v > 0 && p.Muted.Latest() {
					p.SetMuted(false)
				}
			},
		})
	}
	row = append(row, h.Span(cls(s.Time), h.TextFn(func() string { return videoClock(b.pos(), p.Duration.Get()) })),
		h.Div(cls("flex-1")))
	if b.action != nil {
		row = append(row, b.action)
	}
	if b.canFull {
		label, icn := lb.Fullscreen, iconOr(ic.Fullscreen, videoFullscreen)
		if b.full {
			label, icn = lb.ExitFullscreen, iconOr(ic.ExitFullscreen, videoExitFullscreen)
		}
		row = append(row, btn(label, icn, b.toggleFull, false))
	}
	return h.Div(cls(s.Bar, when(!b.visible, s.BarHidden), b.class), h.Dir("ltr"),
		h.OnPointerEnter(func() { b.setOver.Set(true) }), h.OnPointerLeave(func() { b.setOver.Set(false) }),
		h.OnPointerDown(func() { b.setPressing.Set(true) }),
		h.OnPointerUp(func() { b.setPressing.Set(false) }), h.OnPointerCancel(func() { b.setPressing.Set(false) }),
		videoSeek{p: p, s: s, lb: lb, scrub: b.scrub},
		h.Div(row...),
	)
}

// pos is the place the bar shows: the dragged one, or the player's.
func (b videoBar) pos() float64 { return videoPos(b.p, b.scrub) }

// videoPos reads the position to show: the seek bar's dragged time, else the
// player's CurrentTime. It subscribes what calls it in a closure.
func videoPos(p *videoCtl, scrub *tela.Value[float64]) float64 {
	if v := scrub.Get(); v >= 0 {
		return v
	}
	return p.CurrentTime.Get()
}

// videoSeek is the seek bar: a slider on the player's time. It follows
// CurrentTime in paint-phase closures, so the time going on builds nothing;
// the semantics (aria-valuenow, aria-valuetext) are read when the tree is
// built. While it is dragged it shows the dragged time (scrub) and seeks on
// release, or, if the video is paused, every 1% of the way too.
type videoSeek struct {
	p     *videoCtl
	s     *VideoStyle
	lb    VideoLabels
	scrub *tela.Value[float64]
}

func (b videoSeek) Build() tela.Node {
	st := UseStyle()
	r, s, p, lb := &st.Slider, b.s, b.p, b.lb
	total := p.Duration.Get()
	canSeek := total > 0 && !math.IsInf(total, 1) && p.Err.Get() == nil
	maxV, step := total, 1.0
	if !canSeek {
		maxV = 1
	}
	if total < 30 {
		step = 0.1
	}
	// A video whose length is not known has no place to show: the bar is at its
	// start and disabled.
	clamp := func(t float64) float64 {
		if !canSeek {
			return 0
		}
		return min(max(t, 0), maxV)
	}
	pos := func() float64 { return clamp(videoPos(p, b.scrub)) }
	posNow := func() float64 {
		if v := b.scrub.Latest(); v >= 0 {
			return clamp(v)
		}
		return clamp(p.CurrentTime.Latest())
	}
	lastSeek := tela.UseRef(-1.0)
	var res aria.SliderResult
	so := aria.SliderOptions{
		Values:     &[]float64{posNow()},
		LiveValues: func() []float64 { return []float64{posNow()} },
		OnValuesChange: func(v []float64) {
			b.scrub.Set(v[0])
			// Paused, the frames follow the knob, a seek at each 1% of the
			// way; playing, a seek restarts the sound, so it waits for the
			// release.
			if res.IsThumbDragging(0) && p.Paused.Latest() && math.Abs(v[0]-lastSeek.Current) >= maxV/100 {
				lastSeek.Current = v[0]
				p.Seek(v[0])
			}
		},
		OnChangeEnd: func(v []float64) {
			lastSeek.Current = -1
			p.Seek(v[0])
			b.scrub.Set(-1)
		},
		Min: 0, Max: maxV, Step: step, Disabled: !canSeek,
		FormatValue: func(v float64) string { return lb.Position(v, videoTotal(p.Duration.Latest())) },
		AriaLabel:   lb.Seek,
	}
	res = aria.UseSlider(so)
	track := tela.UseSize(res.TrackRef)
	pct := func(int) float64 {
		if maxV <= 0 {
			return 0
		}
		return pos() / maxV * 100
	}
	// The semantics follow the time without a build of the bar.
	live := tela.MergeProps(h.AriaValueNowFn(pos),
		h.AriaValueTextFn(func() string { return lb.Position(pos(), videoTotal(p.Duration.Get())) }))
	return h.Div(cls(r.Root, r.Orientations[Horizontal], when(!canSeek, r.Disabled), s.Seek), res.Props, res.TrackProps,
		// Space plays and pauses from the knob, as in the web's players.
		h.OnKeyDown(videoSpace(p)),
		h.Div(cls(r.Track, r.TrackOrientations[Horizontal], s.SeekTrack),
			sliderRange{pct: pct, n: 1, track: track,
				class: joinClass(r.Range, r.RangeOrientations[Horizontal], s.SeekRange)}),
		sliderThumb{res: res, pct: pct, i: 0, track: track, class: joinClass(r.Thumb, s.SeekThumb), extra: live})
}

// videoTotal is the length a label is told: 0 when it is not known (a stream,
// a video that is not loaded).
func videoTotal(d float64) float64 {
	if d > 0 && !math.IsInf(d, 0) {
		return d
	}
	return 0
}

// videoSpace is the key handler of the sliders: a slider's knob does nothing
// with Space, which plays and pauses as it does anywhere else in the player.
func videoSpace(p *videoCtl) func(tela.KeyboardEvent) {
	return func(e tela.KeyboardEvent) {
		if e.Key != " " || e.DefaultPrevented() || e.Ctrl || e.Alt || e.Meta {
			return
		}
		if !e.Repeat {
			p.Toggle()
		}
		e.PreventDefault()
	}
}

// videoError is the layer of a video that does not play: the reason, as an
// alert, and a button that tries again (Play does).
type videoError struct {
	p   *videoCtl
	err error
	s   *VideoStyle
	lb  VideoLabels
	ic  VideoIcons
}

func (e videoError) Build() tela.Node {
	s := e.s
	return h.Div(cls(s.Error), h.Role("alert"),
		h.Icon(iconOr(e.ic.Error, videoAlert), cls(s.ErrorIcon), h.AriaHidden(true)),
		h.P(cls(s.ErrorText), h.Text(e.lb.Error+": "+videoReason(e.err))),
		Button{Variant: Outline, Size: Sm, Icon: iconOr(e.ic.Replay, videoReplay), OnClick: e.p.Play, Class: s.ErrorButton,
			Children: h.Text(e.lb.Retry)})
}

// videoReason is an error as one line for the message.
func videoReason(err error) string {
	msg := strings.Join(strings.Fields(err.Error()), " ")
	if len(msg) > 240 {
		msg = msg[:240] + "..."
	}
	return msg
}

// videoClock formats elapsed seconds as m:ss, or h:mm:ss when the video
// lasts an hour or more, followed by " / " and the total when it is known.
func videoClock(elapsed, total float64) string {
	hours := total >= 3600
	known := total > 0 && !math.IsInf(total, 0)
	if !known {
		hours = elapsed >= 3600
	}
	if !known {
		return clockString(elapsed, hours)
	}
	return clockString(elapsed, hours) + " / " + clockString(total, hours)
}

func clockString(sec float64, hours bool) string {
	if math.IsNaN(sec) || sec < 0 {
		sec = 0
	}
	n := int(sec)
	if hours {
		return fmt.Sprintf("%d:%02d:%02d", n/3600, n/60%60, n%60)
	}
	return fmt.Sprintf("%d:%02d", n/60, n%60)
}

// spokenTime says seconds as people do, in f's locale: "1 minute 5 seconds".
func spokenTime(f i18n.Formatter, sec float64) string {
	if math.IsNaN(sec) || sec < 0 {
		sec = 0
	}
	n := int(sec)
	var parts []string
	unit := func(v int, id string) {
		if v != 1 {
			id += "s"
		}
		parts = append(parts, f.Label(id, "n", v))
	}
	for _, u := range []struct {
		v  int
		id string
	}{{n / 3600, "tela.video.hour"}, {n / 60 % 60, "tela.video.minute"}, {n % 60, "tela.video.second"}} {
		if u.v != 0 {
			unit(u.v, u.id)
		}
	}
	if len(parts) == 0 {
		unit(0, "tela.video.second")
	}
	return strings.Join(parts, " ")
}
