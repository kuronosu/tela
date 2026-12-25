package video_test

import (
	"errors"
	"io"
	"net/http"
	"syscall/js"
	"testing"
	"time"

	"github.com/kuronosu/tela/telatest"
	"github.com/kuronosu/tela/video"
)

// TestBrowserH264 plays H.264 with the browser's decoder. It runs in a browser,
// by TestLiveDecoder of internal/video/webcodecs.
func TestBrowserH264(t *testing.T) {
	r, err := http.Get(js.Global().Get("location").Get("origin").String() + "/h264.mp4")
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(r.Body)
	r.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	c := mount(t, video.Bytes(b), []video.PlayerOption{video.Loop(true)}, telatest.Size(200, 100))
	if err := c.Err.Get(); err != nil {
		t.Skip(err) // a Chromium without the proprietary codecs
	}
	if got := c.shown(t); got != 0 {
		t.Errorf("before Play: frame %d", got)
	}
	c.Play()
	for range 14 {
		c.app.Advance(220 * ms)           // around the loop
		if at := c.Time(); at < 1980*ms { // or the first frame may be on screen already
			c.expectFrame(t, "playing", at)
		}
	}
	c.Pause()
	for _, at := range []time.Duration{1550 * ms, 250 * ms, 1000 * ms, 1950 * ms} {
		c.Seek(at.Seconds())
		c.app.Advance(50 * ms)
		c.expectFrame(t, "a seek", at)
	}
	c.app.ExpectIdle()
}

// TestBrowserTurned plays a video to be turned with the browser's decoder, by the
// same test as TestBrowserH264.
func TestBrowserTurned(t *testing.T) {
	r, err := http.Get(js.Global().Get("location").Get("origin").String() + "/turned.mp4")
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(r.Body)
	r.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	expectTurned(t, b, 350*time.Millisecond)
}

// TestBrowserAACPlayer plays H.264 with AAC: the picture follows the sound,
// around the loop and after a seek. It runs by TestLiveAAC of
// internal/video/aac.
func TestBrowserAACPlayer(t *testing.T) {
	r, err := http.Get(js.Global().Get("location").Get("origin").String() + "/h264-aac.mp4")
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(r.Body)
	r.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	c := mount(t, video.Bytes(b), []video.PlayerOption{video.Loop(true)}, telatest.Size(200, 100))
	if !js.Global().Get("isSecureContext").Bool() {
		if err := c.Err.Get(); !errors.Is(err, video.ErrUnsupported) {
			t.Errorf("on a page that is not secure: %v", err)
		}
		return
	}
	if err := c.Err.Get(); err != nil {
		t.Fatal(err)
	}
	c.Play()
	for range 14 {
		c.app.Advance(220 * ms)
		if at := c.Time(); at < 1980*ms {
			c.expectFrame(t, "playing", at)
		}
	}
	c.Seek(0.35)
	c.app.Advance(100 * ms)
	c.expectFrame(t, "a seek", c.Time())
	c.Pause()
	c.app.Advance(50 * ms)
	c.app.ExpectIdle()
	sounds := c.app.Audio().Sounds()
	if len(sounds) != 1 || sounds[0].Format.Rate != 44100 || sounds[0].Format.Channels != 2 || sounds[0].Peak() < 0.4 {
		t.Fatalf("%d sounds", len(sounds))
	}
	// The sound is heard again where the loop starts, 2 s after the first time.
	s := sounds[0].Samples
	first := 0
	for first < len(s) && s[first] == 0 {
		first++
	}
	first += 2 * 4410 // after the fade of the start
	for i := range 4410 {
		if d := s[first+i] - s[first+2*88200+i]; d > 1e-3 || d < -1e-3 {
			t.Fatalf("sample %d is %v, and %v two seconds later", first+i, s[first+i], s[first+2*88200+i])
		}
	}
}
