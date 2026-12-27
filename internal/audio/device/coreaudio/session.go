//go:build darwin || linux

package coreaudio

import (
	"errors"
	"sync"
	"time"
)

// AVAudioSession is an app's claim to the phone's sound: what it plays (the
// category), and from when to when (active). While another one has it, the
// units do not run. session keeps the claim for the units there are, and turns
// what the system tells of it into system.held and system.yields. What needs a
// phone is in system_ios.go. Android's audio focus is the same kind of claim,
// without categories (system_android.go).
//
// The category is Playback, which sounds with the silent switch on, and
// PlayAndRecord only while an input is open: it changes how the speaker sounds
// and makes Bluetooth headphones worse.

const (
	// restful is how long the session stays active with nothing that plays: a
	// pause of the user, or the time between two short sounds, does not bring
	// back what another app played.
	restful = 2 * time.Second
	// regret is how long after the app is in front again an interruption may
	// take to end. Not all have an end (AVAudioSession.h; Apple's "Handling
	// audio interruptions"): another app may have gone on with its own music.
	regret = time.Second
	// again is when what was refused is tried again: there is a call, whose
	// end nobody tells an app that had no sound when it came.
	again = 2 * time.Second
	// leaving is how long the app waits for its units to stop as it goes to the
	// background, on the main thread. The system allows about five seconds.
	leaving = 500 * time.Millisecond
)

// claim is what a session asks of AVAudioSession. The calls may take long.
type claim interface {
	// category sets Playback, or PlayAndRecord.
	category(record bool) error
	// activate makes the session active. The error is errRefused if something
	// that matters more has the sound.
	activate() error
	// deactivate ends it, and tells the other apps, which may go on.
	deactivate()
}

var (
	errRefused = errors.New("another app, or a call, has the sound")
	errHeld    = errors.New("the system keeps the sound for a while")
)

type session struct {
	claim claim
	// background tells that the app plays on in the background: its Info.plist
	// says so.
	background bool

	// busy is held while the system is asked, so nothing that the system tells
	// of takes it.
	busy     sync.Mutex
	set      bool // the category was set, to record or not
	record   bool
	active   bool
	activeIn uint32 // the era it was made active in
	running  int
	inputs   int
	rest     *time.Timer

	mu          sync.Mutex
	era         uint32 // goes up when the system stopped the units, or lost them
	reset       bool   // it forgot the category
	interrupted bool   // these four: held
	hidden      bool
	lost        bool
	refused     bool
	taken       bool // interrupted is for good: another app has the sound now
	yielded     uint64
	listeners   map[int]func()
	last        int
}

func (s *session) held() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.heldLocked()
}

func (s *session) heldLocked() bool { return s.interrupted || s.hidden || s.lost || s.refused }

func (s *session) yields() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.yielded
}

// current is the era: a unit of another one does not run any more.
func (s *session) current() uint32 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.era
}

func (s *session) listen(changed func()) (stop func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.last++
	n := s.last
	if s.listeners == nil {
		s.listeners = map[int]func(){}
	}
	s.listeners[n] = changed
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.listeners, n)
	}
}

// tell changes the state, and tells the listeners.
func (s *session) tell(change func()) {
	s.mu.Lock()
	change()
	calls := make([]func(), 0, len(s.listeners))
	for _, f := range s.listeners {
		calls = append(calls, f)
	}
	s.mu.Unlock()
	for _, f := range calls {
		f()
	}
}

// ---- What the units ask for ----

// choose sets the category that the open units need. busy is held.
func (s *session) choose() error {
	s.mu.Lock()
	if s.reset {
		s.reset, s.set = false, false
	}
	s.mu.Unlock()
	record := s.inputs > 0
	if s.set && s.record == record {
		return nil
	}
	if err := s.claim.category(record); err != nil {
		return err
	}
	s.set, s.record = true, record
	return nil
}

// input is called when an input opens, and when it is closed. An error of the
// category is told by begin.
func (s *session) input(open bool) {
	s.busy.Lock()
	defer s.busy.Unlock()
	if open {
		s.inputs++
	} else {
		s.inputs--
	}
	_ = s.choose()
}

