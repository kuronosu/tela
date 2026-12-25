//go:build (darwin || linux) && (amd64 || arm64)

package coreaudio

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"github.com/kuronosu/tela/internal/audio/device"
)

// fakeMac is a scripted CoreAudio: its devices run the real procs, on the time of
// the test (testing/synctest).
type fakeMac struct {
	t     testing.TB
	epoch time.Time

	mu        sync.Mutex
	list      []*hardware // both directions of a device share the id
	inputs    map[uint32]bool
	defaults  [2]uint32
	listeners map[int]listener
	next      int
	units     []*macUnit
	ever      []*macUnit // the closed ones too
	opened    int
	conv      int // converters open
	sems      int
	channels  map[uintptr]chan struct{} // of the semaphores
	mic       error
	asked     int
	noStart   error         // start fails
	slowStart time.Duration // start takes this long
	slowOpen  time.Duration // and open this
	frozen    bool          // the units start but no cycle comes
	noHost    bool          // the times say no host time
	skip      int           // cycles to skip
	kept      bool          // held
	yielded   uint64
}

type listener struct {
	object  uint32
	changed func()
}

func newMac(t testing.TB) *fakeMac {
	return &fakeMac{t: t, epoch: time.Now(), inputs: map[uint32]bool{}, listeners: map[int]listener{}, channels: map[uintptr]chan struct{}{}}
}

func (m *fakeMac) add(h hardware, input, byDefault bool) {
	m.mu.Lock()
	h.alive = true
	if h.buffer == 0 {
		h.buffer, h.bufferMin, h.bufferMax = 512, 15, 4096
	}
	m.list = append(m.list, &h)
	if input {
		m.inputs[h.id] = true
	}
	m.mu.Unlock()
	if byDefault {
		m.setDefault(h.id, input)
	}
	m.tell(0)
}

func (m *fakeMac) remove(id uint32) {
	m.mu.Lock()
	m.list = slices.DeleteFunc(m.list, func(h *hardware) bool { return h.id == id })
	for _, u := range m.units {
		if u.cfg.device == id {
			u.dead = true
		}
	}
	for i := range m.defaults {
		if m.defaults[i] == id {
			m.defaults[i] = 0
			for _, h := range m.list {
				if m.inputs[h.id] == (i == 1) {
					m.defaults[i] = h.id
					break
				}
			}
		}
	}
	m.mu.Unlock()
	m.tell(id)
	m.tell(0)
}

func (m *fakeMac) setDefault(id uint32, input bool) {
	m.mu.Lock()
	m.defaults[index(input)] = id
	m.mu.Unlock()
	m.tell(0)
}

func index(input bool) int {
	if input {
		return 1
	}
	return 0
}

// change changes a device, and tells.
func (m *fakeMac) change(id uint32, f func(*hardware)) {
	m.mu.Lock()
	f(m.hardware(id))
	m.mu.Unlock()
	m.tell(id)
}

func (m *fakeMac) hardware(id uint32) *hardware {
	for _, h := range m.list {
		if h.id == id {
			return h
		}
	}
	return nil
}

func (m *fakeMac) tell(object uint32) {
	m.mu.Lock()
	var calls []func()
	for _, l := range m.listeners {
		if l.object == object {
			calls = append(calls, l.changed)
		}
	}
	m.mu.Unlock()
	for _, c := range calls {
		c()
	}
}

func (m *fakeMac) cycle(id uint32) uint32 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.hardware(id).buffer
}

func (m *fakeMac) everOpened() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.opened
}

// running returns the units that run.
func (m *fakeMac) running() (us []*macUnit) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, u := range m.units {
		if u.quit != nil {
			us = append(us, u)
		}
	}
	return us
}

func (m *fakeMac) devices() ([]uint32, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var ids []uint32
	for _, h := range m.list {
		ids = append(ids, h.id)
	}
	return ids, nil
}

