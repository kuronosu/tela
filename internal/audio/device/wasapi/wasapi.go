// Package wasapi plays and captures on Windows' audio engine, WASAPI in
// shared mode (ADR-338), called through COM without cgo.
//
// The driver and its streams are in files for every system, over the
// interfaces [system] and [endpoint]; the files for Windows implement them
// over COM, and the tests with a device whose time they move.
//
// References: Microsoft's documentation of the Core Audio APIs, Chromium's
// media/audio/win and miniaudio for the quirks.
//
// # Latency
//
// An output keeps in the engine's buffer the latency asked for and no less
// than two periods of the engine: the one it plays and the one the app has to
// answer in. What the engine and the device take comes on top, and
// [device.Stream].Latency tells the whole. The period is 10 ms; with the
// device's own format and less than 20 ms asked, IAudioClient3 gives a shorter
// one where the device's driver has it.
//
// A stream that asks for the lowest starts at 10 ms, or at two periods where
// those are longer, and goes up by half each time its samples come late.
//
// Measured on Windows 11 (26200) with the "Remote Audio" device of a remote
// session, 44.1 kHz stereo, which has no period but 10 ms and takes about
// 40 ms itself: 60 ms for anything up to 20 ms, 70 for 30, 90 for 50, 136 for
// 100 and 236 for 200, without underruns in 30 s of each. It took about 1% of
// a core up to 20 ms, 0.3% at 100 ms and 0.2% at 200 ms.
//
// # Cuts
//
// What is in the engine's buffer cannot be taken back while the stream runs. So
// the device of a stream that is cut (Config.Cuts) has three periods, the rest
// of the latency waits here, and the thread wakes each period to hand one over. A
// cut is heard 20 to 30 ms later, and what the device takes: 64 to 77 ms in all for
// a pause or a seek of a player on "Remote Audio", and no sample was out of its
// place. With two periods, and goroutines that kept every processor busy, samples
// came late; with three, only with twice as many. The device gets one more each
// time they do.
//
// It costs the wakeups, almost all of it the Go scheduler's: at 100 ms, 2.5% of a
// core in that virtual machine in place of 0.8%, both counted in cycles (the
// figures above are by the system's clock, which misses most of it). They come
// when the engine has woken the processor anyway.
//
// Stop, Reset, the samples again and Start would cost nothing until a cut. In the
// device's own format it was heard whole, if it all fitted in a period. But with
// a rate that Windows converts, Reset also clears the converter: of 150 cuts, 24
// to 89 clicked.
//
// # Threads
//
// A stream has a thread while it runs and none when it is stopped. All that
// it does with the device is done there, in order; the methods only say what
// they want, which is why none waits for the system.
//
// # Stop
//
// Windows fades a stopped stream out over one more period, and plays that
// period again, fading in, after Start: nothing of the buffer is lost.
//
// # The volume mixer
//
// It has one slider for all the streams of an app, with the app's name:
// Config.Name and Config.AppID have no place there.
//
// # When the device goes away
//
// The thread opens the stream again on the default device, or on its own one
// if only its format changed, for a few seconds, and then ends it with an
// error. What the old device had not played is lost; the position goes on
// from after it. A stopped stream moves when it starts.
package wasapi

import (
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/kuronosu/tela/internal/audio/device"
	"github.com/kuronosu/tela/internal/audio/pcm"
)

const (
	// patience is how long a running stream looks for a device.
	patience = 8 * time.Second
	// settle is the time that the events about the devices are gathered for:
	// plugging one in gives a dozen.
	settle = 50 * time.Millisecond
)

// system is what the driver needs of Windows. Its methods may be called on
// any goroutine but that of a window, whose thread COM has for itself.
type system interface {
	// now is the time that the endpoints tell theirs in.
	now() time.Time
	devices() ([]device.Info, error)
	// defaultID is the ID of the default device.
	defaultID(input bool) (string, error)
	open(request) (endpoint, error)
	// listen calls changed when a device comes, goes or changes, until stop.
	// It may be called at any time, on any thread, and must not wait.
	listen(changed func(change)) (stop func(), err error)
	// work runs f, the loop of a stream, on a thread made ready for it.
	work(f func())
	newBell() (bell, error)
	close()
}

// change is an event of the devices.
type change struct {
	// The default speaker or microphone is another.
	output, input bool
}

// bell wakes the thread of a stream.
type bell interface {
	ring()
	// wait returns when it rang, or after d.
	wait(d time.Duration)
	close()
}

