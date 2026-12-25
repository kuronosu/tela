//go:build cgobindings

package coreaudio

import (
	"errors"
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sys/unix"

	"github.com/kuronosu/tela/internal/androidsound"
	"github.com/kuronosu/tela/internal/audio/device"
	"github.com/kuronosu/tela/internal/audio/device/aaudio"
)

// Android has one output and one input here: AAudio follows the default device,
// and only Java knows of the others and their names. A unit is an AAudio stream
// and a goroutine that writes to it, or reads, with the procs of softproc.go:
// AAudio's own thread would have to enter Go for each cycle, and what the
// goroutine is late the stream's buffer covers. The price: only a phone with
// AAudio's MMAP path gives it the lowest latency. On the others the system keeps
// its fast mixer for streams with a callback (AudioTrack::createTrack_l), and the
// normal one takes 20 ms or more at once.
//
// References: AAudio.h and the sources of libaaudio (Android's frameworks/av),
// and Oboe's AudioStreamAAudio.cpp for how the devices behave. The audio focus is
// as "Manage audio focus" of developer.android.com tells.

const (
	// focusWait is how long the Activity may take to answer.
	focusWait = 3 * time.Second
	// quitWait is how long the end of a unit waits for its goroutine. A write
	// to a device that hangs has no timeout (AudioStreamTrack::write).
	quitWait = 500 * time.Millisecond
	// firstLate is what is taken for the time to the speaker until a unit
	// measured it.
	firstLate = 60 * time.Millisecond
	// urgentAudio is Android's THREAD_PRIORITY_URGENT_AUDIO.
	urgentAudio = -19
)

// robot is the system of this Android.
type robot struct {
	s      *session
	focus  chan bool
	record chan bool

	mu    sync.Mutex
	side  [2]side // the output and the input
	mayIn bool    // the microphone is allowed
}

type side struct {
	probed bool
	era    uint32
	h      hardware
	cycle  atomic.Uint32 // in frames of the device's rate, 0 for its own
	late   atomic.Int64  // the time to the speaker, or from the microphone
}

var theRobot = sync.OnceValue(func() *robot {
	r := &robot{focus: make(chan bool, 1), record: make(chan bool, 1)}
	r.s = &session{claim: r}
	r.s.hidden = androidsound.Listen(r.event)
	return r
})

// Open returns the driver of Android's audio. The names tell nothing here.
func Open(app, appID string) (*Driver, error) { return newDriver(theRobot()), nil }

// event runs on Android's main thread.
func (r *robot) event(e androidsound.Event) {
	switch e {
	case androidsound.Gained:
		answer(r.focus, true)
		r.s.resume(true)
	case androidsound.Refused:
		answer(r.focus, false)
	case androidsound.Lost:
		r.s.take()
	case androidsound.Paused:
		r.s.interrupt()
	case androidsound.Noisy:
		r.s.unplug(false)
	case androidsound.Hidden:
		r.s.hide()
	case androidsound.Shown:
		r.s.show()
		r.s.front()
	case androidsound.Allowed:
		answer(r.record, true)
	case androidsound.Denied:
		answer(r.record, false)
	}
}

// answer leaves the last answer in c.
func answer(c chan bool, yes bool) {
	select {
	case <-c:
	default:
	}
	select {
	case c <- yes:
	default:
	}
}

// ---- claim ----

func (r *robot) category(record bool) error { return nil }

func (r *robot) activate() error {
	select {
	case <-r.focus: // of before
	default:
	}
	if !androidsound.Ask(androidsound.Focus) {
		return nil // a program without the Activity
	}
	select {
	case yes := <-r.focus:
		if !yes {
			return errRefused
		}
		return nil
	case <-time.After(focusWait):
		return fmt.Errorf("%w: the system did not answer", errRefused)
	}
}

func (r *robot) deactivate() { androidsound.Ask(androidsound.Unfocus) }

// ---- system ----

func (r *robot) held() bool     { return r.s.held() }
func (r *robot) yields() uint64 { return r.s.yields() }
func (r *robot) wanted()        { r.s.wanted() }

func (r *robot) devices() ([]uint32, error) {
	return []uint32{r.byDefault(false), r.byDefault(true)}, nil
}

