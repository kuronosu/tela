package platform

import (
	"errors"
	"math"
	"testing"
	"time"
)

func TestCheckMediaSession(t *testing.T) {
	var d Desktop = UnsupportedDesktop{}
	for _, s := range []*MediaSession{nil, {}, {Artwork: []byte("\xff\xd8\xff\xe0"), Rate: 2, HasVolume: true, Volume: 1, Actions: MediaSetVolume}} {
		if err := d.SetMediaSession(s); !errors.Is(err, errors.ErrUnsupported) {
			t.Errorf("SetMediaSession(%+v) = %v, want ErrUnsupported", s, err)
		}
	}
	for _, c := range []struct {
		contains string
		s        MediaSession
	}{
		{"State", MediaSession{State: 3}},
		{"Repeat", MediaSession{Repeat: 3}},
		{"negative", MediaSession{Position: -1}},
		{"Rate", MediaSession{Rate: math.NaN()}},
		{"Volume", MediaSession{Volume: 1.5}},
		{"Actions", MediaSession{Actions: mediaActionEnd}},
		{"HasVolume is false", MediaSession{Actions: MediaSetVolume}},
		{"neither a PNG", MediaSession{Artwork: []byte("GIF89a")}},
	} {
		expectPanic(t, c.contains, func() { _ = d.SetMediaSession(&c.s) })
	}
	if s := (MediaPlay | MediaSetVolume).String(); s != "play|setvolume" {
		t.Errorf("String() = %q", s)
	}
	for _, e := range []MediaSessionEvent{{}, {Action: MediaPlay | MediaPause}, {Action: MediaPlay, Offset: 1}, {Action: MediaSeekTo, Position: -1}, {Action: MediaSetVolume, Volume: 2},
		{Action: MediaPlay, Shuffle: true}, {Action: MediaSetShuffle, Repeat: MediaRepeatAll}, {Action: MediaSetRepeat, Repeat: 3}} {
		if CheckMediaSessionEvent(e) == "" {
			t.Errorf("CheckMediaSessionEvent(%+v) found nothing", e)
		}
	}
}

func TestMediaSessionPosition(t *testing.T) {
	s := &MediaSession{State: MediaPlaying, Duration: time.Minute, Position: 10 * time.Second, At: 5 * time.Second, Rate: 2}
	for now, want := range map[time.Duration]time.Duration{
		5 * time.Second: 10 * time.Second, 10 * time.Second: 20 * time.Second, time.Hour: time.Minute, 0: 0,
	} {
		if got := s.PositionAt(now); got != want {
			t.Errorf("PositionAt(%v) = %v, want %v", now, got, want)
		}
	}
	now := 10 * time.Second
	paused := *s
	paused.State, paused.Position, paused.At = MediaPaused, 20*time.Second+100*time.Millisecond, now
	if c := paused.Changes(s, now); c != MediaStateChange {
		t.Errorf("a pause changes %b, want the state only", c)
	}
	next := paused
	next.Title, next.Position = "Two", 0
	if c := next.Changes(&paused, now); c != MediaTrack|MediaJump {
		t.Errorf("a new track changes %b", c)
	}
	if c := next.Changes(nil, now); c&MediaArtwork == 0 || c&MediaActions == 0 {
		t.Errorf("a new session changes %b, want everything", c)
	}
}

func TestMediaSessionEvents(t *testing.T) {
	const now = 10 * time.Second
	ev := func(a MediaAction) MediaSessionEvent { return MediaSessionEvent{Action: a} }
	playing := func(a MediaAction) *MediaSession {
		return &MediaSession{State: MediaPlaying, Actions: a, Duration: time.Minute, Position: 30 * time.Second, At: now}
	}
	paused := func(a MediaAction) *MediaSession { s := playing(a); s.State = MediaPaused; return s }
	for i, c := range []struct {
		s    *MediaSession
		ask  func(*MediaSession) (MediaSessionEvent, bool)
		want MediaSessionEvent // zero: none
	}{
		{playing(MediaPlay | MediaPause), func(s *MediaSession) (MediaSessionEvent, bool) { return s.Event(MediaToggle) }, ev(MediaPause)},
		{paused(MediaPlay | MediaPause), func(s *MediaSession) (MediaSessionEvent, bool) { return s.Event(MediaToggle) }, ev(MediaPlay)},
		{playing(MediaToggle), func(s *MediaSession) (MediaSessionEvent, bool) { return s.Event(MediaPause) }, ev(MediaToggle)},
		{playing(MediaToggle), func(s *MediaSession) (MediaSessionEvent, bool) { return s.Event(MediaPlay) }, MediaSessionEvent{}},
		{paused(MediaToggle), func(s *MediaSession) (MediaSessionEvent, bool) { return s.Event(MediaPlay) }, ev(MediaToggle)},
		{playing(MediaPlay), func(s *MediaSession) (MediaSessionEvent, bool) { return s.Event(MediaNext) }, MediaSessionEvent{}},
		{playing(MediaSeekForward), func(s *MediaSession) (MediaSessionEvent, bool) { return s.SeekBy(5*time.Second, now) },
			MediaSessionEvent{Action: MediaSeekForward, Offset: 5 * time.Second}},
		{playing(MediaSeekForward), func(s *MediaSession) (MediaSessionEvent, bool) { return s.SeekBy(-5*time.Second, now) }, MediaSessionEvent{}},
		{playing(MediaSeekTo), func(s *MediaSession) (MediaSessionEvent, bool) { return s.SeekBy(-5*time.Second, now) },
			MediaSessionEvent{Action: MediaSeekTo, Position: 25 * time.Second}},
		{playing(MediaSeekTo), func(s *MediaSession) (MediaSessionEvent, bool) { return s.SeekBy(math.MaxInt64, now) },
			MediaSessionEvent{Action: MediaSeekTo, Position: time.Minute}},
		{playing(MediaSeekTo), func(s *MediaSession) (MediaSessionEvent, bool) { return s.SeekTo(time.Hour, now) },
			MediaSessionEvent{Action: MediaSeekTo, Position: time.Minute}},
		{playing(MediaSeekBackward), func(s *MediaSession) (MediaSessionEvent, bool) { return s.SeekTo(10*time.Second, now) },
			MediaSessionEvent{Action: MediaSeekBackward, Offset: 20 * time.Second}},
	} {
		got, ok := c.ask(c.s)
		if ok != (c.want != MediaSessionEvent{}) || ok && got != c.want {
			t.Errorf("%d: %+v, %v; want %+v", i, got, ok, c.want)
		}
		if ok && CheckMediaSessionEvent(got) != "" {
			t.Errorf("%d: invalid event: %s", i, CheckMediaSessionEvent(got))
		}
	}
}
