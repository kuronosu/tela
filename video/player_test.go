package video_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"io"
	"math"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/telatest"
	"github.com/kuronosu/tela/video"
	_ "github.com/kuronosu/tela/video/av1"
	_ "github.com/kuronosu/tela/video/vp9"
)

// The test files: the ramps of testdata (see sound_test.go), whose frame n is
// a gray of luma 16+10n, and a beep from 0.5 to 0.6 s and from 1.5 to 1.6 s;
// and the files of the containers' tests. The package imports the decoders of
// VP9 and AV1, not that of VP8.
const (
	webm   = "testdata/ramp-vp9-opus.webm"
	mp4    = "testdata/ramp-av1-opus.mp4"
	vorbis = "testdata/ramp-vp9-vorbis.mkv"
	aac    = "testdata/ramp-vp9-aac.mp4"
	h264   = "testdata/h264.mp4"
	silent = "../internal/video/container/ivf/testdata/av1.ivf" // AV1, 64x48, 2 s, no sound
	vp8    = "../internal/video/container/matroska/testdata/vp8.webm"
)

// lead is how early the player submits a frame, and frame the time of a frame
// of the window (60 Hz): a frame is on screen from lead before its time to a
// frame of the window after it.
const (
	lead  = 16 * time.Millisecond
	frame = 17 * time.Millisecond
	ms    = time.Millisecond
)

// clip is a mounted player.
type clip struct {
	*video.Player
	app    *telatest.App
	builds int
	ended  int
	errs   []error
	setSrc tela.Setter[video.Source]
	show   tela.Setter[bool]
}

func mount(t testing.TB, src video.Source, opts []video.PlayerOption, mount ...telatest.Option) *clip {
	t.Helper()
	c := &clip{}
	inner := func() tela.Node {
		c.builds++
		src, setSrc := tela.UseState(src)
		c.setSrc = setSrc
		c.Player = video.UsePlayer(src, append([]video.PlayerOption{
			video.OnEnded(func() { c.ended++ }),
			video.OnError(func(err error) { c.errs = append(c.errs, err) }),
		}, opts...)...)
		return Div(Class("flex flex-col items-start"),
			c.View(Class("w-[64px]"), TestID("video")),
			TextFn(func() string { return fmt.Sprintf("%.1f of %.1f", c.CurrentTime.Get(), c.Duration.Get()) }))
	}
	outer := func() tela.Node {
		show, setShow := tela.UseState(true)
		c.show = setShow
		if !show {
			return Div()
		}
		return tela.C(inner)
	}
	c.app = telatest.Mount(t, tela.C(outer), append([]telatest.Option{telatest.Size(200, 100)}, mount...)...)
	return c
}

// shown is the frame of a ramp on screen, -1 for none.
func (c *clip) shown(t testing.TB) int {
	t.Helper()
	px := c.app.PixelAt(32, 24)
	if px.G > 240 {
		return -1 // the page: no frame
	}
	if px.R != px.G || px.G != px.B {
		if d := max(px.R, px.G, px.B) - min(px.R, px.G, px.B); d > 3 {
			return -1 // not a gray of the ramp
		}
	}
	return int(math.Round(float64(px.G) * 219 / 255 / 10))
}

// expectFrame fails unless the frame on screen is that of the time t of the
// clock: from lead before it to a frame of the window after it.
func (c *clip) expectFrame(t testing.TB, when string, clock time.Duration) {
	t.Helper()
	got := c.shown(t)
	lo, hi := int((clock-frame)/(100*ms)), int((clock+lead)/(100*ms))
	if clock < frame {
		lo = 0
	}
	if got < lo || got > hi {
		t.Errorf("%s: frame %d at %v of the clock, want %d to %d", when, got, clock, lo, hi)
	}
}

// changed counts the pixels of the video that differ.
func changed(a, b *image.RGBA) int {
	n := 0
	for y := range 48 {
		for x := range 64 {
			if a.RGBAAt(x, y) != b.RGBAAt(x, y) {
				n++
			}
		}
	}
	return n
}

func file(t testing.TB, path string) video.Source {
	t.Helper()
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
	return video.File(path)
}

