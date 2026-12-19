//go:build linux

package pulse

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/kuronosu/tela/internal/audio/device"
	"github.com/kuronosu/tela/internal/audio/pcm"
)

const (
	sampleSize = 4 // float32
	// maxBlock is the most frames of a call of Process.
	maxBlock = 4096
	// timingInterval is how often the server is asked for the position while
	// a stream runs, along with its samples; the clock goes on between.
	timingInterval = 100 * time.Millisecond
	// The latency of a stream that asks for the lowest: where it starts, and
	// how far it goes up, half as much again each time the samples come
	// late.
	lowLatency    = 20 * time.Millisecond
	lowLatencyMax = 200 * time.Millisecond
	// minLatency is the least an output asks for: PulseAudio gives even 5 ms,
	// and at that a busy machine came late 21 times in 30 s, and 0 to 2 at 10.
	minLatency = 10 * time.Millisecond
	// maxLatency keeps the sizes of the buffers in their fields; the server
	// has 4 MiB for one.
	maxLatency = 10 * time.Second
	// maxBuffer is the most bytes that a server keeps of a stream
	// (MAX_MEMBLOCKQ_LENGTH), so the most it may ask for.
	maxBuffer = 4 << 20
)

// stream is an output or an input. Its locks, in the order they are taken:
//
//   - ctl serializes Start, Stop, Flush, Close and the opening on a new
//     connection; it may be held while the worker ends, so while Process runs.
//   - order is held while samples, or what must come before or after them, are
//     written, so that given counts exactly the frames the server has got.
//   - mu guards the state, for moments only: the reader's goroutine and
//     Position take it.
type stream struct {
	d      *Driver
	cfg    device.Config
	out    bool
	format pcm.Format
	frame  int // its size in bytes

	ctl    sync.Mutex
	stop   chan struct{} // ends the worker; nil while there is none
	ended  chan struct{} // closed by the worker at its end
	closed bool

	order sync.Mutex

	wake chan struct{} // something for the worker, of capacity 1

	mu       sync.Mutex
	opened   bool  // the first time: before it, nobody has the stream
	conn     *conn // nil while the stream is on no server
	channel  uint32
	lostAt   time.Time // when conn became nil
	killedBy bool      // by the server (its device went away), not with it
	device   string    // what it plays on, the server's name
	running  bool
	err      error // why it ended
	clock    device.Clock
	latency  time.Duration
	stats    device.Stats
	// given counts the frames of Process, for an input those that came for
	// it, and gen changes when those the server has not played are dropped.
	given int64
	gen   uint32
	// wants is the bytes the server asked for and has not got.
	wants int
	// target is the size in bytes of the server's buffer, or of the
	// fragments of an input.
	target uint32
	// primed is set while a lack of samples is an underrun: they played
	// since the stream started or was flushed.
	primed bool
	// ask is the latency asked of the server; raise tells the worker to ask
	// for it again.
	ask   time.Duration
	raise bool
	// flushing counts the flushes of an input the server has not answered:
	// what comes until then is from before them.
	flushing int
	// cut is the function of a Cut that the worker has to do; back is the bytes
	// of the server's buffer that the next samples replace, after one. base is
	// the first frame given after the last cut or flush.
	cut  func(frame int64)
	back int
	base int64
	timing
	ring ring
}

// timing is the request for the position that is under way. epoch changes
// when the answer would say nothing any more: the stream stopped, or started.
type timing struct {
	due     bool // ask now
	asked   bool // the answer has not come
	epoch   uint32
	askedIn uint32 // the epoch
	frames  int64  // given, when it was asked
	full    bool   // it had just got all it wanted
	at      time.Time
	on      reply // onTiming, made once
	// The device had taken the frames before taken, at takenAt, in the epoch
	// takenIn.
	taken   int64
	takenAt time.Time
	takenIn uint32
	told    bool // it is known
}

func newStream(d *Driver, cfg device.Config, out bool, f pcm.Format) *stream {
	s := &stream{
		d: d, cfg: cfg, out: out, format: f,
		frame: f.Channels * sampleSize,
		wake:  make(chan struct{}, 1),
		clock: device.NewClock(f.Rate),
		ask:   min(cfg.Latency, maxLatency),
	}
	if s.ask <= 0 {
		s.ask = lowLatency
	} else if out {
		s.ask = max(s.ask, minLatency)
	}
	s.on = s.onTiming
	if !out {
		// Half a second, or four times what comes at once.
		s.ring.buf = make([]float32, f.Channels*int(max(f.Frames(500*time.Millisecond), 4*f.Frames(s.ask))))
	}
	return s
}