// byDefault is another ID in each era, so that the streams open their units again.
func (r *robot) byDefault(input bool) uint32 {
	id := 2*r.s.current() + 1
	if input {
		id++
	}
	return id
}

const outputID, inputID = "output", "input"

func (r *robot) find(uid string) uint32 {
	switch uid {
	case outputID:
		return r.byDefault(false)
	case inputID:
		return r.byDefault(true)
	}
	return 0
}

func sideOf(input bool) int {
	if input {
		return 1
	}
	return 0
}

func (r *robot) describe(id uint32, input bool) (hardware, error) {
	era := r.s.current()
	switch id {
	case r.byDefault(input):
	case r.byDefault(!input):
		return hardware{id: id}, nil // the other direction has a device of its own
	default:
		return hardware{}, errors.New("the sound goes to another device now")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	d := &r.side[sideOf(input)]
	if !d.probed || d.era != era {
		d.h = r.probe(input)
		d.probed, d.era = !input || r.mayIn, era
	}
	h := d.h
	h.id = id
	if n := d.cycle.Load(); n > 0 {
		h.buffer = n
	}
	late := time.Duration(d.late.Load())
	if late <= 0 {
		late = firstLate
	}
	h.latency = uint32(max(int64(late)*int64(h.rate)/int64(time.Second)-int64(h.buffer), 0))
	return h, nil
}

// probe asks a stream that never starts what the device is.
func (r *robot) probe(input bool) hardware {
	h := hardware{uid: outputID, name: "Speaker", alive: true, rate: 48000, channels: 2, stereo: [2]int{0, 1}, bufferMax: maxSlice, heard: true}
	if input {
		h.uid, h.name, h.channels, h.anyRate = inputID, "Microphone", 1, true
	}
	burst := 0
	if !input || r.mayIn {
		// An error comes again when the unit opens.
		if s, err := aaudio.Open(input, 0, 0); err == nil {
			h.rate, burst = s.Rate, s.Burst
			if input {
				h.channels = s.Channels
			}
			s.Close()
		}
	}
	if burst <= 0 || burst > maxSlice {
		burst = h.rate / 100
	}
	// A part of a long burst: what waits in the ring can still be cut.
	burst /= (burst + h.rate/100 - 1) / max(h.rate/100, 1)
	h.buffer, h.bufferMin = uint32(burst), uint32(burst)
	return h
}

// setBuffer rounds to what the device takes at once, or a part of it.
func (r *robot) setBuffer(id, frames uint32) uint32 {
	input := id == r.byDefault(true)
	r.mu.Lock()
	defer r.mu.Unlock()
	d := &r.side[sideOf(input)]
	if burst := d.h.bufferMin; burst > 0 {
		frames = min(max((frames+burst/2)/burst, 1), maxSlice/burst) * burst
	}
	d.cycle.Store(frames)
	return frames
}

func (r *robot) listen(object uint32, changed func()) (stop func()) {
	if object != 0 {
		return func() {}
	}
	return r.s.listen(changed)
}

func (r *robot) semaphore() semaphore { return make(bell, 1) }

func (r *robot) convert(from, to, channels int) (converter, error) {
	return nil, errors.New("there is no converter: AAudio captures in any rate") // hardware.anyRate
}

func (r *robot) timeOf(host uint64) time.Time {
	now := time.Now()
	return now.Add(time.Duration(int64(host) - monotonic()))
}

func monotonic() int64 {
	var t unix.Timespec
	_ = unix.ClockGettime(unix.CLOCK_MONOTONIC, &t)
	return t.Nano()
}

func (r *robot) askMicrophone() error {
	r.mu.Lock()
	may := r.mayIn
	r.mu.Unlock()
	if may {
		return nil // Android ends the process when the user takes it back
	}
	select {
	case <-r.record: // of before
	default:
	}
	if !androidsound.Ask(androidsound.Microphone) {
		return fmt.Errorf("%w: the program has no Activity to ask for it", device.ErrPermission)
	}
	if !<-r.record {
		return fmt.Errorf("%w: the user said no (Settings, Apps, Permissions), or the app was built without MICROPHONE=\"why the app listens\"", device.ErrPermission)
	}
	r.mu.Lock()
	r.mayIn = true
	r.mu.Unlock()
	return nil
}

// bell is a semaphore of Go's.
type bell chan struct{}

func (b bell) attach(r *ring) { r.notify = b }
func (b bell) close()         {}

func (b bell) wake() {
	select {
	case b <- struct{}{}:
	default:
	}
}

func (b bell) wait(d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-b:
	case <-t.C:
	}
}