// onsets returns the times at which the beeps start in what a speaker heard.
func onsets(s []float32, channels int) []time.Duration {
	var at []time.Duration
	quiet := 4800
	for i := 0; i < len(s); i += channels {
		if math.Abs(float64(s[i])) > 0.1 {
			if quiet >= 4800 {
				at = append(at, time.Duration(i/channels)*time.Second/48000)
			}
			quiet = 0
			continue
		}
		quiet++
	}
	return at
}

func TestPlayInSync(t *testing.T) {
	for _, path := range []string{webm, mp4, vorbis} {
		t.Run(path, func(t *testing.T) {
			c := mount(t, file(t, path), nil)
			if got := c.shown(t); got != 0 {
				t.Errorf("mounted, it shows frame %d, want the first", got)
			}
			if w, h := c.VideoWidth.Get(), c.VideoHeight.Get(); w != 64 || h != 48 {
				t.Errorf("VideoWidth and VideoHeight %d, %d", w, h)
			}
			if d := c.Duration.Get(); d < 2 || d > 2.01 {
				t.Errorf("Duration %v", d)
			}
			if !c.Paused.Get() || c.Err.Get() != nil {
				t.Errorf("paused %v, error %v", c.Paused.Get(), c.Err.Get())
			}
			c.app.ExpectIdle()

			builds := c.builds
			c.Play()
			for c.Time() < 1900*ms {
				c.app.Advance(10 * ms)
				c.expectFrame(t, "playing", c.Time())
			}
			if p := c.app.Pending(); len(p) != 1 || p[0].Kind != telatest.PendingVideo || !strings.Contains(p[0].What, "a video of") {
				t.Errorf("Pending %v, want the video playing", p)
			}
			c.app.Advance(200 * ms)
			if !c.Ended.Get() || !c.Paused.Get() || c.ended != 1 {
				t.Errorf("at the end: ended %v, paused %v, OnEnded %d", c.Ended.Get(), c.Paused.Get(), c.ended)
			}
			if got := c.shown(t); got != 19 {
				t.Errorf("it ends on frame %d, want the last", got)
			}
			c.app.ExpectIdle()
			if c.builds != builds {
				t.Errorf("playing built the component %d times", c.builds-builds)
			}

			// The speaker heard the beeps at the times of their frames.
			sounds := c.app.Audio().Sounds()
			if len(sounds) != 1 {
				t.Fatalf("%d sounds", len(sounds))
			}
			at := onsets(sounds[0].Samples, sounds[0].Format.Channels)
			if len(at) != 2 || at[0] < 497*ms || at[0] > 503*ms || at[1] < 1497*ms || at[1] > 1503*ms {
				t.Errorf("the beeps were heard at %v, want 0.5 and 1.5 s", at)
			}
		})
	}
}

func TestPauseCostsNothing(t *testing.T) {
	c := mount(t, file(t, webm), nil)
	c.Play()
	c.app.Advance(750 * ms)
	c.Pause()
	c.app.Advance(100 * ms)
	at, frame := c.Time(), c.shown(t)
	if frame != 7 {
		t.Errorf("paused at %v on frame %d", at, frame)
	}
	c.app.ExpectIdle()
	before := c.app.TextureStats(telatest.ByTestID("video"))
	if st := c.app.Measure(func() { c.app.Advance(2 * time.Second) }); st.Frames != 0 {
		t.Errorf("%d frames while paused", st.Frames)
	}
	if got := c.app.TextureStats(telatest.ByTestID("video")); got.Submitted != before.Submitted {
		t.Errorf("%d frames submitted while paused", got.Submitted-before.Submitted)
	}
	if c.Time() != at || c.shown(t) != frame {
		t.Errorf("it moved while paused: %v, frame %d", c.Time(), c.shown(t))
	}
	c.Play()
	c.app.Advance(300 * ms)
	c.expectFrame(t, "played again", c.Time())
}

