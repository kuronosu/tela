// Package video plays video files: VP8, VP9 and AV1 in WebM,
// Matroska, MP4 and IVF, with their Opus or Vorbis sound, without cgo. On Windows,
// on macOS, on Linux with the ffmpeg program and in a browser also what the system
// decodes: H.264, HEVC and AAC.
//
// # Playing
//
// [UsePlayer] returns a player of a source, with the names and the rules of
// HTML's video element, which are those of audio.UsePlayer and two more,
// VideoWidth and VideoHeight. [Player.View] shows its frames.
//
//	func Trailer() tela.Node {
//	    v := video.UsePlayer(video.Path("clips/trailer.webm"))
//	    label := "Pause"
//	    if v.Paused.Get() {
//	        label = "Play"
//	    }
//	    return Div(Class("flex flex-col gap-2"),
//	        v.View(Class("w-full rounded-lg bg-black"), AriaLabel("Trailer")),
//	        Button(OnClick(v.Toggle), Text(label)),
//	        TextFn(func() string { return fmt.Sprintf("%.0f s", v.CurrentTime.Get()) }))
//	}
//
// The decoders are not linked unless the app imports them: video/vp8,
// video/vp9 and video/av1, or video/codecs for the three.
//
//	import _ "github.com/kuronosu/tela/video/codecs"
//
// A program for a browser leaves them out also then, unless its build asks for them
// (see below).
//
// H.264, HEVC and AAC need no import: they play with the decoders of the system, on
// Windows, on Linux, on macOS and in a browser. Windows has those of H.264, of 8
// bits, and AAC, an N edition with its Media Feature Pack, and that of HEVC with
// "HEVC Video Extensions" from the Microsoft Store. On Linux the ffmpeg program
// decodes, 4.4 or later, if it is installed: each video is a process of it, and an app
// that opens no such file runs none.
//
// A file of a codec that is not imported, or that the system does not decode, sets
// Err with an error that says what is missing and wraps [ErrUnsupported]. A sound
// that is not decoded is left out, with a dev warning, and the picture plays alone.
// Of several tracks of a kind, the default one plays, else the first.
//
// # In a browser
//
// A program for a browser decodes with the browser's own decoders, through
// WebCodecs, whatever the app imported: VP8, VP9 and AV1, and H.264
// and HEVC in MP4 and Matroska where the browser says that it has them (most
// have H.264; an open-source Chromium may not). A browser gives them only
// to a secure page, one from https or localhost: on another a video sets Err with
// the reason. AAC sound plays there too, and is left out where the browser gives no
// AudioDecoder.
//
// The imported decoders are in the program only when it is built with
//
//	tela build -web -codecs
//
// which sets the build tag telacodecs. They then play VP8, VP9 and AV1 where the
// browser does not, and take over when its decoder fails; they do not reach 1080p in
// WebAssembly. H.264 and HEVC have none.
//
// The browser's decoders take about 8 to 16 ms of the page's main thread for
// each 1080p frame when WebGPU draws the app. Without WebGPU the picture is
// converted and scaled by the CPU rasterizer, which takes about 90 ms for a
// 1080p frame: show smaller videos there.
//
// # Sources
//
// [Path], [FS], [File], [Bytes], [Stream] and [Live] are those of package audio, and
// follow its rules. The format is recognized by the content. A [Stream] plays
// what the file allows without going back (WebM as a live encoder writes it,
// IVF, an MP4 whose index comes first), and does not seek.
//
// # The clock
//
// The sound is the clock: a frame is submitted when the speaker plays its time
// ([Player.Time], which counts the device's latency), 16 ms ahead, so that the
// next frame of the window and the compositor's vsync show it on time. A frame
// that comes late is dropped, and the next one shown. A muted video plays its
// sound at volume 0, on the same clock. A video without sound, or without a
// device to play it on, plays on the computer's clock.
//
// Seek goes exactly to its time: the frame shown is the one that covers it,
// decoded from the key frame before it, also while paused, and the sound
// starts with it. A loop shows the first frame of the next time around without
// a gap: it is decoded before the end.
//
// # Media keys
//
// [UseMediaSession] shows what a player plays in the system's "now playing" and
// makes the media keys work, as audio.UseMediaSession does for a sound.
//
//	video.UseMediaSession(v, video.MediaSession{Title: "Trailer"})
//
// # What it costs
//
// A paused player runs nothing: no goroutine, no timer, no frame, but one that has
// no picture of its place yet asks for it now and then while the system has no
// decoder. One that plays decodes up to 200 ms of frames ahead (8 at most, about
// 25 MB at 1080p) on one goroutine, which the decoders of VP9 and AV1 spread over half of
// GOMAXPROCS (at most 4 and 8), so that a key frame that takes longer than an
// interval to decode does not make the next ones late; a timer submits each to
// the texture when its time comes, with no copy: the planes go to the GPU, or
// to the CPU rasterizer's conversion. A file that can seek is read twice, by
// the sound and by the picture.
//
// A 1080p VP9 video at 30 frames a second, in a 1280x720 window, takes about
// half of one core of a desktop CPU with the GPU renderer, and one and a half
// with the CPU rasterizer, which converts and scales every frame.
//
// # tela dev and tests
//
// A reload of tela dev goes on where the video was, as audio's player does.
//
// In telatest the video plays on the app's fake speaker and clock
// (App.Audio): a test advances it frame by frame, and a playing video is
// pending as telatest.PendingVideo. The headless captures show its first
// frame.
package video
