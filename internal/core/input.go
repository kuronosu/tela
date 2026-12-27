package core

import (
	"time"

	"github.com/kuronosu/tela/internal/gesture"
	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/style"
)

// Pointer input (ARCHITECTURE section 14): platform pointer events become
// DOM-style events dispatched to the elements under the pointer, the
// gestures of the arena (internal/gesture) and the interaction states of
// the hover:, active: and disabled: variants.
//
// # Targets and propagation
//
// The target of an event is the element hit-tested under the pointer
// (hit.go). Events bubble from the target to the root through the
// primitive ancestors (components are transparent), unless a handler calls
// StopPropagation (the other handlers of that element still run). There
// is no capture phase. Enter and leave events do not bubble: they are
// fired on every element the pointer enters or leaves, leaves from the
// innermost outward, enters from the outermost inward, as in the DOM.
//
// A disabled element (Disabled(true)) and its descendants run no pointer
// handler, and their events do not reach it; its ancestors still receive
// them. No gesture recognizer is created for them, and they do not become
// active.
//
// # Pointer and mouse events
//
// Pointer events (OnPointerDown, OnPointerMove, OnPointerUp,
// OnPointerCancel, OnPointerEnter, OnPointerLeave) fire for every pointer.
// Mouse events (OnMouseDown, OnMouseMove, OnMouseUp, OnMouseEnter,
// OnMouseLeave, OnClick, OnDoubleClick, OnContextMenu) are the
// compatibility view of the primary pointer: the mouse, the pen and the
// first touch contact. For one platform event the order is Chromium's
// (the Pointer Events spec's compatibility mapping): pointer leave and
// enter events, mouse leave and enter events, the pointer event, then
// the mouse event; a release is followed by click and, for the second
// click of a sequence, double click. Pointerdown and
// pointerup fire when the first button is pressed and the last released; a
// button pressed or released while another is held fires a pointer move
// (DOM chorded buttons), while mousedown and mouseup fire for each button.
// PreventDefault on pointerdown suppresses the mouse events of the press,
// not the click.
//
// Each finger clicks what it taps, also while others are down, as in the
// systems of phones and not as in a browser, where only the first one does: two
// thumbs that type overlap. An element takes one finger at a time, so two on a
// button are one click. The clicks of the later ones count 1 and move no focus
// (ADR-392).
//
// # Click, double click, context menu
//
// A press with the primary button starts a gesture arena with a tap
// recognizer (when the press's path has click or double-click handlers),
// a drag recognizer per element with drag handlers and a long-press
// recognizer per element with OnLongPress (for a mouse press, not the
// elements whose only long-press handlers are OnTouchLongPress's),
// innermost first. The click
// fires on release, on the nearest common ancestor of the press and
// release targets (DOM), however far the pointer moved, unless a drag or
// long press won the arena. ClickCount is the DOM's detail
// (gesture.ClickCounter: for mice and pens the system's double-click time,
// Config.DoubleClickInterval and SetDoubleClickInterval, or 500 ms when it
// is unknown, and 5 px, the rule title bars drawn by the backends share,
// ADR-192; 300 ms and 100 px for touch); a double click fires after the
// click whose count is 2. OnContextMenu fires on the release of the secondary
// button, and for a finger or a pen that stays down, unless an element of the
// path has a long press of its own.
//
// Under the Mac flavor (Config.Flavor, ADR-221) a primary press with
// Control is a context click, as in Chromium on the Mac (Blink's
// WebFrameWidgetImpl::HandleMouseDown and
// MouseEventManager::DispatchMouseClickIfNeeded): the backend still
// reports the primary button with ModCtrl (AppKit's mouseDown: with the
// Control flag; one-button trackpads have no other way to ask for a
// menu), and its pointer and mouse events, focus, active state, drags
// and long presses are those of a primary press, but it makes no click
// or double click: unless a drag or a long press took the press, its
// release fires OnContextMenu, with the primary button, where the click
// would come (where a secondary release fires it). The decision is taken
// at the press: letting go of Control before the button changes nothing.
//
// Drags (OnDragStart, OnDrag, OnDragEnd) and long presses go to the
// element whose recognizer won, without bubbling. An element with
// Draggable(true) has a drag recognizer too; its drag gesture may become
// a drag and drop, which the OS takes over (dnd.go).
//
// Scrolling (scroll.go, scrollbar.go): a touch press also adds the pan
// recognizer of each scroll container on the path that can scroll, which
// competes like a drag (the inner elements' drags first); when it wins,
// the pressed element gets pointercancel and nothing more of that touch is
// dispatched (no moves, pointerup, mouseup or end of a press outside
// the top overlay) until it is released, as in a browser; a primary press
// on a visible scrollbar takes no part in the arena of the content: the
// thumb's eager drag or a page of the track, without click or focus
// change. A press stops the flings, and pointer movement ends the latched
// wheel transaction.
//
// # Capture
//
// While a touch or pen is down, its events target the element it pressed
// (implicit pointer capture, as in the DOM). A mouse keeps targeting the
// element under it; drags follow the pointer outside the element and the
// window, as backends keep delivering moves while a button is held.
//
// # Interaction states
//
// An element is hovered while a mouse or pen pointer is over it or a
// descendant (touch does not hover, and ends the hover of a mouse that rests:
// unhover; it follows a scroll or a layout under one that rests: rehover),
// active while the primary button pressed on it or a descendant is held (a
// touch until a scroll takes it over), and disabled with Disabled(true).
// A change restyles only the elements whose classes test it: the element
// for hover:, active:, disabled: and enabled:, the descendants of a group
// element (class group) for group-*, the following siblings of a peer
// (class peer) for peer-*. group-* tests every group ancestor and peer-*
// every preceding peer sibling, as Tailwind's selectors do.
//
// # Builds between events
//
// After each discrete event (pointer down and up, mouse down and up,
// click, double click, context menu, long press, drag start and end) the
// queued updates are applied and the build phase runs (React's flush of
// discrete events), so the handlers of the next event see the closures of
// the new build; the rest of the pipeline waits for the frame. Continuous
// events (moves, enter, leave, drag updates) are batched until the frame.
// Hit-testing keeps using the geometry of the last frame.
//
// # Time
//
// The long-press timeout runs on the backend clock: NextDeadline reports
// when the arena needs Tick, and the Host arms one wake-up for it only
// while a press waits.

// pointerKey identifies a platform pointer.
type pointerKey struct {
	kind platform.PointerKind
	id   platform.PointerID
}

