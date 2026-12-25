//go:build linux

// Package pulse plays and captures on a PulseAudio server, or on PipeWire's,
// by its native protocol over its socket (ADR-338): no library and no shared
// memory.
//
// References: PulseAudio's PROTOCOL file, pulsecore/native-common.h and
// protocol-native.c, PipeWire's module-protocol-pulse, and
// github.com/jfreymuth/pulse for the order of the fields.
//
// # Latency
//
// The server splits the latency asked for between its own buffer and the
// device's (ADJUST_LATENCY). Measured at 48 kHz stereo on a null sink, as
// [device.Stream].Latency tells it:
//
//	asked           10   20   30   50  100  200 ms
//	PulseAudio 17   10   20   30   50  100  200
//	PipeWire 1.6    16   16   22   37   70  120
//
// PulseAudio gives what it is asked, so an output asks for 10 ms at least.
// PipeWire never keeps less than 16 ms (three times its pulse.min.req, 256
// samples), and the cycle of its graph, 5 to 20 ms, comes on top where the
// device does not tell of it. Beside a busy process PipeWire did not run dry in
// 30 s at 10 ms asked, and PulseAudio 0 to 2 times (never at 20); the stream
// took 1.4% to 2.2% of a core then, and 0.4% at 100.
//
// A stream that asks for the lowest starts at 20 ms and goes up by half each
// time its samples come late.
//
// The first sound may take longer. With nothing playing, PulseAudio's null
// sink has up to 2 s of silence ahead, which the first stream of any client
// waits for (pacat too); its ALSA sinks take that back, by their source. The
// position holds meanwhile, and Latency leaves it out.
//
// # When the server goes away
//
// The streams are opened again on the next server for a few seconds, where
// PipeWire or PulseAudio restart, and end with an error after them. What the
// old server had not played is lost; the position goes on from after it. Who
// watches the devices waits for a server without a limit ([Await]).
package pulse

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
	// recoverFor is how long a stream looks for a server after losing it,
	// and namedFor how much of that it waits for its own device before it
	// takes the default one: after a restart the devices come one by one.
	recoverFor = 8 * time.Second
	namedFor   = 2 * time.Second
	// settle is the time that the events about the devices are gathered for:
	// plugging one in gives a dozen.
	settle = 50 * time.Millisecond
)

// Driver is the connection of an app to the sound server.
type Driver struct {
	app, appID string
	closing    chan struct{}
	patience   time.Duration // recoverFor, but in tests

	dialing sync.Mutex // one at a time

	mu         sync.Mutex
	conn       *conn // the last one, which may have ended
	streams    []*stream
	recovering bool
	lostAt     time.Time
	closed     bool
	watchers   []*watcher
	await      func() // ends an Await, nil without one
	checking   bool   // a goroutine looks at the devices
	again      bool   // and must look once more
	known      []device.Info
}

type watcher struct {
	mu      sync.Mutex // held while changed runs
	stopped bool
	changed func()
}

// Open connects to the sound server: PULSE_SERVER, or the user's. The error
// wraps device.ErrNoDevice when there is none.
func Open(app, appID string) (*Driver, error) {
	d := &Driver{app: app, appID: appID, closing: make(chan struct{}), patience: recoverFor}
	if _, err := d.connect(); err != nil {
		return nil, err
	}
	return d, nil
}

// Name implements device.Driver.
func (d *Driver) Name() string { return "pulse" }

// connect returns the connection, a new one if the last one ended.
func (d *Driver) connect() (*conn, error) {
	d.dialing.Lock()
	defer d.dialing.Unlock()
	d.mu.Lock()
	c, closed := d.conn, d.closed
	d.mu.Unlock()
	if closed {
		return nil, device.ErrClosed
	}
	if c != nil && c.alive() {
		return c, nil
	}
	c, err := dial(d.app, d.appID)
	if err != nil {
		return nil, err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		go c.close(device.ErrClosed)
		return nil, device.ErrClosed
	}
	if !c.setHandlers(d.look, func() { d.lost(c) }) {
		return nil, fmt.Errorf("%w: %w", device.ErrNoDevice, errLost)
	}
	d.conn = c
	d.stopAwait()
	if len(d.watchers) > 0 {
		subscribe(c, true)
		go d.look() // it may have other devices
	}
	return c, nil
}

func subscribe(c *conn, yes bool) {
	mask := uint32(0)
	if yes {
		mask = subscribeSink | subscribeSource | subscribeServer
	}
	c.send(cmdSubscribe, func(p *packet) { p.u32(mask) }, nil)
}