// on tells whether the session is active. busy is held.
func (s *session) on() bool { return s.active && s.activeIn == s.current() }

// begin makes the session active for a unit that is about to start, and end is
// for one that stopped.
func (s *session) begin() error {
	s.busy.Lock()
	defer s.busy.Unlock()
	s.mu.Lock()
	held, era := s.heldLocked(), s.era
	s.mu.Unlock()
	if held {
		return errHeld
	}
	if err := s.choose(); err != nil {
		return err
	}
	if !s.on() {
		if err := s.claim.activate(); err != nil {
			if errors.Is(err, errRefused) {
				s.tell(func() { s.refused = true })
				time.AfterFunc(again, func() { s.tell(func() { s.refused = false }) })
			}
			return err
		}
		s.active, s.activeIn = true, era
		s.tell(func() {}) // the device's numbers are known now
	}
	s.running++
	if s.rest != nil {
		s.rest.Stop()
	}
	return nil
}

func (s *session) end() {
	s.busy.Lock()
	defer s.busy.Unlock()
	s.running--
	if s.running == 0 {
		if s.rest == nil {
			s.rest = time.AfterFunc(restful, func() {
				s.busy.Lock()
				defer s.busy.Unlock()
				s.release()
			})
		} else {
			s.rest.Reset(restful)
		}
	}
}

// release ends the session if nothing runs. busy is held.
func (s *session) release() {
	if s.running == 0 && s.on() {
		s.claim.deactivate()
		s.active = false
	}
}

// ---- What the system tells ----

// interrupt: something else took the sound, and the system stopped the units.
func (s *session) interrupt() {
	s.tell(func() {
		s.era++
		s.interrupted = true
	})
}

// resume is the end of an interruption. goOn is the system's advice.
func (s *session) resume(goOn bool) {
	s.tell(func() {
		if s.interrupted && !goOn {
			s.yielded++
		}
		s.interrupted, s.taken = false, false
	})
}

// take: another app has the sound for good, as Android says of its audio focus.
// What the user started pauses, and the rest waits until the app is used again
// (front), or starts a stream (wanted).
func (s *session) take() {
	s.tell(func() {
		s.era++
		s.yielded++
		s.interrupted, s.taken = true, true
	})
}

func (s *session) wanted() {
	s.mu.Lock()
	taken := s.taken
	s.mu.Unlock()
	if taken {
		s.tell(func() { s.interrupted, s.taken = false, false })
	}
}

// unplug: what was heard went away. stopped tells that the system stopped the
// units for it.
func (s *session) unplug(stopped bool) {
	s.tell(func() {
		s.yielded++
		if stopped {
			s.era++
		}
	})
}

// die: the system's sound server ended; revive: it is there again, and knows
// nothing (Apple's Technical Q&A QA1749).
func (s *session) die() { s.tell(func() { s.lost = true; s.era++ }) }

func (s *session) revive() {
	s.tell(func() {
		s.lost, s.interrupted, s.taken, s.reset = false, false, false, true
		s.era++
	})
}

// hide: the app went to the background. Without the background mode the system
// would freeze it in the middle of a cycle a moment later, and not tell the
// other apps: so the units stop, which hide waits for, and wait for show.
func (s *session) hide() {
	if s.background {
		return
	}
	s.tell(func() { s.hidden = true })
	for end := time.Now().Add(leaving); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if !s.busy.TryLock() {
			continue
		}
		done := s.running == 0
		s.release()
		s.busy.Unlock()
		if done {
			return
		}
	}
}

func (s *session) show() { s.tell(func() { s.hidden = false }) }

// front: the app has the user's attention again. An interruption that did not
// end by then is taken for ended a moment later: the user chose this app, but
// what it played has to be started again.
func (s *session) front() {
	s.mu.Lock()
	interrupted, era := s.interrupted, s.era
	s.mu.Unlock()
	if !interrupted {
		return
	}
	time.AfterFunc(regret, func() {
		if s.current() == era {
			s.resume(false)
		}
	})
}