// pointerState is the state of one pointer.
type pointerState struct {
	key     pointerKey
	primary bool
	pos     gfx.Point
	buttons platform.Buttons
	mods    platform.Modifiers
	inside  bool // over the window (mouse and pen)
	// last is where the pointer's move before was, or the event that found
	// it, when known is set, and motion the distance from it to a move
	// (MovementX and MovementY), or the locked mouse's.
	last, motion gfx.Point
	known        bool

	// target is the latest target; over is the boundary chain (target up
	// to the root) whose enter events fired.
	target *Element
	over   []*Element
	// capture is the press target of a touch or pen (implicit capture).
	capture *Element

	// The primary-button press.
	pressing   bool
	gid        gesture.PointerID
	down       *Element // its target
	downAt     gfx.Point
	active     []*Element // the elements it made active
	clickCount int
	// noMouse: pointerdown was cancelled, so the mouse events wait for
	// all buttons to be up.
	noMouse bool
	// outside is the top overlay the press started outside of, and
	// noClick reports that its OnInteractOutside cancelled the click
	// (overlay.go).
	outside *Element
	noClick bool
	// clicks is the innermost element of the press that a click is for.
	clicks *Element
	// ctxClick: the press is a Control+primary context click of the Mac
	// flavor (see "Click, double click, context menu"), until a drag or a
	// long press takes it.
	ctxClick bool
	// panned: a touch pan took the press over and cancelled the pointer
	// (scroll.go's panRecognizer), and the pointer left its boundary
	// chain. As in a browser, which sends nothing after pointercancel and
	// the pointerout and pointerleave that follow it, its later moves and
	// its release are not dispatched to elements, nor enter or leave the
	// elements it passes over (the gestures still see them: the pan
	// scrolls and flings), until the press ends.
	panned bool
	// osDrag: the press became a drag and drop of a Draggable element
	// (dnd.go), which the OS owns: the drag gesture's later updates and
	// its end are not dispatched.
	osDrag bool
	// mayDrag: the press may become one (PressDrags).
	mayDrag bool
	// noSelect: a pointerdown handler said the press leaves the static
	// selection alone (NoTextSelection, textsel.go).
	noSelect bool
	// side is the back or forward button of the mouse that is pressed
	// (MouseButtonNone: none), and sideTaken that a handler of its press
	// stopped or prevented it, so the window's default (windowdefault.go)
	// does not run at its release.
	side      MouseButton
	sideTaken bool
	// tap is the target of a touch press whose default action waits for its
	// release, nil once something else took it or a handler prevented it;
	// pressed is when it began (touchsel.go).
	tap     *Element
	tapAt   gfx.Point
	pressed time.Duration
	// middle is the link that a middle press may open (newtab.go).
	middle *Element
	// onCaret: the press is on the caret of the focused field; pasteIn is the
	// field whose caret a middle press put, for its release (selclicks.go).
	onCaret bool
	pasteIn *field
	// hit is what the last hit test at the pointer found (hitPointer).
	hit pointerHit
	// owed: a rehover was left for the release of the press.
	owed bool
	// fled is what the pointer was over before the last rehover, when that
	// asked for frame fledAt (Stats.Frames).
	fled   *Element
	fledAt int
}

// pointerHit is what a hit test at a pointer's position found, kept for
// the auto cursor (Cursor) and the position of the static selection under
// the pointer (posAt), so that a pointer event hit-tests once. It holds
// while the pointer stays at pos and no paint (which places what is hit)
// or build (which mounts, unmounts and makes inert what is hit) ran since
// it was taken (gen, hitGen).
type pointerHit struct {
	gen [2]int // zero: none
	pos gfx.Point
	el  *Element
	// box is the box whose hit gave el (hitter.box), and text reports
	// that pos is on a cluster of its text (hitter.onText).
	box  *Box
	text bool
}

// hitGen returns the generation of what hit tests see: a hit test's
// answer holds while it stays the same (pointerHit).
func (t *Tree) hitGen() [2]int { return [2]int{t.stats.Paints + 1, t.stats.Builds} }

// hitPointer hit-tests at the position of pointer ps, as hitTest does,
// and keeps what it found in ps.hit.
func (t *Tree) hitPointer(ps *pointerState) (*Element, barHit) {
	el, bar := t.hitTest(ps.pos)
	h := &t.in.hit
	ps.hit = pointerHit{gen: t.hitGen(), pos: ps.pos, el: el, box: h.box, text: h.onText != nil && h.onText == h.box}
	h.box, h.onText = nil, nil
	return el, bar
}

// pointerHitAt returns what a hit test at pointer ps's position finds:
// ps.hit when it still holds (pointerHit), else a new hit test's.
func (t *Tree) pointerHitAt(ps *pointerState) pointerHit {
	if h := ps.hit; h.gen != t.hitGen() || h.pos != ps.pos {
		t.hitPointer(ps)
	}
	return ps.hit
}

// inputState is the pointer input state of a Tree (UI thread).
type inputState struct {
	ptrs    map[pointerKey]*pointerState
	arena   gesture.Manager
	clicks  gesture.ClickCounter
	nextGID gesture.PointerID
	hit     hitter
	chain   []*Box
	leaves  []*Element
	enters  []*Element
	// fdrag is the selection dragged in a text field (fieldkeys.go).
	fdrag *fieldDrag
	// fsel is a press on a text field's selection that may drag it
	// (fielddnd.go).
	fsel *fieldSelPress
	// rehover is set while rehover fires boundary events (Rehovered).
	rehover bool
	// afterPress waits for no pointer to be pressed (AfterPress).
	afterPress []func()
	// hitTests counts the hit tests that walked the box tree, for tests.
	hitTests int
}

// HandlePointer dispatches a platform pointer event (see the comment at
// the top of input.go). Call it on the UI thread.
func (t *Tree) HandlePointer(e platform.PointerEvent) {
	t.inputUsed = false
	if t.ins != nil && t.pickPointer(e) {
		t.inputUsed = true
		return // pick mode took it (instrument_pick.go)
	}
	in := &t.in
	key := pointerKey{e.Kind, e.ID}
	ps := in.ptrs[key]
	if ps == nil {
		ps = &pointerState{key: key, primary: true}
		if e.Kind == platform.PointerTouch {
			for k := range in.ptrs {
				if k.kind == platform.PointerTouch {
					ps.primary = false
					break
				}
			}
		}
		if in.ptrs == nil {
			in.ptrs = map[pointerKey]*pointerState{}
		}
		in.ptrs[key] = ps
	}
	locked := t.locked(e.Kind) != nil
	prev := ps.buttons
	moved := ps.pos != gfx.Point{X: e.Pos.X, Y: e.Pos.Y}
	if e.Motion != (platform.Point{}) {
		if !locked && !moved {
			return // the motion of a lock that ended
		}
		moved = true
	}
	ps.pos = gfx.Point{X: e.Pos.X, Y: e.Pos.Y}
	ps.buttons, ps.mods = e.Buttons, e.Mods
	t.scr.now = max(t.scr.now, e.Time)
	if moved || e.Action == platform.PointerDown {
		// A moved pointer ends a wheel transaction (scroll.go).
		t.breakLatch()
	}
	ps.move(e, locked)
	if e.Kind == platform.PointerMouse {
		t.gameHeld(e.Buttons, e.Action != platform.PointerCancel, ps.motion) // gameinput.go
	}
	if e.Kind == platform.PointerTouch && e.Action == platform.PointerDown {
		t.unhover()
	}
	switch d := t.touch.drag; {
	case d != nil && d.ps == ps:
		t.touchDragged(ps, e.Action)
		t.pressEnded()
		return
	case e.Action != platform.PointerDown:
	case prev == 0 && t.touchGrab(ps, e):
		return
	case e.Kind != platform.PointerTouch && !t.onTouchMenu(ps):
		t.touchOff() // the selection is of this pointer now
	}
	switch e.Action {
	case platform.PointerEnter, platform.PointerMove:
		t.pointerMove(ps, e)
	case platform.PointerLeave:
		if locked {
			break
		}
		t.pointerLeave(ps)
	case platform.PointerDown:
		t.pointerDown(ps, e, prev)
		t.gamePressed()
	case platform.PointerUp:
		t.pointerUp(ps, e)
	case platform.PointerCancel:
		t.pointerCancel(ps, e)
	}
	clear(in.leaves)
	clear(in.enters)
	in.leaves, in.enters = in.leaves[:0], in.enters[:0]
	t.pressEnded()
}

