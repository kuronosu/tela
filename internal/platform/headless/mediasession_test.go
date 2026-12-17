package headless

import (
	"errors"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/platform"
)

func TestMediaSession(t *testing.T) {
	b := New(Options{})
	d := b.Desktop()
	expectPanic(t, "no media session", func() { b.InjectApp(platform.MediaSessionEvent{Action: platform.MediaPlay}) })
	s := &platform.MediaSession{Title: "One", State: platform.MediaPlaying, Duration: time.Minute, At: b.Now(),
		Actions: platform.MediaPause | platform.MediaSeekTo}
	if err := d.SetMediaSession(s); err != nil {
		t.Fatal(err)
	}
	// The position playback reached since is no change; a jump is.
	b.Advance(10 * time.Second)
	on := *s
	on.Position, on.At = 10*time.Second, b.Now()
	d.SetMediaSession(&on)
	if got, n := b.MediaSession(); n != 0 || got.PositionAt(b.Now()) != 10*time.Second {
		t.Errorf("after a tick: %+v, %d updates", got, n)
	}
	on.Position = 30 * time.Second
	d.SetMediaSession(&on)
	if got, n := b.MediaSession(); n != 1 || got.PositionAt(b.Now()) != 30*time.Second {
		t.Errorf("after a seek: %+v, %d updates", got, n)
	}

	var got []platform.Event
	b.InjectApp(platform.MediaSessionEvent{Action: platform.MediaPause})
	expectPanic(t, "does not handle nexttrack", func() { b.InjectApp(platform.MediaSessionEvent{Action: platform.MediaNext}) })
	expectPanic(t, "beyond the duration", func() {
		b.InjectApp(platform.MediaSessionEvent{Action: platform.MediaSeekTo, Position: time.Hour})
	})
	if err := b.Run(platform.HandlerFunc(func(_ platform.Window, e platform.Event) {
		got = append(got, e)
		b.Quit()
	})); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != (platform.MediaSessionEvent{Action: platform.MediaPause}) {
		t.Errorf("events %+v", got)
	}
	if err := d.SetMediaSession(nil); err != nil {
		t.Error(err)
	}
	if got, _ := b.MediaSession(); got != nil {
		t.Errorf("the session after nil: %+v", got)
	}
	b.SetUnsupported(ServiceMediaSession)
	if err := d.SetMediaSession(s); !errors.Is(err, platform.ErrUnsupported) {
		t.Errorf("without the service = %v, want ErrUnsupported", err)
	}
}
