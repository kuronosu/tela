package hid

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/kuronosu/tela/internal/gamepad"
)

// log is a sink that writes down what it is told, a line for each change of the
// buttons.
type log struct {
	mu    sync.Mutex
	lines []string
	ids   []gamepad.ID
	down  gamepad.Buttons // of the last pad
}

func (l *log) add(format string, a ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, fmt.Sprintf(format, a...))
}

// number returns the order in which a pad came, from 1.
func (l *log) number(id gamepad.ID) int { return slices.Index(l.ids, id) + 1 }

func (l *log) Connected(id gamepad.ID, name string) {
	l.ids, l.down = append(l.ids, id), 0
	l.add("%d is %s", l.number(id), name)
}
func (l *log) Disconnected(id gamepad.ID) { l.add("%d goes", l.number(id)) }
func (l *log) State(id gamepad.ID, s gamepad.State) {
	if l.down != s.Buttons {
		l.down = s.Buttons
		l.add("%d: %s", l.number(id), names(s.Buttons))
	}
}

// want checks what was told since the last call.
func (l *log) want(t *testing.T, lines ...string) {
	t.Helper()
	synctest.Wait()
	l.mu.Lock()
	defer l.mu.Unlock()
	if !slices.Equal(l.lines, lines) {
		t.Errorf("told %q, want %q", l.lines, lines)
	}
	l.lines = nil
}

// fake is Windows with some pads.
type fake struct {
	mu     sync.Mutex
	pads   map[string]*fakePad
	order  []string
	opened int
	notify chan<- struct{}
}

func (f *fake) list() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.order)
}

func (f *fake) virtual(path string) bool { return strings.HasSuffix(path, "virtual") }

func (f *fake) open(path string) (device, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.opened++
	p := f.pads[path]
	if p == nil || p.held {
		return nil, errors.New("sharing violation")
	}
	p.gone = make(chan struct{})
	return p, nil
}

func (f *fake) watch(c chan<- struct{}) func() {
	f.notify = c
	return func() { f.notify = nil }
}

func (f *fake) change() {
	select {
	case f.notify <- struct{}{}:
	default:
	}
	synctest.Wait()
}

func (f *fake) plug(path string, p *fakePad) *fakePad {
	p.reports = make(chan []byte, 32)
	f.mu.Lock()
	if f.pads == nil {
		f.pads = map[string]*fakePad{}
	}
	f.pads[path], f.order = p, append(f.order, path)
	f.mu.Unlock()
	if f.notify != nil {
		f.change()
	}
	return p
}

func (f *fake) unplug(path string) {
	f.mu.Lock()
	delete(f.pads, path)
	f.order = slices.DeleteFunc(f.order, func(s string) bool { return s == path })
	f.mu.Unlock()
	f.change()
}

// fakePad is a pad in Windows, with its queue of reports.
type fakePad struct {
	held    bool // by another program
	address string
	reports chan []byte
	gone    chan struct{}
	once    sync.Once
	closed  bool
	answer  func(p *fakePad, report []byte)

	mu       sync.Mutex
	sent     [][]byte
	at       []time.Time
	least    time.Duration // between two of them, as written finds it
	features map[byte][]byte
}

var errGone = errors.New("the device is gone")

func (p *fakePad) read(wait time.Duration) ([]byte, error) {
	select {
	case <-p.gone:
		return nil, errGone
	default:
	}
	select {
	case r := <-p.reports:
		if r == nil {
			return nil, errGone
		}
		return r, nil
	default:
	}
	if wait == 0 {
		return nil, nil
	}
	var end <-chan time.Time
	if wait != forever {
		end = time.After(wait)
	}
	select {
	case r := <-p.reports:
		if r == nil {
			return nil, errGone
		}
		return r, nil
	case <-end:
		return nil, nil
	case <-p.gone:
		return nil, errGone
	}
}