// pressEnded runs what waited for no pointer to be pressed (AfterPress).
func (t *Tree) pressEnded() {
	if in := &t.in; len(in.afterPress) > 0 && !in.pressed() {
		after := in.afterPress
		in.afterPress = nil
		for _, f := range after {
			f()
		}
		t.flushDiscrete()
	}
}

// move takes the position of e into ps.last, and the distance from it into
// ps.motion.
func (ps *pointerState) move(e platform.PointerEvent, locked bool) {
	ps.motion = gfx.Point{}
	switch {
	case locked:
		ps.motion = gfx.Point{X: e.Motion.X, Y: e.Motion.Y}
		ps.known = false // where the pointer is after the lock is not known
		return
	case e.Action == platform.PointerLeave:
		ps.known = false
		return
	case e.Action == platform.PointerMove && ps.known:
		ps.motion = ps.pos.Sub(ps.last)
	case e.Action != platform.PointerMove && e.Action != platform.PointerEnter && ps.known:
		return // the next move tells this distance too
	}
	ps.last, ps.known = ps.pos, true
}

// pressed reports whether a button of a pointer is down.
func (in *inputState) pressed() bool {
	for _, ps := range in.ptrs {
		if ps.buttons != 0 {
			return true
		}
	}
	return false
}

// pointerTarget returns the element pointer events of ps target: the
// element that has the mouse locked, the capture target, else the element
// under the pointer, and the scrollbar part under it when it hit tested.
func (t *Tree) pointerTarget(ps *pointerState) (*Element, barHit) {
	if el := t.locked(ps.key.kind); el != nil {
		return el, barHit{}
	}
	if c := ps.capture; c != nil {
		if c.mounted {
			return c, barHit{}
		}
		ps.capture = nil // removed: the capture is lost (DOM)
	}
	if !ps.inside && ps.key.kind != platform.PointerTouch {
		return nil, barHit{}
	}
	return t.hitPointer(ps)
}

func (t *Tree) pointerMove(ps *pointerState, e platform.PointerEvent) {
	locked := t.locked(ps.key.kind) != nil
	if locked && e.Action == platform.PointerEnter {
		return
	}
	ps.inside = ps.inside || !locked
	target, _ := t.pointerTarget(ps)
	ps.target = target
	if !locked && ps.key.kind == platform.PointerMouse {
		t.gamePoint(target, ps.pos)
	}
	if !ps.panned {
		// A panned touch left its chain at the pointercancel
		// (panRecognizer) and enters nothing until it lifts.
		if !locked && (ps.key.kind != platform.PointerTouch || ps.buttons != 0) {
			t.updateOver(ps, target)
		}
		t.fireBoundary(ps)
		pe := t.pointerEvent(ps, platform.ButtonNone)
		pe.MovementX, pe.MovementY = ps.motion.X, ps.motion.Y
		fire(t, evPointerMove, target, pe, true)
		if ps.primary && !ps.noMouse {
			me := t.mouseEvent(ps, platform.ButtonNone, 0)
			me.MovementX, me.MovementY = ps.motion.X, ps.motion.Y
			fire(t, evMouseMove, target, me, true)
		}
	}
	if locked {
		return // no gesture, selection or scrollbar follows the mouse
	}
	if ps.tap != nil {
		if d := ps.pos.Sub(ps.tapAt); max(d.X, -d.X, d.Y, -d.Y) > gesture.TouchSlop {
			ps.tap = nil
		}
	}
	if ps.tap != nil {
		if d := ps.pos.Sub(ps.tapAt); max(d.X, -d.X, d.Y, -d.Y) > gesture.TouchSlop {
			ps.tap = nil
		}
	}
	if ps.pressing {
		t.in.arena.Move(t.gestureEvent(ps, e.Time))
	}
	t.fieldPointerMove(ps)
	t.selPointerMove(ps)
	t.hoverBars(ps)
}

func (t *Tree) pointerLeave(ps *pointerState) {
	// A pointer leaving the window while Alt is down is no lone Alt
	// (menubarkeys.go): the window manager's Alt+drag grabs the pointer
	// (Wayland's wl_pointer.leave, X11's LeaveNotify of a grab) and the
	// app sees only the Alt press and release around it.
	t.loneAlt = false
	ps.inside = false
	t.updateOver(ps, nil)
	t.fireBoundary(ps)
	ps.target = nil
	t.hoverBars(ps)
	if ps.key.kind == platform.PointerTouch && ps.buttons == 0 && !ps.pressing {
		delete(t.in.ptrs, ps.key)
	}
}

// unhover takes away the hover of a mouse or a pen that rests on the window,
// for a finger that presses it (Chromium's too): the pointer comes back when it
// moves or presses.
func (t *Tree) unhover() {
	for _, ps := range t.in.ptrs {
		if ps.inside && ps.buttons == 0 && ps.key.kind != platform.PointerTouch && t.locked(ps.key.kind) == nil {
			t.pointerLeave(ps)
		}
	}
}

