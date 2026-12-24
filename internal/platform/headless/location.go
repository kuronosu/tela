package headless

import (
	"errors"
	"slices"

	"github.com/kuronosu/tela/internal/platform"
)

// The fake device's position (platform.Locator). Until SetLocation or
// SetLocationError a request waits, as for a user who has not answered yet.
// ServiceLocation makes it unsupported.

// locationState is guarded by b.mu.
type locationState struct {
	answer    func() (platform.Location, error) // nil: none yet
	followers []*follower
}

type follower struct {
	precise bool
	f       func(platform.Location, error)
}

var _ platform.Locator = desktop{}

// SetLocation puts the device at l, and lets the app know it: those that
// follow the position get it before this returns, and later requests at once. It
// panics if l is not a place (platform.Location.Valid). Safe from any
// goroutine.
func (b *Backend) SetLocation(l platform.Location) {
	if !l.Valid() {
		panic("headless: SetLocation: a value of the location is out of its range")
	}
	b.answerLocation(func() (platform.Location, error) { return l, nil })
}

// SetLocationError answers with err those that follow the position, and later
// requests; after nil they wait for an answer again. Safe from any goroutine.
func (b *Backend) SetLocationError(err error) {
	if err == nil {
		b.answerLocation(nil)
		return
	}
	b.answerLocation(func() (platform.Location, error) { return platform.Location{}, err })
}

// LocationRequests returns, for each request of the app that goes on, oldest
// first, whether it asks for the precise position. Safe from any goroutine.
func (b *Backend) LocationRequests() []bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []bool
	for _, w := range b.desktop.location.followers {
		out = append(out, w.precise)
	}
	return out
}

// answerLocation keeps the answer and gives it to the followers, before it
// returns: a test that sets a position then sees what the app did with it.
func (b *Backend) answerLocation(answer func() (platform.Location, error)) {
	b.mu.Lock()
	s := &b.desktop.location
	s.answer = answer
	followers := slices.Clone(s.followers)
	b.mu.Unlock()
	if answer != nil {
		for _, w := range followers {
			b.tellLocation(w, answer)
		}
	}
}

func (b *Backend) tellLocation(w *follower, answer func() (platform.Location, error)) {
	l, err := answer()
	if err != nil && !errors.Is(err, platform.ErrLocationUnavailable) {
		b.forgetFollower(w) // nothing follows it
	}
	w.f(l, err)
}

func (b *Backend) forgetFollower(w *follower) {
	b.mu.Lock()
	defer b.mu.Unlock()
	s := &b.desktop.location
	s.followers = slices.DeleteFunc(s.followers, func(x *follower) bool { return x == w })
}

// FollowLocation: see platform.Locator.
func (d desktop) FollowLocation(precise bool, f func(platform.Location, error)) (stop func()) {
	b, w := d.b, &follower{precise, f}
	b.mu.Lock()
	s := &b.desktop.location
	answer := s.answer
	if b.desktop.unsupported[ServiceLocation] {
		answer = func() (platform.Location, error) { return platform.Location{}, platform.ErrUnsupported }
	}
	s.followers = append(s.followers, w)
	b.mu.Unlock()
	if answer != nil {
		b.tellLocation(w, answer)
	}
	return func() { b.forgetFollower(w) }
}