// lost is the end of a connection: its streams look for another one.
func (d *Driver) lost(c *conn) {
	d.mu.Lock()
	d.lostAt = time.Now()
	streams := slices.Clone(d.streams)
	d.mu.Unlock()
	for _, s := range streams {
		s.lost(c)
	}
	d.recoverSoon()
}

// recoverSoon starts the goroutine that opens the streams without a server
// again, unless it runs.
func (d *Driver) recoverSoon() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.recovering && !d.closed {
		d.recovering = true
		go d.recover()
	}
}

func (d *Driver) recover() {
	wait := 20 * time.Millisecond
	for {
		d.mu.Lock()
		var orphans []*stream
		for _, s := range d.streams {
			if s.orphan() {
				orphans = append(orphans, s)
			}
		}
		watching := len(d.watchers) > 0 && !d.conn.alive() && time.Since(d.lostAt) < d.patience
		if d.closed || len(orphans) == 0 && !watching {
			d.recovering = false
			waits := !d.closed && len(d.watchers) > 0 && !d.conn.alive() && d.await == nil
			if waits {
				d.await = Await(d.returned)
			}
			d.mu.Unlock()
			if waits {
				d.returned() // it may have come back since the last attempt
			}
			return
		}
		d.mu.Unlock()
		c, err := d.connect()
		for _, s := range orphans {
			name, age := s.whereTo()
			serr := err
			if serr == nil {
				serr = s.open(c, name, reopenTimeout)
			}
			if serr != nil && age > d.patience {
				go s.fail(noDevice(serr))
			}
		}
		select {
		case <-d.closing:
		case <-time.After(wait):
		}
		wait = min(wait*2, 500*time.Millisecond)
	}
}

// returned connects to a server that may have started, for the watchers.
func (d *Driver) returned() { _, _ = d.connect() }

// stopAwait ends the wait for a server. d.mu is held.
func (d *Driver) stopAwait() {
	if d.await != nil {
		d.await()
		d.await = nil
	}
}

// noDevice gives the error of a stream that finds nothing to play on.
func noDevice(err error) error {
	if errors.Is(err, device.ErrNoDevice) {
		return err
	}
	return fmt.Errorf("%w: %w", device.ErrNoDevice, err)
}

// OpenOutput implements device.Driver.
func (d *Driver) OpenOutput(cfg device.Config) (device.Stream, error) { return d.open(cfg, true) }

// OpenInput implements device.Driver. The sound servers ask for no
// permission; a sandbox may refuse the capture.
func (d *Driver) OpenInput(cfg device.Config) (device.Stream, error) { return d.open(cfg, false) }

func (d *Driver) open(cfg device.Config, out bool) (device.Stream, error) {
	if cfg.Process == nil {
		_, err := cfg.Resolve(pcm.Format{})
		return nil, err
	}
	c, err := d.connect()
	if err != nil {
		return nil, err
	}
	info, err := c.deviceInfo(cfg.Device, !out)
	if err != nil {
		return nil, openError(cfg.Device, out, err)
	}
	if !out && cfg.Device == "" && info.isMonitor {
		// The server's last resort is what the speakers play.
		return nil, errNoMicrophone
	}
	f, err := cfg.Resolve(pcm.Format{Rate: int(info.rate), Channels: int(info.channels)})
	if err != nil {
		return nil, err
	}
	s := newStream(d, cfg, out, f)
	d.mu.Lock()
	if d.closed {
		d.mu.Unlock()
		return nil, device.ErrClosed
	}
	d.streams = append(d.streams, s)
	d.mu.Unlock()
	err = s.open(c, cfg.Device, createTimeout)
	d.mu.Lock()
	closed := d.closed
	d.mu.Unlock()
	if err != nil || closed {
		s.Close()
		if closed {
			return nil, device.ErrClosed
		}
		return nil, openError(cfg.Device, out, err)
	}
	if s.ready(); s.orphan() || !c.alive() {
		s.lost(c) // since it was opened
		d.recoverSoon()
	}
	return s, nil
}

var errNoMicrophone = fmt.Errorf("%w: there is no microphone", device.ErrNoDevice)

// openError tells what an error of the server's means for a stream on the
// device of that name.
func openError(name string, out bool, err error) error {
	switch {
	case errors.Is(err, errNoEntity) && name != "":
		return fmt.Errorf("%w %q", device.ErrNoDevice, name)
	case errors.Is(err, errNoEntity), errors.Is(err, errTimeout), errors.Is(err, errLost):
		return noDevice(err)
	case errors.Is(err, errAccess) && !out:
		return fmt.Errorf("%w: %w", device.ErrPermission, err)
	}
	return fmt.Errorf("opening an audio stream: %w", err)
}