func (s *stream) routes(c *conn) map[uint32]*stream {
	if s.out {
		return c.outputs
	}
	return c.inputs
}

// cmd is the command for the stream's direction.
func (s *stream) cmd(playback, record uint32) uint32 {
	if s.out {
		return playback
	}
	return record
}

func (s *stream) bytes(d time.Duration) uint32 {
	return uint32(max(s.format.Frames(d), 1) * int64(s.frame))
}

func (s *stream) duration(bytes int64) time.Duration {
	return s.format.Duration(bytes / int64(s.frame))
}

// speakers are the channel positions (pa_channel_position_t) of each number
// of channels: pcm's order, those of FLAC for the numbers between.
var speakers = [pcm.MaxChannels + 1][]byte{
	1: {0},                        // mono
	2: {1, 2},                     // front left, front right
	3: {1, 2, 3},                  // and center
	4: {1, 2, 5, 6},               // and rear left, rear right
	5: {1, 2, 3, 5, 6},            //
	6: {1, 2, 3, 7, 5, 6},         // LFE
	7: {1, 2, 3, 7, 4, 10, 11},    // rear center, side left, side right
	8: {1, 2, 3, 7, 5, 6, 10, 11}, //
}

// sampleFormat is float32 in this machine's order of bytes
// (PA_SAMPLE_FLOAT32LE or BE).
var sampleFormat = func() byte {
	if x := uint16(1); *(*byte)(unsafe.Pointer(&x)) == 1 {
		return 5
	}
	return 6
}()

func asBytes(f []float32) []byte {
	if len(f) == 0 {
		return nil
	}
	return unsafe.Slice((*byte)(unsafe.Pointer(&f[0])), len(f)*sampleSize)
}

// open opens the stream on a connection, on the device of that name ("" is
// the default one). It returns when the server has answered; the stream is
// installed by then, stopped or running as it should be.
func (s *stream) open(c *conn, name string, timeout time.Duration) error {
	var mu sync.Mutex // between the reply and a timeout
	gaveUp := false
	var refused error
	err := s.create(c, name, timeout, func(m *message) {
		mu.Lock()
		defer mu.Unlock()
		channel, eavesdrops := s.created(c, m, gaveUp)
		if eavesdrops {
			refused = errNoMicrophone
		}
		if (gaveUp || eavesdrops) && m.err == nil {
			go s.delete(c, channel)
		}
	})
	if err == nil {
		err = refused
	}
	if errors.Is(err, errTimeout) {
		mu.Lock()
		gaveUp = true
		mu.Unlock()
		// It may have been installed just before.
		s.mu.Lock()
		if s.conn == c {
			err = nil
		}
		s.mu.Unlock()
	}
	if err != nil {
		return err
	}
	s.ctl.Lock()
	defer s.ctl.Unlock()
	if s.check() != nil {
		s.leave() // it was closed, or failed, meanwhile
	} else if s.stop != nil {
		s.cork(false)
	}
	return nil
}

func (s *stream) create(c *conn, name string, timeout time.Duration, got func(*message)) error {
	s.mu.Lock()
	size := s.bytes(s.ask)
	s.mu.Unlock()
	props := []prop{
		{"media.name", s.cfg.Name},
		{"application.name", s.cfg.App},
		{"application.id", s.cfg.AppID},
		{"application.icon_name", s.cfg.AppID},
	}
	if s.cfg.Name == "" {
		props[0].value = "Audio"
	}
	return c.call(s.cmd(cmdCreatePlayback, cmdCreateRecord), timeout, func(p *packet) {
		n := s.format.Channels
		p.sampleSpec(sampleFormat, byte(n), uint32(s.format.Rate))
		p.channelMap(speakers[n])
		p.u32(undefined) // the device's index: it goes by its name
		p.string(name)
		p.u32(undefined) // the whole buffer: as large as the server has
		p.bool(true)     // corked
		p.u32(size)      // the target length of the buffer, or the fragment's
		if s.out {
			p.u32(undefined) // before it starts, and after an underrun: full
			p.u32(undefined) // the least to request: the server knows better
			p.u32(0)         // synchronized with no other stream
			p.volume(n)
		}
		p.bools(false, false, false, false, false, false, false) // remap, remix, the device's format, rate and channels, move, variable rate
		p.bool(false)                                            // muted; peaks only, for an input
		p.bool(true)                                             // the size is that of the whole latency (ADJUST_LATENCY)
		p.props(props)
		if s.out {
			p.bools(false, false)        // volume set: the server remembers the app's; early requests
			p.bools(false, false, false) // muted set, do not wake the device, fail when suspended
			p.bools(false, false)        // relative volume, passthrough
			p.u8(0)                      // other formats
			return
		}
		p.u32(undefined)      // of one sink input
		p.bool(false)         // early requests
		p.bools(false, false) // do not wake the device, fail when suspended
		p.u8(0)               // other formats
		p.volume(n)
		p.bools(false, false, false, false, false) // muted, volume set, muted set, relative volume, passthrough
	}, got)
}

