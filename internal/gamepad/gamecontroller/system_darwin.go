//go:build darwin

package gamecontroller

import (
	"runtime"
	"sync"
	"time"

	"github.com/kuronosu/tela/internal/darwin"
	"github.com/kuronosu/tela/internal/gamepad"
)

// Open returns the driver, or nil on a system without the framework.
func Open(sink gamepad.Sink) gamepad.Driver {
	m, err := load()
	if err != nil {
		return nil
	}
	return newDriver(m, sink)
}

// mac is the framework of this Mac.
type mac struct {
	controllers darwin.ID // the class GCController
	queue       uintptr   // where the blocks run
	sel         selectors
}

type selectors struct {
	respondsTo, prewarm, setMonitor, list                              darwin.SEL
	extended, vendor, product, setQueue                                darwin.SEL
	value, isPressed, xAxis, yAxis                                     darwin.SEL
	setPressed, setValue                                               darwin.SEL
	bound, setGesture                                                  darwin.SEL
	haptics, engine, start, stopEngine, alloc, initParam, initEvent    darwin.SEL
	initPattern, newPlayer, play, stopPlayer                           darwin.SEL
	up, down, left, right, dpad, leftStick, rightStick                 darwin.SEL
	a, b, x, y, leftShoulder, rightShoulder, leftTrigger, rightTrigger darwin.SEL
	leftStickButton, rightStickButton, options, menu, home             darwin.SEL
}

var loaded struct {
	once sync.Once
	mac  *mac
	err  error
}

// load opens the framework, once. It is no sync.OnceValue variable, whose
// closure an init makes: that links the package into every app.
func load() (*mac, error) {
	loaded.once.Do(func() {
		if loaded.err = darwin.Load(); loaded.err != nil {
			return
		}
		if loaded.err = darwin.LoadGameController(); loaded.err != nil {
			return
		}
		m := &mac{controllers: darwin.ID(darwin.GetClass("GCController")), queue: darwin.NewSerialQueue("tela.gamepad")}
		for name, sel := range map[string]*darwin.SEL{
			"respondsToSelector:":                          &m.sel.respondsTo,
			"__openXPC_and_CBApplicationDidBecomeActive__": &m.sel.prewarm,
			"setShouldMonitorBackgroundEvents:":            &m.sel.setMonitor,
			"controllers":                                  &m.sel.list,
			"extendedGamepad":                              &m.sel.extended,
			"vendorName":                                   &m.sel.vendor,
			"productCategory":                              &m.sel.product,
			"setHandlerQueue:":                             &m.sel.setQueue,
			"value":                                        &m.sel.value,
			"isPressed":                                    &m.sel.isPressed,
			"xAxis":                                        &m.sel.xAxis,
			"yAxis":                                        &m.sel.yAxis,
			"setPressedChangedHandler:":                    &m.sel.setPressed,
			"setValueChangedHandler:":                      &m.sel.setValue,
			"isBoundToSystemGesture":                       &m.sel.bound,
			"setPreferredSystemGestureState:":              &m.sel.setGesture,
			"haptics":                                      &m.sel.haptics,
			"createEngineWithLocality:":                    &m.sel.engine,
			"startAndReturnError:":                         &m.sel.start,
			"stopWithCompletionHandler:":                   &m.sel.stopEngine,
			"alloc":                                        &m.sel.alloc,
			"initWithParameterID:value:":                   &m.sel.initParam,
			"initWithEventType:parameters:relativeTime:duration:": &m.sel.initEvent,
			"initWithEvents:parameters:error:":                    &m.sel.initPattern,
			"createPlayerWithPattern:error:":                      &m.sel.newPlayer,
			"startAtTime:error:":                                  &m.sel.play,
			"stopAtTime:error:":                                   &m.sel.stopPlayer,
			"up":                                                  &m.sel.up,
			"down":                                                &m.sel.down,
			"left":                                                &m.sel.left,
			"right":                                               &m.sel.right,
			"dpad":                                                &m.sel.dpad,
			"leftThumbstick":                                      &m.sel.leftStick,
			"rightThumbstick":                                     &m.sel.rightStick,
			"buttonA":                                             &m.sel.a,
			"buttonB":                                             &m.sel.b,
			"buttonX":                                             &m.sel.x,
			"buttonY":                                             &m.sel.y,
			"leftShoulder":                                        &m.sel.leftShoulder,
			"rightShoulder":                                       &m.sel.rightShoulder,
			"leftTrigger":                                         &m.sel.leftTrigger,
			"rightTrigger":                                        &m.sel.rightTrigger,
			"leftThumbstickButton":                                &m.sel.leftStickButton,
			"rightThumbstickButton":                               &m.sel.rightStickButton,
			"buttonOptions":                                       &m.sel.options,
			"buttonMenu":                                          &m.sel.menu,
			"buttonHome":                                          &m.sel.home,
		} {
			*sel = darwin.Sel(name)
		}
		loaded.mac = m
	})
	return loaded.mac, loaded.err
}

