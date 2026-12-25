# Recipe: audio

Questions: how to play a sound, a song with a seek bar and volume, a queue; "now playing" and the media keys; making samples (a synthesizer, a game); recording the microphone; which formats play (AAC on Windows and in a browser); devices; testing sound; what is not there.

Package `audio` follows HTML's `<audio>`. `UsePlayer` returns a `*audio.Player` whose state is `tela.Value` fields that only it sets: `CurrentTime`, `Duration`, `Paused`, `Ended`, `Waiting`, `Volume`, `Muted`, `Tags` (`Title`, `Artist`, `Album`, `Cover`), `Err`. Methods: `Play`, `Pause`, `Toggle`, `Seek(seconds)`, `SetVolume(0..1)`, `SetMuted`, `Time()`. They never wait and are safe from any goroutine. A paused player runs nothing.

```go
package main

import (
	"fmt"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/audio"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
)

func Song() tela.Node {
	p := audio.UsePlayer(audio.Path("sounds/intro.ogg"), audio.InitialVolume(0.8))
	volume := p.Volume.Get() * 100
	label := "Pause"
	if p.Paused.Get() {
		label = "Play"
	}
	return Div(Class("flex flex-col gap-2 p-4"),
		Button(OnClick(p.Toggle), Text(label)),
		kit.Slider{AriaLabel: "Seek", ValueSource: p.CurrentTime, Max: p.Duration.Get(), Step: 1, OnValueChange: p.Seek},
		Span(TextFn(func() string { return fmt.Sprintf("%.0f s", p.CurrentTime.Get()) })),
		kit.Slider{AriaLabel: "Volume", Value: &volume, Step: 5, OnValueChange: func(v float64) { p.SetVolume(v / 100) }},
	)
}
```

**Where a Value is read is the cost.** `CurrentTime` changes about ten times a second: read it in a `TextFn`, a style function or a `kit.Slider{ValueSource: ...}`, where a tick builds nothing, and not in the build. `Paused`, `Duration`, `Tags` and `Err` change rarely: read them with `Get` in the build. In a handler use `Latest`.

**HTML's rules.** A new source loads paused unless `audio.Autoplay(true)`; the volume stays. `Play` before data plays when there is; at the end it starts over; `Seek` goes to the nearest place there is. `audio.Loop(true)`, `OnEnded(f)`, `OnError(f)`, `OutputDevice(id)`, `Name(s)` and `Latency(d)` are the other options. `Waiting`: it should play and has no data yet.

