//go:build darwin

package gamecontroller

import (
	"testing"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/kuronosu/tela/internal/darwin"
	"github.com/kuronosu/tela/internal/gamepad"
)

// virtualMac has the framework's own controller without a device, whose
// elements can be set.
type virtualMac struct {
	*mac
	ctrl darwin.ID
}

func (m virtualMac) start()                      {}
func (m virtualMac) stop()                       {}
func (m virtualMac) look(f func(keys []uintptr)) { f([]uintptr{uintptr(m.ctrl)}) }

func virtual(t *testing.T) virtualMac {
	t.Helper()
	m, err := load()
	if err != nil {
		t.Fatal(err)
	}
	defer darwin.Pool()()
	c := darwin.Retain(darwin.Send(m.controllers, darwin.Sel("controllerWithExtendedGamepad")))
	if c == 0 {
		t.Fatal("no virtual controller")
	}
	t.Cleanup(func() { darwin.Release(c) })
	return virtualMac{m, c}
}

// invoke calls the block of a handler as the framework does, with a float in
// its own register.
func invoke(t *testing.T, id darwin.ID, getter string, value float32, pressed bool) {
	t.Helper()
	defer darwin.Pool()()
	block := uintptr(darwin.Send(id, darwin.Sel(getter)))
	if block == 0 {
		t.Fatalf("%s is not set", getter)
	}
	p := block + 16 // see darwin.CallBlock
	code := *(*uintptr)(*(*unsafe.Pointer)(unsafe.Pointer(&p)))
	var call func(block uintptr, element darwin.ID, value float32, pressed bool)
	purego.RegisterFunc(&call, code)
	call(block, id, value, pressed)
}

type states chan gamepad.State

func (s states) Connected(gamepad.ID, string)         {}
func (s states) Disconnected(gamepad.ID)              {}
func (s states) State(_ gamepad.ID, st gamepad.State) { s <- st }

func TestVirtual(t *testing.T) {
	m := virtual(t)
	p := m.open(uintptr(m.ctrl)).(*macPad)
	defer p.close()
	t.Logf("%q, %d buttons, %d with a gesture", p.name(), len(p.buttons), len(p.gestures))
	setValue := darwin.Sel("setValue:")
	// The directions are set together, on their cross: they have no value of their
	// own.
	cross, setCross := darwin.Send(p.profile, m.sel.dpad), darwin.Sel("setValueForXAxis:yAxis:")
	directions := map[gamepad.Button][2]float32{gamepad.DPadUp: {0, 1}, gamepad.DPadDown: {0, -1}, gamepad.DPadLeft: {-1, 0}, gamepad.DPadRight: {1, 0}}
	for _, b := range p.buttons {
		set := func(down float32) {
			if to, ok := directions[b.button]; ok {
				darwin.Send(cross, setCross, down*to[0], down*to[1])
			} else {
				darwin.Send(b.id, setValue, down)
			}
		}
		set(1)
		if got := p.state(); got.Buttons != b.button.Mask() {
			t.Errorf("%v down reads %+v", b.button, got)
		}
		set(0)
	}
	darwin.Send(p.triggers[0], setValue, float32(0.25))
	darwin.Send(p.triggers[1], setValue, float32(0.75))
	for i, a := range p.axes {
		darwin.Send(a, setValue, [...]float32{-0.5, 1, 0.25, -1}[i])
	}
	want := gamepad.State{LeftX: -0.5, LeftY: -1, RightX: 0.25, RightY: 1, LeftTrigger: 0.25, RightTrigger: 0.75}
	if got := p.state(); got != want {
		t.Errorf("the axes read %+v, want %+v", got, want)
	}
	p.rumble(1, 1, time.Second) // it has no motors
}

func TestVirtualHandlers(t *testing.T) {
	m := virtual(t)
	told := make(states, 100)
	d := newDriver(m, told)
	defer d.Close()
	d.SetActive(true)
	p := d.pads[uintptr(m.ctrl)].controller.(*macPad)
	expect := func(when string, want gamepad.State) {
		t.Helper()
		select {
		case got := <-told:
			if got != want {
				t.Errorf("%s: told %+v, want %+v", when, got, want)
			}
		case <-time.After(5 * time.Second):
			t.Errorf("%s: told nothing", when)
		}
	}
	south := p.buttons[0]
	invoke(t, south.id, "pressedChangedHandler", 1, true)
	expect("a press", gamepad.State{Buttons: south.button.Mask()})
	invoke(t, south.id, "pressedChangedHandler", 0, false)
	expect("its release", gamepad.State{})
	invoke(t, p.triggers[1], "valueChangedHandler", 0.625, true)
	expect("a trigger", gamepad.State{RightTrigger: 0.625})
	d.SetActive(false)
	defer darwin.Pool()()
	if darwin.Send(south.id, darwin.Sel("pressedChangedHandler")) != 0 {
		t.Error("inactive, a handler stays")
	}
}

// The real framework, with whatever is connected.
func TestReal(t *testing.T) {
	told := make(states, 1000)
	d := Open(told)
	if d == nil {
		t.Fatal("no GameController")
	}
	d.SetActive(true)
	time.Sleep(2 * period)
	n := len(d.(*driver).pads)
	d.Close()
	t.Logf("%d controllers", n)
}
