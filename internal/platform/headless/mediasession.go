package headless

import (
	"fmt"

	"github.com/kuronosu/tela/internal/platform"
)

// --- media session (platform contract v20, ADR-340) ---
//
// The session the app set is recorded (MediaSession); a test plays the
// user of the OS's media controls by injecting the MediaSessionEvent its
// Event, SeekBy or SeekTo returns, as a real backend sends it
// (InjectApp). ServiceMediaSession makes it unsupported.

// mediaState is the recorded session, guarded by b.mu.
type mediaState struct {
	session *platform.MediaSession // the one last sent, as a real backend keeps it
	updates int
}

// SetMediaSession records s when it changes something.
func (d desktop) SetMediaSession(s *platform.MediaSession) error {
	platform.CheckMediaSession(s)
	if !d.supported(ServiceMediaSession) {
		return platform.ErrUnsupported
	}
	now := d.b.Now()
	d.b.mu.Lock()
	defer d.b.mu.Unlock()
	m := &d.b.desktop.media
	switch {
	case s == nil:
		*m = mediaState{}
	case s.Changes(m.session, now) != 0:
		c := *s
		if m.session != nil {
			m.updates++
		}
		m.session = &c
	}
	return nil
}

// MediaSession returns the app's media session as the OS has it, and how
// often it changed since it began (calls that changed nothing are not
// counted); nil without one. Safe from any goroutine.
func (b *Backend) MediaSession() (s *platform.MediaSession, updates int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.desktop.media.session == nil {
		return nil, 0
	}
	c := *b.desktop.media.session
	return &c, b.desktop.media.updates
}

// checkMediaEvent returns what keeps a real backend from sending e, or
// "". b.mu held.
func (b *Backend) checkMediaEvent(e platform.MediaSessionEvent) string {
	s := b.desktop.media.session
	switch problem := platform.CheckMediaSessionEvent(e); {
	case s == nil:
		return "the app has no media session (SetMediaSession)"
	case problem != "":
		return problem
	case !s.Can(e.Action):
		return fmt.Sprintf("the session does not handle %v (its actions: %v)", e.Action, s.Actions)
	case s.Duration > 0 && e.Position > s.Duration:
		return fmt.Sprintf("Position %v is beyond the duration, %v", e.Position, s.Duration)
	}
	return ""
}
