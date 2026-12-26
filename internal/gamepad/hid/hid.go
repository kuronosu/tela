// Package hid is the second gamepad driver of Windows, beside XInput's
// (ADR-427): the DualShock 4, the DualSense and the Switch Pro Controller, by
// USB and by Bluetooth, from the reports that they send as HID devices. SDL's
// HIDAPI drivers were the reference.
//
// Windows says when a HID device comes or goes, so nothing looks for one. A pad
// sends its reports by itself, several in a frame; one goroutine for each waits
// for them while somebody listens, and leaves them in Windows' queue otherwise.
//
// The rules are in this file, over a small [system] and its devices; sony.go and
// nintendo.go have the reports, and system_windows.go the calls.
package hid

import (
	"math"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kuronosu/tela/internal/gamepad"
)

const (
	// silence is how long a pad may send nothing. By Bluetooth, and through
	// Sony's adapter, that may be all there is when it is turned off.
	silence = time.Second
	// catchUp bounds SetActive's wait for what is held from before.
	catchUp = 200 * time.Millisecond
	// between is the least time between two reports to the motors: by Bluetooth
	// a pad does not take one in every frame (SDL's RUMBLE_WRITE_FREQUENCY_MS).
	between = 30 * time.Millisecond

	forever time.Duration = math.MaxInt64
)

// system is the part of Windows that the driver uses.
type system interface {
	// list returns the paths of the HID devices.
	list() []string
	// virtual reports whether ViGEmBus made the device, a program and no pad.
	virtual(path string) bool
	// open opens a device, unless it is not a pad or another program has it for
	// itself.
	open(path string) (device, error)
	// watch sends to c, if it has room, when a HID device comes or goes.
	watch(c chan<- struct{}) (stop func())
}

// device is an open HID device. One goroutine reads and one writes.
type device interface {
	// read returns the next report, which begins with its ID, until the next
	// call; or nil if none comes in time.
	read(wait time.Duration) ([]byte, error)
	// write sends a report, with zeros up to the length that Windows wants.
	write(report []byte) error
	// feature returns a feature report, or nil.
	feature(id byte) []byte
	// serial returns the serial number, the pad's address by Bluetooth.
	serial() string
	// cancel ends the read, and those after it.
	cancel()
	close()
}

// protocol is how a kind of pad talks.
type protocol interface {
	// start readies the pad to send its reports, if it needs that. It returns
	// the address of a pad by USB where it can, and false if the pad does not
	// answer.
	start(device) (address string, ok bool)
	// parse reads a report, and reports whether it has the state of a pad.
	parse(report []byte) (gamepad.State, bool)
	// steady reports whether the pad sends reports like the last one all the
	// time, and not only when something changes.
	steady() bool
	// rumble sets the motors, from 0 to 255. They stop by themselves if it is
	// not called again within again.
	rumble(d device, low, high uint8)
	again() time.Duration
	// stop leaves the pad as it was found, but for its motors.
	stop(device)
}

// model is a pad that the driver knows.
type model struct {
	name     string
	protocol func(m model, bluetooth bool) protocol
	adapter  bool // Sony's, which sends reports without a pad too
	edge     bool
}

// models are the known pads, by vendor<<16 | product.
var models = map[uint32]model{
	0x054c_05c4: {name: "DualShock 4", protocol: newDualShock},
	0x054c_09cc: {name: "DualShock 4", protocol: newDualShock},
	0x054c_0ba0: {name: "DualShock 4", protocol: newDualShock, adapter: true},
	0x054c_0ce6: {name: "DualSense", protocol: newDualSense},
	0x054c_0df2: {name: "DualSense Edge", protocol: newDualSense, edge: true},
	0x057e_2009: {name: "Nintendo Switch Pro Controller", protocol: newSwitchPro},
}