// forget takes a closed stream off the list.
func (d *Driver) forget(s *stream) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.streams = slices.DeleteFunc(d.streams, func(x *stream) bool { return x == s })
}

// Close implements device.Driver.
func (d *Driver) Close() error {
	d.mu.Lock()
	if d.closed {
		d.mu.Unlock()
		return nil
	}
	d.closed = true
	d.stopAwait()
	close(d.closing)
	streams, c, watchers := slices.Clone(d.streams), d.conn, d.watchers
	d.watchers = nil
	d.mu.Unlock()
	for _, s := range streams {
		s.Close()
	}
	c.close(device.ErrClosed)
	for _, w := range watchers {
		w.stop()
	}
	return nil
}

// deviceInfo asks for the device of that name, "" for the default one.
func (c *conn) deviceInfo(name string, source bool) (deviceInfo, error) {
	cmd := uint32(cmdGetSinkInfo)
	if name == "" {
		name = "@DEFAULT_SINK@"
	}
	if source {
		cmd = cmdGetSourceInfo
		if name == "@DEFAULT_SINK@" {
			name = "@DEFAULT_SOURCE@"
		}
	}
	var info deviceInfo
	err := c.call(cmd, callTimeout, func(p *packet) {
		p.u32(undefined)
		p.string(name)
	}, func(m *message) { info = m.deviceInfo(c.version.Load(), source) })
	return info, err
}

// Devices implements device.Driver. The monitors of the sinks, which record
// what the speakers play, are left out; a stream opens one by its ID, that
// of the sink with ".monitor" after it.
func (d *Driver) Devices() ([]device.Info, error) {
	c, err := d.connect()
	if err != nil {
		return nil, err
	}
	var defaults [2]string // the speaker, the microphone
	err = c.call(cmdGetServerInfo, callTimeout, func(*packet) {}, func(m *message) {
		m.string() // the server's name
		m.string() // its version
		m.string() // user
		m.string() // host
		m.sampleSpec()
		defaults[0] = m.string()
		defaults[1] = m.string()
	})
	var first, rest []device.Info
	for i, cmd := range []uint32{cmdGetSinkInfoList, cmdGetSourceInfoList} {
		if err != nil {
			return nil, fmt.Errorf("listing the audio devices: %w", err)
		}
		err = c.call(cmd, callTimeout, func(*packet) {}, func(m *message) {
			for len(m.b) > 0 {
				v := m.deviceInfo(c.version.Load(), i == 1)
				if v.isMonitor || m.err != nil {
					continue
				}
				info := device.Info{
					ID: v.id, Name: v.name, Input: i == 1,
					Default: v.id == defaults[i],
					Format:  pcm.Format{Rate: int(v.rate), Channels: int(v.channels)},
				}
				if info.Default {
					first = append(first, info)
				} else {
					rest = append(rest, info)
				}
			}
		})
	}
	if err != nil {
		return nil, fmt.Errorf("listing the audio devices: %w", err)
	}
	return append(first, rest...), nil
}

// Watch implements device.Driver. The server tells of its devices only while
// someone watches.
func (d *Driver) Watch(changed func()) (stop func(), err error) {
	c, err := d.connect()
	if err != nil {
		return nil, err
	}
	w := &watcher{changed: changed}
	d.mu.Lock()
	d.watchers = append(d.watchers, w)
	first := len(d.watchers) == 1
	if first {
		d.checking = true // the list below is the first one
	}
	d.mu.Unlock()
	stop = func() { d.unwatch(w) }
	if !first {
		return stop, nil
	}
	subscribe(c, true)
	list, err := d.Devices()
	d.mu.Lock()
	d.known = list
	d.checking = false
	again := d.again
	d.again = false
	d.mu.Unlock()
	if err != nil {
		stop()
		return nil, err
	}
	if again {
		d.look()
	}
	return stop, nil
}

func (d *Driver) unwatch(w *watcher) {
	d.mu.Lock()
	n := len(d.watchers)
	d.watchers = slices.DeleteFunc(d.watchers, func(x *watcher) bool { return x == w })
	last := n == 1 && len(d.watchers) == 0
	if last {
		d.stopAwait()
	}
	c := d.conn
	d.mu.Unlock()
	if last {
		subscribe(c, false)
	}
	w.stop()
}

func (w *watcher) stop() {
	w.mu.Lock()
	w.stopped = true
	w.mu.Unlock()
}

// look compares the devices with the last list, on another goroutine: the
// server also tells of volumes and of the devices going to sleep.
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