func (m *fakeMac) find(uid string) uint32 {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, h := range m.list {
		if h.uid == uid {
			return h.id
		}
	}
	return 0
}

func (m *fakeMac) byDefault(input bool) uint32 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.defaults[index(input)]
}

var errBadObject = errors.New("!obj")

func (m *fakeMac) describe(id uint32, input bool) (hardware, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	h := m.hardware(id)
	if h == nil {
		return hardware{}, errBadObject
	}
	v := *h
	if m.inputs[id] != input {
		v.channels = 0
	}
	return v, nil
}

func (m *fakeMac) setBuffer(id, frames uint32) uint32 {
	m.mu.Lock()
	defer m.mu.Unlock()
	h := m.hardware(id)
	if h == nil {
		return frames
	}
	h.buffer = min(max(frames, h.bufferMin), h.bufferMax)
	return h.buffer
}

func (m *fakeMac) listen(object uint32, changed func()) func() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.next++
	n := m.next
	m.listeners[n] = listener{object, changed}
	return func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if _, ok := m.listeners[n]; !ok {
			m.t.Error("a listener was removed twice")
		}
		delete(m.listeners, n)
	}
}

func (m *fakeMac) timeOf(host uint64) time.Time { return m.epoch.Add(time.Duration(host)) }

func (m *fakeMac) askMicrophone() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.asked++
	return m.mic
}

func (m *fakeMac) held() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.kept
}

func (m *fakeMac) wanted() {}

func (m *fakeMac) yields() uint64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.yielded
}

// keep keeps the sound from the app, or gives it back; yield has what the user
// started pause.
func (m *fakeMac) keep(yes bool) {
	m.mu.Lock()
	m.kept = yes
	m.mu.Unlock()
	m.tell(0)
}

func (m *fakeMac) yield() {
	m.mu.Lock()
	m.yielded++
	m.mu.Unlock()
	m.tell(0)
}

// leaks tells what is still there.
func (m *fakeMac) leaks() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if n := len(m.units) + len(m.listeners) + m.conv + m.sems; n == 0 {
		return ""
	}
	return fmt.Sprintf("%d units, %d listeners, %d converters, %d semaphores", len(m.units), len(m.listeners), m.conv, m.sems)
}

// macUnit is a unit whose cycles are calls of the real proc.
type macUnit struct {
	m     *fakeMac
	cfg   unitConfig
	quit  chan struct{}
	ended chan struct{}
	dead  bool // its device went away

	mu    sync.Mutex
	input fakeInput
	calls uint64    // signals seen
	count uint64    // signals made
	heard []float32 // what an output played, one value for each channel of the ring
	times []time.Duration
}

func (m *fakeMac) open(cfg unitConfig) (unit, error) {
	m.mu.Lock()
	slow := m.slowOpen
	m.mu.Unlock()
	time.Sleep(slow)
	m.mu.Lock()
	defer m.mu.Unlock()
	h := m.hardware(cfg.device)
	if h == nil {
		return nil, errBadObject
	}
	if cfg.input && cfg.rate != h.rate {
		m.t.Errorf("an input of %d Hz on a device of %d Hz", cfg.rate, h.rate)
	}
	want := h.channels
	if cfg.input {
		want = cfg.channels
	}
	if len(cfg.routes) != want {
		m.t.Errorf("%d routes for %d channels", len(cfg.routes), want)
	}
	u := &macUnit{m: m, cfg: cfg}
	m.units, m.ever = append(m.units, u), append(m.ever, u)
	m.opened++
	return u, nil
}

func (u *macUnit) start() error {
	m := u.m
	m.mu.Lock()
	err, slow := m.noStart, m.slowStart
	m.mu.Unlock()
	time.Sleep(slow)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if u.quit != nil {
		m.t.Error("a unit was started twice")
	}
	u.quit, u.ended = make(chan struct{}), make(chan struct{})
	go u.run(u.quit, u.ended)
	return nil
}