func (p *fakePad) write(b []byte) error {
	p.mu.Lock()
	p.sent, p.at = append(p.sent, bytes.Clone(b)), append(p.at, time.Now())
	p.mu.Unlock()
	if p.answer != nil {
		p.answer(p, b)
	}
	return nil
}

func (p *fakePad) written() [][]byte {
	synctest.Wait()
	p.mu.Lock()
	defer p.mu.Unlock()
	s := p.sent
	p.sent = nil
	for i := 1; i < len(p.at); i++ {
		p.least = min(p.least, p.at[i].Sub(p.at[i-1]))
	}
	p.at = nil
	return s
}

func (p *fakePad) feature(id byte) []byte { return p.features[id] }
func (p *fakePad) serial() string         { return strings.ToUpper(p.address) }
func (p *fakePad) cancel()                { p.once.Do(func() { close(p.gone) }) }
func (p *fakePad) close()                 { p.closed = true; p.once = sync.Once{} }

const (
	usbPath       = `\\?\HID#VID_054C&PID_05C4#1`
	bluetoothPath = `\\?\HID#{00001124-0000-1000-8000-00805f9b34fb}_VID&0002054c_PID&05c4#1`
	adapterPath   = `\\?\HID#VID_054C&PID_0BA0#1`
	switchPath    = `\\?\HID#VID_057E&PID_2009#1`
	switchBTPath  = `\\?\HID#{00001124-0000-1000-8000-00805f9b34fb}_VID&0002057e_PID&2009#1`
)

// shock returns a report of a DualShock 4 by USB with its cross up or down.
func shock(cross bool) []byte {
	r := make([]byte, 64)
	copy(r, []byte{1, 128, 128, 128, 128, 8})
	if cross {
		r[5] = 0x28
	}
	return r
}

// run runs a test in a bubble with a driver over f, which is closed at the end.
func run(t *testing.T, f *fake, ignored string, test func(t *testing.T, d *driver, l *log)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		l := &log{}
		for _, p := range f.pads {
			p.reports = make(chan []byte, 32)
		}
		d := newDriver(f, l, ignored)
		test(t, d, l)
		d.Close()
		l.mu.Lock()
		l.lines = nil
		l.mu.Unlock()
		for path, p := range f.pads {
			if p.gone != nil && !p.closed {
				t.Errorf("%s stays open", path)
			}
		}
		l.want(t)
	})
}

func TestDriver(t *testing.T) {
	run(t, &fake{}, "", func(t *testing.T, d *driver, l *log) {
		f := d.sys.(*fake)
		p := f.plug(usbPath, &fakePad{})
		p.reports <- shock(true)
		l.want(t) // nobody listens

		start := time.Now()
		d.SetActive(true)
		if time.Since(start) != 0 {
			t.Error("SetActive waits for more than the first report")
		}
		l.want(t, "1 is DualShock 4", "1: South")
		p.reports <- shock(true)
		l.want(t)
		p.reports <- shock(false)
		l.want(t, "1: ")

		// What it did while nobody listened does not count, but for how it is.
		d.SetActive(false)
		p.reports <- shock(false) // the read that was under way
		synctest.Wait()
		for range 5 {
			p.reports <- shock(true)
			p.reports <- shock(false)
		}
		time.Sleep(time.Hour)
		l.want(t)
		p.reports <- shock(true)
		d.SetActive(true)
		l.want(t, "1: South")

		f.unplug(usbPath)
		l.want(t, "1 goes")
		if !p.closed {
			t.Error("the device stays open")
		}
		f.plug(usbPath, &fakePad{}).reports <- shock(false)
		l.want(t, "2 is DualShock 4")
	})
}