func TestSeek(t *testing.T) {
	for _, path := range []string{webm, mp4} {
		t.Run(path, func(t *testing.T) {
			c := mount(t, file(t, path), nil)
			// Paused: the frame of the time, which covers it.
			for _, s := range []struct {
				to    float64
				frame int
			}{{1.25, 12}, {0.35, 3}, {1.9, 19}, {0, 0}, {1.0, 10}, {0.99, 9}} {
				c.Seek(s.to)
				if got := c.shown(t); got != s.frame || c.CurrentTime.Get() != s.to {
					t.Errorf("paused, Seek(%v) shows frame %d at %v, want %d", s.to, got, c.CurrentTime.Get(), s.frame)
				}
				c.app.ExpectIdle()
			}
			// Playing: the frames and the sound go on from there together.
			c.Play()
			c.app.Advance(200 * ms)
			heard := len(c.app.Audio().Sounds()[0].Samples)
			c.Seek(1.45)
			c.app.Advance(10 * ms)
			c.expectFrame(t, "after a seek", c.Time())
			c.app.Advance(190 * ms)
			c.expectFrame(t, "after a seek", c.Time())
			s := c.app.Audio().Sounds()[0]
			after := onsets(s.Samples[heard:], s.Format.Channels)
			if len(after) != 1 || after[0] < 50*ms || after[0] > 65*ms {
				t.Errorf("after a seek to 1.45 s the beep was heard %v later, want 50 ms and the cut's fade", after)
			}
		})
	}
}

func TestLoop(t *testing.T) {
	c := mount(t, file(t, webm), []video.PlayerOption{video.Loop(true), video.Autoplay(true)})
	if c.Paused.Get() {
		t.Fatal("Autoplay did not play")
	}
	c.app.Advance(1900 * ms)
	wrapped := false
	for range 40 {
		c.app.Advance(10 * ms)
		now := c.Time()
		if now < time.Second {
			wrapped = true
		}
		c.expectFrame(t, "around the loop", now)
	}
	if !wrapped || c.Paused.Get() || c.Ended.Get() || c.ended != 0 {
		t.Errorf("looped %v, paused %v, ended %v (%d)", wrapped, c.Paused.Get(), c.Ended.Get(), c.ended)
	}
	c.app.Advance(2 * time.Second)
	c.expectFrame(t, "the third time", c.Time())
}

func TestMutedKeepsTheClock(t *testing.T) {
	c := mount(t, file(t, mp4), []video.PlayerOption{video.Muted(true), video.Autoplay(true)})
	if !c.Muted.Get() {
		t.Error("not muted")
	}
	c.app.Advance(1200 * ms)
	c.expectFrame(t, "muted", c.Time())
	s := c.app.Audio().Sounds()
	if len(s) != 1 || !s[0].Playing || s[0].Peak() != 0 {
		t.Errorf("muted, the sound plays silence on the speaker: %d sounds", len(s))
	}
	c.SetMuted(false)
	c.app.Advance(500 * ms)
	if s := c.app.Audio().Sounds(); s[0].Peak() < 0.3 {
		t.Errorf("unmuted, the beep has a peak of %v", s[0].Peak())
	}
}

func TestSilentVideo(t *testing.T) {
	for _, path := range []string{silent, aac} {
		t.Run(path, func(t *testing.T) {
			c := mount(t, file(t, path), nil)
			first := c.app.Screenshot()
			c.Play()
			c.app.Advance(1500 * ms)
			if c.Time() != 1500*ms {
				t.Errorf("the clock is at %v after 1.5 s", c.Time())
			}
			if path == aac {
				c.expectFrame(t, "without sound", c.Time())
			} else if changed(first, c.app.Screenshot()) < 100 {
				t.Error("the picture did not change")
			}
			if n := len(c.app.Audio().Sounds()); n != 0 {
				t.Errorf("%d sounds on the speaker", n)
			}
			if p := c.app.Pending(); len(p) != 1 || p[0].Kind != telatest.PendingVideo {
				t.Errorf("Pending %v", p)
			}
			c.app.Advance(time.Second)
			if !c.Ended.Get() || c.Err.Get() != nil {
				t.Errorf("ended %v, error %v", c.Ended.Get(), c.Err.Get())
			}
			c.app.ExpectIdle()
		})
	}
}

