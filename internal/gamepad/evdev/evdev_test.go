//go:build linux

package evdev

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"

	"github.com/kuronosu/tela/internal/gamepad"
)

// TestLayouts checks the structs and the requests against what a C program
// prints for linux/input.h.
func TestLayouts(t *testing.T) {
	long := unsafe.Sizeof(uint(0))
	eventLen, effectLen, setFF := uintptr(24), uintptr(48), uintptr(0x40304580)
	if long == 4 {
		eventLen, effectLen, setFF = 16, 44, 0x402c4580
	}
	for _, c := range []struct {
		name      string
		got, want uintptr
	}{
		{"input_event", unsafe.Sizeof(event{}), eventLen},
		{"input_event.type", unsafe.Offsetof(event{}.Type), 2 * long},
		{"ff_effect", unsafe.Sizeof(effect{}), effectLen},
		{"ff_effect.replay", unsafe.Offsetof(effect{}.Length), 10},
		{"ff_effect.u", unsafe.Offsetof(effect{}.Strong), 16},
		{"EVIOCGID", ior(nrID, unsafe.Sizeof(inputID{})), 0x80084502},
		{"EVIOCGNAME(256)", ior(nrName, 256), 0x81004506},
		{"EVIOCGKEY(96)", ior(nrKey, 96), 0x80604518},
		{"EVIOCGABS(1)", ior(nrAbs+1, unsafe.Sizeof(absInfo{})), 0x80184541},
		{"EVIOCSFF", iow(nrSetFF, unsafe.Sizeof(effect{})), setFF},
		{"EVIOCSMASK", iow(nrMask, unsafe.Sizeof(inputMask{})), 0x40104593},
	} {
		if c.got != c.want {
			t.Errorf("%s: %#x, want %#x", c.name, c.got, c.want)
		}
	}
}

// fakePad is the kernel's side of a node: a socket for the events and the
// answers to ioctl.
type fakePad struct {
	device
	name string
	peer *os.File

	mu      sync.Mutex
	keys    bitset
	axes    [numAxes]int32
	masked  bool
	effects []effect
}

func plug(name string, d device) *fakePad {
	return &fakePad{device: d, name: name, keys: newBitset(numKeys), axes: d.rest()}
}

func (p *fakePad) open(t *testing.T) (*node, error) {
	fds, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_SEQPACKET|unix.SOCK_NONBLOCK|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	p.mu.Lock()
	p.peer = os.NewFile(uintptr(fds[1]), "peer")
	p.mu.Unlock()
	n, err := newNode(os.NewFile(uintptr(fds[0]), "node"), true)
	if err == nil {
		n.ioctl = func(req uintptr, arg unsafe.Pointer) error { return p.ioctl(t, req, arg) }
	}
	return n, err
}

func (p *fakePad) ioctl(t *testing.T, req uintptr, arg unsafe.Pointer) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	c := p.caps()
	size := req >> 16 & 0x3fff
	bits := func(b bitset) error {
		copy(unsafe.Slice((*uint)(arg), size/unsafe.Sizeof(uint(0))), b)
		return nil
	}
	switch nr := req & 0xff; {
	case req>>30 == 2 && nr == nrID:
		*(*inputID)(arg) = inputID{p.bus, p.vendor, p.product, 1}
	case req>>30 == 2 && nr == nrName:
		copy(unsafe.Slice((*byte)(arg), size), p.name+"\x00")
	case req>>30 == 2 && nr == nrProp:
		return bits(c.props)
	case req>>30 == 2 && nr == nrKey:
		return bits(p.keys)
	case req>>30 == 2 && nr == nrBit+evKey:
		return bits(c.keys)
	case req>>30 == 2 && nr == nrBit+evRel:
		return bits(c.rels)
	case req>>30 == 2 && nr == nrBit+evAbs:
		return bits(c.abs)
	case req>>30 == 2 && nr == nrBit+evFF:
		return bits(set(numFF, []int{ffRumble}))
	case req>>30 == 2 && nr >= nrAbs && nr < nrAbs+numAxes:
		r := c.ranges[nr-nrAbs]
		*(*absInfo)(arg) = absInfo{Value: p.axes[nr-nrAbs], Min: r.min, Max: r.max}
	case req>>30 == 1 && nr == nrMask:
		p.masked = (*inputMask)(arg).Size == 0
	case req>>30 == 1 && nr == nrSetFF:
		e := (*effect)(arg)
		if e.ID == -1 {
			e.ID = 3
		}
		p.effects = append(p.effects, *e)
	default:
		t.Errorf("ioctl %#x", req)
		return unix.EINVAL
	}
	return nil
}

