package wasapi

import (
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/audio/device"
	"github.com/kuronosu/tela/internal/audio/pcm"
)

// world is a system whose time the test moves: advance plays a period at a
// time, and waits after each one until every thread is waiting again.
type world struct {
	mu   sync.Mutex
	cond sync.Cond

	clock   time.Time
	list    []*speaker
	eps     []*fakeEndpoint
	ever    []*fakeEndpoint // the closed ones too
	bells   int             // open
	waits   []*waiting
	threads int
	told    []func(change)
	denied  bool
	opens   int
	closed  bool
}

type speaker struct {
	device.Info
	// short is the least period of IAudioClient3, 0 for a device without it.
	short int64
	gone  bool
}

type waiting struct{ due func() bool }

const fakePeriod = 10 * time.Millisecond

func newWorld(t *testing.T) (*world, *Driver) {
	w := &world{clock: time.Unix(1000, 0)}
	w.cond.L = &w.mu
	w.add("speakers", false)
	d := newDriver(w, "Test")
	t.Cleanup(func() {
		d.Close()
		select {
		case <-d.released:
		case <-time.After(10 * time.Second):
			t.Fatal("the driver does not let go")
		}
		w.mu.Lock()
		defer w.mu.Unlock()
		if w.bells != 0 || len(w.eps) != 0 || len(w.told) != 0 || w.threads != 0 || !w.closed {
			t.Errorf("left: %d bells, %d endpoints, %d listeners, %d threads, closed %v", w.bells, len(w.eps), len(w.told), w.threads, w.closed)
		}
	})
	return w, d
}

// add plugs a device in. The first one is the default.
func (w *world) add(id string, input bool) *speaker {
	w.mu.Lock()
	defer w.mu.Unlock()
	s := &speaker{Info: device.Info{ID: id, Name: id, Input: input, Default: w.standard(input) == nil, Format: pcm.Format{Rate: 48000, Channels: 2}}}
	w.list = append(w.list, s)
	return s
}

func (w *world) standard(input bool) *speaker {
	for _, s := range w.list {
		if s.Input == input && s.Default {
			return s
		}
	}
	return nil
}

func (w *world) find(id string, input bool) *speaker {
	if id == "" {
		return w.standard(input)
	}
	for _, s := range w.list {
		if s.ID == id && s.Input == input {
			return s
		}
	}
	return nil
}

func (w *world) tell(c change) {
	w.mu.Lock()
	told := slices.Clone(w.told)
	w.mu.Unlock()
	for _, f := range told {
		if f != nil {
			f(c)
		}
	}
}

// makeDefault changes the default device, or leaves none.
func (w *world) makeDefault(id string, input bool) {
	w.mu.Lock()
	for _, s := range w.list {
		if s.Input == input {
			s.Default = s.ID == id
		}
	}
	w.mu.Unlock()
	w.tell(change{input: input, output: !input})
}

func (w *world) unplug(id string) {
	w.mu.Lock()
	for _, s := range w.list {
		s.gone = s.gone || s.ID == id
	}
	w.list = slices.DeleteFunc(w.list, func(s *speaker) bool { return s.ID == id })
	w.mu.Unlock()
	w.tell(change{})
}

// settle waits until the threads of the streams have nothing to do.
func (w *world) settle(t testing.TB, d *Driver) {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Microsecond) {
		working := 0
		d.mu.Lock()
		streams := slices.Clone(d.streams)
		d.mu.Unlock()
		for _, s := range streams {
			s.mu.Lock()
			if s.working {
				working++
			}
			s.mu.Unlock()
		}
		w.mu.Lock()
		idle := len(w.waits) == working && w.threads == working
		for _, x := range w.waits {
			idle = idle && !x.due()
		}
		w.mu.Unlock()
		if idle {
			return
		}
		if time.Now().After(end) {
			t.Fatal("the streams do not settle")
		}
	}
}

func (w *world) advance(t testing.TB, d *Driver, by time.Duration) {
	t.Helper()
	w.settle(t, d)
	for ; by > 0; by -= time.Millisecond {
		w.step(time.Millisecond)
		w.settle(t, d)
	}
}

// step moves the time without waiting for the threads.
func (w *world) step(by time.Duration) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.clock = w.clock.Add(by)
	for _, e := range w.eps {
		for e.running && !e.sp.gone && !w.clock.Before(e.next) {
			e.next = e.next.Add(e.facts.format.Duration(e.facts.period))
			e.tick()
		}
	}
	w.cond.Broadcast()
}

// wait blocks until due, which is called with mu held.
func (w *world) wait(due func() bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	x := &waiting{due}
	w.waits = append(w.waits, x)
	for !due() {
		w.cond.Wait()
	}
	w.waits = slices.DeleteFunc(w.waits, func(y *waiting) bool { return y == x })
}

func (w *world) now() time.Time {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.clock
}

func (w *world) devices() (list []device.Info, err error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, s := range w.list {
		list = append(list, s.Info)
	}
	return list, nil
}

func (w *world) defaultID(input bool) (string, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if s := w.standard(input); s != nil {
		return s.ID, nil
	}
	return "", eNotFound
}

func (w *world) listen(changed func(change)) (func(), error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.told = append(w.told, changed)
	return func() {
		w.mu.Lock()
		defer w.mu.Unlock()
		w.told = nil // there is one driver
	}, nil
}

func (w *world) work(f func()) {
	w.mu.Lock()
	w.threads++
	w.mu.Unlock()
	f()
	w.mu.Lock()
	w.threads--
	w.mu.Unlock()
}

func (w *world) close() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.closed = true
}

type fakeBell struct {
	w    *world
	rang bool
}

func (w *world) newBell() (bell, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.bells++
	return &fakeBell{w: w}, nil
}