**Sources** (comparable, so a prop or a dependency): `audio.Path(name)` (a file of `tela.Assets`), `audio.FS(fsys, name)` (an `embed.FS`), `audio.File(path)` (a file of the user's, from `desktop.OpenFile`), `audio.Bytes(data)`, `audio.Stream(key, open)` (read once, no seeking), `audio.Live(key, open)` (a radio: `Pause` hangs up, `Play` connects again). The format comes from the content: **WAV, FLAC, MP3, Ogg Vorbis and Opus play; AAC/M4A only in a browser** (over plain http, files up to 11 minutes); on a desktop AAC, and WMA always, are `audio.ErrUnsupported` in `Player.Err`: convert them. `audio.Open(src)` gives the tags and the samples of a file without playing it.

**A queue, the media keys and now playing.** A queue plays in an effect, so it starts silent. Count the turns: the same song twice in a row is the same source, which neither loads again nor runs `Autoplay`. The session is one hook per player, in any component:

```go
package main

import (
	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/audio"
)

func useQueue(songs []audio.Source) (p *audio.Player, play func(song int)) {
	type turn struct{ song, n int } // n counts them, 0 before the first
	now, setNow := tela.UseState(turn{})
	play = func(song int) { setNow.Set(turn{song % len(songs), now.n + 1}) }
	p = audio.UsePlayer(songs[now.song], audio.OnEnded(func() { play(now.song + 1) }))
	tela.UseEffectDo(func() {
		if now.n > 0 {
			p.Seek(0) // the same song may be playing
			p.Play()
		}
	}, now.n)
	return p, play
}

func useSession(p *audio.Player, cover []byte, next, previous func()) {
	audio.UseMediaSession(p, audio.MediaSession{
		Title: "Midnight Drive", Artist: "Neon Harbor", // empty: the file's Tags, then the app's title
		Artwork: cover,                      // PNG or JPEG; empty: the Tags' cover
		OnNext: next, OnPrevious: previous, // nil: no such button
		// Shuffle, OnShuffle func(bool); Repeat, OnRepeat func(audio.RepeatMode): RepeatOff, RepeatOne (use audio.Loop), RepeatAll
	})
}
```

It costs nothing while the sound plays. Play, pause, stop, seeks (for a sound that ends), volume and raising the main window need no code. With several sessions, `video.UseMediaSession`'s too, the player that started last is shown.

**Samples.** `audio.OpenOutput(audio.StreamOptions{Format: audio.Format{Rate: 48000, Channels: 1}}, func(samples []float32) {...})` calls the function on its own goroutine to fill the slice (interleaved, zeroed). It must not wait, lock or allocate; tell it things with an atomic; ramp levels over milliseconds or it clicks. `Start` it, and `Close` it at the end. Open it in a `tela.UseGo` that ends on `ctx.Done()`. `audio.OpenInput` gives the microphone's samples to a function.

**Recording.** `audio.Record(ctx, w, audio.FLAC, audio.StreamOptions{})` in a `tela.UseGo` keyed on the recording state; it ends and finishes the file when `ctx` ends. `errors.Is(err, audio.ErrPermission)`: the user allows it in the system's settings (Windows: Privacy and security, Microphone). On macOS the app declares why, or the first use ends the process: `tela.App{Services: tela.Services{Microphone: "Record voice notes"}}`.

**Devices.** `audio.UseDevices()` lists speakers and microphones (`ID`, `Name`, `Input`, `Default`) and builds again when they change; `audio.Devices()` once. Without one, it is the default. `audio.ErrNoDevice`: nothing to play on.

**Testing.** Every mounted app has a fake speaker and microphone on its clock; nothing is heard outside.

```go
package main

import (
	"fmt"
	"testing"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/audio"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/telatest"
)

func TestSong(t *testing.T) {
	app := telatest.MountFunc(t, func() tela.Node {
		p := audio.UsePlayer(audio.Path("sounds/intro.ogg"))
		audio.UseMediaSession(p, audio.MediaSession{})
		return Div(Button(OnClick(p.Toggle), Text("Play")),
			TextFn(func() string { return fmt.Sprintf("%.0f s", p.CurrentTime.Get()) }))
	})
	app.Click(telatest.ByRole("button", "Play"))
	app.Advance(2 * time.Second)
	app.ExpectText("2 s")
	if s := app.Audio().Sounds(); len(s) != 1 || !s[0].Playing || s[0].Peak() == 0 {
		t.Error("the song does not play")
	}
	app.SendMediaAction("pause")
	app.ExpectIdle()
}
```

`Sounds()` (`Samples`, `Duration()`, `Peak()`), `Speak(samples)`, `Devices`, `AddDevice`, `RemoveDevice`, `SetDefaultDevice`, `DenyMicrophone(true)`, `telatest.WithAudioDevices(...)`. `app.MediaSession()` (`Title`, `Artist`, `Artwork`, `State`, `Position`, `Actions`, `Updates`), `app.SendMediaAction("toggle"|"nexttrack"|...)`, `app.SeekMedia(d)`, `app.SetMediaVolume(v)`, `app.SetMediaShuffle(true)`, `app.SetMediaRepeat("one")`, `app.Unsupported(telatest.MediaSessions)`.

**Not there:** AAC on macOS and Linux, effects, playback rate, ALSA without a server.

## Common mistakes

- **A seek bar that builds ten times a second.** Symptom: the CPU is never idle while it plays. Cause: `p.CurrentTime.Get()` is read in the build. Fix: read it in a `TextFn` and give the slider `ValueSource: p.CurrentTime`. (lint: no)
- **Setting a player's Values.** Symptom: the time or the state jumps back. Cause: `p.Paused.Set(...)` or `p.CurrentTime.Set(...)`: only the player sets them. Fix: call `p.Pause()`, `p.Seek(s)`. (lint: no)
