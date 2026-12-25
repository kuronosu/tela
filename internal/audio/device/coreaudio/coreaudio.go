//go:build darwin || linux

// Package coreaudio plays and captures on macOS (ADR-338): an AUHAL audio
// unit for each stream, through purego (system_darwin.go). All that needs no
// Mac builds on Linux too, where the tests run it on a scripted CoreAudio.
//
// On iOS (ADR-386, experimental) the units are RemoteIO's, on the one route
// that AVAudioSession tells (system_ios.go), and they run while the app has
// the phone's sound (session.go): a call or the background makes the streams
// wait. The rest below holds there too.
//
// On Android (ADR-386, experimental) nothing is CoreAudio's: AAudio is below the
// same streams (system_android.go), with procs in Go (softproc.go).
//
// References: Apple's headers of the macOS 15.5 SDK, its Technical Note
// TN2091, and, for what they do not say, Chromium's media/audio (BSD),
// Mozilla's cubeb-coreaudio-rs (ISC), PortAudio and miniaudio. Nothing is
// ported from them.
//
// # AudioUnit, not AudioQueue
//
// An AudioQueue would do without the code on the real-time thread, since the
// system's own copies its buffers. But it tells neither what it skipped nor
// the frame of a time after a pause or a reset (Ebitengine's oto guesses it),
// it pads the latency by an amount it does not say, and how it follows a
// device that goes away is its own. With a unit the samples wait in a ring of
// ours (ring.go): Stop, Flush, a move and the position are what we make them,
// and the tests show it.
//
// The unit's callback must not be a Go function: see [ring].
//
// # Latency
//
// What [device.Stream].Latency tells is the sum of the ring, the device's
// cycle, its safety offset and its latency and that of its stream, as the
// system says them. The cycle (kAudioDevicePropertyBufferFrameSize) is a
// setting of each process, so other apps keep theirs; the streams of this one
// on the same device share the smallest.
//
// # Cuts
//
// What waits in the ring can be changed, but for what the cycle under way and one
// that may begin meanwhile read: a cut takes back the rest, and what Process gives
// then is written over it (ring.put says why no cycle finds it half done). It is
// heard one to two cycles later, and what the device takes. The cycle of a stream
// that is cut is at most 11 ms, so that this is 24 to 35 ms with the speakers of
// the tests; no Mac has said it yet.
//
// # Overloads
//
// CoreAudio tells of the cycles a device skips on its real-time thread
// (AudioHardware.h, AudioObjectAddPropertyListenerBlock), where Go cannot
// listen. They show as a hole between the times of the cycles instead.
package coreaudio

import (
	"errors"
	"fmt"
	"runtime"
	"slices"
	"sync"
	"time"

	"github.com/kuronosu/tela/internal/audio/device"
	"github.com/kuronosu/tela/internal/audio/pcm"
)

const (
	// patience is how long a stream without a device looks for one.
	patience = 5 * time.Second
	// stall is how long a running unit may go without a cycle before it is
	// opened again, and stalls how many times in a row. Waking from sleep can
	// leave one like that, and a Bluetooth device may take seconds to start.
	stall  = 3 * time.Second
	stalls = 3
	// settle is the time that the changes of the devices are gathered for.
	settle = 50 * time.Millisecond
)

// Driver opens streams on CoreAudio. While nothing is open and nobody watches
// it has no listener, no goroutine and no unit.
type Driver struct {
	sys      system
	patience time.Duration // the constants, but in tests
	stall    time.Duration

	// listening guards what the system was asked to tell: by object, how to
	// stop it. It is held while the system is asked, so no listener takes it.
	listening sync.Mutex
	stops     map[uint32]func()

	// buffering guards the cycles that the streams want of each device. It is
	// held while the system is asked.
	buffering sync.Mutex
	wants     map[uint32]map[*stream]uint32
	gave      map[uint32][2]uint32 // what was asked of a device, and what it has

	asking sync.Mutex // one question about the microphone at a time

	mu        sync.Mutex
	streams   []*stream
	watchers  []*watcher
	closed    bool
	closing   chan struct{}
	attending bool // a goroutine looks at the devices
	again     bool // and must look once more
	listed    bool // known is what the watchers know of
	known     []device.Info
	busy      int           // goroutines that ask the system
	draining  bool          // no more of them come
	idle      chan struct{} // closed when there are none by then
}

type watcher struct {
	mu      sync.Mutex // held while changed runs
	stopped bool
	changed func()
}

func newDriver(sys system) *Driver {
	return &Driver{
		sys: sys, patience: patience, stall: stall,
		stops: map[uint32]func(){}, wants: map[uint32]map[*stream]uint32{}, gave: map[uint32][2]uint32{},
		closing: make(chan struct{}), idle: make(chan struct{}),
	}
}

// Name implements device.Driver.
func (d *Driver) Name() string {
	if runtime.GOOS == "android" {
		return "aaudio"
	}
	return "coreaudio"
}

