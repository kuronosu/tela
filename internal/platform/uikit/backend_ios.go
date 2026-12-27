//go:build cgobindings

package uikit

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	"math"
	"os"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/internal/keyboard"
	"github.com/kuronosu/tela/internal/platform/internal/loop"
	"github.com/kuronosu/tela/internal/platform/internal/userfiles"
)

// Backend is iOS's. See the package documentation.
type Backend struct {
	loop    *loop.Loop[*Window]
	start   time.Time
	uptime  float64 // NSProcessInfo.systemUptime at start, the clock of touches
	handler platform.Handler
	win     *Window
	clip    clipboard
	refresh time.Duration
	look    platform.SystemSettings // what readSettings found
	barred  bool                    // the window told the color it has under the status bar
	light   bool                    // which is light

	queued  atomic.Bool // a pump waits in the main queue
	pumping bool
	asked   time.Duration // when a frame was last asked of the display link
	pumpFn  uintptr
	timer   *time.Timer

	window, controller, view, layer, link objc.ID

	shown   bool
	focused bool
	metrics platform.Metrics
	keysTop float64 // of the keyboard, in the root view; 0 without one
	keys    keysMove

	// textinput_ios.go
	typing        typing
	unsent        int  // edits that the app has not handled
	inText        bool // UIKit is in a method of the text input
	telling       bool // UIKit is being told of a change
	showing       bool // showKeyboard is queued
	inputDelegate objc.ID
	tokenizer     objc.ID
	floating      cgPoint // from the finger on the space bar to the caret

	// keys_ios.go
	held   keyboard.Held
	repeat repeating

	menu editMenu // editmenu_ios.go

	access access           // access_ios.go
	words  platform.Strings // of the app, in its language

	touches map[objc.ID]platform.PointerID
	lastID  platform.PointerID

	// desktop_ios.go, share_ios.go
	lastTouch cgPoint
	document  document
	share     *shareSheet
	network   networkWatch

	// dialogs_ios.go
	copies  *userfiles.Place
	dialogs objc.ID // the delegate of the dialogs
	dialog  fileDialog
	saved   savedFiles

	notes noteCenter // notify_ios.go

	laterMu sync.Mutex
	later   []func() // onMain
}

var _ platform.Backend = (*Backend)(nil)

// app is the backend the classes of Objective-C speak to: a process has one
// UIApplication.
var app *Backend

// New returns the backend. Call it, and Run, on the main thread.
func New() (platform.Backend, error) {
	if loadErr != nil {
		return nil, fmt.Errorf("uikit: %w", loadErr)
	}
	if app != nil {
		return nil, errors.New("uikit: New called twice; a process has one UIApplication")
	}
	b := &Backend{start: time.Now(), touches: map[objc.ID]platform.PointerID{}}
	b.uptime = objc.Send[float64](send(class("NSProcessInfo"), "processInfo"), sel("systemUptime"))
	b.look = platform.SystemSettings{LightMode: true, ReducedMotion: reduceMotion(), HighContrast: darkerColors(), Pointers: platform.PointersCoarse}
	b.clip.b = b
	b.copies = userfiles.NewPlace(os.TempDir())
	b.pumpFn = purego.NewCallback(func(uintptr) { b.queued.Store(false); b.pump() })
	b.loop = loop.New(loop.Options[*Window]{
		Now:     b.Now,
		Notify:  b.signal,
		Pace:    b.pace,
		Refresh: func(*Window) time.Duration { return b.refresh },
	})
	if err := registerClasses(); err != nil {
		return nil, fmt.Errorf("uikit: %w", err)
	}
	app = b
	return b, nil
}

// Name returns "uikit".
func (b *Backend) Name() string { return "uikit" }

// Now: see platform.Backend.
func (b *Backend) Now() time.Duration { return time.Since(b.start) }

// Wake: see platform.Backend.
func (b *Backend) Wake() { b.loop.Wake() }

// Quit: see platform.Backend.
func (b *Backend) Quit() { b.loop.Quit() }

// Settings: see platform.Backend.
func (b *Backend) Settings() platform.SystemSettings {
	return b.look
}

// Clipboard: see platform.Backend.
func (b *Backend) Clipboard() platform.Clipboard { return &b.clip }

// Desktop: see platform.Backend.
func (b *Backend) Desktop() platform.Desktop { return desktop{b: b} }