// created installs the stream the server opened, on the reader's goroutine:
// the server's requests for it come right after. It returns its channel, and
// whether it would record what the speakers play: such a one is not installed.
func (s *stream) created(c *conn, m *message, gaveUp bool) (channel uint32, eavesdrops bool) {
	channel = m.u32()
	m.u32() // its index among all the streams
	var missing uint32
	if s.out {
		missing = m.u32()
	}
	m.u32() // the whole buffer
	target := m.u32()
	if s.out {
		m.u32() // before it starts
		m.u32() // the least to request
	}
	m.sampleSpec()
	m.channelMap()
	m.u32() // device
	name := m.string()
	m.bool() // suspended
	lat := m.usec()
	if m.err != nil || gaveUp {
		return channel, false
	}
	if s.eavesdrops(name) {
		return channel, true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.device != "" && name != "" && name != s.device {
		s.stats.Moves++
	}
	s.conn, s.channel, s.device = c, channel, name
	s.killedBy = false
	s.wants = int(min(missing, maxBuffer))
	s.target = target
	s.latency = lat + s.duration(int64(target))
	s.asked = false
	s.drop(time.Now())
	c.attach(s, channel)
	s.signal()
	return channel, false
}

// eavesdrops tells whether the device of that name is the monitor of a sink,
// which the stream did not ask for: without a microphone a server goes on with
// what the speakers play.
func (s *stream) eavesdrops(name string) bool {
	return !s.out && isMonitor(name) && !isMonitor(s.cfg.Device)
}

// drop forgets what the server has and has not played. mu is held.
func (s *stream) drop(now time.Time) {
	s.gen++
	s.epoch++
	s.primed = false
	s.due = true
	s.wants -= s.back
	s.back, s.base = 0, s.given
	if s.out {
		s.clock.Jump(s.given, now)
	}
}

// takeBack drops the samples that the server has and its device will not take
// yet, and returns the first of them, or the next to give. The worker calls it,
// with order held.
func (s *stream) takeBack() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	if s.conn == nil || !s.told || s.takenIn != s.epoch {
		return s.given
	}
	// The device takes samples in cycles, of a quarter of the buffer at most,
	// and may be about to.
	margin := max(s.duration(int64(s.target))/4, 5*time.Millisecond) + 5*time.Millisecond
	from := min(max(s.taken+s.format.Frames(now.Sub(s.takenAt)+margin), s.base), s.given)
	if n := int(s.given-from) * s.frame; n > 0 {
		s.back += n
		s.wants += n
		s.epoch++
		s.due = true
		s.base = s.given
		s.clock.Jump(s.given, now)
	}
	return from
}

// signal wakes the worker, if there is one.
func (s *stream) signal() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// ---- What the server says, on the reader's goroutine ----

func (s *stream) wanted(n uint32) {
	s.mu.Lock()
	s.wants = min(s.wants+int(min(n, maxBuffer)), maxBuffer)
	s.mu.Unlock()
	s.signal()
}

func (s *stream) started() {
	s.mu.Lock()
	s.primed = s.running
	s.due = true
	s.mu.Unlock()
	s.signal()
}

func (s *stream) underflow() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.running || !s.primed {
		return // nothing was due: the stream has just started, or was flushed
	}
	s.primed = false
	s.stats.Underruns++
	if s.cfg.Latency <= 0 && s.ask < lowLatencyMax {
		s.ask = min(s.ask*3/2, lowLatencyMax)
		s.raise = true
		s.signal()
	}
}