// TestSilence: a pad that sends nothing is off, and may come back.
func TestSilence(t *testing.T) {
	run(t, &fake{}, "", func(t *testing.T, d *driver, l *log) {
		f := d.sys.(*fake)
		p := f.plug(adapterPath, &fakePad{})
		none := shock(false)
		none[31] = 4
		go func() {
			time.Sleep(10 * time.Millisecond)
			p.reports <- none
		}()
		start := time.Now()
		d.SetActive(true)
		if time.Since(start) != 10*time.Millisecond {
			t.Error("SetActive waits for an adapter without a pad")
		}
		l.want(t)
		p.reports <- shock(false)
		l.want(t, "1 is DualShock 4")
		for range 12 {
			time.Sleep(100 * time.Millisecond)
			p.reports <- none
		}
		l.want(t, "1 goes")
		p.reports <- shock(false)
		l.want(t, "2 is DualShock 4")
		time.Sleep(silence + time.Millisecond)
		l.want(t, "2 goes")
	})
}

// TestSetActiveIsBounded: a pad that is off does not hold it.
func TestSetActiveIsBounded(t *testing.T) {
	run(t, &fake{}, "", func(t *testing.T, d *driver, l *log) {
		d.sys.(*fake).plug(usbPath, &fakePad{})
		for _, want := range []time.Duration{catchUp, 0} { // once
			start := time.Now()
			d.SetActive(true)
			if took := time.Since(start); took != want {
				t.Errorf("it takes %v, want %v", took, want)
			}
			d.SetActive(false)
		}
		l.want(t)
	})
}

// TestHeld: a pad that another program holds is tried again only when a device
// comes or goes, and one that fails after it worked is opened again.
func TestHeld(t *testing.T) {
	run(t, &fake{}, "", func(t *testing.T, d *driver, l *log) {
		f := d.sys.(*fake)
		p := f.plug(usbPath, &fakePad{held: true})
		d.SetActive(true)
		time.Sleep(time.Hour)
		if f.opened != 1 {
			t.Errorf("opened %d times", f.opened)
		}
		p.held = false
		f.change()
		p.reports <- shock(false)
		l.want(t, "1 is DualShock 4")
		p.reports <- nil // the device fails, and Windows has it still
		l.want(t, "1 goes")
		if f.opened != 3 {
			t.Errorf("opened %d times", f.opened)
		}
		p.reports <- nil // it did not work again
		time.Sleep(time.Hour)
		if l.want(t); f.opened != 3 {
			t.Errorf("opened %d times", f.opened)
		}
	})
}

// TestTwice: a pad by USB and by Bluetooth at once is one.
func TestTwice(t *testing.T) {
	run(t, &fake{}, "", func(t *testing.T, d *driver, l *log) {
		f := d.sys.(*fake)
		d.SetActive(true)
		b := f.plug(bluetoothPath, &fakePad{address: "a1b2c3d4e5f6"})
		b.reports <- shock(false)[:10]
		l.want(t, "1 is DualShock 4")
		other := f.plug(bluetoothPath+"2", &fakePad{address: "000000000001"})
		other.reports <- shock(false)[:10]
		l.want(t, "2 is DualShock 4")

		address := []byte{0x12, 0xf6, 0xe5, 0xd4, 0xc3, 0xb2, 0xa1, 0, 0}
		u := f.plug(usbPath, &fakePad{features: map[byte][]byte{0x12: address}})
		l.want(t)
		u.reports <- shock(false)
		l.want(t, "1 goes", "3 is DualShock 4")
		b.reports <- shock(true)[:10]
		l.want(t)
		f.unplug(usbPath)
		l.want(t, "3 goes", "4 is DualShock 4", "4: South")
	})
}

// TestAlsoXInput: the pads that XInput has are not here.
func TestAlsoXInput(t *testing.T) {
	run(t, &fake{}, "0x057e/0x2009", func(t *testing.T, d *driver, l *log) {
		f := d.sys.(*fake)
		d.SetActive(true)
		f.plug(switchPath, &fakePad{}) // Steam has it
		f.plug(`\\?\HID#VID_054C&PID_05C4&IG_00#1`, &fakePad{})
		f.plug(`\\?\HID#VID_046D&PID_C52B#1`, &fakePad{}) // a mouse
		if f.opened != 0 {
			t.Errorf("opened %d", f.opened)
		}
		p := f.plug(usbPath, &fakePad{})
		p.reports <- shock(false)
		l.want(t, "1 is DualShock 4") // beside a real Xbox pad

		const made = `\\?\HID#VID_045E&PID_028E&IG_00#virtual`
		f.plug(made, &fakePad{}) // DS4Windows begins
		l.want(t, "1 goes")
		if !p.closed {
			t.Error("the pad stays open")
		}
		f.unplug(made)
		p.reports <- shock(false)
		l.want(t, "2 is DualShock 4")
	})
}