// NewWindow: see platform.Backend. An app has one window here, so the layers
// above draw dialogs inside it.
func (b *Backend) NewWindow(opts platform.WindowOptions) (platform.Window, error) {
	opts = opts.Resolve()
	if b.win != nil && !b.win.Closed() {
		return nil, errors.Join(errors.New("uikit: an app has one window"), platform.ErrUnsupported)
	}
	w := &Window{b: b, visible: !opts.Hidden}
	b.win = w
	b.loop.Add(w)
	b.place()
	return w, nil
}

var argv [1]uintptr // no arguments, and the nil that ends them

// Run: see platform.Backend. It does not return: UIApplicationMain never
// does, and a program that quits exits.
func (b *Backend) Run(h platform.Handler) error {
	if h == nil {
		panic("uikit: Run called with a nil Handler")
	}
	if b.handler != nil {
		panic("uikit: Run called twice; a Backend runs one event loop")
	}
	b.handler = h
	pool := send(send(class("NSAutoreleasePool"), "alloc"), "init")
	defer send(pool, "drain")
	return fmt.Errorf("uikit: UIApplicationMain returned %d",
		uiApplicationMain(0, unsafe.Pointer(&argv), 0, nsString("TelaAppDelegate")))
}

// signal makes the main thread pump. Safe from any goroutine.
func (b *Backend) signal() {
	if !b.queued.Swap(true) {
		dispatchAsync(mainQueue, 0, b.pumpFn)
	}
}

// onMain runs f in the main thread, in a later pass. Safe from any goroutine
// and any thread of the system.
func (b *Backend) onMain(f func()) {
	b.laterMu.Lock()
	b.later = append(b.later, f)
	b.laterMu.Unlock()
	b.signal()
}

func (b *Backend) runLater() {
	b.laterMu.Lock()
	later := b.later
	b.later = nil
	b.laterMu.Unlock()
	for _, f := range later {
		f()
	}
}

// standIn is how long a frame waits for the display link before the loop
// gives it anyway.
const standIn = 100 * time.Millisecond

// linkRest is how long the display link goes on after the last frame asked
// for. One that starts again misses two or three of the display's frames, so
// pausing it whenever a finger moved slower than the display cost a third of
// the frames of a scroll.
const linkRest = 200 * time.Millisecond

// pump makes one delivery pass and arranges the next. It never loops: the
// main thread is UIKit's too, which gives touches and shows frames only when
// it gets the thread back.
func (b *Backend) pump() {
	if b.pumping || b.handler == nil || b.window == 0 {
		return // the pass that runs, or launched, comes back for the rest
	}
	b.pumping = true
	b.runLater()
	w := b.open()
	if w != nil && w.VsyncPending() && b.shown && b.Now()-b.asked >= standIn {
		w.vsync(false)
	}
	repeat, repeats := b.repeatKey()
	b.loop.Deliver(b.handler)
	// An edit has to be done when the method that made it returns.
	for b.inText && b.unsent > 0 && b.loop.Deliver(b.handler) > 0 {
	}
	b.pumping = false
	if b.loop.Quitting() {
		os.Exit(0)
	}
	// What the pass asked for waits for the display, even after a frame
	// slower than the interval: otherwise slow frames would follow each other
	// with nothing in between.
	if w = b.open(); w != nil && w.Requested() && !w.Hidden() && !w.VsyncPending() {
		b.pace(w, 0)
	}
	at, ok := b.loop.Pace()
	if w != nil && w.VsyncPending() && b.shown {
		if t := b.asked + standIn; !ok || t < at {
			at, ok = t, true
		}
	}
	if repeats && (!ok || repeat < at) {
		at, ok = repeat, true
	}
	switch d := max(at-b.Now(), 0); {
	case ok && b.timer == nil:
		b.timer = time.AfterFunc(d, b.signal)
	case ok:
		b.timer.Reset(d)
	case b.timer != nil:
		b.timer.Stop()
	}
	if b.loop.Ready() {
		b.signal()
	}
	b.syncText()
	b.syncMenu()
	b.syncAccess()
}

// pace asks for the display's next frame.
func (b *Backend) pace(w *Window, _ time.Duration) bool {
	if b.link == 0 {
		return false
	}
	w.VsyncRequested()
	b.asked = b.Now()
	b.link.Send(selSetPaused, false)
	return true
}

func (b *Backend) tick() {
	b.followKeys()
	b.refresh = time.Duration(objc.Send[float64](b.link, selDuration) * float64(time.Second))
	w := b.open()
	if w != nil && w.VsyncPending() {
		w.vsync(true)
	}
	b.pump()
	if w = b.open(); w == nil || !w.VsyncPending() && !b.keys.on && b.Now()-b.asked >= linkRest {
		b.link.Send(selSetPaused, true)
	}
}