func (s *stream) resized(target uint32, lat time.Duration) {
	s.mu.Lock()
	s.target = target
	s.latency = lat + s.duration(int64(target))
	s.mu.Unlock()
}

func (s *stream) moved(name string, suspended bool, target uint32, lat time.Duration) {
	s.resized(target, lat)
	s.mu.Lock()
	s.stats.Moves++
	s.device = name
	s.due = true
	s.mu.Unlock()
	s.suspended(suspended)
	if s.eavesdrops(name) {
		go s.fail(fmt.Errorf("%w: the last microphone went away", device.ErrNoDevice))
	}
}

// isMonitor tells the name of the source that records what a sink plays.
func isMonitor(name string) bool { return strings.HasSuffix(name, ".monitor") }

func (s *stream) suspended(yes bool) {
	s.mu.Lock()
	if yes {
		s.clock.Hold(time.Now())
	}
	s.epoch++
	s.due = true
	s.mu.Unlock()
	s.signal()
}

// killed is a stream the server ended, such as one whose device went away
// with nothing to move it to.
func (s *stream) killed() {
	s.mu.Lock()
	c, channel := s.conn, s.channel
	s.killedBy = true
	s.mu.Unlock()
	if c != nil {
		c.detach(s, channel)
	}
	s.lost(c)
	s.d.recoverSoon()
}

// lost takes the stream off its connection: it waits for another one.
func (s *stream) lost(c *conn) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.conn != c || c == nil {
		return
	}
	s.conn = nil
	now := time.Now()
	s.lostAt = now
	s.wants, s.back = 0, 0
	s.epoch++
	s.primed = false
	s.clock.Hold(now)
}

// ready says that the driver's caller gets the stream.
func (s *stream) ready() {
	s.mu.Lock()
	s.opened = true
	s.mu.Unlock()
}

// orphan tells whether the stream waits for a server.
func (s *stream) orphan() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.opened && s.conn == nil && s.err == nil
}

// whereTo is the device to open an orphan on, and how long it has been one.
func (s *stream) whereTo() (name string, age time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	age = time.Since(s.lostAt)
	if s.killedBy || age > namedFor {
		return "", age // its device went away
	}
	return s.cfg.Device, age
}

// onTiming reads the answer to GET_PLAYBACK_LATENCY or GET_RECORD_LATENCY.
func (s *stream) onTiming(m *message, err error) {
	if err != nil {
		s.mu.Lock()
		s.asked = false
		s.mu.Unlock()
		return
	}
	lat := m.usec()     // to the speaker; for an input, only of a monitor: until its samples are heard
	capture := m.usec() // from the microphone
	playing := m.bool()
	m.time() // of the request
	served := m.time()
	written, read := m.s64(), m.s64()
	if m.err != nil {
		return
	}
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.asked = false
	if s.askedIn != s.epoch || !s.running {
		return
	}
	// When the server measured it: by its own clock, which is the same as
	// this one's on the same machine, or else halfway.
	at := now.Add(-now.Round(0).Sub(served))
	if at.Before(s.at) || at.After(now) {
		at = s.at.Add(now.Sub(s.at) / 2)
	}
	queued := s.duration(max(written-read, 0))
	if s.out {
		// What the server had got then is frames, so what is heard is that
		// less what waits in its buffer and in the device's. Its own indexes
		// do not count what a flush dropped.
		s.clock.Report(s.frames-s.format.Frames(queued+lat), at, playing)
		s.taken, s.takenAt, s.takenIn, s.told = s.frames-max(written-read, 0)/int64(s.frame), at, s.epoch, true
		s.primed = s.primed || playing
		// Until it plays, lat is when it will begin: PulseAudio's null sink has
		// up to 2 s of silence ahead that a new stream waits for.
		if s.full && playing {
			s.latency = queued + lat
		}
		return
	}
	// A monitor gives the samples before they are heard.
	s.clock.Report(s.given+s.format.Frames(queued+capture)-s.format.Frames(lat), at, playing)
	// A fragment waits until it is complete.
	if playing {
		s.latency = queued + capture + s.duration(int64(s.target))
	}
}

// captured takes the samples of a message.
func (s *stream) captured(b []byte) {
	s.mu.Lock()
	if s.flushing > 0 {
		s.mu.Unlock()
		return
	}
	n := len(b) / s.frame
	took := s.ring.write(b[:n*s.frame], s.format.Channels)
	s.given += int64(took)
	if took < n {
		s.stats.Underruns++
	}
	s.mu.Unlock()
	s.signal()
}

