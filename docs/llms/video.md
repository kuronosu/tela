# Recipe: video

Questions: how to play a video with controls; which formats and codecs play; how frames and sound stay in sync; how to size the picture; how to test a video; what is not there (H.264, captions).

Package `video` follows HTML's `<video>` and has the names of `audio.UsePlayer`. `UsePlayer` returns a `*video.Player` whose state is `tela.Value` fields that only it sets: `CurrentTime`, `Duration`, `Paused`, `Ended`, `Waiting`, `Volume`, `Muted`, `VideoWidth`, `VideoHeight`, `Tags`, `Err`. The methods are `Play`, `Pause`, `Toggle`, `Seek(seconds)`, `SetVolume(0..1)`, `SetMuted`, `Time()`. They never wait and are safe from any goroutine. `View(props...)` shows the frames. A paused player runs nothing.

```go
package main

import (
	"fmt"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
	"github.com/kuronosu/tela/video"
	_ "github.com/kuronosu/tela/video/codecs" // VP8, VP9 and AV1
)

func Trailer() tela.Node {
	v := video.UsePlayer(video.Path("clips/trailer.webm"), video.Muted(true), video.Autoplay(true))
	label := "Pause"
	if v.Paused.Get() {
		label = "Play"
	}
	return Div(Class("flex flex-col gap-2 p-4"),
		v.View(Class("w-full rounded-lg bg-black"), AriaLabel("Trailer")),
		Div(Class("flex items-center gap-2"),
			Button(OnClick(v.Toggle), Text(label)),
			kit.Slider{AriaLabel: "Seek", ValueSource: v.CurrentTime, Max: v.Duration.Get(), Step: 1, OnValueChange: v.Seek},
			Span(TextFn(func() string { return fmt.Sprintf("%.0f s", v.CurrentTime.Get()) }))),
	)
}
```

**Codecs are imports.** Without `video/vp8`, `video/vp9`, `video/av1` (or `video/codecs` for the three) a file of that codec sets `Err` to an error that names the import. H.264 and HEVC do not play: `errors.Is(err, video.ErrUnsupported)`; convert with `ffmpeg -i in.mp4 -c:v libvpx-vp9 -c:a libopus out.webm`. Sound: Opus and Vorbis; an AAC track is left out with a dev warning and the picture plays alone.

**The picture.** `View` is an `h.Texture` with `object-contain` and, once known, the video's ratio (`aspect-[W/H]`), so one size (`w-full`) sizes it; give it a background. Props after it win. `v.Texture()` is the texture for an `h.Texture` of your own. Before the first frame it shows its background; mounted, it shows the first frame.

**The clock is the sound.** Each frame is shown when the speaker plays its time; late frames are dropped. Muted, the sound plays at volume 0 on the same clock. Without a sound track or a device it follows the computer's clock. `Seek` shows the exact frame, also paused, and the sound starts with it; `video.Loop(true)` has no gap.

**Rules and options** are audio's: a new source loads paused unless `Autoplay(true)`; `Muted(true)` starts muted (autoplaying videos usually are); `InitialVolume`, `OnEnded`, `OnError`, `OutputDevice`, `Name`. **Sources**: `video.Path`, `FS`, `File`, `Bytes`, `Stream(key, open)`. A `Stream` plays WebM as live encoders write it, IVF, or an MP4 whose index is first; another MP4 fails with `video.ErrNotSeekable`. A stream does not seek or loop.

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

**Controls:** `kit.Video{Player: p}` (recipe kit): play, seek, volume, time, fullscreen, keys. **Not there:** H.264, HEVC, AAC, captions, playback rate, media keys for a video (`audio.UseMediaSession` takes an `audio.Player`).

## Common mistakes

- **No codec imported.** Symptom: `Err` says "no decoder for VP9". Cause: `video` links no decoder by itself. Fix: `import _ "github.com/kuronosu/tela/video/codecs"` (or the one codec). (lint: no)
- **A seek bar that builds ten times a second.** Symptom: the CPU is never idle while it plays. Cause: `v.CurrentTime.Get()` is read in the build. Fix: read it in a `TextFn` and give the slider `ValueSource: v.CurrentTime`. (lint: no)
