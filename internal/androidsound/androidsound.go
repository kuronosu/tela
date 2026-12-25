// Package androidsound is what the audio driver and the Activity of an Android
// app tell each other (ADR-386): AAudio plays without Java, but who may play
// now, the headphones that go away and the permission for the microphone are
// known only there. The driver and the backend import it, and not each other.
package androidsound

import "sync"

// Want is something that the driver asks of the Activity.
type Want int

const (
	Focus      Want = iota // the audio focus: answered with Gained or Refused
	Unfocus                // give it back
	Microphone             // the permission: answered with Allowed or Denied
)

// Event is what the Activity tells. Keep in step with Sound.java.
type Event int32

const (
	Gained  Event = iota // the focus that was asked for, or that a pause took
	Refused              // something that matters more has it, such as a call
	Lost                 // another app has it now
	Paused               // another one has it for a while
	Noisy                // the headphones went away: the speaker would go on
	Hidden               // the app went to the background
	Shown
	Allowed
	Denied
)

var state struct {
	mu     sync.Mutex
	ask    func(Want)
	listen func(Event)
	hidden bool
}

// Host sets what brings a Want to the Activity.
func Host(ask func(Want)) {
	state.mu.Lock()
	defer state.mu.Unlock()
	state.ask = ask
}

// Ask is false if there is no Activity to ask.
func Ask(w Want) bool {
	state.mu.Lock()
	ask := state.ask
	state.mu.Unlock()
	if ask == nil {
		return false
	}
	ask(w)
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

// Tell is called by the Activity.
func Tell(e Event) {
	state.mu.Lock()
	switch e {
	case Hidden, Shown:
		state.hidden = e == Hidden
	}
	f := state.listen
	state.mu.Unlock()
	if f != nil {
		f(e)
	}
}
