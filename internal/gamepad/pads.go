package gamepad

import (
	"slices"
	"sync"
	"time"
)

// Max is how many pads are numbered; more are ignored until one goes.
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

	mu      sync.Mutex
	slots   [Max]slot
	readers []*Reader
	running bool // run has not ended
	waking  bool // the driver is becoming active: what it tells is from before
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

// Reader is one who reads the pads.
type Reader struct {
	p       *Pads
	started bool // it has asked for a pad
	on      bool
	pads    [Max]readerPad
}

type readerPad struct {
	// ignored are the buttons that were down when the reader came on, which it
	// does not see until they are up.
	ignored, down, pressed Buttons
}

// Pad is a pad as a Reader sees it.
type Pad struct {
	Connected bool
	Name      string
	State     State   // at rest while the reader is off
	Pressed   Buttons // that went down since the Read before, though they may be up again

	slot int
	id   ID
}

// NewReader returns a Reader, off and not started. Close it.
func (p *Pads) NewReader() *Reader {
	r := &Reader{p: p}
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
	r.on, r.started = false, false
	p.readers = slices.DeleteFunc(p.readers, func(x *Reader) bool { return x == r })
	p.changed()
}

// Start opens the driver if it is the first one. It does not wait for it.
func (r *Reader) Start() {
	p := r.p
	p.mu.Lock()
	defer p.mu.Unlock()
	if !r.started {
		r.started = true
		p.changed()
	}
}

// SetOn says whether r gets the input. The buttons that are down when it comes
// on are not its own: they are down for it once they are pressed again.
func (r *Reader) SetOn(on bool) {
	p := r.p
	p.mu.Lock()
	defer p.mu.Unlock()
	if r.on == on {
		return
	}
	r.on = on
	for i := range r.pads {
		r.pads[i] = readerPad{ignored: p.slots[i].state.Buttons}
	}
	p.changed()
}

// Read returns the pads, and forgets what was pressed.
func (r *Reader) Read() (pads [Max]Pad) {
	p := r.p
	p.mu.Lock()
	defer p.mu.Unlock()
	for i := range pads {
		s, rp := &p.slots[i], &r.pads[i]
		if !s.on {
			rp.pressed = 0
			continue
		}
		pads[i] = Pad{Connected: true, Name: s.name, slot: i, id: s.id}
		if r.on {
			pads[i].State, pads[i].Pressed = s.state, rp.pressed
			pads[i].State.Buttons = rp.down
		}
		rp.pressed = 0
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

// Rumbling returns the speed of the motors of a pad. For tests.
func (p *Pads) Rumbling(pad int) (low, high float32) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.slots[pad].rumble.low, p.slots[pad].rumble.high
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

// Connected is Sink's.
func (p *Pads) Connected(id ID, name string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, s := p.slot(id); s != nil {
		s.name = name
		return
	}
	for i := range p.slots {
		if s := &p.slots[i]; !s.on {
			*s = slot{id: id, on: true, name: name}
			return
		}
	}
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
}

// State is Sink's.
func (p *Pads) State(id ID, st State) {
	st = filter(st)
	p.mu.Lock()
	defer p.mu.Unlock()
	i, s := p.slot(id)
	if s == nil {
		return
	}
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
		rp.down = down
	}
}

// --- the driver ---

// changed makes run look again; p.mu is held.
func (p *Pads) changed() {
	if !p.active() {
		for i := range p.slots { // nobody may stop them later
			if s := &p.slots[i]; s.rumble.low != 0 || s.rumble.high != 0 {
				p.setRumble(s, 0, 0, 0)
			}
		}
	}
	if p.open != nil && !p.running && p.wanted() {
		p.running = true
		go p.run()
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

func (p *Pads) setWaking(on bool) {
	p.mu.Lock()
	p.waking = on
	p.mu.Unlock()
}

// run opens the driver, tells it what changes and closes it when no reader is
// left.
func (p *Pads) run() {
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
			p.setWaking(true)
			d.SetActive(true)
			p.setWaking(false)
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
