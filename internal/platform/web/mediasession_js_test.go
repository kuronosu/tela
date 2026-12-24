package web

import (
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/platform"
)

// TestMediaSession runs in a page, as TestConformance does.
func TestMediaSession(t *testing.T) {
	made, err := New()
	if err != nil {
		t.Fatal(err)
	}
	b := made.(*Backend)
	defer b.end()
	d := &b.services
	// The browser keeps what it gets to itself.
	global.Call("eval", `
		window.media = { handlers: {}, position: null, metadata: null, playbackState: "none", calls: 0,
			setActionHandler(name, f) { this.calls++; if (name === "stop") throw new TypeError("unknown"); this.handlers[name] = f },
			setPositionState(p) { this.calls++; if (p && !(p.position >= 0 && p.position <= p.duration)) throw new TypeError("position"); this.position = p } }
		Object.defineProperty(navigator, "mediaSession", { value: media, configurable: true })
		window.said = js => String(eval(js))`)
	defer global.Call("eval", `delete navigator.mediaSession`)
	is := func(js, want string) {
		t.Helper()
		if got := global.Call("said", js).String(); got != want {
			t.Errorf("%s is %s, not %s", js, got, want)
		}
	}
	s := platform.MediaSession{Title: "Midnight Drive", Artist: "Neon Harbor", Album: "Tela", Artwork: []byte("\xff\xd8\xffjpeg"),
		State: platform.MediaPlaying, Duration: 30 * time.Second, Position: 5 * time.Second, At: b.Now(),
		Actions: platform.MediaPlay | platform.MediaPause | platform.MediaStop | platform.MediaNext | platform.MediaSeekTo}
	if err := d.SetMediaSession(&s); err != nil {
		t.Fatal(err)
	}
	is(`[media.metadata.title, media.metadata.artist, media.metadata.album, media.metadata.artwork[0].type, media.metadata.artwork[0].src.slice(0, 5), media.playbackState]`,
		"Midnight Drive,Neon Harbor,Tela,image/jpeg,blob:,playing")
	is(`media.position.duration + " " + Math.round(media.position.position) + " " + media.position.playbackRate`, "30 5 1")
	is(`Object.keys(media.handlers).filter(k => media.handlers[k])`, "play,pause,nexttrack,seekto,seekforward,seekbackward")

	// The same again, as playback goes on, says nothing to the browser.
	calls := global.Get("media").Get("calls").Int()
	again := s
	again.Position, again.At = s.PositionAt(b.Now()+20*time.Millisecond), b.Now()+20*time.Millisecond
	if err := d.SetMediaSession(&again); err != nil || global.Get("media").Get("calls").Int() != calls {
		t.Errorf("the same session is sent again: %v", err)
	}

	for _, c := range []struct {
		js   string
		want platform.MediaSessionEvent
	}{
		{`media.handlers.pause({action: "pause"})`, platform.MediaSessionEvent{Action: platform.MediaPause}},
		{`media.handlers.nexttrack({action: "nexttrack"})`, platform.MediaSessionEvent{Action: platform.MediaNext}},
		{`media.handlers.seekto({action: "seekto", seekTime: 12.5})`, platform.MediaSessionEvent{Action: platform.MediaSeekTo, Position: 12500 * time.Millisecond}},
		{`media.handlers.seekto({action: "seekto", seekTime: 99})`, platform.MediaSessionEvent{Action: platform.MediaSeekTo, Position: 30 * time.Second}},
		{`media.handlers.seekforward({action: "seekforward"})`, platform.MediaSessionEvent{Action: platform.MediaSeekTo, Position: 15 * time.Second}},
	} {
		var got heardEvents
		global.Call("eval", c.js)
		b.loop.Deliver(&got)
		if len(got) != 1 {
			t.Errorf("%s gives %v", c.js, got)
			continue
		}
		e, _ := got[0].(platform.MediaSessionEvent)
		if e.Position-c.want.Position < 0 || e.Position-c.want.Position > 500*time.Millisecond || e.Action != c.want.Action {
			t.Errorf("%s gives %+v, not %+v", c.js, e, c.want)
		}
	}

	// A live stream, paused.
	if err := d.SetMediaSession(&platform.MediaSession{Title: "Radio", State: platform.MediaPaused, Actions: platform.MediaToggle}); err != nil {
		t.Fatal(err)
	}
	is(`[media.metadata.title, media.metadata.artwork.length, media.playbackState, media.position.duration]`, "Radio,0,paused,Infinity")
	is(`Object.keys(media.handlers).filter(k => media.handlers[k])`, "play,pause")

	if err := d.SetMediaSession(nil); err != nil {
		t.Fatal(err)
	}
	is(`[media.metadata, media.playbackState, media.position]`, ",none,")
	is(`Object.keys(media.handlers).filter(k => media.handlers[k])`, "")
}

// heardEvents is a handler that keeps the events of the app.
type heardEvents []platform.Event

func (h *heardEvents) HandleEvent(_ platform.Window, e platform.Event) { *h = append(*h, e) }