func (b *fakeBell) ring() {
	b.w.mu.Lock()
	defer b.w.mu.Unlock()
	b.rang = true
	b.w.cond.Broadcast()
}

func (b *fakeBell) wait(d time.Duration) {
	end := b.w.now().Add(d)
	b.w.wait(func() bool { return b.rang || !b.w.clock.Before(end) })
	b.w.mu.Lock()
	b.rang = false
	b.w.mu.Unlock()
}

func (b *fakeBell) close() {
	b.w.mu.Lock()
	defer b.w.mu.Unlock()
	b.w.bells--
}

// fakeEndpoint plays to played, or captures the numbers of its frames.
type fakeEndpoint struct {
	w       *world
	sp      *speaker
	input   bool
	facts   about
	bell    *fakeBell
	running bool
	ready   bool
	next    time.Time
	since   int64 // frames since the reset
	queue   []float32
	played  []float32
	dry     int // periods without samples
	// An input's.
	packets []fakePacket
	count   int
	missed  bool
}

type fakePacket struct {
	b []float32
	c capture
}

func (w *world) open(r request) (endpoint, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.opens++
	if r.input && w.denied {
		return nil, hresult(eAccessDenied).check("Initialize")
	}
	sp := w.find(r.device, r.input)
	if sp == nil {
		return nil, hresult(eNotFound).check("GetDevice")
	}
	f, err := r.format(sp.Format)
	if err != nil {
		return nil, err
	}
	e := &fakeEndpoint{w: w, sp: sp, input: r.input, bell: r.bell.(*fakeBell)}
	e.facts = about{id: sp.ID, format: f, period: f.Frames(fakePeriod), buffer: f.Frames(max(r.ask, captureRoom)) + f.Frames(fakePeriod)}
	if p, ok := lowPeriod(f.Frames(r.ask), e.facts.period, 16, sp.short, e.facts.period); ok {
		e.facts.period, e.facts.buffer = p, 3*p
	}
	w.eps, w.ever = append(w.eps, e), append(w.ever, e)
	return e, nil
}

func (e *fakeEndpoint) tick() {
	ch := e.facts.format.Channels
	n := int(e.facts.period) * ch
	e.ready = true
	if !e.input {
		k := copy(make([]float32, n), e.queue)
		e.played = append(e.played, e.queue[:k]...)
		e.queue = e.queue[k:]
		e.since += int64(k / ch)
		if k == 0 {
			e.dry++
		}
		return
	}
	p := fakePacket{b: make([]float32, n), c: capture{at: e.w.clock.Add(-e.facts.format.Duration(e.facts.period)), missed: e.count == 0 || e.missed}}
	e.missed = false
	for i := 0; i < n; i += ch {
		e.count++
		p.b[i] = float32(e.count)
	}
	e.packets = append(e.packets, p)
}

func (e *fakeEndpoint) lock() error {
	e.w.mu.Lock()
	if e.sp.gone {
		return hresult(errDeviceInvalidated).check("a call")
	}
	return nil
}

func (e *fakeEndpoint) about() about { return e.facts }

func (e *fakeEndpoint) queued() (int64, error) {
	defer e.w.mu.Unlock()
	if err := e.lock(); err != nil {
		return 0, err
	}
	n := len(e.queue)
	for _, p := range e.packets {
		n += len(p.b)
	}
	return int64(n / e.facts.format.Channels), nil
}

func (e *fakeEndpoint) write(b []float32) error {
	defer e.w.mu.Unlock()
	if err := e.lock(); err != nil {
		return err
	}
	e.queue = append(e.queue, b...)
	if int64(len(e.queue)/e.facts.format.Channels) > e.facts.buffer {
		panic("too many samples for the buffer")
	}
	return nil
}

func (e *fakeEndpoint) read(buf []float32) ([]float32, capture, error) {
	defer e.w.mu.Unlock()
	if err := e.lock(); err != nil || len(e.packets) == 0 {
		return buf[:0], capture{}, err
	}
	p := e.packets[0]
	e.packets = e.packets[1:]
	return append(buf[:0], p.b...), p.c, nil
}

func (e *fakeEndpoint) heard() (int64, time.Time, error) {
	defer e.w.mu.Unlock()
	if err := e.lock(); err != nil {
		return 0, time.Time{}, err
	}
	return e.since, e.w.clock, nil
}

func (e *fakeEndpoint) start() error {
	defer e.w.mu.Unlock()
	err := e.lock()
	if err == nil && !e.running {
		e.running = true
		e.next = e.w.clock.Add(e.facts.format.Duration(e.facts.period))
	}
	return err
}

func (e *fakeEndpoint) stop() error {
	defer e.w.mu.Unlock()
	err := e.lock()
	e.running = false
	return err
}

func (e *fakeEndpoint) reset() error {
	defer e.w.mu.Unlock()
	if e.lock(); e.running {
		panic("a reset of a running endpoint")
	}
	e.queue, e.packets, e.since = nil, nil, 0
	return nil
}

func (e *fakeEndpoint) wait(nap, limit time.Duration) {
	now := e.w.now()
	awake, end := now.Add(nap), now.Add(nap+limit)
	e.w.wait(func() bool {
		now := e.w.clock
		return e.bell.rang || e.ready && !now.Before(awake) || !now.Before(end)
	})
	e.w.mu.Lock()
	if e.bell.rang {
		e.bell.rang = false
	} else {
		e.ready = false
	}
	e.w.mu.Unlock()
}

func (e *fakeEndpoint) close() {
	e.w.mu.Lock()
	defer e.w.mu.Unlock()
	e.w.eps = slices.DeleteFunc(e.w.eps, func(x *fakeEndpoint) bool { return x == e })
}