func TestUnsupported(t *testing.T) {
	for _, c := range []struct{ path, want string }{
		{h264, "H.264 is not supported"},
		{vp8, `import _ "github.com/kuronosu/tela/video/codecs" or build with tela build -codecs`},
	} {
		t.Run(c.path, func(t *testing.T) {
			v := mount(t, file(t, c.path), nil)
			err := v.Err.Get()
			if err == nil || !strings.Contains(err.Error(), c.want) || !strings.Contains(err.Error(), c.path) || !errors.Is(err, video.ErrUnsupported) {
				t.Errorf("Err %v, want one with %q", err, c.want)
			}
			v.Play()
			v.app.Advance(100 * ms)
			if !v.Paused.Get() || len(v.app.Audio().Sounds()) != 0 || len(v.errs) == 0 {
				t.Errorf("it plays: paused %v, %d errors", v.Paused.Get(), len(v.errs))
			}
			v.app.ExpectIdle()
		})
	}
}

func TestStream(t *testing.T) {
	open := func(path string) func(context.Context) (io.ReadCloser, error) {
		return func(context.Context) (io.ReadCloser, error) {
			f, err := os.Open(path)
			// Only a reader: a stream does not seek.
			return struct {
				io.Reader
				io.Closer
			}{f, f}, err
		}
	}
	c := mount(t, video.Stream("live", open(webm)), nil)
	if c.shown(t) != -1 && c.shown(t) != 0 {
		t.Error("a stream shows a frame before it plays")
	}
	c.Play()
	// The clock does not wait for a stream that takes its time, as this file may.
	c.app.WaitFor("it plays", func() bool { return !c.Waiting.Get() })
	c.app.Advance(600 * ms)
	c.expectFrame(t, "a stream", c.Time())
	c.Seek(0.1)
	c.app.Advance(100 * ms)
	c.expectFrame(t, "a stream does not seek", c.Time())
	if c.Time() < 650*ms {
		t.Errorf("Seek moved a stream to %v", c.Time())
	}

	m := mount(t, video.Stream("mp4", open(mp4)), nil)
	m.Play()
	m.app.WaitFor("it plays", func() bool { return !m.Waiting.Get() })
	m.app.Advance(600 * ms)
	m.expectFrame(t, "an MP4 whose index is at its end, from a stream", m.Time())
}

// TestLive turns a broadcast off and on. Each connection joins it at an hour of
// its own time, and starts at 0 for the player.
func TestLive(t *testing.T) {
	data, err := os.ReadFile(webm)
	if err != nil {
		t.Fatal(err)
	}
	// Its one Cluster, whose Timestamp (E7, 1 byte) becomes 3 600 000 ms.
	at := bytes.Index(data, []byte("\x1f\x43\xb6\x75\x65\x78\xe7\x81\x00"))
	if at < 0 {
		t.Fatal("the Cluster of the file")
	}
	data = slices.Concat(data[:at], []byte("\x1f\x43\xb6\x75\x65\x7a\xe7\x83\x36\xee\x80"), data[at+9:])
	var opened, closed atomic.Int32
	answer := make(chan struct{}, 2)
	c := mount(t, video.Live("camera", func(ctx context.Context) (io.ReadCloser, error) {
		opened.Add(1)
		<-answer
		context.AfterFunc(ctx, func() { closed.Add(1) })
		return io.NopCloser(bytes.NewReader(data)), nil
	}), nil)
	expect := func(when string, o, end int32) {
		t.Helper()
		c.app.WaitFor(when+": the end of the connection", func() bool { return closed.Load() >= end })
		if opened.Load() != o || closed.Load() != end {
			t.Errorf("%s: %d connections, %d closed; want %d and %d", when, opened.Load(), closed.Load(), o, end)
		}
	}
	answer <- struct{}{}
	c.Play()
	c.app.WaitFor("it plays", func() bool { return !c.Waiting.Get() })
	c.app.Advance(1100 * ms)
	c.expectFrame(t, "on", c.Time())
	if now := c.Time(); now < 1000*ms || now > 1200*ms || !math.IsInf(c.Duration.Get(), 1) {
		t.Errorf("on: at %v of %v", now, c.Duration.Get())
	}
	if got := onsets(c.app.Audio().Sounds()[0].Samples, 1); len(got) != 1 || got[0] < 450*ms || got[0] > 550*ms {
		t.Errorf("the beeps are heard at %v", got)
	}
	c.Pause()
	c.app.Advance(time.Second)
	expect("off", 1, 1)
	c.app.ExpectIdle()
	last := c.shown(t)
	if last < 10 {
		t.Errorf("off: frame %d", last)
	}

	c.Play()
	c.app.WaitFor("the connection", func() bool { return opened.Load() == 2 })
	c.app.Advance(500 * ms)
	if got := c.shown(t); got != last || !c.Waiting.Get() || c.VideoWidth.Get() != 64 {
		t.Errorf("while it connects: frame %d, want %d; waiting %v", got, last, c.Waiting.Get())
	}
	answer <- struct{}{}
	c.app.WaitFor("it plays again", func() bool { return !c.Waiting.Get() })
	c.app.Advance(300 * ms)
	if now := c.Time(); now < 200*ms || now > 400*ms {
		t.Errorf("on again: at %v", now)
	}
	c.expectFrame(t, "on again", c.Time())
	c.show.Set(false)
	expect("unmounted", 2, 2)
	if len(c.errs) > 0 {
		t.Error(c.errs)
	}
}