// open is the open window, or nil.
func (b *Backend) open() *Window {
	if b.win == nil || b.win.Closed() {
		return nil
	}
	return b.win
}

// launched makes the UIWindow with its controller and the view of the pixels.
func (b *Backend) launched() {
	screen := send(class("UIScreen"), "mainScreen")
	bounds := objc.Send[cgRect](screen, sel("bounds"))
	b.window = send(send(class("UIWindow"), "alloc"), "initWithFrame:", bounds)
	b.controller = send(send(class("TelaController"), "alloc"), "init")
	b.view = send(send(class("TelaView"), "alloc"), "initWithFrame:", bounds)
	send(b.view, "setMultipleTouchEnabled:", true)
	b.layer = send(b.view, "layer")
	send(b.layer, "setContentsGravity:", nsString("topLeft"))
	send(b.layer, "setOpaque:", true)
	root := send(b.controller, "view")
	send(root, "setBackgroundColor:", send(class("UIColor"), "systemBackgroundColor"))
	send(root, "addSubview:", b.view)
	b.newKeysView(root)

	b.link = send(send(class("CADisplayLink"), "displayLinkWithTarget:selector:", b.controller, sel("telaTick:")), "retain")
	b.link.Send(selSetPaused, true)
	// More than 60 frames a second, where the screen has them, needs both
	// this and CADisableMinimumFrameDurationOnPhone in Info.plist.
	send(b.link, "setPreferredFrameRateRange:", frameRates{Min: 60, Max: 120, Preferred: 120})
	send(b.link, "addToRunLoop:forMode:", send(class("NSRunLoop"), "mainRunLoop"), commonModes)

	send(send(class("NSNotificationCenter"), "defaultCenter"), "addObserver:selector:name:object:", b.controller,
		sel("telaKeyboard:"), nsString("UIKeyboardWillChangeFrameNotification"), objc.ID(0))
	for name, method := range map[string]string{
		"UIContentSizeCategoryDidChangeNotification":                   "telaSettings:",
		"UIAccessibilityReduceMotionStatusDidChangeNotification":       "telaSettings:",
		"UIAccessibilityDarkerSystemColorsStatusDidChangeNotification": "telaSettings:",
		"UIAccessibilityVoiceOverStatusDidChangeNotification":          "telaAccess:",
		"UIAccessibilitySwitchControlStatusDidChangeNotification":      "telaAccess:",
	} {
		if name := constant(name); name != 0 {
			send(send(class("NSNotificationCenter"), "defaultCenter"), "addObserver:selector:name:object:", b.controller,
				sel(method), name, objc.ID(0))
		}
	}

	b.shown = true
	send(b.window, "setRootViewController:", b.controller)
	send(b.window, "makeKeyAndVisible")
	send(b.controller, "becomeFirstResponder")
	b.readSettings()
	b.pump()
}

func (b *Backend) readSettings() {
	const dark = 2 // UIUserInterfaceStyleDark
	is := objc.Send[int](send(b.window, "traitCollection"), sel("userInterfaceStyle")) == dark
	look := platform.SystemSettings{DarkMode: is, LightMode: !is, ReducedMotion: reduceMotion(), HighContrast: darkerColors(),
		Pointers: platform.PointersCoarse, TextScale: textScale()}
	if look != b.look {
		b.look = look
		b.loop.Enqueue(nil, platform.SettingsEvent{Settings: look})
		b.signal()
	}
}

// textScale is the size of a body text over the one it has by default: 17
// points, and from 14 to 23 with the slider of Settings, or to 53 with the
// larger sizes of Accessibility (the tables of Apple's typography guidelines).
func textScale() float64 {
	const body = 17
	font := send(class("UIFont"), "preferredFontForTextStyle:", constant("UIFontTextStyleBody"))
	return min(objc.Send[float64](font, sel("pointSize"))/body, platform.MaxTextScale)
}

// SetBarColors: see platform.BarColorer. The home indicator takes its color
// from what is behind it by itself.
func (w *Window) SetBarColors(top, bottom color.NRGBA) {
	b := w.b
	// What a rotation shows beyond the frame of the old size.
	send(send(b.controller, "view"), "setBackgroundColor:", send(class("UIColor"), "colorWithRed:green:blue:alpha:",
		float64(bottom.R)/255, float64(bottom.G)/255, float64(bottom.B)/255, 1.0))
	b.light, b.barred = platform.LightColor(top), true
	send(b.controller, "setNeedsStatusBarAppearanceUpdate")
}

