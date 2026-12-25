//go:build darwin

package cocoa

import (
	"bytes"
	"image"
	"image/png"
	"slices"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/darwin"
	"github.com/kuronosu/tela/internal/platform"
)

// TestMediaSession sets a session, reads it back from the center of this
// process, and calls the command handlers' blocks as the system does (from
// another thread, with no event object, whose values are then 0). What the
// Now Playing controls show, and the media keys, need a person.
func TestMediaSession(t *testing.T) {
	var art bytes.Buffer
	if err := png.Encode(&art, image.NewRGBA(image.Rect(0, 0, 40, 30))); err != nil {
		t.Fatal(err)
	}
	s := platform.MediaSession{
		Title: "Canción", Artist: "An artist", Album: "An album", Artwork: art.Bytes(),
		State: platform.MediaPlaying, Duration: 3 * time.Minute, Position: 30 * time.Second, Rate: 2,
		Actions: platform.MediaPause | platform.MediaPlay | platform.MediaNext | platform.MediaSeekTo | platform.MediaSeekForward |
			platform.MediaSetShuffle | platform.MediaSetRepeat,
		Shuffle: true, Repeat: platform.MediaRepeatAll,
	}
	b := newBackend(t)
	d := b.Desktop()
	var events []platform.MediaSessionEvent
	start := time.Now()
	desktopRun(t, b, 20*time.Second, func(w *Window) {
		s.At = b.Now()
		if err := d.SetMediaSession(&s); err != nil {
			t.Errorf("SetMediaSession: %v", err)
			return
		}
		m := b.desk.media
		info := darwin.Send(infoCenter(), darwin.Sel("nowPlayingInfo"))
		if info == 0 {
			t.Error("nowPlayingInfo is nil")
			return
		}
		t.Logf("nowPlayingInfo: %s", darwin.GoString(darwin.Send(info, darwin.Sel("description"))))
		get := func(key darwin.ID) darwin.ID { return darwin.Send(info, darwin.Sel("objectForKey:"), key) }
		for _, v := range []struct {
			name      string
			key       darwin.ID
			want      string
			low, high float64
		}{
			{"title", m.keys.Title, "Canción", 0, 0}, {"artist", m.keys.Artist, "An artist", 0, 0}, {"album", m.keys.AlbumTitle, "An album", 0, 0},
			{"duration", m.keys.Duration, "", 180, 180}, {"elapsed", m.keys.ElapsedTime, "", 30, 35},
			{"rate", m.keys.PlaybackRate, "", 2, 2}, {"default rate", m.keys.DefaultPlayRate, "", 2, 2},
		} {
			if v.want != "" {
				if got := darwin.GoString(get(v.key)); got != v.want {
					t.Errorf("%s = %q, want %q", v.name, got, v.want)
				}
			} else if got := darwin.SendFloat(get(v.key), darwin.Sel("doubleValue")); got < v.low || got > v.high {
				t.Errorf("%s = %v, want %v to %v", v.name, got, v.low, v.high)
			}
		}
		if state := darwin.SendUint(infoCenter(), darwin.Sel("playbackState")); state != darwin.MPNowPlayingPlaybackStatePlaying {
			t.Errorf("playbackState = %d, want %d (playing)", state, darwin.MPNowPlayingPlaybackStatePlaying)
		}
		img := darwin.Send(get(m.keys.Artwork), darwin.Sel("imageWithSize:"), darwin.CGSize{Width: 40, Height: 30})
		if size := darwin.SendPoint(img, darwin.Sel("size")); img == 0 || size.X != 40 || size.Y != 30 {
			t.Errorf("the artwork's image is %#x, %v by %v, want 40 by 30", img, size.X, size.Y)
		}
		for _, c := range m.commands {
			on := darwin.SendBool(c.command, darwin.Sel("isEnabled"))
			t.Logf("%s: command %#x, target %#x, enabled %v", c.name, c.command, c.target, on)
			if c.command == 0 || c.target == 0 || on != s.Can(c.can) {
				t.Errorf("%s: command %#x, target %#x, enabled %v, want %v", c.name, c.command, c.target, on, s.Can(c.can))
			}
		}
		center := commandCenter()
		if v := darwin.SendInt(darwin.Send(center, darwin.Sel("changeShuffleModeCommand")), darwin.Sel("currentShuffleType")); v != darwin.MPShuffleTypeItems {
			t.Errorf("currentShuffleType = %d, want %d", v, darwin.MPShuffleTypeItems)
		}
		if v := darwin.SendInt(darwin.Send(center, darwin.Sel("changeRepeatModeCommand")), darwin.Sel("currentRepeatType")); v != darwin.MPRepeatTypeAll {
			t.Errorf("currentRepeatType = %d, want %d", v, darwin.MPRepeatTypeAll)
		}
		blocks := m.commands
		go func() {
			for _, c := range blocks {
				darwin.CallBlock(darwin.ID(c.block), 0)
			}
		}()
	}, func(_ *Window, e platform.Event) bool {
		if e, ok := e.(platform.MediaSessionEvent); ok {
			if eventWindow != nil {
				t.Errorf("%+v came with a window", e)
			}
			events = append(events, e)
		}
		if len(events) < 8 && time.Since(start) < 10*time.Second {
			return false
		}
		if err := d.SetMediaSession(nil); err != nil {
			t.Errorf("SetMediaSession(nil): %v", err)
		}
		if info := darwin.Send(infoCenter(), darwin.Sel("nowPlayingInfo")); info != 0 && darwin.SendUint(info, darwin.Sel("count")) != 0 {
			t.Errorf("after the end nowPlayingInfo is %s", darwin.GoString(darwin.Send(info, darwin.Sel("description"))))
		}
		return true
	})
	t.Logf("events: %+v", events)
	want := []platform.MediaSessionEvent{
		{Action: platform.MediaPlay}, {Action: platform.MediaPause}, {Action: platform.MediaPause}, // the toggle's
		{Action: platform.MediaNext}, {Action: platform.MediaSeekForward}, {Action: platform.MediaSeekTo},
		{Action: platform.MediaSetShuffle}, {Action: platform.MediaSetRepeat},
	}
	if !slices.Equal(events, want) {
		t.Errorf("the handlers gave %+v, want %+v", events, want)
	}
}