// identify returns the vendor and product in a path, and whether the device is
// connected by Bluetooth:
//
//	\\?\HID#VID_054C&PID_05C4#6&35da1ee3&0&0000#{4d1e55b2-f16f-11cf-88cb-001111000030}
//	\\?\HID#{00001124-0000-1000-8000-00805f9b34fb}_VID&0002054c_PID&05c4#8&1a2b3c4d&0&0000#{4d1e…}
//
// There, 00001124 is the HID service, and 0002 says that the vendor is a USB one.
func identify(path string) (id uint32, bluetooth bool) {
	path = strings.ToUpper(path)
	hex := func(key string) uint32 {
		_, s, _ := strings.Cut(path, key)
		s = strings.TrimLeft(s, "_&")
		if i := strings.IndexFunc(s, func(r rune) bool { return !strings.ContainsRune("0123456789ABCDEF", r) }); i >= 0 {
			s = s[:i]
		}
		v, _ := strconv.ParseUint(s, 16, 32)
		return uint32(v) & 0xffff
	}
	return hex("VID")<<16 | hex("PID"), strings.Contains(path, "-0000-1000-8000-00805F9B34FB}")
}

// ofXInput reports whether a device is one of XInput's, by Microsoft's rule.
func ofXInput(path string) bool { return strings.Contains(strings.ToUpper(path), "&IG_") }

// parseIgnored reads a list as "0x054c/0x05c4,0x057e/0x2009".
func parseIgnored(list string) map[uint32]bool {
	ids := map[uint32]bool{}
	for s := range strings.SplitSeq(list, ",") {
		v, p, _ := strings.Cut(strings.TrimSpace(s), "/")
		vendor, err1 := strconv.ParseUint(v, 0, 16)
		product, err2 := strconv.ParseUint(p, 0, 16)
		if err1 == nil && err2 == nil {
			ids[uint32(vendor<<16|product)] = true
		}
	}
	return ids
}

// Mark is in every ID of this driver and in none of XInput's.
const Mark gamepad.ID = 1 << 63

// lastID is of the process: a driver that opens later must not repeat an ID.
var lastID atomic.Uint64

type driver struct {
	sys     system
	sink    gamepad.Sink
	ignored map[uint32]bool
	changed chan struct{} // the devices, for watch
	quit    chan struct{}
	unwatch func()
	wg      sync.WaitGroup

	mu     sync.Mutex
	turn   *sync.Cond // active, closed, or a pad's behind
	pads   map[string]*pad
	active bool
	closed bool
}

type pad struct {
	path      string
	model     model
	bluetooth bool
	dev       device
	protocol  protocol
	order     chan struct{} // for motors: rumble has changed

	// Under the driver's mu.
	address string // of the pad, "" if it is not known
	live    bool   // it sends reports
	worked  bool   // it was live
	behind  bool   // state is from before the driver became active
	off     bool   // SetActive waited for it in vain, and does not again
	id      gamepad.ID
	state   gamepad.State
	told    gamepad.State
	rumble  rumble
}

type rumble struct {
	low, high uint8
	until     time.Time
}

// newDriver returns a driver without the pads of ignored, a list like
// SDL_GAMECONTROLLER_IGNORE_DEVICES: Steam gives it to a game with the pads that
// the game gets from Steam as others, XInput's.
func newDriver(sys system, sink gamepad.Sink, ignored string) *driver {
	d := &driver{
		sys: sys, sink: sink, ignored: parseIgnored(ignored),
		changed: make(chan struct{}, 1), quit: make(chan struct{}), pads: map[string]*pad{},
	}
	d.turn = sync.NewCond(&d.mu)
	// The watch goes first, so that nothing falls between it and the scan.
	d.unwatch = sys.watch(d.changed)
	d.scan()
	d.wg.Go(d.watch)
	return d
}

func (d *driver) watch() {
	for {
		select {
		case <-d.changed:
			d.scan()
		case <-d.quit:
			return
		}
	}
}

// scan opens the pads that are new and forgets those that are gone. One that
// cannot be opened, as another program holds it, is tried again when some device
// comes or goes.
//
// With a pad of ViGEmBus there are none: DS4Windows and its like read the pads
// and make one of XInput's for each.
func (d *driver) scan() {
	paths := d.sys.list()
	known := map[string]bool{}
	for _, path := range paths {
		if ofXInput(path) {
			if d.sys.virtual(path) {
				clear(known)
				break
			}
			continue
		}
		id, _ := identify(path)
		if _, ok := models[id]; ok && !d.ignored[id] {
			known[path] = true
		}
	}
	d.mu.Lock()
	for path, p := range d.pads {
		if known[path] {
			delete(known, path)
		} else {
			d.forget(p)
		}
	}
	d.mu.Unlock()
	for _, path := range paths {
		if known[path] {
			d.add(path)
		}
	}
}