// pool is an autorelease pool for the calls until the function it returns.
func pool() func() {
	runtime.LockOSThread()
	p := darwin.PoolPush()
	return func() {
		darwin.PoolPop(p)
		runtime.UnlockOSThread()
	}
}

// onMain runs f on the main thread, as the framework's users do, without
// waiting for it. The child of tela dev has no main run loop: there f runs a
// second later on another thread.
func onMain(f func()) {
	var once sync.Once
	run := func() {
		once.Do(func() {
			defer pool()()
			f()
		})
	}
	darwin.RunLoopPerformBlock(darwin.CFRunLoopGetMain(), darwin.CFRunLoopCommonModes, run)
	time.AfterFunc(time.Second, run)
}

func (m *mac) start() {
	onMain(func() {
		// The framework starts by itself when the app becomes active, which
		// was before Tela opened it, and never happens to a child of tela dev.
		// WebKit, which opens it late too, starts it so
		// (GameControllerGamepadProvider::prewarmGameControllerDevicesIfNecessary).
		if darwin.SendBool(m.controllers, m.sel.respondsTo, m.sel.prewarm) {
			darwin.Send(m.controllers, m.sel.prewarm)
		}
		// The app decides by the focus of its windows, and a child of tela dev
		// is never the active app.
		darwin.Send(m.controllers, m.sel.setMonitor, true)
	})
}

func (m *mac) stop() {
	onMain(func() { darwin.Send(m.controllers, m.sel.setMonitor, false) })
}

func (m *mac) look(f func(keys []uintptr)) {
	defer pool()() // the array keeps the controllers until its end
	var keys []uintptr
	for _, c := range darwin.ArrayItems(darwin.Send(m.controllers, m.sel.list)) {
		keys = append(keys, uintptr(c))
	}
	f(keys)
}

func (m *mac) open(key uintptr) controller {
	defer pool()()
	if c := m.gamepad(darwin.ID(key)); c != nil {
		return c
	}
	return nil
}

// macPad is a GCController with an extendedGamepad.
type macPad struct {
	*mac
	ctrl     darwin.ID
	profile  darwin.ID // GCExtendedGamepad
	buttons  []macButton
	triggers [2]darwin.ID // GCControllerButtonInput
	axes     [4]darwin.ID // GCControllerAxisInput: left x and y, right x and y
	gestures []darwin.ID  // the buttons that macOS has a use for
	owned    []darwin.ID
	motors   [2]motor // low, high
}

type macButton struct {
	id     darwin.ID // GCControllerButtonInput
	button gamepad.Button
}