func (t *Tree) pointerDown(ps *pointerState, e platform.PointerEvent, prev platform.Buttons) {
	t.loneAlt = false     // Alt+click is no lone Alt (menubarkeys.go)
	t.foc.gone = false    // FocusFromNowhere (focus.go)
	t.lock.barred = false // pointerlock.go
	if prev == 0 && ps.pressing {
		// The release of the previous press never came: drop it.
		ps.pressing, ps.panned = false, false
		t.in.arena.Cancel(t.gestureEvent(ps, e.Time))
		t.clearActive(ps)
	}
	locked := t.locked(ps.key.kind) != nil
	ps.inside = ps.inside || !locked
	target, bar := t.pointerTarget(ps)
	ps.target = target
	if ps.key.kind == platform.PointerMouse {
		if !locked {
			t.gamePoint(target, ps.pos)
		}
		t.gamePress(target, MouseButton(e.Button))
	}
	if !locked {
		t.updateOver(ps, target)
	}
	t.fireBoundary(ps)
	// A press stops kinetic scrolling.
	t.stopFlings()
	own := inTouchUI(target) // the menu of a selection: a press of nothing else
	ps.tap = nil
	if prev == 0 {
		if ps.key.kind != platform.PointerMouse {
			ps.capture = target
		}
		t.noteMouse()
		pe := t.pointerEvent(ps, e.Button)
		st := &eventState{}
		ps.noClick = false
		if outsideButton(ps, e.Button) && !own {
			// The top overlay's press outside, as in the capture phase
			// of the document (overlay.go): a right or middle click too.
			t.outsideDown(ps, target, pe, st)
		}
		if !st.stopped {
			dispatchWith(t, evPointerDown, target, pe, true, true, st)
		}
		ps.noMouse = st.defaultPrevented()
		ps.noSelect = st.noSelect
		ps.side, ps.sideTaken = MouseButtonNone, false
		if b := MouseButton(e.Button); isSideButton(b) && ps.key.kind == platform.PointerMouse {
			ps.side, ps.sideTaken = b, st.stopped || st.defaultPrevented()
		}
		t.flushDiscrete()
	} else {
		fire(t, evPointerMove, target, t.pointerEvent(ps, e.Button), true)
	}
	prevented := ps.noMouse
	if ps.primary {
		ps.clickCount = t.in.clicks.Press(gesture.Kind(ps.key.kind), uint8(e.Button),
			gesture.Point{X: ps.pos.X, Y: ps.pos.Y}, e.Time)
		if !ps.noMouse {
			st := fire(t, evMouseDown, target, t.mouseEvent(ps, e.Button, ps.clickCount), true)
			prevented = st.defaultPrevented()
			ps.sideTaken = ps.sideTaken || st.isStopped() || prevented
			t.flushDiscrete()
		}
		// The default action of a primary mousedown moves the focus
		// (focus.go); cancelling pointerdown or mousedown prevents it. A
		// press on a scrollbar does not move it.
		if prev == 0 && bar.s == nil {
			t.contextPress(ps, target)
		}
		switch {
		case prev != 0 || e.Button != platform.ButtonPrimary || prevented || bar.s != nil || own:
		case ps.key.kind == platform.PointerTouch:
			ps.tap, ps.tapAt, ps.pressed = target, ps.pos, e.Time // at the release (touchTap)
		default:
			focused := t.foc.el == target
			t.mouseFocus(target)
			if t.locked(ps.key.kind) == nil {
				// A press in a text field puts its caret (fieldkeys.go), so
				// focusing it revealed nothing (fieldFocused).
				t.fieldPress(ps, target, focused)
				// Elsewhere it may select static text (textsel.go).
				t.selPress(ps, target)
			}
		}
	}
	if e.Button == platform.ButtonMiddle {
		ps.middlePress(t, target, prevented)
		t.primaryPress(ps, target, prevented || bar.s != nil)
	}
	if e.Button != platform.ButtonPrimary || ps.pressing {
		return
	}
	ps.pressing, ps.osDrag, ps.mayDrag = true, false, false
	ps.down, ps.downAt = target, ps.pos
	t.setActive(ps, target)
	t.in.nextGID++
	ps.gid = t.in.nextGID
	ps.ctxClick = t.flavor == platform.FlavorMac && e.Mods&platform.ModCtrl != 0 && bar.s == nil
	if bar.s != nil {
		// A scrollbar press: the thumb's drag or a page, and no click.
		t.in.arena.Down(t.gestureEvent(ps, e.Time), t.barPress(bar))
		return
	}
	t.in.arena.Down(t.gestureEvent(ps, e.Time), t.recognizers(ps, target)...)
}

func (t *Tree) pointerUp(ps *pointerState, e platform.PointerEvent) {
	if el := ps.tap; el != nil && ps.pressing {
		// Before the events of the release, whose handlers may move the focus,
		// as a mouse does it at its press.
		ps.tap = nil
		t.touchTap(ps, el)
		t.flushDiscrete()
	}
	target, _ := t.pointerTarget(ps)
	ps.target = target
	// side: the release of the back or forward button that nothing took
	// so far, which the window's default may use (windowdefault.go).
	side := MouseButton(e.Button) == ps.side && ps.side != MouseButtonNone && !ps.sideTaken && !ps.panned
	prevented := ps.noMouse
	switch {
	case ps.panned:
		// Cancelled by a touch pan: the release only ends the gestures.
	case e.Buttons == 0:
		pe := t.pointerEvent(ps, e.Button)
		st := &eventState{}
		t.outsideUp(ps, target, pe, st)
		if st.defaultPrevented() {
			ps.noClick = true
		}
		if !st.stopped {
			dispatchWith(t, evPointerUp, target, pe, true, true, st)
		}
		prevented = prevented || st.defaultPrevented()
		side = side && !st.stopped && !st.defaultPrevented()
		t.flushDiscrete()
	default:
		fire(t, evPointerMove, target, t.pointerEvent(ps, e.Button), true)
		side = false
	}
	if ps.primary && !ps.noMouse && !ps.panned {
		st := fire(t, evMouseUp, target, t.mouseEvent(ps, e.Button, ps.clickCount), true)
		prevented = prevented || st.defaultPrevented()
		side = side && !st.isStopped() && !st.defaultPrevented()
		t.flushDiscrete()
	}
	if MouseButton(e.Button) == ps.side {
		ps.side, ps.sideTaken = MouseButtonNone, false
	}
	if side {
		t.inputUsed = t.unhandledButtons.run(t, MouseButton(e.Button))
	}
	if e.Button == platform.ButtonMiddle {
		ps.middleRelease(t, target, prevented)
		t.primaryRelease(ps, prevented)
	}
	ctxClick := false
	if e.Button == platform.ButtonPrimary && ps.pressing {
		ps.pressing = false
		t.fieldPointerUp(ps, false)
		t.selPointerUp(ps, false)
		t.touchReleased(ps)
		// Routes the release: the click (tap), the end of a drag.
		t.in.arena.Up(t.gestureEvent(ps, e.Time))
		ctxClick, ps.ctxClick = ps.ctxClick, false
		if ctxClick {
			// It does not count toward a double click.
			t.in.clicks.Reset()
		}
		t.clearActive(ps)
		ps.down = nil
	}
	if (e.Button == platform.ButtonSecondary || ctxClick) && ps.primary && !ps.panned {
		t.contextSelect(ps, target) // selclicks.go
		fire(t, evContextMenu, target, t.mouseEvent(ps, e.Button, ps.clickCount), true)
		t.flushDiscrete()
	}
	if e.Buttons == 0 {
		t.endPress(ps)
	}
}

func (t *Tree) pointerCancel(ps *pointerState, e platform.PointerEvent) {
	target, _ := t.pointerTarget(ps)
	ps.target = target
	ps.buttons = 0
	if !ps.panned { // a pan cancelled it already
		fire(t, evPointerCancel, target, t.pointerEvent(ps, platform.ButtonNone), true)
	}
	t.dropPress(ps, e.Time)
	t.flushDiscrete()
	t.endPress(ps)
}

// dropPress ends the press of ps without a click: its gestures are cancelled.
func (t *Tree) dropPress(ps *pointerState, now time.Duration) {
	ps.outside, ps.middle, ps.pasteIn = nil, nil, nil
	if ps.pressing {
		ps.pressing = false
		t.fieldPointerUp(ps, true)
		t.selPointerUp(ps, true)
		t.touchReleased(ps)
		t.in.arena.Cancel(t.gestureEvent(ps, now))
		t.in.clicks.Reset()
		t.clearActive(ps)
		ps.down = nil
	}
}

// endPress ends the capture once every button is up: a touch contact is
// gone (it leaves everything), a pen goes back to hovering.
func (t *Tree) endPress(ps *pointerState) {
	if ps.panned && t.touch.mode != touchNone {
		t.requestRepaint() // the handles come back
	}
	ps.noMouse, ps.panned, ps.tap = false, false, nil
	captured, owed := ps.capture != nil, ps.owed
	ps.capture, ps.owed = nil, false
	switch {
	case ps.key.kind == platform.PointerTouch:
		t.updateOver(ps, nil)
		t.fireBoundary(ps)
		ps.target = nil
		delete(t.in.ptrs, ps.key)
	case (captured || owed) && ps.inside:
		target, _ := t.hitPointer(ps)
		ps.target = target
		t.updateOver(ps, target)
		t.in.rehover = !captured
		t.fireBoundary(ps)
		t.in.rehover = false
	}
}

