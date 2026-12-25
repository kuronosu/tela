package gamepad

import (
	"slices"
	"sync"
	"time"
)

// Max is how many pads are numbered. One more is ignored, also when a number is
// free later, until it is plugged in again.
const Max = 8

// maxRumble bounds a rumble, so that no forgotten one goes on.
const maxRumble = 5 * time.Second

// Pads numbers the connected pads and keeps their state. A pad keeps its number
// until it goes; the next one takes the lowest free.
//
// The driver is opened, told and closed by one goroutine of its own (run), so
// that nothing here waits for the system.
type Pads struct {
	open func(Sink) Driver
	wake chan struct{} // for run: something changed
	// now is the clock of a test, which ends the rumbles without timers.
	now func() time.Time

	mu      sync.Mutex
	slots   [Max]slot
	readers []*Reader
	running bool          // run has not ended
	done    chan struct{} // closed when run ends, nil before the first
	waking  bool          // the driver is becoming active: what it tells is from before
	// followed: the driver has been active since a reader came on, so the states
	// are of now. A Pads without a driver has no other.
	followed bool
}

type slot struct {
	id     ID
	on     bool
	name   string
	state  State
	rumble rumble
}

type rumble struct {
	low, high float32
	until     time.Time
	dirty     bool // the driver has not been told
	timer     *time.Timer
}

// New returns the pads that open tells about. It may return nil: the system has
// no pads. With a nil open there is no driver, and the caller uses the Pads as
// the sink itself: a test.
func New(open func(Sink) Driver) *Pads { return &Pads{open: open, wake: make(chan struct{}, 1)} }

// NewFake returns the pads of a test, which tells them itself. A rumble ends by
// the clock now.
func NewFake(now func() time.Time) *Pads {
	p := New(nil)
	p.now = now
	return p
}

// Reader is one who reads the pads.
type Reader struct {
	p       *Pads
	notify  func()
	started bool // it has asked for a pad
	on      bool
	fresh   bool // a Read would return something else
	pads    [Max]readerPad
}

type readerPad struct {
	// ignored are the buttons that were down when the reader came on, which it
	// does not see until they are up.
	ignored, down, pressed, released Buttons
}

// tell says that r has something new to read; p.mu is held.
func (r *Reader) tell() {
	if r.started && !r.fresh {
		r.fresh = true
		if r.notify != nil {
			r.notify()
		}
	}
}

// Pad is a pad as a Reader sees it.
type Pad struct {
	Connected bool
	Name      string
	State     State // at rest while the reader is off, and until the driver has looked
	// Pressed and Released are the buttons that the user pressed and let go since
	// the Read before. When the reader goes off or the pad goes, all are up and
	// none is Released.
	Pressed, Released Buttons

	slot int
	id   ID
}

// NewReader returns a Reader, off and not started. Close it. Once it has started,
// notify is called when it has something new to read, once until the next Read:
// from any goroutine, under a lock, so it only passes the news on.
func (p *Pads) NewReader(notify func()) *Reader {
	r := &Reader{p: p, notify: notify}
	p.mu.Lock()
	p.readers = append(p.readers, r)
	p.mu.Unlock()
	return r
}

// Close forgets r.
func (r *Reader) Close() {
	p := r.p
	p.mu.Lock()
	defer p.mu.Unlock()
	r.setOn(false)
	r.started = false
	p.readers = slices.DeleteFunc(p.readers, func(x *Reader) bool { return x == r })
	p.changed()
}

// Start opens the driver if it is the first one, without waiting for it. The pads
// that another reader has already are new to r.
func (r *Reader) Start() {
	p := r.p
	p.mu.Lock()
	defer p.mu.Unlock()
	if !r.started {
		r.started = true
		if slices.ContainsFunc(p.slots[:], func(s slot) bool { return s.on }) {
			r.tell()
		}
		p.changed()
	}
}

// SetOn says whether r gets the input. The buttons that are down when it comes
// on are not its own: they are down for it once they are pressed again.
func (r *Reader) SetOn(on bool) {
	p := r.p
	p.mu.Lock()
	defer p.mu.Unlock()
	if r.on != on {
		r.setOn(on)
		p.changed()
	}
}