// gamepad returns nil for a controller without an extendedGamepad, such as a
// remote.
func (m *mac) gamepad(ctrl darwin.ID) *macPad {
	profile := darwin.Send(ctrl, m.sel.extended)
	if profile == 0 {
		return nil
	}
	p := &macPad{mac: m, ctrl: ctrl, profile: profile}
	own := func(id darwin.ID) darwin.ID {
		if id != 0 {
			p.owned = append(p.owned, darwin.Retain(id))
		}
		return id
	}
	own(ctrl)
	own(profile)
	add := func(of darwin.ID, sel darwin.SEL, b gamepad.Button) {
		if id := own(darwin.Send(of, sel)); id != 0 { // some pads lack some
			p.buttons = append(p.buttons, macButton{id, b})
			if b == gamepad.Back || b == gamepad.Start || b == gamepad.Guide {
				if darwin.SendBool(id, m.sel.bound) {
					p.gestures = append(p.gestures, id)
				}
			}
		}
	}
	face := faces(darwin.GoString(darwin.Send(ctrl, m.sel.product)))
	add(profile, m.sel.a, face[0])
	add(profile, m.sel.b, face[1])
	add(profile, m.sel.x, face[2])
	add(profile, m.sel.y, face[3])
	add(profile, m.sel.leftShoulder, gamepad.LeftShoulder)
	add(profile, m.sel.rightShoulder, gamepad.RightShoulder)
	add(profile, m.sel.options, gamepad.Back)
	add(profile, m.sel.menu, gamepad.Start)
	add(profile, m.sel.home, gamepad.Guide)
	add(profile, m.sel.leftStickButton, gamepad.LeftStick)
	add(profile, m.sel.rightStickButton, gamepad.RightStick)
	dpad := darwin.Send(profile, m.sel.dpad)
	add(dpad, m.sel.up, gamepad.DPadUp)
	add(dpad, m.sel.down, gamepad.DPadDown)
	add(dpad, m.sel.left, gamepad.DPadLeft)
	add(dpad, m.sel.right, gamepad.DPadRight)
	p.triggers = [2]darwin.ID{own(darwin.Send(profile, m.sel.leftTrigger)), own(darwin.Send(profile, m.sel.rightTrigger))}
	left, right := darwin.Send(profile, m.sel.leftStick), darwin.Send(profile, m.sel.rightStick)
	p.axes = [4]darwin.ID{own(darwin.Send(left, m.sel.xAxis)), own(darwin.Send(left, m.sel.yAxis)),
		own(darwin.Send(right, m.sel.xAxis)), own(darwin.Send(right, m.sel.yAxis))}
	darwin.Send(ctrl, m.sel.setQueue, m.queue)
	return p
}

func (p *macPad) close() {
	defer pool()()
	for i := range p.motors {
		p.motors[i].stop(p.mac)
	}
	for _, id := range p.owned {
		darwin.Release(id)
	}
}

func (p *macPad) name() string {
	defer pool()()
	for _, sel := range [...]darwin.SEL{p.sel.vendor, p.sel.product} {
		if s := darwin.GoString(darwin.Send(p.ctrl, sel)); s != "" {
			return s
		}
	}
	return "Gamepad"
}

func (p *macPad) state() (s gamepad.State) {
	for _, b := range p.buttons {
		setButton(b.button, darwin.SendBool(b.id, p.sel.isPressed))(&s)
	}
	for i, t := range p.triggers {
		setTrigger(gamepad.LeftTrigger+gamepad.Button(i), darwin.SendFloat32(t, p.sel.value))(&s)
	}
	p.sticks()(&s)
	return s
}

func (p *macPad) sticks() func(*gamepad.State) {
	var v [4]float32
	for i, a := range p.axes {
		v[i] = darwin.SendFloat32(a, p.sel.value)
	}
	return setSticks(v[0], v[1], v[2], v[3])
}

