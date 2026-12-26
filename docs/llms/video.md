# Recipe: video

Questions: how to play a video with controls; which formats and codecs play; how frames and sound stay in sync; how to size the picture; how to test a video; H.264, HEVC and AAC (Windows, macOS, Linux with ffmpeg, browsers); the camera; what is not there (captions).

Package `video` follows HTML's `<video>`. `video.UsePlayer` returns a `*video.Player` that works as `audio.Player` does (recipe audio): the same methods, and state in `tela.Value` fields that only it sets, plus `VideoWidth` and `VideoHeight`. `View(props...)` shows the frames. A paused player runs nothing.

```go
package main

import (
	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
	"github.com/kuronosu/tela/video"
)

func Trailer() tela.Node {
	v := video.UsePlayer(video.Path("clips/trailer.webm"), video.Muted(true), video.Autoplay(true))
	return Div(Class("p-4"), kit.Video{Player: v, Title: "Trailer", Class: "max-w-3xl"})
}
```

Controls of your own: read the time in `TextFn` or a slider's `ValueSource`, never `Get()` in the build (it builds ten times a second). A seek bar seeks on `OnValueCommit` (a `[]float64`), not on each `OnValueChange` (a seek restarts the sound), and its `Max` is `v.Duration.Latest()` only when that is above 0 and not `+Inf` (a stream); `kit.Video` does all this.

**Decoders are the platform's**, with nothing to import: the browser's (https or localhost); on Linux the `ffmpeg` program; on Windows extensions of the Microsoft Store for VP9, AV1 and HEVC; on macOS no VP8, and AV1 needs hardware. Tela's VP8, VP9 and AV1 are a fallback: `tela build -codecs` (also `run`, `dev`, `package`), or on a desktop import `video/codecs`. Without a decoder, `errors.Is(err, video.ErrUnsupported)`: convert your own files with `ffmpeg -i in.mp4 -c:v libvpx-vp9 -c:a libopus out.webm`. Sound: Opus and Vorbis; an AAC track without a decoder is left out with a dev warning.

**The picture.** `View` is an `h.Texture` with `object-contain` and, once known, the video's ratio (`aspect-[W/H]`), so one size (`w-full`) sizes it; give it a background. Props after it win. `v.Texture()` is the texture for an `h.Texture` of your own. Before the first frame it shows its background; mounted, it shows the first frame.

**The clock is the sound.** Each frame is shown when the speaker plays its time; late frames are dropped. Muted, the sound plays at volume 0 on the same clock. Without a sound track or a device it follows the computer's clock. `Seek` shows the exact frame, also paused, and the sound starts with it; `video.Loop(true)` has no gap.

**Rules and options** are audio's: a new source loads paused unless `Autoplay(true)`; `Muted(true)` starts muted (autoplaying videos usually are); `InitialVolume`, `OnEnded`, `OnError`, `OutputDevice`, `Name`. **Sources**: `video.Path`, `FS`, `File`, `Bytes`, `Stream(key, open)`, `Live(key, open)` (a broadcast: `Pause` closes the connection, `Play` opens another). A `Stream` plays WebM as live encoders write it, IVF, an MP4 whose index is first, or another once it is whole (over 64 MB, `video.ErrNotSeekable`). A stream does not seek or loop.

**Media keys and now playing:** `video.UseMediaSession(v, video.MediaSession{Title: "Trailer", OnNext: next})`, as in recipe audio.

**Testing.** The video plays on the app's fake speaker and clock: advance it and read pixels.

```go
package main

import (
	"testing"
	"time"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/telatest"
	"github.com/kuronosu/tela/video"
	_ "github.com/kuronosu/tela/video/codecs" // on any machine
)

func TestTrailer(t *testing.T) {
	var v *video.Player
	app := telatest.MountFunc(t, func() tela.Node {
		v = video.UsePlayer(video.File("testdata/clip.webm"))
		return Div(v.View(Class("w-[320px]"), TestID("video")))
	})
	app.ExpectIdle() // paused: nothing runs
	v.Play()
	app.Advance(time.Second)
	if p := app.Pending(); len(p) != 1 || p[0].Kind != telatest.PendingVideo {
		t.Errorf("Pending %v", p)
	}
	if st := app.TextureStats(telatest.ByTestID("video")); st.Shown == 0 {
		t.Error("no frame was shown")
	}
}
```

**Camera** (package `camera`): on the desktop, and in browsers on a secure page; on macOS (never tried on a Mac) `tela.App` says why: `Services: tela.Services{Camera: "Scan tickets"}`. `cam := camera.UseCamera()`, `cam.View(...)`, `cam.JPEG(85)`; mount it when the user asks for it.

**Controls:** `kit.Video{Player: p}` (recipe kit): play, seek, volume, time, fullscreen, keys. **Not there:** captions, playback rate.

## Common mistakes

- **No decoder.** Symptom: `Err` says "no decoder for VP9". Cause: the platform has none, as Linux without `ffmpeg`. Fix: `tela build -codecs`, or import `video/codecs`. (lint: no)