// send changes the state of the pad, with its events if somebody listens.
func (p *fakePad) send(events ...event) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, e := range events {
		switch e.Type {
		case evKey:
			p.keys.set(int(e.Code), e.Value != 0)
		case evAbs:
			p.axes[e.Code] = e.Value
		}
	}
	if !p.masked && p.peer != nil {
		p.peer.Write(unsafe.Slice((*byte)(unsafe.Pointer(&events[0])), len(events)*eventSize))
	}
}

// logSink is a Sink that a test reads as lines.
type logSink chan string

func (s logSink) Connected(id gamepad.ID, name string) { s <- "connected " + name }
func (s logSink) Disconnected(gamepad.ID)              { s <- "disconnected" }
func (s logSink) State(_ gamepad.ID, st gamepad.State) {
	line := "state"
	for b := range gamepad.NumButtons {
		if st.Buttons.Has(b) {
			line += " " + b.String()
		}
	}
	if x := math.Round(float64(st.LeftX)*10) / 10; x != 0 {
		line += fmt.Sprintf(" x=%g", x)
	}
	s <- line
}

func (s logSink) expect(t *testing.T, want ...string) {
	t.Helper()
	for _, w := range want {
		select {
		case got := <-s:
			if got != w {
				t.Fatalf("%q, want %q", got, w)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("nothing, want %q", w)
		}
	}
	select {
	case got := <-s:
		t.Fatalf("%q, want nothing more", got)
	default:
	}
}

// bench is a driver over a directory of its own, whose files stand for nodes.
type bench struct {
	t    *testing.T
	dir  string
	sink logSink
	d    *driver

	mu     sync.Mutex
	pads   map[string]*fakePad
	opened map[string]int
}

func newBench(t *testing.T) *bench {
	return &bench{t: t, dir: t.TempDir(), sink: make(logSink, 100), pads: map[string]*fakePad{}, opened: map[string]int{}}
}

func (b *bench) start() {
	b.d = newDriver(b.sink, b.dir, func(path string) (*node, error) {
		b.mu.Lock()
		defer b.mu.Unlock()
		name := filepath.Base(path)
		b.opened[name]++
		// Like udev: whoever may not write it may not open it yet.
		if fi, err := os.Stat(path); err != nil || fi.Mode()&0o200 == 0 {
			return nil, unix.EACCES
		}
		return b.pads[name].open(b.t)
	})
	b.t.Cleanup(b.d.Close)
}

func (b *bench) plug(name string, p *fakePad, mode os.FileMode) {
	b.t.Helper()
	b.mu.Lock()
	b.pads[name] = p
	b.mu.Unlock()
	if err := os.WriteFile(filepath.Join(b.dir, name), nil, mode); err != nil {
		b.t.Fatal(err)
	}
}

func (b *bench) unplug(name string) {
	b.t.Helper()
	if err := os.Remove(filepath.Join(b.dir, name)); err != nil {
		b.t.Fatal(err)
	}
}

func TestHotPlug(t *testing.T) {
	b := newBench(t)
	os.Mkdir(filepath.Join(b.dir, "by-id"), 0o755)
	b.plug("event10", plug("Ten", xbox360), 0o600)
	b.plug("event9", plug("Nine", dualSense), 0o600)
	b.plug("event1", plug("Mouse", device{keys: span(btnMouse, 0x117), rels: []int{0, 1}}), 0o600)
	b.plug("js0", nil, 0o600)
	b.start()
	b.sink.expect(t, "connected Nine", "connected Ten")

	// udev makes it readable a moment later.
	b.plug("event11", plug("Eleven", switchPro), 0o400)
	os.Chmod(filepath.Join(b.dir, "event11"), 0o600)
	b.sink.expect(t, "connected Eleven")

	b.unplug("event9")
	b.sink.expect(t, "disconnected")
	b.plug("event9", plug("Other", dualShock4), 0o600)
	b.sink.expect(t, "connected Other")

	// A device that goes is told by its read too, and only once.
	b.pads["event10"].peer.Close()
	b.sink.expect(t, "disconnected")
	b.unplug("event10")
	// The mouse is not opened again.
	os.Chmod(filepath.Join(b.dir, "event1"), 0o600)
	b.plug("event12", plug("Twelve", xbox360), 0o600)
	b.sink.expect(t, "connected Twelve")
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.opened["event1"] != 1 || b.opened["js0"] != 0 || b.opened["by-id"] != 0 {
		t.Errorf("opened %v", b.opened)
	}
}

func TestActive(t *testing.T) {
	b := newBench(t)
	p := plug("Pad", xbox360)
	b.plug("event0", p, 0o600)
	b.start()
	b.sink.expect(t, "connected Pad")
	p.send(key(btnSouth, 1), syn)
	b.d.SetActive(true)
	b.sink.expect(t, "state South")
	p.send(key(btnSouth, 0), syn, key(btnEast, 1), syn, key(btnEast, 0), syn)
	b.sink.expect(t, "state", "state East", "state")

	b.d.SetActive(false)
	p.send(key(btnSouth, 1), syn, key(btnSouth, 0), syn)
	p.send(abs(absX, 32767), syn)
	b.d.SetActive(true)
	b.sink.expect(t, "state x=1")

	// The buffer of the kernel ran over: what is read is the present.
	p.mu.Lock()
	p.keys.set(btnStart, true)
	p.mu.Unlock()
	p.send(dropped, abs(absX, 0), syn)
	b.sink.expect(t, "state Start")

	late := plug("Late", switchPro)
	late.keys.set(btnNorth, true)
	b.plug("event1", late, 0o600)
	b.sink.expect(t, "connected Late", "state North")
}

// A pad has 0 for the axes that it has not reported: the sticks are at rest, and
// the triggers too.
func TestUnreported(t *testing.T) {
	b := newBench(t)
	p := plug("Pad", generic)
	p.axes = [numAxes]int32{}
	b.plug("event0", p, 0o600)
	b.start()
	b.d.SetActive(true)
	b.sink.expect(t, "connected Pad", "state")
	p.send(abs(absX, 255), syn, abs(absX, 0), syn)
	b.sink.expect(t, "state x=1", "state x=-1")
	b.d.SetActive(false)
	p.send(key(btnSouth, 1), syn)
	b.d.SetActive(true)
	b.sink.expect(t, "state South x=-1")
}

func TestRumble(t *testing.T) {
	b := newBench(t)
	p := plug("Pad", xbox360)
	b.plug("event0", p, 0o600)
	b.start()
	b.sink.expect(t, "connected Pad")
	id := b.d.nodes["event0"].id
	plays := func(want int32) {
		t.Helper()
		var e event
		p.peer.SetReadDeadline(time.Now().Add(10 * time.Second))
		if _, err := p.peer.Read(unsafe.Slice((*byte)(unsafe.Pointer(&e)), eventSize)); err != nil {
			t.Fatal(err)
		}
		if e.Type != evFF || e.Code != 3 || e.Value != want {
			t.Errorf("played %+v, want %d", e, want)
		}
	}
	b.d.Rumble(id, 0, 0, 0) // there is none to stop
	b.d.Rumble(id+1, 1, 1, time.Second)
	b.d.Rumble(id, 1, 0.5, 1500*time.Millisecond)
	plays(1)
	b.d.Rumble(id, 0.25, 0, time.Microsecond)
	plays(1)
	b.d.Rumble(id, 0, 0, 0)
	plays(0)
	want := []effect{
		{Type: ffRumble, ID: 3, Strong: 0xffff, Weak: 0x8000, Length: 1500},
		{Type: ffRumble, ID: 3, Strong: 0x4000, Length: 1},
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.effects) != len(want) || p.effects[0] != want[0] || p.effects[1] != want[1] {
		t.Errorf("effects %+v, want %+v", p.effects, want)
	}
}

// TestClose closes while events come: after it the sink hears nothing.
func TestClose(t *testing.T) {
	b := newBench(t)
	p := plug("Pad", xbox360)
	b.plug("event0", p, 0o600)
	b.start()
	b.d.SetActive(true)
	b.sink.expect(t, "connected Pad", "state") // the middle of 16 bits is not 0
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
				p.send(key(btnSouth, i%2), syn)
			}
		}
	}()
	for range 20 {
		<-b.sink
	}
	go func() { // the driver must not wait for a test that does not read
		for range b.sink {
		}
	}()
	b.d.Close()
	close(b.sink) // a call after Close would panic
	close(stop)
	<-done
}

func TestNoDirectory(t *testing.T) {
	if d := newDriver(make(logSink, 1), filepath.Join(t.TempDir(), "input"), openNode); d != nil {
		t.Error("a driver without a directory")
	}
}