// ---- The worker ----

// work runs Process while the stream runs. It sleeps until the server asks
// for samples, or sends them.
func (s *stream) work(stop, ended chan struct{}) {
	defer close(ended)
	// The header of a message goes before its samples, in the same buffer.
	const header = headerSize / sampleSize
	buf := make([]float32, header+maxBlock*s.format.Channels)
	for {
		select {
		case <-stop:
			return
		default:
		}
		s.mu.Lock()
		cut := s.cut
		s.cut = nil
		s.mu.Unlock()
		if cut != nil {
			s.order.Lock()
			from := s.takeBack()
			s.order.Unlock()
			cut(from)
		}
		s.mu.Lock()
		gen := s.gen
		n := 0
		if s.out && s.conn != nil {
			n = max(min(s.wants/s.frame, maxBlock), 0)
		} else if !s.out {
			n = s.ring.read(buf[header:], s.format.Channels)
		}
		s.mu.Unlock()
		samples := buf[header : header+n*s.format.Channels]
		if s.out && n > 0 {
			clear(samples)
		}
		if n > 0 {
			s.cfg.Process(samples)
		}
		s.order.Lock()
		if s.out && n > 0 {
			s.play(buf[:header+len(samples)], n, gen)
		}
		s.askServer(n > 0)
		s.order.Unlock()
		if n > 0 {
			continue
		}
		select {
		case <-stop:
			return
		case <-s.wake:
		}
	}
}

// play sends a block of n frames, after the room for its header, unless it
// was dropped meanwhile. order is held.
func (s *stream) play(b []float32, n int, gen uint32) {
	s.mu.Lock()
	c, channel := s.conn, s.channel
	send := s.gen == gen && c != nil
	back := 0
	if send {
		back, s.back = s.back, 0
		// Counted before it is sent: its answer may come before the return.
		s.given += int64(n)
		s.wants -= n * s.frame
		s.clock.Limit(s.given)
	} else {
		s.given += int64(n)
		s.clock.Jump(s.given, time.Now())
	}
	s.mu.Unlock()
	if send {
		c.sendSamples(channel, asBytes(b), back)
	}
}

// askServer sends the requests that go between the samples: the position,
// now and then, and a larger buffer. fed tells that samples went just before.
// order is held.
func (s *stream) askServer(fed bool) {
	now := time.Now()
	s.mu.Lock()
	c, channel := s.conn, s.channel
	timing := c != nil && !s.asked && (s.due || now.Sub(s.at) >= timingInterval)
	if timing {
		s.due, s.asked, s.askedIn, s.frames, s.at = false, true, s.epoch, s.given, now
		s.full = fed && s.wants < s.frame
	}
	raise := s.raise && c != nil
	size := s.bytes(s.ask)
	if raise {
		s.raise = false
	}
	s.mu.Unlock()
	if raise {
		c.send(cmdSetPlaybackAttr, func(p *packet) {
			p.u32(channel)
			p.u32(undefined)
			p.u32(size)
			p.u32(undefined)
			p.u32(undefined)
			p.bools(true, false) // as in create
		}, s.onAttr)
	}
	if timing {
		c.send(s.cmd(cmdGetPlaybackLatency, cmdGetRecordLatency), func(p *packet) {
			p.u32(channel)
			p.time(now)
		}, s.on)
	}
}

func (s *stream) onAttr(m *message, err error) {
	if err != nil {
		return
	}
	m.u32()
	target := m.u32()
	m.u32()
	m.u32()
	if lat := m.usec(); m.err == nil {
		s.resized(target, lat)
	}
}

// ---- device.Stream ----

func (s *stream) Format() pcm.Format { return s.format }

func (s *stream) Start() error {
	s.ctl.Lock()
	defer s.ctl.Unlock()
	if err := s.check(); err != nil || s.stop != nil {
		return err
	}
	s.mu.Lock()
	s.running = true
	s.epoch++
	s.due = true
	s.mu.Unlock()
	s.cork(false)
	s.stop, s.ended = make(chan struct{}), make(chan struct{})
	go s.work(s.stop, s.ended)
	return nil
}

func (s *stream) Stop() error {
	s.ctl.Lock()
	defer s.ctl.Unlock()
	if err := s.check(); err != nil || s.stop == nil {
		return err
	}
	s.cork(true) // silence first: the worker may take a while
	s.halt()
	return nil
}