func (r *Reader) setOn(on bool) {
	r.on = on
	for i := range r.pads {
		r.pads[i].down, r.pads[i].ignored = 0, r.p.slots[i].state.Buttons
	}
	r.tell()
}

// Fresh reports whether a Read would return something new.
func (r *Reader) Fresh() bool {
	r.p.mu.Lock()
	defer r.p.mu.Unlock()
	return r.fresh
}

// Read returns the pads, and forgets what was pressed and released. A button that
// was pressed and is up already is down for this Read alone, which is new again.
func (r *Reader) Read() (pads [Max]Pad) {
	p := r.p
	p.mu.Lock()
	defer p.mu.Unlock()
	r.fresh = false
	for i := range pads {
		s, rp := &p.slots[i], &r.pads[i]
		if !s.on {
			continue
		}
		pads[i] = Pad{Connected: true, Name: s.name, Pressed: rp.pressed, Released: rp.released, slot: i, id: s.id}
		if r.on && (p.followed || p.open == nil) {
			pads[i].State = s.state
			pads[i].State.Buttons = rp.down
		}
		if rp.pressed&^rp.down != 0 {
			r.tell()
		}
		rp.pressed, rp.released = 0, 0
	}
	return pads
}

// Rumble shakes a pad that r read, for d. It does nothing while r is off, or if
// the pad is gone.
func (r *Reader) Rumble(pad Pad, low, high float32, d time.Duration) {
	p := r.p
	p.mu.Lock()
	defer p.mu.Unlock()
	if !r.on || !pad.Connected || !p.slots[pad.slot].on || p.slots[pad.slot].id != pad.id {
		return
	}
	low, high = unit(low), unit(high)
	d = min(d, maxRumble)
	if d <= 0 {
		low, high = 0, 0
	}
	p.setRumble(&p.slots[pad.slot], low, high, d)
	p.changed()
}

func unit(v float32) float32 { return float32(max(0, min(finite(v), 1))) }

// setRumble sets a rumble and when it ends; p.mu is held.
func (p *Pads) setRumble(s *slot, low, high float32, d time.Duration) {
	if s.rumble.timer != nil {
		s.rumble.timer.Stop()
	}
	s.rumble = rumble{low: low, high: high, dirty: true}
	if low == 0 && high == 0 {
		return
	}
	if p.now != nil {
		s.rumble.until = p.now().Add(d)
		return
	}
	s.rumble.until = time.Now().Add(d)
	id := s.id
	var t *time.Timer
	t = time.AfterFunc(d, func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		if s.on && s.id == id && s.rumble.timer == t {
			p.setRumble(s, 0, 0, 0)
			p.changed()
		}
	})
	s.rumble.timer = t
}

// WaitClosed waits, once every reader is closed, until the driver has stopped the
// motors and closed, or until limit: the process may end after it.
func (p *Pads) WaitClosed(limit time.Duration) {
	p.mu.Lock()
	done := p.done
	p.mu.Unlock()
	if done == nil {
		return
	}
	select {
	case <-done:
	case <-time.After(limit):
	}
}

// Rumbling returns the speed of the motors of a pad. For tests.
func (p *Pads) Rumbling(id ID) (low, high float32) {
	p.mu.Lock()
	defer p.mu.Unlock()
	_, s := p.slot(id)
	if s == nil {
		return 0, 0
	}
	r := s.rumble
	if p.now != nil && !p.now().Before(r.until) {
		return 0, 0
	}
	return r.low, r.high
}

// --- Sink ---

var _ Sink = (*Pads)(nil)

func (p *Pads) slot(id ID) (int, *slot) {
	for i := range p.slots {
		if s := &p.slots[i]; s.on && s.id == id {
			return i, s
		}
	}
	return -1, nil
}

func (p *Pads) tell() {
	for _, r := range p.readers {
		r.tell()
	}
}

// Connected is Sink's.
func (p *Pads) Connected(id ID, name string) { p.Connect(id, name) }

// Connect is Connected, and reports whether there was a number for the pad.
func (p *Pads) Connect(id ID, name string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	defer p.tell()
	if _, s := p.slot(id); s != nil {
		s.name = name
		return true
	}
	for i := range p.slots {
		if s := &p.slots[i]; !s.on {
			*s = slot{id: id, on: true, name: name}
			return true
		}
	}
	return false
}