// statusBar is a UIStatusBarStyle.
func (b *Backend) statusBar() int {
	switch {
	case !b.barred:
		return 0 // the system's scheme
	case b.light:
		return 3 // dark texts
	}
	return 1
}

// layout gives the view the whole screen, and the window its size and what the
// system has over it: the bars, the cutout and the keyboard.
func (b *Backend) layout() {
	if b.view == 0 {
		return
	}
	root := send(b.controller, "view")
	r := objc.Send[cgRect](root, sel("bounds"))
	in := objc.Send[insets](root, sel("safeAreaInsets"))
	scale := objc.Send[float64](send(class("UIScreen"), "mainScreen"), sel("scale"))
	if r.W < 1 || r.H < 1 {
		return
	}
	size := image.Pt(int(math.Round(r.W*scale)), int(math.Round(r.H*scale)))
	px := func(v float64) float32 { return float32(math.Round(max(v, 0)*scale) / scale) }
	m := platform.Metrics{Size: platform.LogicalSize(size, scale), Scale: scale,
		Safe: platform.Insets{Top: px(in.Top), Right: px(in.Right), Bottom: px(in.Bottom), Left: px(in.Left)}}
	if b.keysTop > 0 {
		m.Keyboard = px(r.H - b.keysTop)
	}
	old := b.metrics
	b.metrics = m
	switch {
	case m == old:
		return
	case m.Size == old.Size && m.Scale == old.Scale:
		// The keyboard moves: the surface stays, and the content alone is laid
		// out again.
		if w := b.open(); w != nil {
			b.loop.Enqueue(w, platform.InsetsEvent{Safe: m.Safe, Keyboard: m.Keyboard})
		}
	default:
		send(b.view, "setFrame:", cgRect{W: r.W, H: r.H})
		send(b.layer, "setContentsScale:", scale)
		if w := b.open(); w != nil {
			w.placeLayer()
		}
		b.place()
	}
	b.pump()
}

// place gives the window the view's size and the app's state.
func (b *Backend) place() {
	w := b.open()
	if w == nil || b.metrics.Scale == 0 {
		return // no size yet: the window waits for its first
	}
	b.loop.Enqueue(w, platform.ConfigureEvent{Metrics: b.metrics})
	b.tellFocus()
	w.updateState()
	b.readAccess()
}

func (b *Backend) setShown(shown bool) {
	b.shown = shown
	if shown {
		b.readSettings()
	}
	if w := b.open(); w != nil && b.metrics.Scale != 0 {
		w.suspendLayer(!shown)
		w.updateState()
	}
	b.pump()
}

func (b *Backend) setFocused(focused bool) {
	b.focused = focused
	if !focused {
		b.releaseKeys()
	}
	b.tellFocus()
	b.pump()
}

// tellFocus gives the window the app's focus, once it has a size.
func (b *Backend) tellFocus() {
	if w := b.open(); w != nil && b.metrics.Scale != 0 && w.focused != b.focused {
		w.focused = b.focused
		b.loop.Enqueue(w, platform.FocusEvent{Focused: b.focused})
	}
}

// touch queues the touches of a set. UIKit keeps one UITouch per finger from
// its start to its end.
func (b *Backend) touch(a platform.PointerAction, set objc.ID) {
	w := b.open()
	if w == nil || b.metrics.Scale == 0 {
		return
	}
	all := set.Send(selAllObjects)
	for i := range objc.Send[int](all, selCount) {
		t := all.Send(selObjectAtIndex, i)
		id, known := b.touches[t]
		if a == platform.PointerDown {
			b.lastID++
			id = b.lastID
			b.touches[t] = id
		} else if !known {
			continue
		}
		p := objc.Send[cgPoint](t, selLocationInView, b.view)
		b.lastTouch = p
		at := objc.Send[float64](t, selTimestamp) - b.uptime
		e := platform.PointerEvent{Action: a, Kind: platform.PointerTouch, ID: id,
			Pos: platform.Point{X: float32(p.X), Y: float32(p.Y)}, Time: max(time.Duration(at*float64(time.Second)), 0)}
		switch a {
		case platform.PointerDown:
			e.Button, e.Buttons = platform.ButtonPrimary, platform.ButtonPrimary.Mask()
		case platform.PointerMove:
			e.Buttons = platform.ButtonPrimary.Mask()
		case platform.PointerUp:
			e.Button = platform.ButtonPrimary
			delete(b.touches, t)
		default:
			delete(b.touches, t)
		}
		b.loop.QueuePointer(w, e)
	}
	b.pump()
}
