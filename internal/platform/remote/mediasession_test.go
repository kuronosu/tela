package remote

import (
	"errors"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/headless"
)

func testSession(title string) *platform.MediaSession {
	return &platform.MediaSession{
		AppName: "Tela Player", Title: title, Artist: "Ana", Album: "Uno",
		Artwork: []byte("\x89PNG\r\n\x1a\n1234"), State: platform.MediaPaused,
		Duration: 3 * time.Minute, Position: time.Minute, Rate: 1.5,
		Actions:   platform.MediaPlay | platform.MediaPause | platform.MediaSeekTo | platform.MediaSetVolume,
		HasVolume: true, Volume: 0.5, Shuffle: true, Repeat: platform.MediaRepeatOne,
	}
}

func (a *app) setMedia(s *platform.MediaSession) error {
	var err error
	a.ui(func() { err = a.b.Desktop().SetMediaSession(s) })
	return err
}

func mustSet(t *testing.T, a *app, s *platform.MediaSession) {
	t.Helper()
	if err := a.setMedia(s); err != nil {
		t.Fatalf("SetMediaSession: %v", err)
	}
}

// TestMediaSessionForwarded: the session is the host backend's, whole,
// sent only when it changes, and its events come back.
func TestMediaSessionForwarded(t *testing.T) {
	p := newPair(t, HostOptions{}, headless.Options{})
	a := p.dial("a").start()
	a.newWindow(platform.WindowOptions{Title: "media"})
	a.configured()
	s := testSession("One")
	mustSet(t, a, s)
	same := *s
	mustSet(t, a, &same)
	got, updates := p.hb.MediaSession()
	if got == nil || got.Changes(s, 0) != 0 || got.AppName != s.AppName || string(got.Artwork) != string(s.Artwork) || updates != 0 {
		t.Fatalf("the host's session %+v (%d updates), want %+v", got, updates, s)
	}
	// A seek keeps the artwork, which is not sent again.
	seek := *s
	seek.Position = 2 * time.Minute
	mustSet(t, a, &seek)
	if got, updates = p.hb.MediaSession(); got.Position != 2*time.Minute || string(got.Artwork) != string(s.Artwork) || updates != 1 {
		t.Errorf("after a seek: %+v (%d updates)", got, updates)
	}
	e := platform.MediaSessionEvent{Action: platform.MediaSeekTo, Position: 42 * time.Second}
	p.hb.InjectApp(e)
	if got := a.waitEvent("MediaSessionEvent", isType[platform.MediaSessionEvent]); got != e {
		t.Errorf("event %+v, want %+v", got, e)
	}
	mustSet(t, a, nil)
	if got, _ := p.hb.MediaSession(); got != nil {
		t.Errorf("the session after nil: %+v", got)
	}
	p.hb.SetUnsupported(headless.ServiceMediaSession)
	if err := a.setMedia(s); !errors.Is(err, platform.ErrUnsupported) {
		t.Errorf("without the service = %v, want ErrUnsupported", err)
	}
}

// TestMediaSessionAcrossReloads: a starting build's session waits for its
// promotion, the replaced build's stays until then, and a build that sets
// none ends it after the grace.
func TestMediaSessionAcrossReloads(t *testing.T) {
	p := newPair(t, HostOptions{ReloadGrace: 100 * time.Millisecond}, headless.Options{})
	title := func() string {
		if s, _ := p.hb.MediaSession(); s != nil {
			return s.Title
		}
		return ""
	}
	a := p.dial("a").start()
	a.newWindow(platform.WindowOptions{Title: "media"})
	a.configured()
	mustSet(t, a, testSession("One"))

	reload := func(name string, n int, s *platform.MediaSession) *app {
		p.ui(p.host.Freeze)
		b := p.dial(name).start()
		b.newWindow(platform.WindowOptions{Title: "media"})
		c := p.child(n)
		b.configured()
		if s != nil {
			mustSet(t, b, s)
		}
		if title() != "One" && title() != "Two" {
			t.Errorf("a starting build changed the session to %q", title())
		}
		p.promote(c)
		return b
	}
	b := reload("b", 1, testSession("Two"))
	if title() != "Two" {
		t.Errorf("the session after the promotion is %q, want B's", title())
	}
	// The replaced build's cleanup ends nothing.
	mustSet(t, a, nil)
	time.Sleep(200 * time.Millisecond)
	if title() != "Two" {
		t.Errorf("the replaced build ended the session (%q)", title())
	}
	_ = b

	c := reload("c", 2, nil)
	if title() != "Two" {
		t.Errorf("the session ended at once with a build that has none yet (%q)", title())
	}
	// What the user asks of the old build's session is not for the new one.
	p.hb.InjectApp(platform.MediaSessionEvent{Action: platform.MediaPause})
	waitFor(t, "the session to end", func() bool { return title() == "" })
	// Its session set later is shown.
	mustSet(t, c, testSession("Three"))
	if title() != "Three" {
		t.Errorf("the session is %q, want Three", title())
	}
	e := platform.MediaSessionEvent{Action: platform.MediaPlay}
	p.hb.InjectApp(e)
	if got := c.waitEvent("MediaSessionEvent", isType[platform.MediaSessionEvent]); got != e {
		t.Errorf("event %+v, want %+v", got, e)
	}
}
