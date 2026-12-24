package web

import (
	"encoding/binary"
	"errors"
	"syscall/js"
	"time"

	"github.com/kuronosu/tela/internal/platform"
)

// session is the app's media session in navigator.mediaSession, from which
// the browser makes its media controls and the system's, and to which it gives
// the media keys.
type session struct {
	b        *Backend
	api      js.Value
	s        *platform.MediaSession
	handlers map[string]js.Func
	silence  js.Value // an audio element
	urls     []string // of the silence and of the artwork
}

// mediaActions are the web's actions, with those of an app that can carry each
// out.
var mediaActions = []struct {
	name string
	can  platform.MediaAction
}{
	{"play", platform.MediaPlay | platform.MediaToggle},
	{"pause", platform.MediaPause | platform.MediaToggle},
	{"stop", platform.MediaStop},
	{"nexttrack", platform.MediaNext},
	{"previoustrack", platform.MediaPrevious},
	{"seekto", platform.MediaSeekTo},
	{"seekforward", platform.MediaSeekForward | platform.MediaSeekTo},
	{"seekbackward", platform.MediaSeekBackward | platform.MediaSeekTo},
}

// seekStep is how far the browser's buttons go when it does not say, as its
// own do.
const seekStep = 10 // seconds

// SetMediaSession: see platform.Desktop. The controls show once the page
// sounds.
func (d *desktop) SetMediaSession(s *platform.MediaSession) error {
	platform.CheckMediaSession(s)
	if s == nil {
		if d.mediaEnd != nil {
			d.mediaEnd()
		}
		return nil
	}
	if d.media == nil {
		api := global.Get("navigator").Get("mediaSession")
		if !api.Truthy() || !global.Get("MediaMetadata").Truthy() {
			return platform.ErrUnsupported
		}
		m := &session{b: d.b, api: api, handlers: map[string]js.Func{}}
		if err := m.listen(); err != nil {
			return errors.Join(errors.New("web: SetMediaSession"), err)
		}
		d.media, d.mediaEnd = m, func() {
			m.end()
			d.media, d.mediaEnd = nil, nil
		}
	}
	c := *s
	d.media.update(&c)
	return nil
}

// listen makes the functions of the actions, and the element that plays
// silence while the app plays: browsers give their controls and the media keys
// to a page that plays an audio or video element, and package audio plays with
// the Web Audio API, which has none.
func (m *session) listen() error {
	for _, a := range mediaActions {
		m.handlers[a.name] = js.FuncOf(func(_ js.Value, args []js.Value) any {
			details := undef
			if len(args) > 0 {
				details = args[0]
			}
			m.asked(a.name, details)
			return nil
		})
	}
	return try(func() {
		m.silence = document.Call("createElement", "audio")
		m.silence.Set("loop", true)
		m.silence.Set("src", m.url(silentWAV(), "audio/wav"))
	})
}

// silentWAV is a sound of 10 seconds without a sound: Chromium takes one of
// less than 5 for a notification, which has no controls.
func silentWAV() []byte {
	const rate, n = 8000, 10 * 8000
	b := make([]byte, 44, 44+n)
	copy(b, "RIFF\x00\x00\x00\x00WAVEfmt \x10\x00\x00\x00\x01\x00\x01\x00")
	le := binary.LittleEndian
	le.PutUint32(b[4:], 36+n)
	le.PutUint32(b[24:], rate)
	le.PutUint32(b[28:], rate)
	le.PutUint16(b[32:], 1)
	le.PutUint16(b[34:], 8)
	copy(b[36:], "data")
	le.PutUint32(b[40:], n)
	for range n {
		b = append(b, 0x80)
	}
	return b
}

// url returns an address of the page's for data.
func (m *session) url(data []byte, kind string) string {
	parts := global.Get("Array").New()
	parts.Call("push", fromBytes(data))
	u := global.Get("URL").Call("createObjectURL", global.Get("Blob").New(parts, props("type", kind))).String()
	m.urls = append(m.urls, u)
	return u
}