func (u *macUnit) stop() {
	u.m.mu.Lock()
	quit, ended := u.quit, u.ended
	u.quit = nil
	u.m.mu.Unlock()
	if quit == nil {
		u.m.t.Error("a unit was stopped twice")
		return
	}
	close(quit)
	<-ended
}

func (u *macUnit) close() {
	m := u.m
	m.mu.Lock()
	defer m.mu.Unlock()
	if u.quit != nil {
		m.t.Error("a unit was closed while it runs")
	}
	i := slices.Index(m.units, u)
	if i < 0 {
		m.t.Error("a unit was closed twice")
		return
	}
	m.units = slices.Delete(m.units, i, i+1)
	if atomic.LoadUint64(&u.cfg.ring.run) != 0 {
		m.t.Error("a late cycle of a closed unit would play or capture")
	}
}

// run is the thread of the device: a cycle every buffer.
func (u *macUnit) run(quit, ended chan struct{}) {
	m := u.m
	r := u.cfg.ring
	// The ring's semaphore is the number of a channel here: the proc counts
	// in count meanwhile.
	sem := r.sem
	m.mu.Lock()
	ch := m.channels[sem]
	m.mu.Unlock()
	defer func() {
		r.sem = sem
		close(ended)
	}()
	p := newCaller(r)
	r.sem = uintptr(unsafe.Pointer(&u.count))
	r.unit = uintptr(unsafe.Pointer(&u.input))
	host := time.Since(m.epoch)
	var left float64 // of a frame, when the rates differ
	for {
		m.mu.Lock()
		h := m.hardware(u.cfg.device)
		if h == nil || u.dead {
			m.mu.Unlock()
			<-quit // a device that went away makes no cycles
			return
		}
		v, frozen, noHost := *h, m.frozen, m.noHost
		skip := m.skip > 0
		if skip {
			m.skip--
		}
		m.mu.Unlock()
		period := time.Duration(float64(v.buffer) / float64(v.rate) * 1e9)
		select {
		case <-quit:
			return
		case <-time.After(host + period - time.Since(m.epoch)):
		}
		host += period
		if frozen || skip {
			continue
		}
		u.mu.Lock()
		if u.cfg.input {
			// The first frame was captured a cycle, the safety offset and
			// the latency before.
			at := host - period - time.Duration(float64(v.safety)/float64(v.rate)*1e9)
			if noHost {
				at = 0
			}
			p.capture(m.t, int(v.buffer), uint64(max(at, 0)))
		} else {
			left += float64(v.buffer) * float64(u.cfg.rate) / float64(v.rate)
			n := int(left)
			left -= float64(n)
			at := host + period + time.Duration(float64(v.safety)/float64(v.rate)*1e9)
			if noHost {
				at = 0
			}
			out := p.play(m.t, n, uint64(at))
			u.heard = append(u.heard, out...)
			for i := range n {
				u.times = append(u.times, at+time.Duration((float64(v.latency)/float64(v.rate)+float64(i)/float64(u.cfg.rate))*1e9))
			}
		}
		signaled := u.count != u.calls
		u.calls = u.count
		u.mu.Unlock()
		if signaled {
			select {
			case ch <- struct{}{}:
			default:
			}
		}
	}
}

type macSemaphore struct {
	m      *fakeMac
	id     uintptr
	ch     chan struct{}
	closed bool
}

func (m *fakeMac) semaphore() semaphore {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sems++
	s := &macSemaphore{m: m, id: uintptr(len(m.channels) + 1), ch: make(chan struct{}, 1)}
	m.channels[s.id] = s.ch
	return s
}

func (s *macSemaphore) attach(r *ring) { r.signal, r.sem = fakeSignalAddr, s.id }

func (s *macSemaphore) wake() {
	select {
	case s.ch <- struct{}{}:
	default:
	}
}

func (s *macSemaphore) wait(d time.Duration) {
	select {
	case <-s.ch:
	case <-time.After(d):
	}
}