// ---- The unit ----

// track is a unit: an AAudio stream, which its goroutine uses while it runs.
type track struct {
	r    *robot
	cfg  unitConfig
	side *side
	era  uint32
	rate int // the device's
	s    *aaudio.Stream

	quit chan struct{} // nil while it does not run
	done chan struct{} // closed when the last goroutine ended

	// The goroutine's.
	frames int64 // of the AAudio stream since it was opened
	xruns  int
	size   int // of the AAudio stream's buffer
	late   lateness
}

func (r *robot) open(cfg unitConfig) (unit, error) {
	r.mu.Lock()
	d := &r.side[sideOf(cfg.input)]
	h := d.h
	r.mu.Unlock()
	if h.rate == 0 {
		return nil, errors.New("the device is not known")
	}
	channels := h.channels
	if !cfg.input {
		channels = len(cfg.routes)
	}
	s, err := aaudio.Open(cfg.input, cfg.rate, channels)
	if err != nil {
		return nil, err
	}
	if s.Rate != cfg.rate || s.Channels != channels || s.Burst <= 0 {
		s.Close()
		return nil, fmt.Errorf("AAudio opened %d channels at %d Hz instead of %d at %d", s.Channels, s.Rate, channels, cfg.rate)
	}
	return &track{r: r, cfg: cfg, side: d, era: r.s.current(), rate: h.rate, s: s, xruns: s.XRuns()}, nil
}

func (u *track) start() error {
	if u.done != nil {
		select {
		case <-u.done:
		default:
			return errors.New("the device hangs")
		}
	}
	if err := u.r.s.begin(); err != nil {
		return err
	}
	err := u.renew()
	if err == nil {
		err = u.s.Start()
	}
	if err != nil {
		u.r.s.end()
		if errors.Is(err, aaudio.Disconnected) {
			u.gone()
		}
		return err
	}
	u.quit, u.done = make(chan struct{}), make(chan struct{})
	go u.run(u.quit, u.done)
	return nil
}

// renew opens the AAudio stream again if what it has must not be heard. AAudio
// can drop that, but on some paths its timestamps do not count it then
// (AudioStreamTrack::requestFlush_l).
func (u *track) renew() error {
	if u.cfg.input || !u.cfg.ring.stale.Swap(false) || u.frames == 0 {
		return nil
	}
	s, err := aaudio.Open(false, u.cfg.rate, u.s.Channels)
	if err != nil {
		u.cfg.ring.stale.Store(true)
		return err
	}
	u.s.Close()
	u.s, u.frames, u.xruns, u.size = s, 0, s.XRuns(), 0
	return nil
}

func (u *track) stop() {
	if u.quit == nil {
		return
	}
	close(u.quit)
	u.quit = nil
	select {
	case <-u.done:
	case <-time.After(quitWait):
	}
	u.r.s.end()
}

func (u *track) close() {
	if u.done == nil {
		u.s.Close()
		return
	}
	select {
	case <-u.done:
		u.s.Close()
	default:
		go func() {
			<-u.done
			u.s.Close()
		}()
	}
}

// gone has the streams open their units again: the sound goes elsewhere. Each of
// them finds out, and the first one tells.
func (u *track) gone() {
	u.r.s.tell(func() {
		if u.r.s.era == u.era {
			u.r.s.era++
		}
	})
}

func (u *track) halt() {
	if u.cfg.input {
		_ = u.s.Stop()
	} else {
		_ = u.s.Pause()
	}
}