// revoke frees the addresses from i on.
func (m *session) revoke(i int) {
	for _, u := range m.urls[i:] {
		global.Get("URL").Call("revokeObjectURL", u)
	}
	m.urls = m.urls[:i]
}

// asked sends what the user asked for.
func (m *session) asked(action string, details js.Value) {
	s, now := m.s, m.b.Now()
	if s == nil {
		return
	}
	seconds := func(name string, or float64) time.Duration {
		if details.Type() == js.TypeObject {
			or = number(details.Get(name), or)
		}
		return time.Duration(min(max(or, 0), 1<<32) * float64(time.Second))
	}
	var e platform.MediaSessionEvent
	ok := false
	switch action {
	case "play":
		e, ok = s.Event(platform.MediaPlay)
	case "pause":
		e, ok = s.Event(platform.MediaPause)
	case "stop":
		e, ok = s.Event(platform.MediaStop)
	case "nexttrack":
		e, ok = s.Event(platform.MediaNext)
	case "previoustrack":
		e, ok = s.Event(platform.MediaPrevious)
	case "seekto":
		e, ok = s.SeekTo(seconds("seekTime", 0), now)
	case "seekforward":
		e, ok = s.SeekBy(seconds("seekOffset", seekStep), now)
	case "seekbackward":
		e, ok = s.SeekBy(-seconds("seekOffset", seekStep), now)
	}
	if ok {
		m.b.loop.Enqueue(nil, e)
		m.b.pump()
	}
}

// update gives the browser what changed in s.
func (m *session) update(s *platform.MediaSession) {
	now := m.b.Now()
	c := s.Changes(m.s, now)
	if c == 0 {
		return // keeping m.s, so that a slow drift ends as a jump
	}
	m.s = s
	if c&platform.MediaActions != 0 {
		for _, a := range mediaActions {
			f := js.Null()
			if s.Can(a.can) {
				f = m.handlers[a.name].Value
			}
			_ = try(func() { m.api.Call("setActionHandler", a.name, f) }) // one that the browser does not know
		}
	}
	if c&(platform.MediaTrack|platform.MediaArtwork) != 0 {
		m.revoke(1)
		data := props("title", s.Title, "artist", s.Artist, "album", s.Album)
		if len(s.Artwork) > 0 {
			kind := platform.MediaArtworkType(s.Artwork)
			data.Set("artwork", []any{map[string]any{"src": m.url(s.Artwork, kind), "type": kind}})
		}
		_ = try(func() { m.api.Set("metadata", global.Get("MediaMetadata").New(data)) })
	}
	if c&platform.MediaStateChange != 0 {
		m.api.Set("playbackState", s.State.String())
		if s.State == platform.MediaPlaying {
			_ = try(func() { await(m.silence.Call("play"), func(js.Value, error) {}) }) // refused before a gesture, as the sound is
		} else {
			m.silence.Call("pause")
		}
	}
	if c&(platform.MediaStateChange|platform.MediaDuration|platform.MediaJump|platform.MediaRate) != 0 {
		length := global.Get("Infinity")
		if s.Duration > 0 {
			length = js.ValueOf(s.Duration.Seconds())
		}
		_ = try(func() {
			m.api.Call("setPositionState", props("duration", length, "position", s.PositionAt(now).Seconds(), "playbackRate", s.Speed()))
		})
	}
}

// end takes the session away.
func (m *session) end() {
	m.s = nil
	for _, a := range mediaActions {
		_ = try(func() { m.api.Call("setActionHandler", a.name, js.Null()) })
		f := m.handlers[a.name]
		f.Release()
	}
	m.silence.Call("pause")
	m.silence.Call("removeAttribute", "src")
	m.api.Set("metadata", js.Null())
	m.api.Set("playbackState", "none")
	_ = try(func() { m.api.Call("setPositionState") })
	m.revoke(0)
}