// spawn runs f on a goroutine that Close waits for.
func (d *Driver) spawn(f func()) {
	d.mu.Lock()
	d.busy++
	d.mu.Unlock()
	go func() {
		defer d.done()
		f()
	}()
}

// done is the end of what busy counts.
func (d *Driver) done() {
	d.mu.Lock()
	d.busy--
	d.rest()
	d.mu.Unlock()
}

// rest tells Close that nothing runs. mu is held.
func (d *Driver) rest() {
	if d.draining && d.busy == 0 {
		select {
		case <-d.idle:
		default:
			close(d.idle)
		}
	}
}

func (d *Driver) isClosed() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.closed
}

// OpenOutput implements device.Driver.
func (d *Driver) OpenOutput(cfg device.Config) (device.Stream, error) { return d.open(cfg, true) }

// OpenInput implements device.Driver. It waits for the user's answer when the
// system asks for the microphone.
func (d *Driver) OpenInput(cfg device.Config) (device.Stream, error) { return d.open(cfg, false) }

func (d *Driver) open(cfg device.Config, out bool) (device.Stream, error) {
	if cfg.Process == nil {
		_, err := cfg.Resolve(pcm.Format{})
		return nil, err
	}
	if d.isClosed() {
		return nil, device.ErrClosed
	}
	h, err := d.pick(cfg.Device, out, true)
	if err != nil {
		return nil, err
	}
	f, err := cfg.Resolve(pcm.Format{Rate: h.rate, Channels: h.channels})
	if err != nil {
		return nil, err
	}
	if !out {
		d.asking.Lock()
		err := d.sys.askMicrophone()
		d.asking.Unlock()
		if err != nil {
			return nil, err
		}
	}
	s := newStream(d, cfg, out, f)
	d.mu.Lock()
	if d.closed {
		d.mu.Unlock()
		s.wake.close()
		return nil, device.ErrClosed
	}
	d.streams = append(d.streams, s)
	d.busy++ // Close waits for this unit too
	d.mu.Unlock()
	d.look() // and listen: what changes from here on is seen
	err = s.first()
	if d.isClosed() {
		err = device.ErrClosed
	} else if err != nil {
		err = fmt.Errorf("opening an audio stream: %w", err)
	}
	if err != nil {
		s.Close()
	}
	d.done()
	if err != nil {
		return nil, err
	}
	return s, nil
}

// pick returns the device of a name, or the default one when it has no name
// or, unless it is the first time (strict), when that one is not there. A
// device that comes back is picked again.
func (d *Driver) pick(name string, out, strict bool) (hardware, error) {
	if name != "" {
		if id := d.sys.find(name); id != 0 {
			if h, err := d.sys.describe(id, !out); err == nil && h.alive && h.channels > 0 {
				return h, nil
			}
		}
		if strict {
			return hardware{}, fmt.Errorf("%w %q", device.ErrNoDevice, name)
		}
	}
	id := d.sys.byDefault(!out)
	if id == 0 {
		return hardware{}, fmt.Errorf("%w: the system has no default one", device.ErrNoDevice)
	}
	h, err := d.sys.describe(id, !out)
	if err != nil {
		return hardware{}, noDevice(err)
	}
	if !h.alive || h.channels == 0 {
		return hardware{}, fmt.Errorf("%w: %q is not working", device.ErrNoDevice, h.name)
	}
	return h, nil
}

func noDevice(err error) error {
	if errors.Is(err, device.ErrNoDevice) {
		return err
	}
	return fmt.Errorf("%w: %w", device.ErrNoDevice, err)
}

// want sets the cycle that a stream wants of a device, 0 for none any more,
// and returns the one the device has.
func (d *Driver) want(s *stream, h *hardware, frames uint32) uint32 {
	d.buffering.Lock()
	defer d.buffering.Unlock()
	all := d.wants[h.id]
	if all == nil {
		all = map[*stream]uint32{}
		d.wants[h.id] = all
	}
	if frames == 0 {
		delete(all, s)
	} else {
		all[s] = frames
	}
	least := uint32(0)
	for _, n := range all {
		if least == 0 || n < least {
			least = n
		}
	}
	if least == 0 {
		delete(d.wants, h.id)
		delete(d.gave, h.id)
		return h.buffer
	}
	// To ask again for what the device rounds would go on for ever: each
	// change of it is told.
	if frames != 0 && (least == h.buffer || d.gave[h.id] == [2]uint32{least, h.buffer}) {
		return h.buffer
	}
	got := d.sys.setBuffer(h.id, least)
	d.gave[h.id] = [2]uint32{least, got}
	if got != h.buffer {
		for o := range all {
			if o != s {
				o.poke() // its latency is another one
			}
		}
	}
	return got
}

// forget takes a closed stream off the list.
func (d *Driver) forget(s *stream) {
	d.mu.Lock()
	d.streams = slices.DeleteFunc(d.streams, func(x *stream) bool { return x == s })
	d.mu.Unlock()
	d.look() // perhaps nobody needs the listeners
}