func TestNewSource(t *testing.T) {
	c := mount(t, file(t, webm), []video.PlayerOption{video.Autoplay(true)})
	c.app.Advance(500 * ms)
	c.setSrc.Set(file(t, mp4))
	c.app.Advance(0)
	if got := c.shown(t); got != 0 {
		t.Errorf("the new source shows frame %d, want its first", got)
	}
	if c.CurrentTime.Get() != 0 {
		t.Errorf("CurrentTime %v", c.CurrentTime.Get())
	}
	c.app.Advance(400 * ms)
	c.expectFrame(t, "the new source", c.Time())

	c.setSrc.Set(video.Source{})
	c.app.Advance(0)
	c.app.Pending() // the Values set from the player's goroutine
	if c.VideoWidth.Get() != 0 || c.shown(t) != -1 && c.shown(t) != 0 {
		t.Errorf("no source: width %d, frame %d", c.VideoWidth.Get(), c.shown(t))
	}
	c.app.ExpectIdle()
}

func TestView(t *testing.T) {
	c := mount(t, file(t, webm), nil)
	// w-[64px] and the ratio of the video.
	if s := c.app.TextureSize(telatest.ByTestID("video")); s.Width != 64 || s.Height != 48 {
		t.Errorf("the view is %dx%d", s.Width, s.Height)
	}
	if c.Texture() == nil || c.app.Texture(telatest.ByTestID("video")) != c.Texture() {
		t.Error("Texture is not the view's")
	}
}

func TestRenderShowsTheFirstFrame(t *testing.T) {
	img, err := telatest.Render(tela.C(func() tela.Node {
		v := video.UsePlayer(video.File(mp4))
		return Div(Class("p-2"), v.View(Class("w-[64px]")))
	}), telatest.Size(100, 80), telatest.NoDev())
	if err != nil {
		t.Fatal(err)
	}
	// Frame 0 is black, on the white page.
	if c := img.RGBAAt(8+32, 8+24); c.G > 8 {
		t.Errorf("the capture shows %v where the first frame is", c)
	}
	if c := img.RGBAAt(8+32, 8+48+4); c.G < 240 {
		t.Errorf("the capture shows %v below the frame, want the page", c)
	}
}

// The screen stays on while a video plays, but not for one that decorates.
func TestKeepsAwake(t *testing.T) {
	c := mount(t, file(t, webm), nil)
	is := func(when string, want bool) {
		t.Helper()
		if got := c.app.KeepsAwake(); got != want {
			t.Errorf("%s: KeepsAwake() = %v", when, got)
		}
	}
	is("loaded", false)
	c.Play()
	is("playing", true)
	c.Pause()
	is("paused", false)
	c.Play()
	c.app.Advance(3 * time.Second)
	is("ended", false)
	c.Play()
	is("again", true)
	c.show.Set(false)
	is("unmounted", false)

	c = mount(t, file(t, webm), []video.PlayerOption{video.Loop(true), video.Muted(true), video.Autoplay(true)})
	is("a loop without sound", false)
	c.SetMuted(false)
	is("a loop with sound", true)
}
