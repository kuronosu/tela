# Audio

[Package `audio`](https://pkg.go.dev/github.com/kuronosu/tela/audio) plays and
records sound: music and effects from files, samples that a function makes as
they are heard, and the microphone. It talks to PipeWire or PulseAudio on Linux,
WASAPI on Windows, CoreAudio on macOS and the Web Audio API in a
[browser](#in-a-browser), in Go, without cgo.

The player follows the names and the rules of HTML's `<audio>` element:

```go
func Song() tela.Node {
	p := audio.UsePlayer(audio.Path("sounds/intro.ogg"))
	label := "Pause"
	if p.Paused.Get() {
		label = "Play"
	}
	return Div(
		Button(OnClick(p.Toggle), Text(label)),
		TextFn(func() string { return fmt.Sprintf("%.0f s", p.CurrentTime.Get()) }))
}
```

[`examples/player`](https://github.com/kuronosu/tela/tree/main/examples/player)
is a music player with a queue, a seek bar, volume, the media keys and files that
the user opens or drops on the window, with the tests that go with them.

## Playing

`audio.UsePlayer(src, options...)` returns a `*audio.Player`, the same one on
every build, and closes it when the component unmounts. Its state is in
[`tela.Value`](Hooks#observable-values-usevalue) fields that only the player
sets: `CurrentTime` and `Duration` (seconds), `Paused`, `Ended`, `Waiting`
(should play and has no data yet), `Volume`, `Muted`, `Tags` and `Err`. The
methods are `Play`, `Pause`, `Toggle`, `Seek(seconds)`, `SetVolume(0..1)`,
`SetMuted(bool)` and `Time()` (exact, by the device's clock). None of them
waits, and all are safe from any goroutine.

Where you read a Value decides what it costs:

- `Paused`, `Err`, `Duration` and `Tags` change rarely: read them with `Get` in
  the build, and the component builds again when they change.
- `CurrentTime` changes about ten times a second while it plays. Read it in an
  `h.TextFn` or a style function and a tick builds nothing; read it in the
  build and the component builds ten times a second.
- In a handler read with `Latest`, which applies what is queued.

The rules are HTML's: a new `src` stops the sound and loads the other, paused
unless there is `audio.Autoplay(true)`, and the volume stays; `Play` before there
is data plays when there is; `Play` at the end starts over; `Seek` goes to the
nearest place there is; pausing, seeking and changing the volume make no noise
(a short fade avoids the click, also when the app quits). A paused player costs
nothing but its memory: no goroutine, no timer, no frame.

| Option | |
|---|---|
| `audio.Autoplay(true)` | Plays the source of this build as soon as it is loaded |
| `audio.Loop(true)` | Starts over at the end, without a gap |
| `audio.InitialVolume(v)` | The volume of a new player |
| `audio.OnEnded(f)`, `audio.OnError(f)` | Run on the UI thread |
| `audio.OutputDevice(id)` | A device of `audio.Devices`; without it, the default one, which the player follows |
| `audio.Name(s)` | Its name in the system's volume mixer |
| `audio.Latency(d)` | The time between the player and the speaker |

### A seek bar and a volume

`kit.Slider` has a `ValueSource` for exactly this: it follows a `tela.Value`,
repaints its knob and range on each tick and builds nothing.

```go
func Transport(p *audio.Player) tela.Node {
	volume := p.Volume.Get() * 100
	return Div(Class("flex flex-col gap-3"),
		kit.Slider{
			AriaLabel: "Seek", ValueSource: p.CurrentTime, Max: p.Duration.Get(), Step: 1,
			OnValueChange: p.Seek,
		},
		kit.Slider{
			AriaLabel: "Volume", Value: &volume, Step: 5,
			OnValueChange: func(v float64) { p.SetVolume(v / 100) },
		})
}
```

A text with the time reads `CurrentTime` in a `TextFn`. It is read on each tick,
and its paragraph is laid out only when the text changes, such as once a second;
the bar is only painted. When `aria-valuenow`
must follow the music for assistive technologies, the component that holds the
slider builds once a second on a counter of its own, as `examples/player` does.

### A queue, and the next song

A player that starts silent and then plays the song that the user chooses, and
the one after it, gives its player the source of the current one and calls `Play`
in an effect. Count the turns, because the same song may come twice in a row, and
the player does not load the source that it has:

```go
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
```

## Sources and formats

A source is a comparable value, so it can be a prop and a dependency; one made
again on every build from the same arguments is the same source, and the player
does not load it again.

| Source | Is |
|---|---|
| `audio.Path("sounds/intro.ogg")` | A file of the file systems registered with `tela.Assets`, as `h.SrcPath` |
| `audio.FS(fsys, name)` | A file of any `fs.FS` (an `embed.FS`, `os.DirFS`) |
| `audio.File(path)` | A file of the computer, such as one chosen with `desktop.OpenFile` |
| `audio.Bytes(data)` | An encoded sound in memory |
| `audio.Stream(key, open)` | A stream that is read once, such as a song of the network; it opens at the first `Play`, cannot seek, and has an infinite `Duration` unless the data says it. Paused, it stays open |
| `audio.Live(key, open)` | A `Stream` of what goes on without the player, such as a radio: `Pause` ends the connection, and `Play` opens another and plays what is on now, from time 0 |

The format is recognized by the content: **WAV, FLAC, MP3** (and MPEG layers I
and II), **Ogg Vorbis and Ogg Opus**. **AAC (`.m4a`, `.aac`) plays with the
system's decoder**: on Windows (an N edition needs its Media Feature Pack), on
macOS, on Linux with the [`ffmpeg` program](Video#on-linux) installed, and
[in a browser](#in-a-browser). Without a decoder, and for WMA, the error is
`audio.ErrUnsupported`. A `Stream` of an `.m4a` plays at once if its index comes
first (ffmpeg's `-movflags +faststart`), and else once it is whole, up to 64 MB. A file that
does not open or decode sets `Player.Err` and calls `OnError`; `Play` tries again.

`Player.Tags` is what the file says about itself: `Title`, `Artist`, `Album`,
`Track` and `Cover`, the encoded image of its front cover, which `h.SrcBytes`
shows. An `.m4a` gives them without the `Cover`, and an `.aac` none; nor does an
`.aac` say how much silence its encoder put before the sound, about 25 to 50 ms:
use `.m4a` for a loop. A short sound without a picture (the click of a button) is
a player too: `Seek(0)` and `Play`.

Each player is a stream of its own, so the system mixes it with the others and
with the other apps, and gives it its volume slider, named by `audio.Name`, the
title of the recording or the app's. Tela does not mix nor resample.

## Media keys and "now playing"

`audio.UseMediaSession` puts what a player plays in the system's media controls
(the shell's player widget on Linux, the volume flyout and lock screen on
Windows, the Now Playing center on macOS, the browser's own controls on a page)
and makes the keyboard's media keys work. It is the web's Media Session API:

```go
audio.UseMediaSession(p, audio.MediaSession{
	Title: "Midnight Drive", Artist: "Neon Harbor", // empty: the file's Tags, then the app's title
	Artwork:    cover,                               // PNG or JPEG; empty: the Tags' cover
	OnNext:     next,                                // nil: the button is not offered
	OnPrevious: previous,
})
```

- The session exists while the component is mounted and the player has a
  source. The system gets the state, the position and the duration **when they
  change** (a play, a pause, a seek, a loop, a new source), never per tick: it
  counts the time itself, so a session costs nothing while the sound plays.
- The actions are play, pause, stop (a pause and a seek to the start), seeking
  for a sound that has an end, next and previous when there is a function for
  them, the player's volume and raising the app's main window. `Raise` shows it
  if it is hidden, so an app in the tray comes back from the shell's widget.
- An app has one session. With several components, it is the one whose player
  started last, and it goes back to another when that is unmounted.
- A [video](Video#media-keys) has the same with `video.UseMediaSession`, and takes
  turns with the sounds. `video.MediaSession` is the same type, so an app that
  plays both, such as `examples/player`, makes one and gives it to the two hooks.
- `Shuffle` with `OnShuffle`, and `Repeat` with `OnRepeat`, put those two controls
  in the system's, but not in a browser's, which have none. They only tell and
  ask: the order of the list is the app's, and `RepeatOne` is `audio.Loop`.
- Every action runs on the UI thread. Where the system has no sessions (a Linux
  without a session bus), the hook does nothing.

```go
shuffle, setShuffle := tela.UseState(false)
repeat, setRepeat := tela.UseState(audio.RepeatOff)
p := audio.UsePlayer(src, audio.Loop(repeat == audio.RepeatOne), audio.OnEnded(next))
audio.UseMediaSession(p, audio.MediaSession{
	OnNext:  next, // by shuffle, and by repeat at the end of the list
	Shuffle: shuffle, OnShuffle: setShuffle.Set,
	Repeat:  repeat, OnRepeat: setRepeat.Set, // audio.RepeatOff, RepeatOne or RepeatAll
})
```

## Synthesizing: `OpenOutput`

For a synthesizer, a game's engine or a mixer, `audio.OpenOutput` calls a
function that fills the samples as they are heard. It opens stopped, in the
device's own format and with its lowest latency unless `StreamOptions` says
otherwise.

```go
tela.UseGo(func(ctx context.Context) {
	const rate = 48000
	var phase float64
	out, err := audio.OpenOutput(audio.StreamOptions{
		Name:   "Synthesizer",
		Format: audio.Format{Rate: rate, Channels: 1},
	}, func(samples []float32) {
		for i := range samples {
			samples[i] = float32(0.2 * math.Sin(phase))
			phase = math.Mod(phase+2*math.Pi*440/rate, 2*math.Pi)
		}
	})
	if err != nil {
		return // there is no sound in this computer
	}
	defer out.Close()
	out.Start()
	<-ctx.Done()
}, tela.Once)
```

The function runs on a goroutine of its own, many times a second, and fills the
whole slice (interleaved, at first all zero, which is silence). It must not wait
for a channel, a file or a lock, nor allocate much: a late one is heard as a gap
(`Output.Underruns` counts them). Tell it things with an atomic. Samples that
jump are heard as a click: raise and lower a sound over a few milliseconds.
`Output.Time` is the device's clock, for what must follow the sound.

## Recording: `Record` and `OpenInput`

`audio.Record(ctx, w, codec, opts)` writes what the microphone hears to a writer
as WAV or FLAC until `ctx` ends, and finishes the file. Run it in a goroutine
that ends with the state it depends on:

```go
tela.UseGo(func(ctx context.Context) {
	if !recording {
		return
	}
	f, err := os.Create(path)
	if err == nil {
		err = errors.Join(audio.Record(ctx, f, audio.FLAC, audio.StreamOptions{}), f.Close())
	}
	switch {
	case errors.Is(err, audio.ErrPermission):
		setStatus.Set("Allow the microphone in the system's settings")
	case err != nil:
		setStatus.Set(err.Error())
	default:
		setStatus.Set("Saved")
	}
}, recording, path)
```

`audio.WithTags`, as a last argument, gives the file a [title](#decoding-and-encoding).
An app that quits while it records waits for the file, up to two seconds.

`audio.OpenInput(opts, f)` gives the samples to a function, as `OpenOutput` takes
them from one (a meter, a recognizer).

The microphone is a permission:

- **macOS**: declare why in `tela.App`: `Services: tela.Services{Microphone: "Record voice notes"}`.
  Tela turns it into the `NSMicrophoneUsageDescription` and the entitlement. Without
  it the call returns `audio.ErrPermission`, and the error says what to declare.
- **Windows**: the user allows desktop apps in Settings, Privacy and security,
  Microphone. Without it the call returns `audio.ErrPermission`, and the error
  says to allow it there.
- **Linux**: a sandbox needs the permission declared in the same `Services`; a
  plain session needs none.
- **Browser**: the browser asks the user, and only on a page over https or on
  localhost. See [In a browser](#in-a-browser).

Test for `audio.ErrPermission` and `audio.ErrNoDevice` with `errors.Is` and say
what the user can do; `App.Audio().DenyMicrophone(true)` plays the refusal in a
test.

## Devices

`audio.UseDevices()` lists the speakers and microphones (`ID`, `Name`, `Input`,
`Default`, `Format`) and builds the component again when they change, so a
picker follows a headset being plugged in. `audio.Devices()` is the same list
once. A player or stream with no device follows the default one when the user
changes it, and one whose device goes away goes on in the default one; give
`OutputDevice(id)` or `StreamOptions.Device` to choose.

## In a browser

The same code plays on a page, over http too. What is different:

- **The first click.** A browser lets a page sound once the user clicked, tapped
  or pressed a key in it. A player that starts before (`audio.Autoplay(true)`)
  waits for it: `Paused` is false, `CurrentTime` stands still, and it is heard
  from its start then. It is not an error, so show a Play button rather than
  count on it.
- **Long frames.** The page has one thread. A player gives the browser half a
  second ahead, so a frame that takes less does not cut it; pausing, seeking and
  the volume are heard at once all the same. An `Output` starts with 80 ms ahead,
  and takes more each time the page was late; ask for more with
  `StreamOptions.Latency` if a gap is worse than a delay.
- **The browser's sound thread.** On a page over https or on localhost the
  samples go to an `AudioWorklet`: a change of volume is heard at once, a gap
  fades out and in rather than click, and the microphone loses nothing during a
  long frame. Its script is the file `tela.<hash>.js`, which the `tela` command
  puts beside a program with sound. Over http, in an older browser, without that
  file or under a `Content-Security-Policy` of your own that refuses it
  (`script-src 'self'` allows it), the sound plays with the other nodes of Web
  Audio, and there is nothing to handle.
- **A tab in the background** goes on playing, and goes to the next song.
- **The microphone** needs a page over https or on localhost: elsewhere browsers
  have none, and the error, an `audio.ErrNoDevice`, says so. When the user
  refuses it is `audio.ErrPermission`. `Record` and `OpenInput` wait for the
  answer: call them on a goroutine (`tela.UseGo`), never in an event handler,
  which would stop the page. Without the worklet a frame longer than some 85 ms loses
  samples, which `Input.Overruns` counts; a longer `Latency` allows longer frames.
- **Devices.** The microphones come without their names until the user allows
  one. From then on, in Chrome and the other browsers of its family,
  `UseDevices` lists the outputs too, and `OutputDevice(id)` and
  `StreamOptions.Device` play on one. Elsewhere there is the default output
  alone, and naming another is `audio.ErrNoDevice`.
- **AAC plays**, as `.m4a` and `.aac`, with the browser's decoder: all of the
  player, and `audio.Open`, work as with the other formats. On a page from https
  or localhost it is decoded as it plays, whatever its length, a network radio
  (`audio.Live`) too. Over plain http, and in a browser without `AudioDecoder`
  (Safari before 26), the file is decoded whole when it loads: up to 256 MB of
  samples, 11 minutes in stereo at 48 kHz, and no `Stream` nor `Live`. Past that, and in a
  browser without AAC, `Player.Err` says why (`audio.ErrUnsupported`).

## Decoding and encoding

`audio.Open(src)` and `audio.NewDecoder(r)` give a `*Decoder` that reads the
samples of a file (`Read` fills interleaved float32 frames, `Seek`, `Format`,
`Duration`, `Tags`) for a waveform, a conversion or a mixer. `audio.NewEncoder`
writes `audio.WAV` or `audio.FLAC`, with `audio.Bits(24)` (else 16; a WAV also
32, float) and `audio.WithTags(audio.Tags{Title: "Take 1", Cover: png})`, whose
cover a WAV leaves out: it has no place for one. Close what you open.

## Testing

Each app that `telatest` mounts has a speaker and a microphone of its own, on the
app's clock, which moves only while nothing of the sound has work to do, so what
is heard is the same on every run. A test binary never opens the machine's
devices.

```go
app := telatest.Mount(t, tela.C(Song))
app.Click(telatest.ByRole("button", "Play"))
app.Advance(2 * time.Second)
app.ExpectText("2 s")
if s := app.Audio().Sounds(); len(s) != 1 || !s[0].Playing || s[0].Peak() == 0 {
	t.Error("the song does not play")
}
```

`app.Audio().Sounds()` lists a `Sound` for each stream (`Samples`, `Duration()`,
`Peak()`). `Speak(samples)` makes the microphone hear; it waits until the app
records, and since a goroutine of the app finishes the file, wait for it with
`app.ExpectText("Saved")`. A paused player passes `app.ExpectIdle()`. Devices can
be plugged, unplugged and chosen, and the media session and media keys can be read
and pressed: see [Testing](Testing#desktop-integration-in-tests).

## Latency and cost

A player asks for a long latency, which wakes the computer less; an `Output` asks
for the lowest, which a synthesizer wants. What each system gets, and why a pause
and a seek are heard when they are, is in the
[package documentation](https://pkg.go.dev/github.com/kuronosu/tela/audio#hdr-Latency).
The connection to the sound server opens with the first sound and closes some
seconds after the last. The package and its decoders add about 1.7 MB to the
binary of an app, and an app that never imports `audio` pays nothing.

## What is not there

- **WMA**, and any other format that is not in the list above: convert them, or
  decode them with a package of your own and give an `Output` the samples.
- **Effects**: no reverb, equalizer or pitch-preserving rate (`playbackRate`);
  an `Output` can do them to its own samples.
- ALSA without a sound server and PipeWire's own protocol: PipeWire is reached
  through its PulseAudio server.

## See also

- [Video](Video): video files, whose sound plays through this package.
- [Hooks](Hooks): `UseValue`, `UseGo`.
- [Desktop Integration](Desktop-Integration): the tray, global shortcuts and
  launches that go with a player that lives in the background.
- [Testing](Testing): the helpers of sound and of media sessions.
- The API: [`audio`](https://pkg.go.dev/github.com/kuronosu/tela/audio).