func (s *macSemaphore) close() {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	if s.closed {
		s.m.t.Error("a semaphore was closed twice")
	}
	s.closed = true
	s.m.sems--
}

// macConverter halves or doubles the rate, or any other ratio, by taking the
// nearest frames.
type macConverter struct {
	m        *fakeMac
	from, to int
	channels int
	in, out  int // frames so far
	resets   int
}

func (m *fakeMac) convert(from, to, channels int) (converter, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.conv++
	return &macConverter{m: m, from: from, to: to, channels: channels}, nil
}

func (c *macConverter) convert(src []float32) ([]float32, error) {
	n := len(src) / c.channels
	var out []float32
	for ; ; c.out++ {
		i := c.out*c.from/c.to - c.in
		if i >= n {
			break
		}
		out = append(out, src[i*c.channels:(i+1)*c.channels]...)
	}
	c.in += n
	return out, nil
}

func (c *macConverter) reset() { c.in, c.out = 0, 0; c.resets++ }

func (c *macConverter) close() {
	c.m.mu.Lock()
	defer c.m.mu.Unlock()
	c.m.conv--
}

// The devices of the tests.
var (
	speakers = hardware{id: 10, uid: "BuiltInSpeakerDevice", name: "Speakers", rate: 48000, channels: 2, stereo: [2]int{0, 1}, safety: 100, latency: 50}
	usb      = hardware{id: 20, uid: "USB-1", name: "Headphones", rate: 44100, channels: 2, stereo: [2]int{0, 1}, safety: 50, latency: 20}
	mic      = hardware{id: 30, uid: "BuiltInMicrophoneDevice", name: "Microphone", rate: 48000, channels: 1, safety: 60, latency: 40}
	headset  = hardware{id: 40, uid: "BT", name: "Headset", rate: 16000, channels: 1}
)

// source plays the number of each frame.
type source struct {
	mu       sync.Mutex
	channels int
	next     int
	calls    int
	late     time.Duration
}

func (s *source) process(b []float32) {
	s.mu.Lock()
	for i := 0; i < len(b); i += s.channels {
		s.next++
		for c := range s.channels {
			b[i+c] = float32(s.next)
		}
	}
	s.calls++
	late := s.late
	s.mu.Unlock()
	time.Sleep(late)
}

func (s *source) given() (frames, calls int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.next, s.calls
}

func (s *source) setLate(d time.Duration) {
	s.mu.Lock()
	s.late = d
	s.mu.Unlock()
}

// played returns the frames a unit played, and when each was heard.
func (u *macUnit) played(channels int) (frames []int, at []time.Duration) {
	u.mu.Lock()
	defer u.mu.Unlock()
	for i := 0; i < len(u.heard); i += channels {
		frames = append(frames, int(u.heard[i]))
	}
	return frames, slices.Clone(u.times)
}

// inOrder checks that the frames that are not silence go from first on, each
// after the one before it, and returns the last one and the number of holes.
func inOrder(t testing.TB, frames []int, first int) (last, holes int) {
	t.Helper()
	last = first - 1
	silent := false
	for i, f := range frames {
		if f == 0 {
			silent = last >= first
			continue
		}
		if f != last+1 {
			t.Fatalf("frame %d follows %d at %d", f, last, i)
		}
		if silent {
			holes++
			silent = false
		}
		last = f
	}
	return last, holes
}

func (m *fakeMac) onlyUnit(t testing.TB) *macUnit {
	t.Helper()
	us := m.running()
	if len(us) != 1 {
		t.Fatalf("%d units run", len(us))
	}
	return us[0]
}

type recorder struct {
	mu sync.Mutex
	b  []uint32
}

func (r *recorder) process(b []float32) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, v := range b {
		r.b = append(r.b, math.Float32bits(v))
	}
}

func (r *recorder) got() []uint32 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.b)
}

var _ system = (*fakeMac)(nil)
var _ device.Driver = (*Driver)(nil)
var _ device.Cutter = (*stream)(nil)
