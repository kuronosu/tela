package video_test

import (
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