// Disconnected is Sink's.
func (p *Pads) Disconnected(id ID) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if i, s := p.slot(id); s != nil {
		p.drop(i)
	}
}

// drop frees a slot; p.mu is held.
func (p *Pads) drop(i int) {
	if t := p.slots[i].rumble.timer; t != nil {
		t.Stop()
	}
	p.slots[i] = slot{}
	for _, r := range p.readers {
		r.pads[i] = readerPad{}
	}
	p.tell()
}

// State is Sink's.
func (p *Pads) State(id ID, st State) {
	p.set(id, filter(st))
}

// SetState is State with what is left past the dead zones: what the readers get.
// For tests.
func (p *Pads) SetState(id ID, st State) { p.set(id, deadZones(st, 0, 0, 0)) }

func (p *Pads) set(id ID, st State) {
	p.mu.Lock()
	defer p.mu.Unlock()
	i, s := p.slot(id)
	if s == nil {
		return
	}
	st = hold(st, s.state.Buttons)
	changed := s.state != st
	s.state = st
	for _, r := range p.readers {
		if !r.on {
			continue
		}
		rp := &r.pads[i]
		if p.waking {
			rp.ignored |= st.Buttons &^ rp.down
		}
		rp.ignored &= st.Buttons
		down := st.Buttons &^ rp.ignored
		rp.pressed |= down &^ rp.down
		rp.released |= rp.down &^ down
		rp.down = down
		if changed {
			r.tell()
		}
	}
}

// --- the driver ---

// changed makes run look again; p.mu is held.
func (p *Pads) changed() {
	if !p.active() {
		p.followed = false
		for i := range p.slots { // nobody may stop them later
			if s := &p.slots[i]; s.rumble.low != 0 || s.rumble.high != 0 {
				p.setRumble(s, 0, 0, 0)
			}
		}
	}
	if p.open != nil && !p.running && p.wanted() {
		p.running, p.done = true, make(chan struct{})
		go p.run(p.done)
		return
	}
	select {
	case p.wake <- struct{}{}:
	default:
	}
}

// wanted reports whether a reader has started, and active whether one that has
// is on; p.mu is held.
func (p *Pads) wanted() bool {
	return slices.ContainsFunc(p.readers, func(r *Reader) bool { return r.started })
}

func (p *Pads) active() bool {
	return slices.ContainsFunc(p.readers, func(r *Reader) bool { return r.started && r.on })
}

// wakes says that the driver is about to be active.
func (p *Pads) wakes() {
	p.mu.Lock()
	p.waking = true
	p.mu.Unlock()
}

// follows says that the driver is active: it has told what the pads are like now.
func (p *Pads) follows() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.waking = false
	if !p.followed && p.active() {
		p.followed = true
		p.tell()
	}
}

// run opens the driver, tells it what changes and closes it when no reader is
// left.
func (p *Pads) run(done chan struct{}) {
	defer close(done)
	d := p.open(p)
	if d == nil {
		return // running stays: there is nothing to try again
	}
	active := false
	for {
		p.mu.Lock()
		want, on := p.wanted(), p.active()
		var rumbles []slot
		for i := range p.slots {
			if s := &p.slots[i]; s.on && s.rumble.dirty {
				s.rumble.dirty = false
				rumbles = append(rumbles, *s)
			}
		}
		p.mu.Unlock()
		if on && !active {
			p.wakes()
			d.SetActive(true)
		}
		if on {
			p.follows()
		}
		for _, s := range rumbles {
			var left time.Duration
			if !s.rumble.until.IsZero() {
				left = max(0, time.Until(s.rumble.until))
			}
			d.Rumble(s.id, s.rumble.low, s.rumble.high, left)
		}
		if !on && active {
			d.SetActive(false)
		}
		active = on
		if want {
			<-p.wake
			continue
		}
		d.Close()
		p.mu.Lock()
		for i := range p.slots {
			p.drop(i)
		}
		if !p.wanted() {
			p.running = false
			p.mu.Unlock()
			return
		}
		p.mu.Unlock()
		if d = p.open(p); d == nil {
			return
		}
		active = false
	}
}