// run moves the samples until quit is closed, and stops the stream. The thread
// ends with it, and its priority too.
func (u *track) run(quit, done chan struct{}) {
	defer close(done)
	runtime.LockOSThread()
	_ = unix.Setpriority(unix.PRIO_PROCESS, 0, urgentAudio)
	u.late.n = 0
	in, out := make([]float32, maxSlice*u.cfg.channels), make([]float32, maxSlice*u.s.Channels)
	for {
		select {
		case <-quit:
			u.halt()
			return
		default:
		}
		n := u.cycle()
		var err error
		if r := u.cfg.ring; r.stale.Load() && atomic.LoadUint64(&r.run) != 0 {
			// Stopped, flushed and started before the unit was told.
			if err = u.renew(); err == nil {
				err = u.s.Start()
			}
			n = u.cycle()
		}
		switch {
		case err != nil:
		case u.cfg.input:
			err = u.take(out[:n*u.s.Channels], in)
		default:
			err = u.give(in[:n*u.cfg.channels], out[:n*u.s.Channels])
		}
		if err == nil {
			u.overloads()
			continue
		}
		if code := aaudio.Error(0); errors.As(err, &code) {
			atomic.StoreUint64(&u.cfg.ring.lastErr, uint64(uint32(code)))
		}
		u.halt()
		if errors.Is(err, aaudio.Disconnected) {
			time.Sleep(20 * time.Millisecond) // the new route settles
			u.gone()
		}
		// Else no more cycles come, which the stream sees (stream.observe).
		return
	}
}

// cycle is how many frames to move now, in the stream's rate.
func (u *track) cycle() int {
	n := int(u.side.cycle.Load())
	if n == 0 {
		n = u.s.Burst
	}
	n = min(max(n*u.cfg.rate/u.rate, 1), maxSlice)
	// Two bursts are the least that AAudio plays without holes.
	if size := max(2*u.s.Burst, n+u.s.Burst); size > u.size {
		u.size = size
		u.s.SetBuffer(size)
	}
	return n
}

// host is the time of a frame of the stream.
func (u *track) host(frame int64) uint64 {
	known, at, ok := u.s.Timestamp()
	if !ok {
		return 0
	}
	now := monotonic()
	host := hostOf(frame, known, at, now, u.cfg.rate, u.cfg.input)
	if host == 0 {
		return 0
	}
	if d, ok := u.late.see(time.Duration(int64(host) - now).Abs()); ok {
		u.side.late.Store(int64(d))
		u.r.s.tell(func() {}) // Latency is another one
	}
	return host
}

// await waits for the samples of a cycle: the device takes several at once, so the
// stream's goroutine is behind for a moment. What waits in the AAudio stream plays
// meanwhile.
func (u *track) await(frames uint64) {
	r := u.cfg.ring
	ready := func() bool {
		return atomic.LoadUint64(&r.run) == 0 || uint64(max(r.level(), 0)) >= frames
	}
	if ready() {
		return
	}
	most := min(time.Duration(u.s.Burst)*time.Second/time.Duration(2*u.cfg.rate), 10*time.Millisecond)
	for end := time.Now().Add(most); !ready() && time.Now().Before(end); {
		u.wake()
		time.Sleep(200 * time.Microsecond)
	}
}

func (u *track) give(samples, out []float32) error {
	u.await(uint64(len(samples) / u.cfg.channels))
	host := u.host(u.frames)
	if _, _, wake := u.cfg.ring.play(samples, host); wake {
		u.wake()
	}
	remix(out, u.s.Channels, samples, u.cfg.channels, u.cfg.routes)
	for len(out) > 0 {
		n, err := u.s.Write(out)
		if err != nil {
			return err
		}
		u.frames += int64(n)
		out = out[n*u.s.Channels:]
	}
	return nil
}

func (u *track) take(from, samples []float32) error {
	n, err := u.s.Read(from)
	if err != nil || n == 0 {
		return err
	}
	host := u.host(u.frames)
	u.frames += int64(n)
	samples = samples[:n*u.cfg.channels]
	remix(samples, u.cfg.channels, from[:n*u.s.Channels], u.s.Channels, u.cfg.routes)
	if u.cfg.ring.capture(samples, host) {
		u.wake()
	}
	return nil
}

func (u *track) wake() {
	select {
	case u.cfg.ring.notify <- struct{}{}:
	default:
	}
}

// overloads counts the cycles that the device skipped, and gives it more room
// for the next time.
func (u *track) overloads() {
	x := u.s.XRuns()
	if x <= u.xruns {
		return
	}
	u.xruns = x
	atomic.AddUint64(&u.cfg.ring.lacks, 1)
	if limit := 8 * u.s.Burst; u.size < limit {
		u.size += u.s.Burst
		u.s.SetBuffer(u.size)
	}
}
