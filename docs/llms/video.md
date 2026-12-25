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
	_ "github.com/kuronosu/tela/video/codecs" // VP8, VP9 and AV1
)

func Trailer() tela.Node {
	v := video.UsePlayer(video.Path("clips/trailer.webm"), video.Muted(true), video.Autoplay(true))
	return Div(Class("p-4"), kit.Video{Player: v, Title: "Trailer", Class: "max-w-3xl"})
}
```

Controls of your own: read the time in `TextFn` or a slider's `ValueSource`, never `Get()` in the build (it builds ten times a second). A seek bar seeks on `OnValueCommit` (a `[]float64`), not on each `OnValueChange` (a seek restarts the sound), and its `Max` is `v.Duration.Latest()` only when that is above 0 and not `+Inf` (a stream); `kit.Video` does all this.

**Codecs are imports.** Without `video/vp8`, `video/vp9`, `video/av1` (or `video/codecs` for the three) a file of that codec sets `Err` to an error that names the import. H.264, HEVC and AAC need none: the system decodes them, on Windows (HEVC with an extension of its Store), on macOS, on Linux with the `ffmpeg` program installed (`apt install ffmpeg`) and in a browser (https or localhost). A browser decodes VP8, VP9 and AV1 too, and a web program has Tela's decoders only when built with `tela build -web -codecs` (pages over plain http). Without a decoder, `errors.Is(err, video.ErrUnsupported)`: convert your own files with `ffmpeg -i in.mp4 -c:v libvpx-vp9 -c:a libopus out.webm`. Sound: Opus and Vorbis; an AAC track without a decoder is left out with a dev warning.

**The picture.** `View` is an `h.Texture` with `object-contain` and, once known, the video's ratio (`aspect-[W/H]`), so one size (`w-full`) sizes it; give it a background. Props after it win. `v.Texture()` is the texture for an `h.Texture` of your own. Before the first frame it shows its background; mounted, it shows the first frame.

**The clock is the sound.** Each frame is shown when the speaker plays its time; late frames are dropped. Muted, the sound plays at volume 0 on the same clock. Without a sound track or a device it follows the computer's clock. `Seek` shows the exact frame, also paused, and the sound starts with it; `video.Loop(true)` has no gap.

**Rules and options** are audio's: a new source loads paused unless `Autoplay(true)`; `Muted(true)` starts muted (autoplaying videos usually are); `InitialVolume`, `OnEnded`, `OnError`, `OutputDevice`, `Name`. **Sources**: `video.Path`, `FS`, `File`, `Bytes`, `Stream(key, open)`, `Live(key, open)` (a broadcast: `Pause` closes the connection, `Play` opens another). A `Stream` plays WebM as live encoders write it, IVF, or an MP4 whose index is first; another MP4 fails with `video.ErrNotSeekable`. A stream does not seek or loop.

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

- **No codec imported.** Symptom: `Err` says "no decoder for VP9". Cause: `video` links no decoder by itself. Fix: `import _ "github.com/kuronosu/tela/video/codecs"` (or the one codec). (lint: no)
