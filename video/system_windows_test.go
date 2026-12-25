package video_test

import (
	"errors"
	"testing"

	sound "github.com/kuronosu/tela/internal/video/aac"
	"github.com/kuronosu/tela/internal/video/media"
	"github.com/kuronosu/tela/internal/video/mediafoundation"
	"github.com/kuronosu/tela/telatest"
	"github.com/kuronosu/tela/video"
)

const h264aac = "../internal/video/aac/testdata/h264-aac.mp4"

// withSystem gives the test the decoders of Windows, if it has them.
func withSystem(t *testing.T) {
	media.SetPlatform(mediafoundation.Video())
	sound.SetSystem(mediafoundation.Sound)
	t.Cleanup(func() {
		media.SetPlatform(nil)
		sound.SetSystem(nil)
	})
	c, err := mediafoundation.Sound(sound.Params{Config: []byte{0x11, 0x90}, Object: 2, Rate: 48000, Channels: 2})
	if errors.Is(err, media.ErrUnsupported) {
		t.Skip(err) // an N edition, or a server
	} else if err != nil {
		t.Fatal(err)
	}
	c.Close()
}

// The picture follows the sound around the loop and after seeks, and the sound is the
// same each time.
func TestSystemPlayer(t *testing.T) {
	withSystem(t)
	c := mount(t, file(t, h264aac), []video.PlayerOption{video.Loop(true)}, telatest.Size(200, 100))
	if err := c.Err.Get(); err != nil {
		t.Fatal(err)
	}
	if got := c.shown(t); got != 0 {
		t.Errorf("before Play: frame %d", got)
	}
	c.Play()
	for range 14 {
		c.app.Advance(220 * ms)
		if at := c.Time(); at < 1980*ms { // the first frame may be on screen already
			c.expectFrame(t, "playing", at)
		}
	}
	for _, at := range []float64{1.55, 0.35, 1, 1.85} {
		c.Seek(at)
		c.app.Advance(100 * ms)
		c.expectFrame(t, "a seek", c.Time())
	}
	c.Pause()
	c.app.Advance(50 * ms)
	c.app.ExpectIdle()
	sounds := c.app.Audio().Sounds()
	if len(sounds) != 1 || sounds[0].Format.Rate != 44100 || sounds[0].Format.Channels != 2 || sounds[0].Peak() < 0.4 {
		t.Fatalf("%d sounds", len(sounds))
	}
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

// Two play at once, and one goes away in the middle.
func TestSystemTwoPlayers(t *testing.T) {
	withSystem(t)
	a, b := mount(t, file(t, h264aac), nil), mount(t, file(t, h264), nil)
	a.Play()
	b.Play()
	for range 4 {
		a.app.Advance(200 * ms)
		b.app.Advance(200 * ms)
		a.expectFrame(t, "the first", a.Time())
		b.expectFrame(t, "the second", b.Time())
	}
	a.show.Set(false)
	a.app.Advance(50 * ms)
	a.app.ExpectIdle()
	b.app.Advance(400 * ms)
	b.expectFrame(t, "the second alone", b.Time())
	if err := errors.Join(append(a.errs, b.errs...)...); err != nil {
		t.Error(err)
	}
}

// A player whose video becomes another goes on with it.
func TestSystemNextSource(t *testing.T) {
	withSystem(t)
	c := mount(t, file(t, h264aac), nil)
	c.Play()
	c.app.Advance(300 * ms)
	c.setSrc.Set(file(t, webm))
	c.app.Advance(100 * ms)
	c.setSrc.Set(file(t, h264))
	c.app.Advance(100 * ms)
	c.Seek(0.95)
	c.app.Advance(50 * ms)
	c.expectFrame(t, "the third", c.Time())
	if len(c.errs) != 0 {
		t.Error(c.errs)
	}
}
