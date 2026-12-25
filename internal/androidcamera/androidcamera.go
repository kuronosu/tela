// Package androidcamera is what the camera driver and the Activity of an Android
// app tell each other (ADR-391): the driver uses the NDK's camera functions, but
// the permission, how the screen is turned and whether the app is in front are
// known only in Java. The driver and the backend import it, and not each other,
// as package androidsound.
package androidcamera

import "sync"

// Event is what the Activity tells. Keep in step with Camera.java.
type Event int32

const (
	Allowed    Event = iota // the permission
	Denied                  // the user said no, now or before
	Undeclared              // the manifest does not have the permission
	Turned                  // the screen
	Hidden                  // the app went to the background
	Shown
)

var state struct {
	mu     sync.Mutex
	ask    func()
	listen func(Event)
	hidden bool
	screen int
}

// Host sets what asks the Activity for the permission.
func Host(ask func()) {
	state.mu.Lock()
	defer state.mu.Unlock()
	state.ask = ask
}

// Ask asks the user for the permission, unless the answer is known. Allowed,
// Denied or Undeclared follows. It is false if there is no Activity to ask.
func Ask() bool {
	state.mu.Lock()
	ask := state.ask
	state.mu.Unlock()
	if ask == nil {
		return false
	}
	ask()
	return true
}

// Listen sets who hears the events, on Android's main thread, and returns
// whether the app is in the background now.
func Listen(f func(Event)) (hidden bool) {
	state.mu.Lock()
	defer state.mu.Unlock()
	state.listen = f
	return state.hidden
}

// Screen is how many quarters the screen's content is turned (Surface.ROTATION_90
// is 1), as it was told last: from the first Ask on.
func Screen() int {
	state.mu.Lock()
	defer state.mu.Unlock()
	return state.screen
}

// Tell is called by the Activity. screen counts for the events of Camera.java,
// all but Hidden and Shown.
func Tell(e Event, screen int) {
	state.mu.Lock()
	switch e {
	case Hidden, Shown:
		state.hidden = e == Hidden
	default:
		state.screen = screen
	}
	f := state.listen
	state.mu.Unlock()
	if f != nil {
		f(e)
	}
}