// request is a stream to open on a device.
type request struct {
	device string // "" is the default one
	app    string // the name in the mixer
	input  bool
	// loopback captures what an output device plays.
	loopback bool
	// format says the stream's format on a device of that format.
	format func(dev pcm.Format) (pcm.Format, error)
	ask    time.Duration
	// grows asks for a buffer with room for more latency, if it can be had.
	grows bool
	bell  bell
}

// endpoint is a stream on a device. One goroutine at a time uses it.
type endpoint interface {
	about() about
	// queued is how many frames wait in the buffer.
	queued() (int64, error)
	// write adds samples to the buffer of an output, which has room.
	write(samples []float32) error
	// read takes the next captured frames, in buf or in a larger one that it
	// returns. No samples means that there are no more for now.
	read(buf []float32) ([]float32, capture, error)
	// heard is how many frames the speaker had played at that time, since the
	// first or the last reset.
	heard() (frames int64, at time.Time, err error)
	start() error
	stop() error
	// reset drops the buffer of a stopped stream.
	reset() error
	// wait returns when the device has played or captured a period or the
	// bell rang, whatever is first, and after limit anyway. During the first
	// nap of it only the bell counts.
	wait(nap, limit time.Duration)
	close()
}

// about is what an endpoint is like. The sizes are in frames of the stream's.
type about struct {
	id             string
	format         pcm.Format
	period, buffer int64
	// latency is that of the device and the engine, past the buffer.
	latency time.Duration
}

// capture describes the samples of an endpoint.read.
type capture struct {
	at     time.Time // of the first one; zero when the device does not know
	missed bool      // samples were lost before these
}

// Driver is the connection of an app to the audio engine.
type Driver struct {
	sys      system
	app      string
	closing  chan struct{}
	released chan struct{} // closed when Close has let go of everything
	users    sync.WaitGroup

	listening sync.Mutex // held while listen and its stop run
	listeners int
	deafen    func()

	mu       sync.Mutex
	streams  []*stream
	closed   bool
	watchers []*watcher
	checking bool // a goroutine looks at the devices
	again    bool // and must look once more
	known    []device.Info
}

type watcher struct {
	mu      sync.Mutex // held while changed runs
	stopped bool
	changed func()
}

func newDriver(sys system, app string) *Driver {
	return &Driver{sys: sys, app: app, closing: make(chan struct{}), released: make(chan struct{})}
}

// Name implements device.Driver.
func (d *Driver) Name() string { return "wasapi" }

// away runs f on a goroutine of its own and waits for it: the caller's may be
// a window's, on a thread whose COM is not ours.
func away(f func()) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		f()
	}()
	<-done
}

// OpenOutput implements device.Driver.
func (d *Driver) OpenOutput(cfg device.Config) (device.Stream, error) {
	return d.open(cfg, false, false)
}

// OpenInput implements device.Driver. Windows asks the user nothing: its
// privacy settings either let desktop apps use the microphone or do not.
func (d *Driver) OpenInput(cfg device.Config) (device.Stream, error) { return d.open(cfg, true, false) }

// OpenLoopback captures what the default output plays, for the tests that listen
// to it.
func (d *Driver) OpenLoopback(cfg device.Config) (device.Stream, error) {
	return d.open(cfg, true, true)
}

func (d *Driver) open(cfg device.Config, input, loopback bool) (device.Stream, error) {
	if cfg.Process == nil {
		_, err := cfg.Resolve(pcm.Format{})
		return nil, err
	}
	if !d.enter() {
		return nil, device.ErrClosed
	}
	var s *stream
	var err error
	away(func() { s, err = newStream(d, cfg, input, loopback) })
	if err != nil {
		d.users.Done()
		return nil, err
	}
	d.mu.Lock()
	closed := d.closed
	if !closed {
		d.streams = append(d.streams, s)
	}
	d.mu.Unlock()
	if closed {
		s.Close()
		return nil, device.ErrClosed
	}
	return s, nil
}

// enter counts a user of the system, for users.Done at its end. It is false
// once the driver is closed.
func (d *Driver) enter() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return false
	}
	d.users.Add(1)
	return true
}

// listen asks the system for the events of the devices, and unlisten ends it
// with the last one who asked.
func (d *Driver) listen() error {
	d.listening.Lock()
	defer d.listening.Unlock()
	if d.listeners == 0 {
		stop, err := d.sys.listen(d.changed)
		if err != nil {
			return err
		}
		d.deafen = stop
	}
	d.listeners++
	return nil
}

func (d *Driver) unlisten() {
	d.listening.Lock()
	defer d.listening.Unlock()
	if d.listeners--; d.listeners == 0 {
		d.deafen()
	}
}