// flushDiscrete applies the queued updates and builds what they marked,
// after a discrete event (React's flush): the next event's handlers see
// the new closures.
func (t *Tree) flushDiscrete() {
	t.ApplyUpdates()
	t.buildPhase()
	if t.foc.auto != nil || len(t.foc.restores) > 0 || len(t.foc.scopeAuto) > 0 {
		t.focusWork()
	}
	if len(t.layoutFx) == 0 && len(t.layoutGone) == 0 {
		// A focus lost inside a containing scope comes back now, unless a
		// layout effect of the commit (which runs in the frame, after
		// layout) may focus first: then the frame does it (lostWork).
		t.lostWork()
	}
}

// ---------------------------------------------------------------------
// Gestures.

func (t *Tree) gestureEvent(ps *pointerState, at time.Duration) gesture.Event {
	return gesture.Event{Pointer: ps.gid, Kind: gesture.Kind(ps.key.kind),
		Pos: gesture.Point{X: ps.pos.X, Y: ps.pos.Y}, Time: at}
}

// recognizers returns the recognizers of a primary-button press on
// target: a long press and a drag for each element of the path with those
// handlers (innermost first), then a tap when the path has click handlers
// and no other finger is on the innermost of them. Disabled elements and their
// descendants take no part.
func (t *Tree) recognizers(ps *pointerState, target *Element) []gesture.Recognizer {
	var rs []gesture.Recognizer
	locked := t.locked(ps.key.kind) != nil // only the tap (pointerlock.go)
	if r := t.textDragRecognizer(ps, target); r != nil {
		// A press on a text field's selection drags it (fielddnd.go).
		rs, ps.mayDrag = append(rs, r), true
	}
	if r := t.selDragRecognizer(ps); r != nil {
		// So does a press on the selection of static text (textsel.go).
		rs, ps.mayDrag = append(rs, r), true
	}
	if t.touchMenu(ps, target) {
		// A finger that stays asks for the context menu.
		rs = append(rs, &gesture.LongPress{OnLongPress: func(gesture.Event) { t.longMenu(ps, target) }})
	} else if r := t.touchRecognizer(ps, target); r != nil {
		// Or it selects a word (touchsel.go).
		rs = append(rs, r)
	}
	ps.clicks = nil
	inert := outermostDisabled(target)
	allow := touchAny // touchaction.go
	for el := target; el != nil; el = el.styleParent() {
		allow.up(el)
		if inert != nil {
			if el == inert {
				inert = nil
			}
			continue
		}
		if s := el.box.scr; s != nil && ps.key.kind == platform.PointerTouch &&
			(s.userX && s.max.X > 0 || s.userY && s.max.Y > 0) {
			// Touch scrolling: the container's pan competes with the
			// drags of the elements inside it (scroll.go).
			if r := t.panRecognizer(s, ps, allow); r != nil {
				rs = append(rs, r)
			}
		}
		m := el.node.d.evMask
		if !locked && m&evLongPress.mask() != 0 && (ps.key.kind != platform.PointerMouse || el.node.d.mouseLongPress()) {
			// A touch-only long press (OnTouchLongPress) leaves a mouse
			// press to the click.
			rs = append(rs, &gesture.LongPress{OnLongPress: func(ge gesture.Event) { t.longPress(ps, el, ge) }})
		}
		if !locked && (m&dragMask != 0 || el.node.d.draggable) {
			// A Draggable element's drag starts its drag and drop
			// (dnd.go).
			ps.mayDrag = ps.mayDrag || el.node.d.draggable
			r := &gesture.Drag{
				OnStart:  func(u gesture.DragUpdate) { t.drag(ps, el, evDragStart, u) },
				OnUpdate: func(u gesture.DragUpdate) { t.drag(ps, el, evDrag, u) },
				OnEnd:    func(u gesture.DragUpdate) { t.drag(ps, el, evDragEnd, u) },
			}
			if allow.said && ps.key.kind == platform.PointerTouch {
				pans := allow
				r.Takes = func(d gesture.Point) bool { return !pans.pans(gfx.Point{X: d.X, Y: d.Y}) }
			}
			rs = append(rs, r)
		}
		if m&clickMask != 0 || el.box.kind == style.KindButton || el.box.kind == style.KindLabel ||
			isLink(el) && t.tabLink(el, ps.mods) != nil {
			// Buttons and labels have activation behavior (form.go), and
			// links in a browser (newtab.go).
			if ps.clicks == nil {
				ps.clicks = el
			}
		}
	}
	if ps.clicks != nil && (ps.primary || !t.fingerOn(ps.clicks, ps)) {
		rs = append(rs, &gesture.Tap{
			OnTap: func(gesture.Event) { t.click(ps) },
			OnReject: func() {
				if ps.primary {
					t.in.clicks.Reset()
				}
			},
		})
	}
	return rs
}

// fingerOn reports whether a pointer other than ps is pressing el, or
// something in it that no click is for.
func (t *Tree) fingerOn(el *Element, ps *pointerState) bool {
	for _, o := range t.in.ptrs {
		if o != ps && o.pressing && o.clicks == el {
			return true
		}
	}
	return false
}

// click fires the click (and the double click) of a press of ps that the
// tap recognizer won: on the nearest common ancestor of the press and
// release targets. A touch or a pen is captured by what it pressed, so past the
// slop its release target is what is under it: sliding off a button lets go of
// it, as in the systems of phones and in browsers.
func (t *Tree) click(ps *pointerState) {
	release := ps.target
	if d := ps.pos.Sub(ps.downAt); ps.capture != nil && max(d.X, -d.X, d.Y, -d.Y) > gesture.TouchSlop {
		release = t.pointerHitAt(ps).el
	}
	ct := commonAncestor(ps.down, release)
	if ct == nil || ps.noClick || ps.ctxClick {
		// Or the top overlay's OnInteractOutside cancelled it
		// (overlay.go), or it is a Mac context click (pointerUp).
		return
	}
	n := ps.clickCount
	if !ps.primary {
		n = 1
	}
	t.dispatchClick(ct, t.mouseEvent(ps, platform.ButtonPrimary, n))
	if n == 2 {
		fire(t, evDoubleClick, ct, t.mouseEvent(ps, platform.ButtonPrimary, n), true)
		t.flushDiscrete()
	}
}

func (t *Tree) longPress(ps *pointerState, el *Element, ge gesture.Event) {
	t.in.clicks.Reset()
	ps.ctxClick, ps.tap = false, nil
	if !el.mounted {
		return
	}
	e := t.pointerEvent(ps, platform.ButtonPrimary)
	e.X, e.Y = ge.Pos.X, ge.Pos.Y
	// The press rides along, for KeepOutsidePress (overlay.go).
	dispatchWith(t, evLongPress, el, e, false, true, &eventState{press: ps})
	t.flushDiscrete()
}