func (s *stream) Flush() error {
	s.ctl.Lock()
	defer s.ctl.Unlock()
	if err := s.check(); err != nil {
		return err
	}
	s.order.Lock()
	defer s.order.Unlock()
	s.mu.Lock()
	c, channel := s.conn, s.channel
	s.ring.clear()
	s.drop(time.Now())
	if c != nil {
		s.flushing++
	}
	s.mu.Unlock()
	if c != nil {
		c.send(s.cmd(cmdFlushPlayback, cmdFlushRecord), func(p *packet) { p.u32(channel) }, func(*message, error) {
			s.mu.Lock()
			s.flushing--
			s.mu.Unlock()
		})
	}
	s.signal()
	return nil
}

// Cut implements device.Cutter. The worker does it, between two calls of
// Process.
func (s *stream) Cut(change func(frame int64)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running && s.out {
		s.cut = change
		s.signal()
	}
}

func (s *stream) Position() (int64, time.Time, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	frame, ok := s.clock.Position(now)
	return frame, now, ok
}

func (s *stream) Latency() time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.latency
}

func (s *stream) Stats() device.Stats {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stats
}

func (s *stream) Close() error {
	s.ctl.Lock()
	defer s.ctl.Unlock()
	if s.closed {
		return nil
	}
	s.closed = true
	s.leave() // the sound ends now, the worker when Process returns
	s.halt()
	s.d.forget(s)
	return nil
}

// check tells whether the stream can still be used. ctl is held.
func (s *stream) check() error {
	if s.closed {
		return device.ErrClosed
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.err
}

// halt ends the worker and waits for it. ctl is held.
func (s *stream) halt() {
	s.mu.Lock()
	s.running = false
	s.epoch++
	s.primed = false
	s.clock.Hold(time.Now())
	s.mu.Unlock()
	if s.stop != nil {
		close(s.stop)
		<-s.ended
		s.stop, s.ended = nil, nil
		s.mu.Lock()
		s.cut = nil
		s.mu.Unlock()
	}
}

func (s *stream) cork(yes bool) {
	s.mu.Lock()
	c, channel := s.conn, s.channel
	s.mu.Unlock()
	if c != nil {
		c.send(s.cmd(cmdCorkPlayback, cmdCorkRecord), func(p *packet) {
			p.u32(channel)
			p.bool(yes)
		}, nil)
	}
}

// leave takes the stream off its server, dropping what is buffered.
func (s *stream) leave() {
	s.mu.Lock()
	c, channel := s.conn, s.channel
	s.mu.Unlock()
	if c == nil {
		return
	}
	c.detach(s, channel)
	s.lost(c)
	s.delete(c, channel)
}

func (s *stream) delete(c *conn, channel uint32) {
	c.send(s.cmd(cmdDeletePlayback, cmdDeleteRecord), func(p *packet) { p.u32(channel) }, nil)
}

// fail ends the stream by itself.
func (s *stream) fail(err error) {
	s.ctl.Lock()
	if s.check() != nil {
		s.ctl.Unlock()
		return
	}
	s.mu.Lock()
	s.err = err
	s.mu.Unlock()
	s.leave()
	s.halt()
	s.d.forget(s)
	s.ctl.Unlock()
	if s.cfg.Failed != nil {
		s.cfg.Failed(err)
	}
}

// ring is a queue of samples between the reader and the worker of an input.
type ring struct {
	buf  []float32
	r, n int // the first sample, and how many
}

func (q *ring) clear() { q.r, q.n = 0, 0 }

// write takes the samples of b that fit, in whole frames, and returns how
// many frames it took.
func (q *ring) write(b []byte, channels int) int {
	n := min(len(b)/sampleSize, len(q.buf)-q.n) / channels * channels
	b = b[:n*sampleSize]
	w := (q.r + q.n) % max(len(q.buf), 1)
	k := copy(asBytes(q.buf[w:]), b)
	copy(asBytes(q.buf), b[k:])
	q.n += n
	return n / channels
}

// read moves frames to dst and returns how many.
func (q *ring) read(dst []float32, channels int) int {
	n := min(q.n, len(dst)) / channels * channels
	k := copy(dst[:n], q.buf[q.r:])
	copy(dst[k:n], q.buf)
	q.n -= n
	if len(q.buf) > 0 {
		q.r = (q.r + n) % len(q.buf)
	}
	return n / channels
}
