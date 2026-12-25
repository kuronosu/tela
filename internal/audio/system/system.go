// Package system is what package audio plays and captures on (ADR-339): the
// process's driver, opened when something first needs it and closed a while
// after nothing does, or in telatest the fake devices of one app.
//
// # Goroutines and tests
//
// What plays runs on goroutines ([Worker], [Bell]), and what a test hears must
// not depend on how fast they run. So a System counts those that have
// something to do, from the call that wakes one to the moment it waits again,
// and telatest passes the time of the fake devices only while [System.Busy]
// says that there are none.
package system

import (
	"errors"
	"fmt"
	"os"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kuronosu/tela/internal/audio/device"
	"github.com/kuronosu/tela/internal/audio/device/auto"
)

// Key is the key of the service of an app (core.Options.Services) that holds
// its own *System.
var Key any = new(byte)

// lingerTime is how long the driver of the process stays open with nothing on
// it: the next sound of an app that plays short ones finds it there.
const lingerTime = 10 * time.Second

// System is where an app plays and captures.
type System struct {
	// Await, after an Acquire that failed, calls changed when another may not;
	// it returns nil when there is nothing to wait for. It may be nil.
	Await func(changed func()) (stop func())

	open   func(app, id string) (device.Driver, error)
	linger time.Duration
	pacer  device.Pacer // nil: device.Realtime

	opening sync.Mutex // one at a time

	mu      sync.Mutex
	driver  device.Driver // nil while there is none
	users   int
	closing *time.Timer
	ended   bool
	members []Member

	holds map[*byte]func() bool // Hold

	working atomic.Int64
	test    bool
	outside map[*byte]time.Time // Outside, since when, in a test
}

// New returns a System whose driver open connects to.
func New(open func(app, id string) (device.Driver, error)) *System {
	return &System{open: open, linger: lingerTime}
}

// NewTest returns the System of an app under test, on fake devices.
func NewTest(f *device.Fake) *System {
	s := New(func(string, string) (device.Driver, error) { return f, nil })
	s.test = true
	s.pacer = f
	return s
}

// Pacer is the clock of what runs at the time of the sound without a device:
// the machine's, or the fake devices' in a test.
func (s *System) Pacer() device.Pacer {
	if s.pacer == nil {
		return device.Realtime
	}
	return s.pacer
}

// None is the System of a tree that nobody will hear: what plays on it waits
// forever for a device, without an error.
var None = &System{}

// Process returns the System of the process. In the binary of a test, which
// must not make a sound, its driver does not open. It is a function and not a
// sync.OnceValue variable, whose closure an init would make: the drivers are
// linked only into an app that plays or records.
func Process() *System {
	process.once.Do(func() {
		if testBinary() {
			process.s = New(func(string, string) (device.Driver, error) {
				return nil, fmt.Errorf("%w: a test plays on no device of the machine; mount the app with telatest, whose App.Audio plays the speakers and the microphone", device.ErrNoDevice)
			})
			return
		}
		process.s = New(auto.Open)
		process.s.Await = auto.Await
	})
	return process.s
}

var process struct {
	once sync.Once
	s    *System
}

// testBinary tells a binary of go test, as core.ReleaseBuild does.
func testBinary() bool {
	if bi, ok := debug.ReadBuildInfo(); ok && strings.HasSuffix(bi.Path, ".test") {
		return true
	}
	return strings.HasSuffix(strings.TrimSuffix(os.Args[0], ".exe"), ".test")
}

// Silent tells None.
func (s *System) Silent() bool { return s == None }

// ErrEnded is the error of a System after End.
var ErrEnded = errors.New("the app ended")

// Acquire returns the driver, opening it if it is not, until Release. It
// blocks while the system answers. app and id name the app in the system's
// mixer; those of the first call stay.
func (s *System) Acquire(app, id string) (device.Driver, error) {
	s.opening.Lock()
	defer s.opening.Unlock()
	s.mu.Lock()
	if s.ended {
		s.mu.Unlock()
		return nil, ErrEnded
	}
	if s.driver != nil {
		s.users++
		s.mu.Unlock()
		return s.driver, nil
	}
	s.mu.Unlock()
	d, err := s.open(app, id)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.driver = d
	s.users++
	return d, nil
}

// Release ends the use of the driver of an Acquire.
func (s *System) Release() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.users--; s.users > 0 || s.test {
		return
	}
	if s.closing != nil {
		s.closing.Reset(s.linger)
		return
	}
	s.closing = time.AfterFunc(s.linger, s.rest)
}

// rest closes the driver if nothing uses it.
func (s *System) rest() {
	s.opening.Lock()
	defer s.opening.Unlock()
	s.mu.Lock()
	d := s.driver
	if s.users > 0 {
		d = nil
	} else {
		s.driver = nil
	}
	s.mu.Unlock()
	if d != nil {
		d.Close()
	}
}

// ---- What plays ----

// State is what a [Member] does.
type State uint8

const (
	// Idle costs nothing: paused, ended, stopped.
	Idle State = iota
	// Waiting has no data to play: it comes from a goroutine.
	Waiting
	// Running plays or captures.
	Running
	// Ending plays the last milliseconds of a sound that was paused or closed.
	Ending
)

// Member is a player or a stream of the System.
type Member interface {
	// State says what it does, and what it is, for people.
	State() (State, string)
	// Refresh tells the application where it is now.
	Refresh()
	// End closes it at once.
	End()
}

// Join adds a member, and Leave takes it out.
func (s *System) Join(m Member) {
	if s == None {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.members = append(s.members, m)
}

func (s *System) Leave(m Member) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, x := range s.members {
		if x == m {
			s.members = append(s.members[:i:i], s.members[i+1:]...)
			return
		}
	}
}