// touchMenu reports whether a long press of ps, a finger or a pen, on target
// fires OnContextMenu: an element of the path has a handler for it and none has
// a long press of its own, which goes first.
func (t *Tree) touchMenu(ps *pointerState, target *Element) (menu bool) {
	if ps.key.kind == platform.PointerMouse {
		return false
	}
	inert := outermostDisabled(target)
	for el := target; el != nil; el = el.styleParent() {
		if inert != nil {
			if el == inert {
				inert = nil
			}
			continue
		}
		if el.node.d.evMask&evLongPress.mask() != 0 {
			return false
		}
		menu = menu || el.node.d.touchMenu
	}
	return menu
}

// longMenu fires OnContextMenu for a long press of ps on target, with the
// secondary button, as the context menu asked for in other ways has. It makes
// no click, and a pen selects no more text.
func (t *Tree) longMenu(ps *pointerState, target *Element) {
	t.in.clicks.Reset()
	ps.tap = nil
	t.fieldPointerUp(ps, true)
	t.selPointerUp(ps, true)
	t.clearActive(ps)
	if target.mounted {
		fire(t, evContextMenu, target, t.mouseEvent(ps, platform.ButtonSecondary, 0), true)
		t.flushDiscrete()
	}
}

func (t *Tree) drag(ps *pointerState, el *Element, k eventKind, u gesture.DragUpdate) {
	if k == evDragStart {
		t.in.clicks.Reset()
		ps.ctxClick, ps.tap = false, nil
		t.selDragWon(ps) // the drag takes the press (textsel.go)
	}
	if ps.osDrag || !el.mounted {
		// The OS owns a drag and drop: its OnDragEnd comes with the
		// outcome (dnd.go), not with the cancelled press.
		return
	}
	e := DragEvent{
		X: u.Pos.X, Y: u.Pos.Y,
		DeltaX: u.Delta.X, DeltaY: u.Delta.Y,
		OffsetX: u.Offset.X, OffsetY: u.Offset.Y,
		VelocityX: u.Velocity.X, VelocityY: u.Velocity.Y,
		Button: MouseButtonLeft,
	}
	e.Shift, e.Ctrl, e.Alt, e.Meta = modifiers(ps.mods)
	if k == evDragStart && el.node.d.draggable {
		press := gfx.Point{X: u.Pos.X - u.Offset.X, Y: u.Pos.Y - u.Offset.Y}
		t.dragStart(ps, el, e, press)
		t.flushDiscrete()
		return
	}
	fire(t, k, el, e, false)
	if k != evDrag {
		t.flushDiscrete()
	}
}

// NextDeadline reports when the tree needs TickGestures, in the backend
// clock: a long press waiting for its timeout, overlay scrollbars
// waiting to fade, a caret waiting to blink, a UseInterval due, the
// delay of a drag's autoscroll (fielddnd.go), an answer to a request for
// the lock of the mouse (pointerlock.go). ok is false when nothing waits: an idle app arms no timer.
func (t *Tree) NextDeadline() (at time.Duration, ok bool) { return t.nextDeadline(0) }

// nextDeadline is NextDeadline of the deadlines after past, 0 for all.
func (t *Tree) nextDeadline(past time.Duration) (at time.Duration, ok bool) {
	at, ok = t.nextWaitDeadline(past)
	if c, has := t.caretDeadline(); has && (past == 0 || c > past) && (!ok || c < at) {
		at, ok = c, true
	}
	return at, ok
}

// NextWaitDeadline is NextDeadline without the caret's blink: the next
// deadline at which something other than the caret's paint changes, the
// one a test's wait may move the clock to (telatest). A blink changes no
// state a test waits for, and a wait that moved the clock to it would
// leave the caret in a phase that depends on how many tries failed, so on
// the machine's speed.
func (t *Tree) NextWaitDeadline() (at time.Duration, ok bool) { return t.nextWaitDeadline(0) }

func (t *Tree) nextWaitDeadline(past time.Duration) (at time.Duration, ok bool) {
	next := func(d time.Duration, has bool) {
		if has && (past == 0 || d > past) && (!ok || d < at) {
			at, ok = d, true
		}
	}
	next(t.in.arena.NextDeadline())
	next(t.scrollDeadline())
	next(t.intervalDeadline())
	next(t.dragAutoscrollDeadline())
	next(t.lockDeadline())
	next(t.PictureDeadline())
	next(t.touchDeadline())
	return at, ok
}

// TickGestures lets what waits for a deadline at or before now (the
// backend clock) act: a long press is recognized and its handler runs,
// overlay scrollbars start fading, the caret blinks, the functions of the
// UseInterval hooks due run.
func (t *Tree) TickGestures(now time.Duration) {
	t.scr.now = max(t.scr.now, now)
	t.in.arena.Tick(now)
	t.tickScroll(now)
	t.tickCaret(now)
	t.tickIntervals(now)
	t.tickDragAutoscroll()
	t.tickLock(now)
	t.tickPictures(now)
	t.tickTouch(now)
}

// resetInput forgets every pointer: presses end without events (the
// tree's content is gone).
func (t *Tree) resetInput() {
	t.in.arena = gesture.Manager{}
	clear(t.in.ptrs)
	t.in.clicks.Reset()
	t.in.fdrag = nil
	t.in.fsel = nil
	t.tsel.drag, t.tsel.inSel = nil, nil
	t.touch = touchSel{ui: t.touch.ui}
	t.scr.wheel = wheelLatch{}
	t.dnd = dndState{}
}

// ---------------------------------------------------------------------
// Boundaries and states.

// chainOf appends to out the boundary chain of target: target and its
// primitive ancestors up to the root.
func chainOf(out []*Element, target *Element) []*Element {
	for el := target; el != nil; el = el.styleParent() {
		out = append(out, el)
	}
	return out
}

// updateOver makes target's chain the boundary chain of ps: the elements
// left (innermost first) go to in.leaves and the elements entered
// (outermost first) to in.enters, for fireBoundary; hover states follow
// for mice and pens.
func (t *Tree) updateOver(ps *pointerState, target *Element) {
	in := &t.in
	clear(in.leaves)
	clear(in.enters)
	in.leaves, in.enters = in.leaves[:0], in.enters[:0]
	if len(ps.over) > 0 && ps.over[0] == target {
		return
	}
	nw := chainOf(nil, target)
	old := ps.over
	// The common tail (shared ancestors, up to the root).
	i, j := len(old), len(nw)
	for i > 0 && j > 0 && old[i-1] == nw[j-1] {
		i--
		j--
	}
	hovers := ps.key.kind != platform.PointerTouch
	for _, el := range old[:i] {
		in.leaves = append(in.leaves, el)
		if hovers {
			el.hoverN--
			if el.hoverN <= 0 {
				el.hoverN = 0
				t.setState(el, style.StateHover, false)
			}
		}
	}
	for k := j - 1; k >= 0; k-- {
		el := nw[k]
		in.enters = append(in.enters, el)
		if hovers {
			el.hoverN++
			t.setState(el, style.StateHover, true)
		}
	}
	ps.over = nw
	if t.dbg.flags&DebugLayout != 0 {
		t.debugTouch() // the layout overlay emphasizes the hovered element
	}
}