func (d *driver) add(path string) {
	dev, err := d.sys.open(path)
	if err != nil {
		return
	}
	id, bluetooth := identify(path)
	m := models[id]
	p := &pad{
		path: path, model: m, bluetooth: bluetooth, dev: dev, protocol: m.protocol(m, bluetooth),
		order: make(chan struct{}, 1), behind: true,
	}
	if bluetooth {
		p.address = strings.ToLower(dev.serial())
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		dev.close()
		return
	}
	d.pads[path] = p
	d.wg.Go(func() { d.serve(p) })
}

// forget takes p away and ends its goroutines; d.mu is held.
func (d *driver) forget(p *pad) {
	if d.pads[p.path] == p {
		delete(d.pads, p.path)
	}
	p.live = false
	if !d.closed {
		d.gone(p)
	}
	d.settle() // its twin may be one again
	p.dev.cancel()
	d.turn.Broadcast()
}

// serve reads p until its device fails.
func (d *driver) serve(p *pad) {
	for d.session(p) {
	}
	d.mu.Lock()
	// It may be there again already, under the same path.
	if d.pads[p.path] == p && p.worked {
		select {
		case d.changed <- struct{}{}:
		default:
		}
	}
	d.forget(p)
	d.mu.Unlock()
	p.dev.close()
}

// session readies p and reads it until it goes silent, or returns false if its
// device failed.
func (d *driver) session(p *pad) bool {
	address, ok := p.protocol.start(p.dev)
	if !ok {
		// It may be off: Windows may keep a pad that was paired.
		if _, err := p.dev.read(forever); err != nil {
			return false
		}
		address, _ = p.protocol.start(p.dev)
	}
	if !p.bluetooth {
		d.mu.Lock()
		p.address = address
		d.mu.Unlock()
	}
	quit := make(chan struct{})
	var motors sync.WaitGroup
	motors.Go(func() { d.motors(p, quit) })
	alive := d.follow(p)
	d.mu.Lock()
	p.live = false
	d.settle()
	d.mu.Unlock()
	close(quit)
	motors.Wait()
	p.protocol.stop(p.dev)
	return alive
}

// follow tells what p reports, while the driver is active.
func (d *driver) follow(p *pad) bool {
	var (
		state  gamepad.State
		live   bool      // it has told a state
		last   time.Time // and when, or when somebody began to listen
		queued = true    // the reports are from before: only the last one counts
		fresh  bool      // state is of the queue
	)
	for {
		waited, ok := d.wait(p)
		if !ok {
			return false
		}
		if waited {
			queued, fresh, last = true, false, time.Now()
		}
		wait := forever
		if queued {
			wait = 0
		} else if live && p.protocol.steady() {
			wait = silence
		}
		report, err := p.dev.read(wait)
		if err != nil {
			return false
		}
		if queued && report == nil {
			queued = false
			if fresh {
				d.tell(p, state)
			}
			continue
		}
		s, ok := p.protocol.parse(report)
		if ok {
			state, live, fresh, last = s, true, true, time.Now()
		}
		switch {
		case queued:
		case ok:
			d.tell(p, state)
		case live && p.protocol.steady() && time.Since(last) >= silence:
			return true
		default: // an adapter without a pad
			d.mu.Lock()
			d.caughtUp(p)
			d.mu.Unlock()
		}
	}
}

// wait returns once the driver is active, and whether it had to wait; or false
// when p is over.
func (d *driver) wait(p *pad) (waited, ok bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for {
		if d.closed || d.pads[p.path] != p {
			return waited, false
		}
		if d.active {
			return waited, true
		}
		waited = true
		d.turn.Wait()
	}
}

func (d *driver) tell(p *pad, s gamepad.State) {
	d.mu.Lock()
	defer d.mu.Unlock()
	p.state, p.live, p.worked, p.off = s, true, true, false
	d.settle()
	d.caughtUp(p)
}