func TestRumble(t *testing.T) {
	run(t, &fake{}, "", func(t *testing.T, d *driver, l *log) {
		p := d.sys.(*fake).plug(usbPath, &fakePad{})
		stop := make(chan struct{})
		defer func() {
			close(stop)
			time.Sleep(time.Second)
		}()
		go func() { // it goes on sending
			for {
				select {
				case p.reports <- shock(false):
				case <-stop:
					return
				}
				time.Sleep(4 * time.Millisecond)
			}
		}()
		d.SetActive(true)
		synctest.Wait()
		id := l.ids[0]
		if id&Mark == 0 {
			t.Error("an ID without its mark")
		}
		speeds := func(want ...string) {
			t.Helper()
			var got []string
			p.least = forever
			for _, r := range p.written() {
				got = append(got, fmt.Sprintf("%d %d", r[5], r[4]))
			}
			if p.least < between {
				t.Errorf("two reports in %v", p.least)
			}
			if !slices.Equal(got, want) {
				t.Errorf("the motors: %q, want %q", got, want)
			}
		}
		d.Rumble(id, 1, .5, 5*time.Second)
		speeds("255 128")
		time.Sleep(4900 * time.Millisecond)
		speeds("255 128", "255 128") // or the pad stops them
		time.Sleep(200 * time.Millisecond)
		speeds("0 0")

		// Three frames are the first and the last.
		for i := range 3 {
			d.Rumble(id, float32(i+1)/5, 0, time.Second)
			synctest.Wait()
		}
		time.Sleep(100 * time.Millisecond)
		speeds("51 0", "153 0")
		d.Rumble(id, 0, 0, 0)
		speeds("0 0")

		d.Rumble(id+1, 1, 1, time.Second)
		speeds()
		d.Rumble(id, 1, 1, time.Second)
		time.Sleep(50 * time.Millisecond)
		d.SetActive(false)
		d.Close()
		speeds("255 255", "0 0")
		d.quit = make(chan struct{}) // for run
	})
}

// switchAnswers is the other side of a Switch Pro's commands.
func switchAnswers(p *fakePad, r []byte) {
	reply := func(b ...byte) { p.reports <- append(b, make([]byte, 64-len(b))...) }
	switch {
	case r[0] == proUSB && r[1] == usbStatus:
		reply(proUSBAck, usbStatus, 0, 3, 0xf6, 0xe5, 0xd4, 0xc3, 0xb2, 0xa1)
	case r[0] == proUSB && r[1] != usbOnly:
		reply(proUSBAck, r[1])
	case r[0] == proCommand:
		p.reports <- full(0) // between the command and its reply
		b := make([]byte, 64)
		b[0], b[13], b[14] = proReply, 0x90, r[10]
		if copy(b[15:], r[11:]); r[10] == cmdMemory {
			at := binary.LittleEndian.Uint32(r[11:])
			// 1000 to each side of 2000.
			stick := []byte{0xe8, 0x83, 0x3e, 0xd0, 0x07, 0x7d, 0xe8, 0x83, 0x3e, 0xd0, 0x07, 0x7d, 0xe8, 0x83, 0x3e, 0xe8, 0x83, 0x3e}
			if at == userSticks {
				stick = make([]byte, userLen)
			}
			copy(b[20:], stick)
		}
		p.reports <- b
	}
}