func (p *macPad) listen(change func(edit func(*gamepad.State))) {
	defer pool()()
	// Both kinds of handler of a button have the type
	// void (^)(GCControllerButtonInput *button, float value, BOOL pressed).
	handle := func(id darwin.ID, set darwin.SEL, f func(value float32, pressed bool)) {
		b := darwin.NewBlock(func(_ darwin.Block, _ darwin.ID, value float32, pressed bool) { f(value, pressed) })
		darwin.Send(id, set, b) // copies it
		b.Release()
	}
	for _, b := range p.buttons {
		handle(b.id, p.sel.setPressed, func(_ float32, pressed bool) { change(setButton(b.button, pressed)) })
	}
	for i, t := range p.triggers {
		handle(t, p.sel.setValue, func(v float32, _ bool) { change(setTrigger(gamepad.LeftTrigger+gamepad.Button(i), v)) })
	}
	// GCExtendedGamepadValueChangedHandler, for any element: the sticks have
	// two axes, read together.
	// change reads them, and not after quiet, when they may be released.
	b := darwin.NewBlock(func(_ darwin.Block, _, _ darwin.ID) { change(func(s *gamepad.State) { p.sticks()(s) }) })
	darwin.Send(p.profile, p.sel.setValue, b)
	b.Release()
	// While they are listened to, the buttons that open something of macOS are
	// the app's, as SDL, WebKit and Chromium do.
	for _, id := range p.gestures {
		darwin.Send(id, p.sel.setGesture, darwin.GCSystemGestureStateDisabled)
	}
}

func (p *macPad) quiet() {
	defer pool()()
	for _, b := range p.buttons {
		darwin.Send(b.id, p.sel.setPressed, uintptr(0))
	}
	for _, t := range p.triggers {
		darwin.Send(t, p.sel.setValue, uintptr(0))
	}
	darwin.Send(p.profile, p.sel.setValue, uintptr(0))
	for _, id := range p.gestures {
		darwin.Send(id, p.sel.setGesture, darwin.GCSystemGestureStateEnabled)
	}
}

// --- rumble ---

// motor is the CHHapticEngine of a handle and what it plays.
type motor struct{ engine, player darwin.ID }

func (p *macPad) rumble(low, high float32, d time.Duration) {
	defer pool()()
	device := darwin.Send(p.ctrl, p.sel.haptics)
	if device == 0 {
		return // no motors
	}
	h, err := darwin.LoadCoreHaptics()
	if err != nil {
		return
	}
	for i, v := range [...]float32{low, high} {
		m := &p.motors[i]
		if v <= 0 || d <= 0 || !m.play(p.mac, device, [...]darwin.ID{h.LeftHandle, h.RightHandle}[i], h, v, d) {
			m.stop(p.mac)
		}
	}
}

// play starts the motor. Its engine runs until stop, so that a game may rumble
// again at each frame; the system may stop it before, and then it starts again
// here.
func (m *motor) play(mac *mac, device, locality darwin.ID, h darwin.Haptics, v float32, d time.Duration) bool {
	sel, noError := &mac.sel, uintptr(0)
	if m.engine == 0 {
		m.engine = darwin.Retain(darwin.Send(device, sel.engine, locality))
	}
	if m.engine == 0 || !darwin.SendBool(m.engine, sel.start, noError) {
		return false
	}
	m.silence(mac)
	alloc := func(class string) darwin.ID { return darwin.SendClass(darwin.GetClass(class), sel.alloc) }
	param := darwin.Send(alloc("CHHapticEventParameter"), sel.initParam, h.Intensity, v)
	defer darwin.Release(param)
	if param == 0 {
		return false
	}
	event := darwin.Send(alloc("CHHapticEvent"), sel.initEvent, h.Continuous, darwin.NSArray(param), float64(0), d.Seconds())
	defer darwin.Release(event)
	if event == 0 {
		return false
	}
	pattern := darwin.Send(alloc("CHHapticPattern"), sel.initPattern, darwin.NSArray(event), darwin.NSArray(), noError)
	defer darwin.Release(pattern)
	if pattern == 0 {
		return false
	}
	m.player = darwin.Retain(darwin.Send(m.engine, sel.newPlayer, pattern, noError))
	return m.player != 0 && darwin.SendBool(m.player, sel.play, float64(0), noError)
}

func (m *motor) silence(mac *mac) {
	if m.player != 0 {
		darwin.SendBool(m.player, mac.sel.stopPlayer, float64(0), uintptr(0))
		darwin.Release(m.player)
		m.player = 0
	}
}

func (m *motor) stop(mac *mac) {
	m.silence(mac)
	if m.engine != 0 {
		darwin.Send(m.engine, mac.sel.stopEngine, uintptr(0))
		darwin.Release(m.engine)
		m.engine = 0
	}
}