// fireBoundary fires the leave and enter events of the last updateOver:
// the pointer's, then the mouse's for a primary pointer (Chromium's order,
// the Pointer Events spec's compatibility mapping), before the event that
// moved the pointer.
func (t *Tree) fireBoundary(ps *pointerState) {
	in := &t.in
	if len(in.leaves) == 0 && len(in.enters) == 0 {
		return
	}
	for _, el := range in.leaves {
		fire(t, evPointerLeave, el, t.pointerEvent(ps, platform.ButtonNone), false)
	}
	for _, el := range in.enters {
		fire(t, evPointerEnter, el, t.pointerEvent(ps, platform.ButtonNone), false)
	}
	if ps.primary {
		for _, el := range in.leaves {
			fire(t, evMouseLeave, el, t.mouseEvent(ps, platform.ButtonNone, 0), false)
		}
		for _, el := range in.enters {
			fire(t, evMouseEnter, el, t.mouseEvent(ps, platform.ButtonNone, 0), false)
		}
	}
	clear(in.leaves)
	clear(in.enters)
	in.leaves, in.enters = in.leaves[:0], in.enters[:0]
}

// setActive makes target and its ancestors active for the press of ps,
// except disabled elements and their descendants.
func (t *Tree) setActive(ps *pointerState, target *Element) {
	inert := outermostDisabled(target)
	for el := target; el != nil; el = el.styleParent() {
		if inert != nil {
			if el == inert {
				inert = nil
			}
			continue
		}
		ps.active = append(ps.active, el)
		el.activeN++
		t.setState(el, style.StateActive, true)
	}
}

// clearActive ends the active state of the press of ps.
func (t *Tree) clearActive(ps *pointerState) {
	for _, el := range ps.active {
		el.activeN--
		if el.activeN <= 0 {
			el.activeN = 0
			t.setState(el, style.StateActive, false)
		}
	}
	clear(ps.active)
	ps.active = ps.active[:0]
}

// setState turns an interaction state of primitive el on or off and
// restyles the elements whose classes test it: el (hover:...), the
// descendants of a group (group-*), the following siblings of a peer
// (peer-*).
func (t *Tree) setState(el *Element, flag style.StateFlags, on bool) {
	old := el.istate
	if flag == style.StateDisabled {
		el.istate |= style.StateEnabled
		if on {
			el.istate &^= style.StateEnabled
		}
	}
	if on {
		el.istate |= flag
	} else {
		el.istate &^= flag
	}
	changed := old ^ el.istate
	if changed == 0 || !el.mounted {
		return
	}
	if changed&(style.StateDisabled|style.StateInvalid) != 0 {
		t.semMark(el, semSelf) // its semantics states
	}
	bx := el.box
	if bx.stateUse&changed != 0 {
		t.markStyle(el)
	}
	if bx.isGroup && el.groupKids {
		t.markGroupUsers(el, changed)
	}
	if bx.isPeer {
		t.markPeerUsers(el, changed)
	}
}

// markGroupUsers restyles the descendants of el whose classes test the
// changed states of a group ancestor.
func (t *Tree) markGroupUsers(el *Element, changed style.StateFlags) {
	for _, c := range el.children {
		if c.kind == elemPrimitive && c.box.groupUse&changed != 0 {
			t.markStyle(c)
		}
		if c.groupKids {
			t.markGroupUsers(c, changed)
		}
	}
}

// markPeerUsers restyles the siblings after el whose classes test the
// changed states of a peer.
func (t *Tree) markPeerUsers(el *Element, changed style.StateFlags) {
	sp := el.styleParent()
	if sp == nil {
		return
	}
	after := false
	eachPrimitiveChild(sp, func(c *Element) bool {
		if c == el {
			after = true
		} else if after && c.box.peerUse&changed != 0 {
			t.markStyle(c)
		}
		return true
	})
}

// groupState returns the states of el's group ancestors (Tailwind's
// group-* selectors test any ancestor with the class group).
func groupState(el *Element) style.StateFlags {
	var s style.StateFlags
	for a := el.styleParent(); a != nil; a = a.styleParent() {
		if a.box.isGroup {
			s |= a.istate
		}
	}
	return s
}

// peerState returns the states of el's preceding peer siblings
// (Tailwind's peer-* selectors test any preceding sibling with the class
// peer).
func peerState(el *Element) style.StateFlags {
	sp := el.styleParent()
	if sp == nil {
		return 0
	}
	var s style.StateFlags
	eachPrimitiveChild(sp, func(c *Element) bool {
		if c == el {
			return false
		}
		if c.box.isPeer {
			s |= c.istate
		}
		return true
	})
	return s
}

// eachPrimitiveChild calls f on the primitive children of p in order,
// looking through components, until f returns false.
func eachPrimitiveChild(p *Element, f func(c *Element) bool) bool {
	for _, c := range p.children {
		switch c.kind {
		case elemPrimitive:
			if !f(c) {
				return false
			}
		case elemComponent:
			if !eachPrimitiveChild(c, f) {
				return false
			}
		}
	}
	return true
}

// outermostDisabled returns the outermost disabled element among target
// and its ancestors, or nil: it and everything below it are inert.
func outermostDisabled(target *Element) *Element {
	var d *Element
	for el := target; el != nil; el = el.styleParent() {
		if el.istate&style.StateDisabled != 0 {
			d = el
		}
	}
	return d
}

// commonAncestor returns the nearest common ancestor of a and b among
// the mounted primitives (an unmounted element counts as its nearest
// mounted ancestor).
func commonAncestor(a, b *Element) *Element {
	a, b = mountedAncestor(a), mountedAncestor(b)
	if a == nil || b == nil {
		return nil
	}
	for x := a; x != nil; x = x.styleParent() {
		for y := b; y != nil; y = y.styleParent() {
			if x == y {
				return x
			}
		}
	}
	return nil
}

func mountedAncestor(el *Element) *Element {
	for el != nil && !el.mounted {
		el = el.styleParent()
	}
	return el
}

// ---------------------------------------------------------------------
// Events and dispatch.

func modifiers(m platform.Modifiers) (shift, ctrl, alt, meta bool) {
	return m&platform.ModShift != 0, m&platform.ModCtrl != 0, m&platform.ModAlt != 0, m&platform.ModSuper != 0
}

// publicPointerID numbers pointers for PointerEvent.PointerID: unique
// across kinds, the mouse is 1.
func publicPointerID(k pointerKey) int { return int(k.id)*3 + int(k.kind) + 1 }

func (t *Tree) pointerEvent(ps *pointerState, button platform.PointerButton) PointerEvent {
	e := PointerEvent{
		X: ps.pos.X, Y: ps.pos.Y,
		Button: MouseButton(button), Buttons: MouseButtons(ps.buttons),
		Kind: PointerKind(ps.key.kind), PointerID: publicPointerID(ps.key),
		IsPrimary: ps.primary, rehover: t.in.rehover,
	}
	if ps.buttons != 0 {
		e.Pressure = 0.5
	}
	e.Shift, e.Ctrl, e.Alt, e.Meta = modifiers(ps.mods)
	return e
}

func (t *Tree) mouseEvent(ps *pointerState, button platform.PointerButton, count int) MouseEvent {
	e := MouseEvent{
		X: ps.pos.X, Y: ps.pos.Y,
		Button: MouseButton(button), Buttons: MouseButtons(ps.buttons),
		ClickCount: count,
	}
	e.Shift, e.Ctrl, e.Alt, e.Meta = modifiers(ps.mods)
	return e
}