// caughtUp lets SetActive return, if p was the last; d.mu is held.
func (d *driver) caughtUp(p *pad) {
	if p.behind {
		p.behind = false
		d.turn.Broadcast()
	}
}

// settle tells the sink what differs from what it knows; d.mu is held.
func (d *driver) settle() {
	if d.closed {
		return
	}
	for _, p := range d.pads {
		if p.id != 0 && !d.shown(p) {
			d.gone(p)
		}
	}
	for _, p := range d.pads {
		if !d.shown(p) {
			continue
		}
		if p.id == 0 {
			p.id, p.told = Mark|gamepad.ID(lastID.Add(1)), gamepad.State{}
			d.sink.Connected(p.id, p.model.name)
		}
		if d.active && p.state != p.told {
			p.told = p.state
			d.sink.State(p.id, p.state)
		}
	}
}

func (d *driver) gone(p *pad) {
	if p.id != 0 {
		d.sink.Disconnected(p.id)
		p.id, p.rumble = 0, rumble{}
	}
}

// shown reports whether p is a pad for the sink. One that charges by USB while it
// is connected by Bluetooth is there twice, and the cable is the quicker.
func (d *driver) shown(p *pad) bool {
	if !p.live || !p.bluetooth || p.address == "" {
		return p.live
	}
	for _, o := range d.pads {
		if o.live && !o.bluetooth && o.address == p.address {
			return false
		}
	}
	return true
}

// SetActive implements gamepad.Driver. It waits a little for the first report of
// each pad, which tells what was held from before.
func (d *driver) SetActive(active bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.active == active {
		return
	}
	d.active = active
	d.turn.Broadcast()
	if !active {
		return
	}
	for _, p := range d.pads {
		p.behind = !p.off
	}
	late := false
	timer := time.AfterFunc(catchUp, func() {
		d.mu.Lock()
		late = true
		d.mu.Unlock()
		d.turn.Broadcast()
	})
	defer timer.Stop()
	for !late && d.anyBehind() {
		d.turn.Wait()
	}
	for _, p := range d.pads {
		p.off = p.behind
	}
}

func (d *driver) anyBehind() bool {
	for _, p := range d.pads {
		if p.behind {
			return true
		}
	}
	return false
}

// Rumble implements gamepad.Driver.
func (d *driver) Rumble(id gamepad.ID, low, high float32, t time.Duration) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, p := range d.pads {
		if p.id == id {
			p.rumble = rumble{speed(low), speed(high), time.Now().Add(t)}
			select {
			case p.order <- struct{}{}:
			default:
			}
		}
	}
}

func speed(v float32) uint8 { return uint8(v*255 + 0.5) }

// motors does what Rumble asks of p, repeats it for as long as it lasts, and
// stops the motors at its end, or at quit's.
func (d *driver) motors(p *pad, quit <-chan struct{}) {
	timer := time.NewTimer(0)
	timer.Stop()
	defer timer.Stop()
	var on rumble // what they do
	var at time.Time
	for {
		select {
		case <-p.order:
		case <-timer.C:
		case <-quit:
			if on != (rumble{}) {
				p.protocol.rumble(p.dev, 0, 0)
			}
			return
		}
		d.mu.Lock()
		want := p.rumble
		d.mu.Unlock()
		now := time.Now()
		until := want.until
		if want.until = (time.Time{}); !now.Before(until) {
			want = rumble{}
		}
		still := want == rumble{}
		if want != on || !still && now.Sub(at) >= p.protocol.again() {
			p.protocol.rumble(p.dev, want.low, want.high)
			on, at = want, now
			time.Sleep(between) // and of what is ordered meanwhile, the last is done
		}
		if still {
			timer.Stop()
		} else {
			timer.Reset(min(time.Until(until), time.Until(at.Add(p.protocol.again()))))
		}
	}
}

// Close implements gamepad.Driver.
func (d *driver) Close() {
	d.unwatch()
	close(d.quit)
	d.mu.Lock()
	d.closed = true
	for _, p := range d.pads {
		p.dev.cancel()
	}
	d.turn.Broadcast()
	d.mu.Unlock()
	d.wg.Wait()
}