// Members returns the open members, in the order they joined.
func (s *System) Members() []Member {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Member(nil), s.members...)
}

// End closes every member; nothing opens after it.
func (s *System) End() {
	s.mu.Lock()
	s.ended = true
	s.mu.Unlock()
	for _, m := range s.Members() {
		m.End()
	}
}

// Hold says, until done is called, that something has work left when the app
// ends: while ending reports it, [System.Rest] waits.
func (s *System) Hold(ending func() bool) (done func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.holds == nil {
		s.holds = map[*byte]func() bool{}
	}
	k := new(byte)
	s.holds[k] = ending
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.holds, k)
	}
}

// How long Rest waits for a fade, which takes the latency of its device, and for
// what Hold says.
const (
	fadeLimit = 300 * time.Millisecond
	holdLimit = 2 * time.Second
)

// Rest waits, when the app ended and before its process does, for what that
// would cut: the fades of the players that closed, which would be clicks, and the
// files of the recordings. With nothing of it, it returns at once.
func (s *System) Rest() {
	for start := time.Now(); time.Since(start) < s.unfinished(); {
		time.Sleep(time.Millisecond)
	}
}

// unfinished is how long to wait for what is not finished, 0 for nothing.
func (s *System) unfinished() time.Duration {
	s.mu.Lock()
	for _, ending := range s.holds {
		if ending() {
			s.mu.Unlock()
			return holdLimit
		}
	}
	s.mu.Unlock()
	for _, m := range s.Members() {
		if state, _ := m.State(); state == Ending {
			return fadeLimit
		}
	}
	return 0
}

// ---- The goroutines ----

// patience is how long a goroutine in code of the app's counts as working.
const patience = 50 * time.Millisecond

func (s *System) begin() { s.working.Add(1) }
func (s *System) done()  { s.working.Add(-1) }

// Busy reports whether a goroutine has something to do: not those that have
// been for a while in code of the app's that may wait forever ([System.Outside]).
func (s *System) Busy() bool {
	n := s.working.Load()
	if n == 0 {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, since := range s.outside {
		if time.Since(since) > patience {
			n--
		}
	}
	return n > 0
}

// Touch gives the goroutines in code of the app's another while to come
// back: the test may have just given them what they waited for.
func (s *System) Touch() {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for k := range s.outside {
		s.outside[k] = now
	}
}

// Outside says that the goroutine goes into code of the app's that may wait,
// such as the reader of a stream, until back is called.
func (s *System) Outside() (back func()) {
	if !s.test {
		return func() {}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.outside == nil {
		s.outside = map[*byte]time.Time{}
	}
	k := new(byte)
	s.outside[k] = time.Now()
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.outside, k)
	}
}

// Worker runs a function on a goroutine that exists only while it has
// something to do or to wait for.
type Worker struct {
	sys  *System
	work func() (stay bool)
	wake chan struct{}

	mu      sync.Mutex
	alive   bool
	waiting bool
	again   bool
}

// Worker returns a Worker whose work does all there is to do and returns
// whether its goroutine waits for the next call of Poke or Ring, or ends.
func (s *System) Worker(work func() (stay bool)) *Worker {
	return &Worker{sys: s, work: work, wake: make(chan struct{}, 1)}
}

// Poke makes work run once more after now, starting its goroutine if it is
// not there. It never blocks, from any goroutine.
func (w *Worker) Poke() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.alive {
		w.ring()
		return
	}
	w.alive = true
	w.sys.begin()
	go w.run()
}

// Ring is Poke for a goroutine that is there, and does nothing if it ended.
// It does not allocate: the process functions of the devices call it.
func (w *Worker) Ring() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.alive {
		w.ring()
	}
}

// Alive reports whether its goroutine is there.
func (w *Worker) Alive() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.alive
}

func (w *Worker) ring() {
	if !w.waiting {
		w.again = true
		return
	}
	w.waiting = false
	w.sys.begin()
	w.wake <- struct{}{}
}

func (w *Worker) run() {
	for {
		stay := w.work()
		w.mu.Lock()
		switch {
		case w.again:
			w.again = false
			w.mu.Unlock()
		case stay:
			w.waiting = true
			w.mu.Unlock()
			w.sys.done()
			<-w.wake
		default:
			w.alive = false
			w.mu.Unlock()
			w.sys.done()
			return
		}
	}
}

// Bell wakes the one goroutine that waits for it, which is not the System's
// but the caller's: it counts as working from a Ring to its next Wait.
type Bell struct {
	sys  *System
	wake chan struct{}

	mu            sync.Mutex
	rung, waiting bool
}

// Bell returns a Bell for the calling goroutine, which counts as working
// until it calls End.
func (s *System) Bell() *Bell {
	s.begin()
	return &Bell{sys: s, wake: make(chan struct{}, 1)}
}

// Ring wakes the goroutine, now or at its next Wait. It never blocks and
// does not allocate.
func (b *Bell) Ring() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.waiting {
		b.rung = true
		return
	}
	b.waiting = false
	b.sys.begin()
	b.wake <- struct{}{}
}

// Wait returns at the next Ring, or when done is closed.
func (b *Bell) Wait(done <-chan struct{}) {
	b.mu.Lock()
	if b.rung {
		b.rung = false
		b.mu.Unlock()
		return
	}
	b.waiting = true
	b.mu.Unlock()
	b.sys.done()
	select {
	case <-b.wake:
		return
	case <-done:
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.waiting { // a Ring came too
		<-b.wake
		return
	}
	b.waiting = false
	b.sys.begin()
}

// End says that the goroutine goes on with something else.
func (b *Bell) End() { b.sys.done() }