// event is the set of handler event types.
type event interface {
	MouseEvent | PointerEvent | DragEvent | KeyboardEvent | FocusEvent | WheelEvent | ScrollEvent |
		InputEvent | ChangeEvent | CompositionEvent | SelectEvent | SubmitEvent
}

// eventPtr gives fire access to an event's dispatch fields: prepare sets
// the shared dispatch state and the fields that depend on the element
// whose handlers run (the local position of pointer events), and for the
// events with modifiers the Tree's flavor in the state (CmdOrCtrl).
type eventPtr[E event] interface {
	*E
	prepare(t *Tree, st *eventState, cur *Element)
}

func (e *MouseEvent) prepare(t *Tree, st *eventState, cur *Element) {
	l := t.eventPoint(cur, gfx.Point{X: e.X, Y: e.Y})
	e.st, e.LocalX, e.LocalY = st, l.X, l.Y
	st.flavor = t.flavor
	st.onLink = st.tab != nil && st.tab == cur
}

func (e *PointerEvent) prepare(t *Tree, st *eventState, cur *Element) {
	l := t.eventPoint(cur, gfx.Point{X: e.X, Y: e.Y})
	e.st, e.LocalX, e.LocalY = st, l.X, l.Y
	st.flavor = t.flavor
}

func (e *DragEvent) prepare(t *Tree, st *eventState, cur *Element) {
	l := t.eventPoint(cur, gfx.Point{X: e.X, Y: e.Y})
	e.st, e.LocalX, e.LocalY = st, l.X, l.Y
	st.flavor = t.flavor
}

func (e *WheelEvent) prepare(t *Tree, st *eventState, cur *Element) {
	l := t.eventPoint(cur, gfx.Point{X: e.X, Y: e.Y})
	e.st, e.LocalX, e.LocalY = st, l.X, l.Y
	st.flavor = t.flavor
}

func (e *ScrollEvent) prepare(_ *Tree, st *eventState, _ *Element) { e.st = st }
func (e *KeyboardEvent) prepare(t *Tree, st *eventState, cur *Element) {
	e.st, st.flavor = st, t.flavor
	st.onLink = st.tab != nil && st.tab == cur
}
func (e *FocusEvent) prepare(_ *Tree, st *eventState, _ *Element)  { e.st = st }
func (e *InputEvent) prepare(_ *Tree, st *eventState, _ *Element)  { e.st = st }
func (e *ChangeEvent) prepare(_ *Tree, st *eventState, _ *Element) { e.st = st }
func (e *CompositionEvent) prepare(_ *Tree, st *eventState, _ *Element) {
	e.st = st
}
func (e *SelectEvent) prepare(_ *Tree, st *eventState, _ *Element) { e.st = st }
func (e *SubmitEvent) prepare(_ *Tree, st *eventState, _ *Element) { e.st = st }

// fire runs the handlers of kind k for an event at target: bubbling from
// target to the root until a handler stops it, or on target alone.
// Disabled elements and their descendants are skipped. It returns the
// dispatch state (whether a handler prevented the default), nil when no
// handler ran: the methods of eventState read nil as neither stopped nor
// prevented.
func fire[E event, P eventPtr[E]](t *Tree, k eventKind, target *Element, e E, bubbles bool) *eventState {
	return dispatch[E, P](t, k, target, e, bubbles, true)
}

// dispatch is fire; skipInert false also runs the handlers of disabled
// elements (the blur of an element that became disabled).
func dispatch[E event, P eventPtr[E]](t *Tree, k eventKind, target *Element, e E, bubbles, skipInert bool) *eventState {
	return dispatchWith[E, P](t, k, target, e, bubbles, skipInert, nil)
}

// dispatchWith is dispatch with the state st of a dispatch begun by the
// listeners of the capture phase (overlay.go); a nil st is made by the
// first element that handles k. Every handler of an element runs, in the
// order its props were given: several props may handle the same event
// (package aria merges its props with the user's).
func dispatchWith[E event, P eventPtr[E]](t *Tree, k eventKind, target *Element, e E, bubbles, skipInert bool, st *eventState) *eventState {
	if target == nil {
		return st
	}
	t.handlerDepth++
	defer func() { t.handlerDepth-- }()
	var inert *Element
	if skipInert {
		inert = outermostDisabled(target)
	}
	// pe is the event the handlers get, copied to the heap at the first
	// element that handles k: e itself stays on the stack, so a dispatch
	// that reaches no handler (most pointer moves) allocates nothing.
	var pe P
	for cur := target; cur != nil; cur = cur.styleParent() {
		if inert != nil {
			if cur == inert {
				inert = nil
			}
		} else if cur.mounted && cur.node.d.evMask&k.mask() != 0 {
			if pe == nil {
				pe = P(new(E))
				*pe = e
				if st == nil {
					st = &eventState{}
				}
			}
			pe.prepare(t, st, cur)
			for i := range cur.node.d.events {
				if ep := &cur.node.d.events[i]; ep.kind == k {
					ep.Handler.(func(E))(*pe)
				}
			}
			if st.stopped {
				break
			}
		}
		if !bubbles {
			break
		}
	}
	return st
}

// ---------------------------------------------------------------------
// Cursor.

// cursorOf maps the style cursors to the platform's (by CSS name).
var cursorOf = func() []platform.Cursor {
	var m []platform.Cursor
	for i := 0; ; i++ {
		name := style.Cursor(i).String()
		if name == "?" {
			return m
		}
		c, ok := platform.CursorFromName(name)
		if !ok {
			c = platform.CursorDefault // auto
		}
		m = append(m, c)
	}
}()

// Cursor returns the cursor the window should show: the cursor style
// (inherited) of the element under the mouse or pen, default when there
// is none. "auto" is Chromium's: the text cursor over text that a press
// may select (textsel.go), the default arrow elsewhere.
func (t *Tree) Cursor() platform.Cursor {
	var ps *pointerState
	for k, p := range t.in.ptrs {
		if p.inside && k.kind != platform.PointerTouch && (ps == nil || k.kind == platform.PointerMouse) {
			ps = p
		}
	}
	if ps == nil {
		return platform.CursorDefault
	}
	el := mountedAncestor(ps.target)
	if el == nil || el.box.cs == nil {
		return platform.CursorDefault
	}
	if el.box.cs.Cursor == style.CursorAuto {
		return t.autoCursor(ps)
	}
	if c := int(el.box.cs.Cursor); c < len(cursorOf) {
		return cursorOf[c]
	}
	return platform.CursorDefault
}

// autoCursor resolves cursor: auto for pointer ps (Chromium's
// EventHandler::SelectAutoCursor): the text cursor when it is over a
// cluster of text whose element may start a selection, or of a link
// (ShouldShowIBeamForNode's IsOverLink: a link whose classes set cursor:
// auto, since a link's own cursor is the hand, style.Input.Link), else
// the default arrow. It reads the hit test that routed the pointer's last
// event, or hit-tests again when the content under it moved since
// (pointerHitAt).
func (t *Tree) autoCursor(ps *pointerState) platform.Cursor {
	if h := t.pointerHitAt(ps); h.text {
		if ok, _ := canStartSel(h.el); ok {
			return platform.CursorText
		}
	}
	return platform.CursorDefault
}
