package remote

import (
	"errors"
	"fmt"
	"time"

	"github.com/kuronosu/tela/internal/platform"
)

// Media session (platform contract v20, protocol 22, ADR-340).
//
// The session is the host backend's. The child compares with what it sent
// last, as a backend does, so a call that changes nothing sends nothing,
// and an artwork that did not change is sent as a flag. Its times are of
// the host's clock, which is the child's too (Backend.Now).
//
// The host holds the session across reloads: a starting build's is kept
// and set at its promotion (the call answers nil, as nobody knows yet
// whether the backend takes it, unless it refused one before); the
// session of a replaced or lost build stays until the next one sets its
// own, at most HostOptions.ReloadGrace, so the OS's controls neither
// flicker nor move to another player. MediaSessionEvents go to the active
// child, unless the session is still that of another one.

// hostMedia is the media session of the host's backend. UI thread.
type hostMedia struct {
	owner *Child // the child whose session is set, nil without one
	// err is ErrUnsupported once the backend refused a session with it.
	err error
}

// --- child side ---

// SetMediaSession sends s to the host when it changes something.
func (d childDesktop) SetMediaSession(s *platform.MediaSession) error {
	platform.CheckMediaSession(s)
	b := d.b
	old := b.media
	if s == nil && old == nil || s != nil && s.Changes(old, b.Now()) == 0 {
		return nil
	}
	sameArt := s != nil && old != nil && s.Changes(old, 0)&platform.MediaArtwork == 0
	if _, err := d.call(dSetMediaSession, 0, func(e *enc) { e.mediaSession(s, sameArt) }); err != nil {
		b.media = nil // sent in full next time
		return err
	}
	b.media = nil
	if s != nil {
		c := *s
		b.media = &c
	}
	return nil
}

// --- host side ---

// setMediaSession serves a child's SetMediaSession. A replaced child's is
// dropped.
func (h *Host) setMediaSession(c *Child, s *platform.MediaSession, sameArt bool, call func(func() error) error) error {
	if sameArt {
		if c.media == nil {
			return errors.New("remote: a media session keeps the artwork of none")
		}
		s.Artwork = c.media.Artwork
	}
	if err := try(func() { platform.CheckMediaSession(s) }); err != nil {
		return err
	}
	switch c.state {
	case stateDetached:
		return nil
	case statePending:
		c.media = s
		return h.media.err
	}
	if s == nil && h.media.owner != c {
		c.media = nil
		return nil // the replaced build's session ends with its grace
	}
	if err := h.applyMedia(c, s, call); err != nil {
		c.media = nil
		return err
	}
	c.media = s
	return nil
}

// applyMedia sets the backend's session to c's.
func (h *Host) applyMedia(c *Child, s *platform.MediaSession, call func(func() error) error) error {
	err := call(func() error { return h.b.Desktop().SetMediaSession(s) })
	h.media.err = nil
	switch {
	case errors.Is(err, errors.ErrUnsupported):
		h.media.err = err
	case err == nil && s == nil:
		h.media.owner = nil
	case err == nil:
		h.media.owner = c
	}
	return err
}

// promoteMedia sets the session of c, the new active child, if it has one.
func (h *Host) promoteMedia(c *Child) {
	if c.media == nil {
		return
	}
	if err := h.applyMedia(c, c.media, callSafe); err != nil && !errors.Is(err, errors.ErrUnsupported) {
		h.reportError(fmt.Errorf("remote: setting the media session: %w", err))
	}
}

// holdsMedia tells whether the session that the OS shows is c's and does a.
func (h *Host) holdsMedia(c *Child, a platform.MediaAction) bool {
	return h.media.owner == c && c.media != nil && c.media.Can(a)
}

// dropMedia ends the session of c, which was detached or lost, once the
// reload grace is over and no build took it over.
func (h *Host) dropMedia(c *Child) {
	c.media = nil
	if h.media.owner != c {
		return
	}
	time.AfterFunc(h.reloadGrace(), func() {
		h.post(func() {
			if h.media.owner != c {
				return
			}
			if err := h.applyMedia(nil, nil, callSafe); err != nil {
				h.reportError(fmt.Errorf("remote: ending the media session: %w", err))
			}
		})
	})
}

// --- encoding ---

// mediaSession encodes an optional session; with sameArt its artwork is
// the one of the last session sent.
func (e *enc) mediaSession(s *platform.MediaSession, sameArt bool) {
	e.boolean(s != nil)
	if s == nil {
		return
	}
	e.str(s.AppName)
	e.str(s.Title)
	e.str(s.Artist)
	e.str(s.Album)
	e.u8(uint8(s.State))
	e.dur(s.Duration)
	e.dur(s.Position)
	e.dur(s.At)
	e.f64(s.Rate)
	e.u16(uint16(s.Actions))
	e.boolean(s.HasVolume)
	e.f64(s.Volume)
	e.boolean(s.Shuffle)
	e.u8(uint8(s.Repeat))
	e.boolean(sameArt)
	if !sameArt {
		e.blob(s.Artwork)
	}
}

func (d *dec) mediaSession() (s *platform.MediaSession, sameArt bool) {
	if !d.boolean() {
		return nil, false
	}
	s = &platform.MediaSession{
		AppName:   d.str(),
		Title:     d.str(),
		Artist:    d.str(),
		Album:     d.str(),
		State:     platform.MediaState(d.u8()),
		Duration:  d.dur(),
		Position:  d.dur(),
		At:        d.dur(),
		Rate:      d.f64(),
		Actions:   platform.MediaAction(d.u16()),
		HasVolume: d.boolean(),
		Volume:    d.f64(),
		Shuffle:   d.boolean(),
		Repeat:    platform.MediaRepeat(d.u8()),
	}
	if sameArt = d.boolean(); !sameArt {
		s.Artwork = d.blob()
	}
	return s, sameArt
}