// full returns a full report of a Switch Pro at rest with some of its first
// buttons.
func full(buttons byte) []byte {
	return append([]byte{proFull, 0, 0x91, buttons, 0, 0, 0xd0, 0x07, 0x7d, 0xd0, 0x07, 0x7d}, make([]byte, 52)...)
}

func TestSwitchPro(t *testing.T) {
	run(t, &fake{}, "", func(t *testing.T, d *driver, l *log) {
		d.SetActive(true)
		p := d.sys.(*fake).plug(switchPath, &fakePad{answer: switchAnswers})
		var got []string
		for _, r := range p.written() {
			if r[0] == proCommand {
				got = append(got, fmt.Sprintf("%d %x", r[1], r[10:]))
			} else {
				got = append(got, fmt.Sprintf("%x", r))
			}
		}
		if want := []string{
			"8001", "8002", "8003", "8002", "8004",
			"0 101080000016", "1 103d60000012", "2 4801", "3 0330", "8004",
		}; !slices.Equal(got, want) {
			t.Errorf("%q, want %q", got, want)
		}
		p.reports <- full(0x04)
		l.want(t, "1 is Nintendo Switch Pro Controller", "1: South")
		for _, pad := range d.pads {
			if pad.address != "a1b2c3d4e5f6" {
				t.Errorf("its address is %q", pad.address)
			}
			if want := (axis{2000, 1000, 1000}); pad.protocol.(*switchPro).sticks[1].x != want {
				t.Errorf("its sticks are %v", pad.protocol.(*switchPro).sticks)
			}
		}
	})
}

// TestSwitchProOff: Windows has a pad that was paired and is off. It is asked
// again once it says something, and left with the reports that it had.
func TestSwitchProOff(t *testing.T) {
	run(t, &fake{}, "", func(t *testing.T, d *driver, l *log) {
		f := d.sys.(*fake)
		d.SetActive(true)
		p := f.plug(switchBTPath, &fakePad{})
		time.Sleep(time.Hour)
		if n := len(p.written()); n != tries {
			t.Errorf("%d commands to a pad that is off", n)
		}
		simple := []byte{proSimple, 1, 0, 8, 0, 128, 0, 128, 0, 128, 0, 128}
		p.reports <- simple
		time.Sleep(time.Second) // it does not answer
		if n := len(p.written()); n != tries {
			t.Errorf("%d commands more", n)
		}
		p.reports <- simple
		l.want(t, "1 is Nintendo Switch Pro Controller", "1: South")
		time.Sleep(time.Hour) // it says only what changes
		l.want(t)
		f.unplug(switchBTPath)
		l.want(t, "1 goes")
		if w := p.written(); len(w) != 1 || w[0][10] != cmdMode || w[0][11] != proSimple {
			t.Errorf("at the end, %x", w)
		}
	})
}

// TestReadDoesNotAllocate: a pad sends up to a thousand reports in a second.
func TestReadDoesNotAllocate(t *testing.T) {
	l := &quiet{}
	d := &driver{sink: l, active: true, pads: map[string]*pad{}}
	d.turn = sync.NewCond(&d.mu)
	for id := range models {
		p := &pad{path: fmt.Sprint(id), live: true, bluetooth: true, address: fmt.Sprint(id), protocol: newProtocol(id, true)}
		d.pads[p.path] = p
	}
	p := d.pads[fmt.Sprint(ds5)]
	a, b := signed(t, "31 01 80 80 80 00 00 ff 02 27 40"), signed(t, "31 01 80 80 80 00 00 ff 02 28 40")
	if n := testing.AllocsPerRun(100, func() {
		for _, r := range [][]byte{a, b} {
			s, _ := p.protocol.parse(r)
			d.tell(p, s)
		}
	}); n != 0 {
		t.Errorf("a report allocates %g times", n)
	}
}

type quiet struct{}

func (*quiet) Connected(gamepad.ID, string)    {}
func (*quiet) Disconnected(gamepad.ID)         {}
func (*quiet) State(gamepad.ID, gamepad.State) {}
