# Video

[Package `video`](https://pkg.go.dev/github.com/kuronosu/tela/video) plays VP8,
VP9 and AV1 in WebM, Matroska, MP4 and IVF, with their Opus or Vorbis sound, in
Go, without cgo. It is above [`audio`](Audio), whose player plays the sound of a
video and gives the clock that its frames follow.

The player has the names and the rules of HTML's `<video>` element, which are
those of `audio.UsePlayer` with two more:

```go
import "github.com/kuronosu/tela/video"

func Trailer() tela.Node {
	v := video.UsePlayer(video.Path("clips/trailer.webm"))
	label := "Pause"
	if v.Paused.Get() {
		label = "Play"
	}
	return Div(Class("flex flex-col gap-2"),
		v.View(Class("w-full rounded-lg bg-black"), AriaLabel("Trailer")),
		Button(OnClick(v.Toggle), Text(label)),
		TextFn(func() string { return fmt.Sprintf("%.0f s", v.CurrentTime.Get()) }))
}
```

## Playing

`video.UsePlayer(src, options...)` returns a `*video.Player`, the same one on
every build, and closes it when the component unmounts. Its state is in
[`tela.Value`](Hooks#observable-values-usevalue) fields that only the player
sets: `CurrentTime` and `Duration` (seconds), `Paused`, `Ended`, `Waiting`,
`Volume`, `Muted`, `VideoWidth` and `VideoHeight` (pixels, 0 until known),
`Tags` and `Err`. The methods are `Play`, `Pause`, `Toggle`, `Seek(seconds)`,
`SetVolume(0..1)`, `SetMuted(bool)` and `Time()`. None of them waits, and all
are safe from any goroutine. Read `CurrentTime` in a `TextFn` or give it to a
`kit.Slider` as its `ValueSource`, as with [audio](Audio#a-seek-bar-and-a-volume),
so that the time going on builds nothing. [`kit.Video`](Kit#video) is the
controls over a player, with both done.

The options are `Autoplay`, `Loop`, `Muted` (it starts muted, as HTML's
attribute: a video that plays by itself usually is), `InitialVolume`,
`OnEnded`, `OnError`, `OutputDevice` and `Name`. A new source loads paused
unless `Autoplay(true)`, and shows its first frame.

The screen stays on while a video plays, where the system lets an app ask for it
([`desktop.UseKeepAwake`](Windows-and-Desktop#keeping-the-screen-on)), unless it
is muted and loops.

## The picture

`v.View(props...)` is an `h.Texture` with `object-contain` and, once the size is
known, the video's ratio (`aspect-[W/H]`): give it one size, such as `w-full`,
and a background for the bars. Its props go after these and win over them, so
`aspect-video` or `object-cover` replace them. Before the first frame it shows
its background. A video that a phone filmed upright is shown upright, and its size
is that of the turned picture. `v.Texture()` is the texture, for an `h.Texture` of your own.

## Sync

The sound is the clock. A frame is shown when the speaker plays its time
(`Time()`, which counts the latency of the device), and a frame that comes late is
dropped.

- **Muted**, the sound plays at volume 0 on the same clock.
- **Without a sound track**, or **without a device** to play it on, the video
  follows the computer's clock.
- **Seek** shows the frame that covers its time, decoded from the key frame
  before it, also while paused; the sound waits for it and starts with it.
- **Loop** has no gap: the first frames of the next time around are decoded
  before the end.

## Codecs and sources

`video` plays with the decoders of the platform, and nothing is imported:

| | VP8, VP9 and AV1 | H.264, HEVC and AAC |
|---|---|---|
| [Browser](#in-a-browser) | Its own, on https or localhost | Those it has, on https or localhost |
| Windows | With the free "VP9 Video Extensions" and "AV1 Video Extension" of the Microsoft Store, which many PCs already have | H.264 (of 8 bits) and AAC; HEVC with "HEVC Video Extensions"; an N edition needs its Media Feature Pack |
| [Linux](#on-linux) | With the `ffmpeg` program | With the `ffmpeg` program |
| macOS | VP9 on Apple silicon and many Macs with Intel; AV1 only with hardware for it (M3 or later); not VP8 | Yes |

The decoders of Windows, Linux and macOS take the usual video, of 4:2:0 in 8 or 10
bits. For another VP9 or AV1 (4:4:4, 12 bits, one without color) the program needs
[Tela's](#telas-decoders).

Without a decoder a video sets `Err`, which says what is missing
(`errors.Is(err, video.ErrUnsupported)`). Files of your own play on most machines
as VP9: `ffmpeg -i in.mp4 -c:v libvpx-vp9 -c:a libopus out.webm`.

A sound that is not decoded is left out
with a dev warning, which says why, and the picture plays alone. Of several tracks of a kind, the default one plays.
An MP4 may go on in another codec, or in the same one with other parameters: the picture
does too, and the sound if its rate and its channels are the same (else silence).

The sources are [those of audio](Audio#sources-and-formats): `video.Path`, `FS`,
`File`, `Bytes`, `Stream(key, open)` and `Live(key, open)`. A `Stream` is read once: it plays WebM as a live encoder
writes it, IVF, and an MP4 whose index comes first (ffmpeg's
`-movflags +faststart`, or a fragmented one). An MP4 with its index at its end
starts once it is whole, kept in memory; over 64 MB it fails with
`video.ErrNotSeekable`. A stream does not seek or loop. A `Live`, for a broadcast or
a camera, is a `Stream` whose connection `Pause` ends: `Play` opens another and
shows what is on now, and the last frame stays until it comes.

### Tela's decoders

Tela has decoders of VP8, VP9 and AV1 of its own, in Go, as a fallback. A program
has none unless you ask:

```bash
tela build -codecs ./cmd/app    # also tela run, tela dev and tela package
```

**Ask for them when the app must play VP8, VP9 or AV1 on a Linux without `ffmpeg`
or a Windows without the extensions.** The same goes for a Mac without the decoder
and a page over plain http. They come behind the platform's, which still play
first, and take over when those fail. Nothing changes in the app's code. `-codecs`
sets the build tag `telacodecs`, which `go build` takes too.

On a desktop, importing `video/codecs` does the same, and `video/vp8`, `video/vp9`
or `video/av1` adds one alone. A program for a browser has them only with the flag.
What each adds to the binary, and how fast it decodes, is in
[their documentation](https://pkg.go.dev/github.com/kuronosu/tela/video/codecs).
H.264, HEVC and AAC have none.

## Media keys

`video.UseMediaSession` puts the video in the system's media controls and makes
the media keys work, with the rules of
[`audio.UseMediaSession`](Audio#media-keys-and-now-playing):

```go
v := video.UsePlayer(video.File(p.Path))
video.UseMediaSession(v, video.MediaSession{Title: p.Title, OnNext: p.Next})
```

## On Linux

Linux has no decoder of its own for these codecs, so the `ffmpeg` program
decodes them, 4.4 or later, if it is installed: `apt install ffmpeg`,
`pacman -S ffmpeg`, and on Fedora the one of RPM Fusion for HEVC. A deb of
[`tela package`](CLI#deb) recommends it, so `apt` installs both. Your program stays
static, and one that opens no such file runs nothing.

- **Without it** `Err` says that it has to be installed. An app in a Flatpak or a Snap
  does not see the one of the system.
- **A video is a process**, and its AAC sound another. They read and write pipes and get
  no file name and no network. They wait while the video is paused, and end with the
  player or the app. If one crashes the video goes on with another.
- **The first picture** of a file takes about 0.1 s at 1080p and 0.2 s at 4K. A seek
  takes some 20 ms and up to 0.1 s, in the same process, but one of H.264 to a key frame
  of an open group of pictures starts another.
- **It is fast enough for 4K**: some 350 pictures a second of H.264 at 1080p and 100 at
  4K, on four cores of an i5-10400. `ffmpeg` takes 110 MB for a video of 1080p, and 280 MB
  for one of 4K (460 MB in HEVC of 10 bits).

## In a browser

An app built for the web decodes with the browser's own decoders, through
WebCodecs, whatever it imported: VP8, VP9 and AV1, and H.264 and HEVC in MP4 and
Matroska where the browser says that it has them (most have H.264; HEVC depends
on the computer). The AAC sound of those files plays the same way, in step with
the picture. Nothing changes in the app's code.

- **Serve the page over https, or from localhost.** A browser gives its decoders
  only to a secure page. On another a video sets `Err` to an error that says why.
- **[Tela's decoders](#telas-decoders) are in the program only with**
  `tela build -web -codecs`, though the app imports them. They add about 0.5 MB
  compressed, play VP8, VP9 and AV1 on a page over plain http and in a browser
  without WebCodecs, too slowly for 1080p, and take over when the browser's fail.
  H.264 and HEVC have nothing behind them.
- **AAC has nothing behind it**: on a page over plain http, or in a browser
  without it (Safari before 26 has no `AudioDecoder`), the picture plays without
  sound and a dev warning says why. Opus and Vorbis always play.
- **Firefox on Linux** gives its decoders' frames converted to RGB. They look the
  same, and take more memory and longer to copy.

A 1080p video at 30 frames a second shows every frame and takes the page's
thread 8 to 16 ms for each, with WebGPU. Without it the CPU rasterizer converts
each frame, which takes about 90 ms at 1080p: use a smaller video.

## Cost

A paused player runs nothing: no goroutine, no timer, no frame. One that plays
keeps a few decoded frames ahead (about 25 MB at 1080p). A 1080p VP9 video at 30
frames a second, in a 1280x720 window, with Tela's decoder, takes about half of one
core of an i5-10400 with the GPU renderer, and one and a half with the CPU
rasterizer.

## Testing

A video plays on the fake speaker and clock of the app that
[`telatest`](Testing) mounts, so its frames are the same on every run: advance
the clock, and read the pixels or the texture's counters.

```go
var v *video.Player
app := telatest.MountFunc(t, func() tela.Node {
	v = video.UsePlayer(video.File("testdata/clip.webm"))
	return Div(v.View(Class("w-[320px]"), TestID("video")))
})
app.ExpectIdle() // paused: nothing runs
v.Play()
app.Advance(time.Second)
if st := app.TextureStats(telatest.ByTestID("video")); st.Shown == 0 {
	t.Error("no frame was shown")
}
```

A video that plays is pending as `telatest.PendingVideo`. Its sound is in
`app.Audio().Sounds()`; a video without sound opens none. The headless captures
(`tela snapshot`, `telatest.Render`) show its first frame. An app that imports
`video/codecs` decodes with Tela's decoders in a test and in a capture, whatever the
computer has; import it in the test alone if the app does not.

## What is not there

- **Captions, playback rate, picture-in-picture.**

## See also

- [Audio](Audio): the player whose rules this one follows.
- [Canvas](Canvas): `Texture` and what it shows.
- The API: [`video`](https://pkg.go.dev/github.com/kuronosu/tela/video).