// changed is an event of the devices, on a thread of the system's.
func (d *Driver) changed(c change) {
	d.mu.Lock()
	for _, s := range d.streams {
		s.changed(c)
	}
	d.mu.Unlock()
	d.look()
}

// forget takes a closed stream off the list.
func (d *Driver) forget(s *stream) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.streams = slices.DeleteFunc(d.streams, func(x *stream) bool { return x == s })
}

// Close implements device.Driver. The system's side ends in the background.
func (d *Driver) Close() error {
	d.mu.Lock()
	if d.closed {
		d.mu.Unlock()
		return nil
	}
	d.closed = true
	close(d.closing)
	streams, watchers := slices.Clone(d.streams), slices.Clone(d.watchers)
	d.mu.Unlock()
	for _, s := range streams {
		s.Close()
	}
	for _, w := range watchers {
		d.unwatch(w)
	}
	go func() {
		d.users.Wait()
		d.sys.close()
		close(d.released)
	}()
	return nil
}

// Devices implements device.Driver.
func (d *Driver) Devices() ([]device.Info, error) {
	if !d.enter() {
		return nil, device.ErrClosed
	}
	defer d.users.Done()
	var list []device.Info
	var err error
	away(func() { list, err = d.sys.devices() })
	if err != nil {
		return nil, fmt.Errorf("listing the audio devices: %w", err)
	}
	// The default ones first, and the speakers before the microphones.
	rank := func(i device.Info) (r int) {
		if !i.Default {
			r = 2
		}
		if i.Input {
			r++
		}
		return r
	}
	slices.SortStableFunc(list, func(a, b device.Info) int { return rank(a) - rank(b) })
	return list, nil
}

// Watch implements device.Driver.
func (d *Driver) Watch(changed func()) (stop func(), err error) {
	if !d.enter() {
		return nil, device.ErrClosed
	}
	away(func() { err = d.listen() })
	if err != nil {
		d.users.Done()
		return nil, fmt.Errorf("watching the audio devices: %w", err)
	}
	w := &watcher{changed: changed}
	d.mu.Lock()
	d.watchers = append(d.watchers, w)
	first := len(d.watchers) == 1 && !d.checking
	if first {
		d.checking = true // the list below is the first one
	}
	d.mu.Unlock()
	if !first {
		return func() { d.unwatch(w) }, nil
	}
	list, err := d.Devices()
	d.mu.Lock()
	d.known = list
	d.checking = false
	again := d.again
	d.again = false
	d.mu.Unlock()
	if err != nil {
		d.unwatch(w)
		return nil, err
	}
	if again {
		d.look()
	}
	return func() { d.unwatch(w) }, nil
}

func (d *Driver) unwatch(w *watcher) {
	d.mu.Lock()
	n := len(d.watchers)
	d.watchers = slices.DeleteFunc(d.watchers, func(x *watcher) bool { return x == w })
	here := len(d.watchers) < n
	d.mu.Unlock()
	if here {
		go func() {
			d.unlisten()
			d.users.Done()
		}()
	}
	w.mu.Lock()
	w.stopped = true
	w.mu.Unlock()
}

// look compares the devices with the last list, on another goroutine: the
// system also tells of properties that the list does not have.
func (d *Driver) look() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.watchers) == 0 || d.closed {
		return
	}
	if d.checking {
		d.again = true
		return
	}
	d.checking = true
	go d.check()
}

func (d *Driver) check() {
	for {
		select {
		case <-d.closing:
			return
		case <-time.After(settle):
		}
		d.mu.Lock()
		d.again = false
		d.mu.Unlock()
		list, err := d.Devices()
		d.mu.Lock()
		changed := err == nil && !slices.Equal(list, d.known)
		if changed {
			d.known = list
		}
		watchers := slices.Clone(d.watchers)
		d.mu.Unlock()
		if changed {
			for _, w := range watchers {
				w.mu.Lock()
				if !w.stopped {
					w.changed()
				}
				w.mu.Unlock()
			}
		}
		d.mu.Lock()
		if !d.again {
			d.checking = false
			d.mu.Unlock()
			return
		}
		d.mu.Unlock()
	}
}

// lastGone is the error of a stream that found no device for a while.
func lastGone(err error) error {
	if errors.Is(err, device.ErrNoDevice) {
		return err
	}
	return fmt.Errorf("the audio device went away: %w", err)
}

var (
	_ device.Driver = (*Driver)(nil)
	_ device.Stream = (*stream)(nil)
	_ device.Cutter = (*stream)(nil)
)