// Close implements device.Driver. It waits a moment for the units to end.
func (d *Driver) Close() error {
	d.mu.Lock()
	if d.closed {
		d.mu.Unlock()
		return nil
	}
	d.closed = true
	close(d.closing)
	streams, watchers := slices.Clone(d.streams), d.watchers
	d.watchers = nil
	d.mu.Unlock()
	for _, s := range streams {
		s.Close()
	}
	for _, w := range watchers {
		w.stop()
	}
	d.mu.Lock()
	d.draining = true
	d.rest()
	d.mu.Unlock()
	select {
	case <-d.idle:
	case <-time.After(3 * time.Second): // a device that does not answer
	}
	d.listen()
	return nil
}

// Devices implements device.Driver. A device's ID is its UID; one that plays
// and captures, such as a headset, is listed twice with the same.
func (d *Driver) Devices() ([]device.Info, error) {
	if d.isClosed() {
		return nil, device.ErrClosed
	}
	ids, err := d.sys.devices()
	if err != nil {
		return nil, fmt.Errorf("listing the audio devices: %w", err)
	}
	defaults := [2]uint32{d.sys.byDefault(false), d.sys.byDefault(true)}
	var first, rest []device.Info
	for i, input := range []bool{false, true} {
		for _, id := range ids {
			h, err := d.sys.describe(id, input)
			if err != nil || !h.alive || h.channels == 0 {
				continue // it has just gone, or has nothing in this direction
			}
			info := device.Info{
				ID: h.uid, Name: h.name, Input: input, Default: id == defaults[i],
				Format: pcm.Format{Rate: h.rate, Channels: h.channels},
			}
			if info.Default {
				first = append(first, info)
			} else {
				rest = append(rest, info)
			}
		}
	}
	return append(first, rest...), nil
}

// Watch implements device.Driver.
func (d *Driver) Watch(changed func()) (stop func(), err error) {
	w := &watcher{changed: changed}
	d.mu.Lock()
	if d.closed {
		d.mu.Unlock()
		return nil, device.ErrClosed
	}
	d.watchers = append(d.watchers, w)
	d.mu.Unlock()
	stop = func() { d.unwatch(w) }
	// Listen first, and then list: what changes from here on is told.
	d.listen()
	list, err := d.Devices()
	if err != nil {
		stop()
		return nil, err
	}
	d.mu.Lock()
	if !d.listed {
		d.listed, d.known = true, list
	}
	d.mu.Unlock()
	return stop, nil
}

func (d *Driver) unwatch(w *watcher) {
	d.mu.Lock()
	d.watchers = slices.DeleteFunc(d.watchers, func(x *watcher) bool { return x == w })
	d.listed = d.listed && len(d.watchers) > 0
	d.mu.Unlock()
	w.stop()
	d.look()
}

func (w *watcher) stop() {
	w.mu.Lock()
	w.stopped = true
	w.mu.Unlock()
}

// listen makes the system tell of what the driver needs now: nothing without
// streams and watchers, else the list of the devices and each of them.
func (d *Driver) listen() {
	d.listening.Lock()
	defer d.listening.Unlock()
	d.mu.Lock()
	needed := !d.closed && (len(d.streams) > 0 || len(d.watchers) > 0)
	d.mu.Unlock()
	objects := map[uint32]bool{}
	if needed {
		objects[0] = true
		if d.stops[0] == nil {
			d.stops[0] = d.sys.listen(0, d.look) // before the list is read
		}
		if ids, err := d.sys.devices(); err == nil {
			for _, id := range ids {
				objects[id] = true
			}
		}
	}
	for id, stop := range d.stops {
		if !objects[id] {
			stop()
			delete(d.stops, id)
		}
	}
	for id := range objects {
		if d.stops[id] == nil {
			d.stops[id] = d.sys.listen(id, d.look)
		}
	}
}

// look has a goroutine look at the devices: they, or who needs them, changed.
// It is called by the system's threads too.
func (d *Driver) look() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return // Close ends what is left
	}
	d.again = true
	if !d.attending {
		d.attending = true
		d.busy++
		go d.attend()
	}
}

func (d *Driver) attend() {
	for {
		d.mu.Lock()
		if !d.again || d.closed {
			d.attending = false
			d.busy--
			d.rest()
			d.mu.Unlock()
			return
		}
		d.again = false
		streams, watched := slices.Clone(d.streams), len(d.watchers) > 0
		d.mu.Unlock()
		d.listen()
		for _, s := range streams {
			s.poke()
		}
		if !watched {
			continue
		}
		select {
		case <-d.closing:
			continue
		case <-time.After(settle):
		}
		list, err := d.Devices()
		d.mu.Lock()
		changed := err == nil && d.listed && !slices.Equal(list, d.known)
		if changed {
			d.known = list
		}
		watchers := slices.Clone(d.watchers)
		d.mu.Unlock()
		if !changed {
			continue
		}
		for _, w := range watchers {
			w.mu.Lock()
			if !w.stopped {
				w.changed()
			}
			w.mu.Unlock()
		}
	}
}
