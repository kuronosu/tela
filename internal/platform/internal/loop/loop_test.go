package loop

import (
	"fmt"
	"image"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/platform"
)

// win is a minimal backend window.
type win struct {
	WindowState
	name string
}

func (w *win) Present(*image.RGBA, []image.Rectangle) error { return nil }
func (w *win) SetTitle(string)                              {}
func (w *win) SetCursor(platform.Cursor)                    {}
func (w *win) SetSize(platform.Size)                        {}
func (w *win) SetTextInput(*platform.TextInputState)        {}
func (w *win) ResetTextInput()                              {}
func (w *win) Close()                                       {}
func (w *win) Minimize()                                    {}
func (w *win) SetMaximized(bool)                            {}
func (w *win) SetFullscreen(bool)                           {}
func (w *win) SetVisible(bool)                              {}
func (w *win) SetAlwaysOnTop(bool)                          {}
func (w *win) SetMinSize(platform.Size)                     {}
func (w *win) SetMaxSize(platform.Size)                     {}
func (w *win) SetPosition(image.Point)                      {}
func (w *win) Activate()                                    {}
func (w *win) SetIcon([]image.Image)                        {}
func (w *win) SetTitleBarColors(platform.TitleBarColors)    {}
func (w *win) SetBackdrop(platform.Backdrop)                {}
func (w *win) SetHitRegions([]platform.HitRegion)           {}
func (w *win) RestoreToken() string                         { return "" }
func (w *win) ActivateWithToken(string)                     {}
func (w *win) SetDropEffect(platform.DropEffect, ...string) {}
func (w *win) StartDrag(platform.DragOptions) error         { return platform.ErrUnsupported }
func (w *win) SetMenu([]platform.MenuItem) error            { return platform.ErrUnsupported }
func (w *win) SetAccessibility(platform.AccessUpdate)       {}
func (w *win) PopupMenu(platform.Point, []platform.MenuItem, func(platform.MenuItemID, error)) error {
	return platform.ErrUnsupported
}

// rig is a Loop with a manual clock and a recording handler.
type rig struct {
	t       *testing.T
	l       *Loop[*win]
	clock   time.Duration
	notifed int
	log     []string
	on      func(w platform.Window, e platform.Event)
}

func newRig(t *testing.T, pace func(*win, time.Duration) bool) *rig {
	r := &rig{t: t}
	r.l = New(Options[*win]{
		Now:      func() time.Duration { return r.clock },
		Notify:   func() { r.notifed++ },
		Interval: 10 * time.Millisecond,
		Pace:     pace,
	})
	return r
}

var metrics = platform.Metrics{Size: platform.Size{W: 10, H: 10}, Scale: 1}

func (r *rig) window(name string) *win {
	w := &win{name: name}
	r.l.Add(w)
	return w
}

func (r *rig) HandleEvent(w platform.Window, e platform.Event) {
	name := "app"
	if w != nil {
		name = w.(*win).name
	}
	var s string
	switch e := e.(type) {
	case platform.ConfigureEvent:
		s = fmt.Sprintf("%s configure %v", name, e.Size)
		if w.Metrics() != e.Metrics {
			r.t.Errorf("Metrics() = %v during ConfigureEvent %v", w.Metrics(), e.Metrics)
		}
	case platform.FrameEvent:
		s = fmt.Sprintf("%s frame %v", name, e.Time)
	case platform.WindowStateEvent:
		s = fmt.Sprintf("%s state %v", name, e.State)
		if w.State() != e.State {
			r.t.Errorf("State() = %v during WindowStateEvent %v", w.State(), e.State)
		}
	default:
		s = fmt.Sprintf("%s %T", name, e)
	}
	r.log = append(r.log, strings.TrimPrefix(s, "app platform."))
	if r.on != nil {
		r.on(w, e)
	}
}

func (r *rig) pass() string {
	r.t.Helper()
	r.l.Deliver(r)
	s := strings.Join(r.log, "; ")
	r.log = nil
	return s
}

func (r *rig) expect(want string) {
	r.t.Helper()
	if got := r.pass(); got != want {
		r.t.Errorf("pass:\n got %s\nwant %s", got, want)
	}
}

func TestDeliveryOrder(t *testing.T) {
	r := newRig(t, nil)
	a, b := r.window("a"), r.window("b")
	r.l.Enqueue(a, platform.ConfigureEvent{Metrics: metrics})
	r.l.Enqueue(nil, platform.SettingsEvent{})
	r.l.Enqueue(b, platform.ConfigureEvent{Metrics: metrics})
	r.l.Post(func() { r.log = append(r.log, "posted") })
	r.l.Enqueue(a, platform.FocusEvent{Focused: true})
	r.l.Wake()
	r.l.Wake()
	if r.notifed != 2 {
		t.Errorf("Wake notified %d times, want once per call", r.notifed)
	}
	if !r.l.Ready() {
		t.Fatalf("not ready with queued events")
	}
	// Wake first (coalesced), then FIFO, then frames in creation order:
	// the ConfigureEvents forced them.
	r.expect("WakeEvent; a configure 10x10; SettingsEvent; b configure 10x10; posted; a platform.FocusEvent; a frame 0s; b frame 0s")
	if r.l.Ready() {
		t.Errorf("ready after a full pass")
	}
	if !a.NeedsFull() {
		t.Errorf("a ConfigureEvent does not force a full Present")
	}
}

func TestWorkQueuedDuringPassWaits(t *testing.T) {
	r := newRig(t, nil)
	a := r.window("a")
	r.l.Enqueue(a, platform.ConfigureEvent{Metrics: metrics})
	r.on = func(w platform.Window, e platform.Event) {
		if _, ok := e.(platform.ConfigureEvent); ok {
			r.l.Enqueue(a, platform.CloseRequestedEvent{})
			r.l.Wake()
		}
	}
	r.expect("a configure 10x10; a frame 0s")
	r.on = nil
	r.expect("WakeEvent; a platform.CloseRequestedEvent")
}

func TestReconfigureCoalesces(t *testing.T) {
	r := newRig(t, nil)
	a := r.window("a")
	r.l.Reconfigure(a, metrics)
	r.l.Enqueue(a, platform.FocusEvent{})
	big := platform.Metrics{Size: platform.Size{W: 20, H: 30}, Scale: 2}
	r.l.Reconfigure(a, big)
	// One ConfigureEvent, at the position of the first, with the latest
	// metrics.
	r.expect("a configure 20x30; a platform.FocusEvent; a frame 0s")
	// Back and forth before delivery: nothing changed, nothing delivered.
	r.l.Reconfigure(a, metrics)
	r.l.Reconfigure(a, big)
	r.expect("")
	if a.FramePending() {
		t.Errorf("an unchanged coalesced configure forced a frame")
	}
}

func TestUpdateStateCoalesces(t *testing.T) {
	r := newRig(t, nil)
	a := r.window("a")
	r.l.Enqueue(a, platform.ConfigureEvent{Metrics: metrics})
	r.expect("a configure 10x10; a frame 0s")
	maxed := platform.WindowState{Maximized: true}
	moved := platform.WindowState{Maximized: true, HasPosition: true, Position: image.Pt(3, 4)}
	r.l.UpdateState(a, maxed)
	r.l.Enqueue(a, platform.FocusEvent{})
	r.l.UpdateState(a, moved)
	if got := r.l.PendingState(a); got != moved {
		t.Errorf("PendingState = %v, want %v", got, moved)
	}
	// One WindowStateEvent, at the position of the first, with the latest
	// state; no frame is forced.
	r.expect("a state {maximized at 3,4}; a platform.FocusEvent")
	if a.State() != moved {
		t.Errorf("State() = %v after delivery, want %v", a.State(), moved)
	}
	// Back and forth before delivery: nothing delivered.
	r.l.UpdateState(a, platform.WindowState{})
	r.l.UpdateState(a, moved)
	r.expect("")
	// Equal to the delivered state: nothing queued.
	r.l.UpdateState(a, moved)
	if r.l.Ready() {
		t.Errorf("an unchanged state was queued")
	}
	// A direct WindowStateEvent also updates State.
	r.l.Enqueue(a, platform.WindowStateEvent{})
	r.expect("a state {}")
	if a.State() != (platform.WindowState{}) {
		t.Errorf("State() = %v after a direct event", a.State())
	}
	// Closed windows queue nothing.
	r.l.Remove(a)
	r.l.UpdateState(a, maxed)
	r.expect("")
}

// The state goes before the size it comes with even when a ConfigureEvent
// of the window was queued before the state changed (a resize, then a
// maximize in the same pass): the coalesced configure carries the
// maximized size, so the state saying maximized is delivered first, at
// the configure's position. Core records the size outside maximized from
// a ConfigureEvent delivered while the state is normal; the maximized
// size must not be taken for it.
func TestStateGoesBeforeCoalescedConfigure(t *testing.T) {
	r := newRig(t, nil)
	a := r.window("a")
	r.l.Reconfigure(a, metrics)
	r.expect("a configure 10x10; a frame 0s")
	normal := platform.Metrics{Size: platform.Size{W: 20, H: 20}, Scale: 1}
	big := platform.Metrics{Size: platform.Size{W: 100, H: 80}, Scale: 1}
	maxed := platform.WindowState{Maximized: true}

	r.l.Reconfigure(a, normal) // a resize: the state did not change
	r.l.Enqueue(a, platform.FocusEvent{})
	r.l.UpdateState(a, maxed) // maximizing: the state, then its size
	r.l.Reconfigure(a, big)
	r.expect("a state {maximized}; a configure 100x80; a platform.FocusEvent; a frame 0s")
	if r.l.Ready() {
		t.Error("the state delivered with the configure is delivered again")
	}

	// The same when the OS answers inside the handler (Win32's ShowWindow
	// sends WM_SIZE synchronously) while the configure waits in the pass.
	r.clock += 10 * time.Millisecond
	r.l.Enqueue(a, platform.FocusEvent{Focused: true})
	r.l.Reconfigure(a, normal)
	r.on = func(w platform.Window, e platform.Event) {
		if _, ok := e.(platform.FocusEvent); ok {
			r.l.UpdateState(a, platform.WindowState{})
			r.l.Reconfigure(a, metrics)
		}
	}
	r.expect("a platform.FocusEvent; a state {}; a configure 10x10; a frame 10ms")
	r.on = nil
	r.expect("")

	// Nothing precedes a window's first ConfigureEvent, not even a state
	// queued with it.
	b := r.window("b")
	r.l.Reconfigure(b, metrics)
	r.l.UpdateState(b, maxed)
	r.expect("b configure 10x10; b state {maximized}; b frame 10ms")
}

func TestFramePacing(t *testing.T) {
	r := newRig(t, nil)
	a := r.window("a")
	r.l.Enqueue(a, platform.ConfigureEvent{Metrics: metrics})
	r.expect("a configure 10x10; a frame 0s")

	// Requested within the interval: paced by the timer.
	r.clock = 3 * time.Millisecond
	a.RequestFrame()
	a.RequestFrame()
	if r.l.Ready() {
		t.Errorf("a request within the interval is due at once")
	}
	if d, ok := r.l.Pace(); !ok || d != 10*time.Millisecond {
		t.Errorf("Pace = %v, %v; want 10ms", d, ok)
	}
	r.expect("")
	r.clock = 10 * time.Millisecond
	r.expect("a frame 10ms")

	// Not drawn recently: due on the next pass.
	r.clock = 100 * time.Millisecond
	a.RequestFrame()
	r.expect("a frame 100ms")

	// Idle: no deadline, not ready.
	if _, ok := r.l.Pace(); ok || r.l.Ready() {
		t.Errorf("idle loop has a deadline or is ready")
	}

	// Hidden windows keep their request until shown again.
	a.RequestFrame()
	a.SetHidden(true)
	r.clock = 200 * time.Millisecond
	if _, ok := r.l.Pace(); ok || r.l.Ready() {
		t.Errorf("a hidden window is paced")
	}
	a.SetHidden(false)
	r.expect("a frame 200ms")
}

func TestEmptyWindowGetsNoFrames(t *testing.T) {
	r := newRig(t, nil)
	a := r.window("a")
	r.l.Enqueue(a, platform.ConfigureEvent{Metrics: platform.Metrics{Scale: 1}})
	r.expect("a configure 0x0")
	a.RequestFrame()
	if _, ok := r.l.Pace(); ok || r.l.Ready() {
		t.Errorf("an empty window is paced")
	}
	r.l.Enqueue(a, platform.ConfigureEvent{Metrics: metrics})
	r.expect("a configure 10x10; a frame 0s")
}

func TestVsyncGate(t *testing.T) {
	var paced []string
	hook := true
	r := newRig(t, func(w *win, now time.Duration) bool {
		paced = append(paced, w.name)
		if hook {
			w.VsyncRequested()
		}
		return hook
	})
	a := r.window("a")
	r.l.Enqueue(a, platform.ConfigureEvent{Metrics: metrics})
	r.expect("a configure 10x10; a frame 0s")

	// Not due: the hook arranges a display signal, no timer.
	a.RequestFrame()
	if d, ok := r.l.Pace(); ok {
		t.Errorf("Pace returned a deadline %v although the hook arranged a signal", d)
	}
	if len(paced) != 1 || !a.VsyncPending() {
		t.Fatalf("hook calls %v, pending %v", paced, a.VsyncPending())
	}
	// Even after the interval, a pending signal holds the frame back.
	r.clock = time.Second
	if r.l.Ready() {
		t.Errorf("a frame is due while the display signal is outstanding")
	}
	r.l.Pace()
	if len(paced) != 1 {
		t.Errorf("the hook was offered a frame that already waits for a signal")
	}
	a.VsyncDone()
	r.expect("a frame 1s")

	// A signal that arrived since the last frame makes the next request
	// due at once, even within the interval.
	a.VsyncRequested()
	a.VsyncDone()
	a.RequestFrame()
	r.expect("a frame 1s")

	// Without a signal, the hook declines: timer pacing.
	hook = false
	a.RequestFrame()
	if d, ok := r.l.Pace(); !ok || d != time.Second+10*time.Millisecond {
		t.Errorf("Pace = %v, %v; want the interval deadline", d, ok)
	}
}

// The Refresh hook is asked for each window's frame when it is delivered,
// and not for a window closed by then; without it the interval is unknown.
func TestRefresh(t *testing.T) {
	r := newRig(t, nil)
	var asked []string
	var got []time.Duration
	refresh := map[string]time.Duration{"a": 7 * time.Millisecond}
	r.l.opts.Refresh = func(w *win) time.Duration {
		asked = append(asked, w.name)
		return refresh[w.name]
	}
	a, b, c := r.window("a"), r.window("b"), r.window("c")
	r.on = func(w platform.Window, e platform.Event) {
		if f, ok := e.(platform.FrameEvent); ok {
			got = append(got, f.Refresh)
			if w == platform.Window(a) {
				refresh["b"] = 4 * time.Millisecond
				r.l.Remove(c)
			}
		}
	}
	for _, w := range []*win{a, b, c} {
		r.l.Enqueue(w, platform.ConfigureEvent{Metrics: metrics})
	}
	r.expect("a configure 10x10; b configure 10x10; c configure 10x10; a frame 0s; b frame 0s")
	if want := []time.Duration{7 * time.Millisecond, 4 * time.Millisecond}; !slices.Equal(got, want) {
		t.Errorf("Refresh = %v, want %v", got, want)
	}
	if want := []string{"a", "b"}; !slices.Equal(asked, want) {
		t.Errorf("the hook was asked for %v, want %v", asked, want)
	}
	r.l.opts.Refresh, got = nil, nil
	a.RequestFrame()
	r.clock += time.Second
	r.expect("a frame 1s")
	if len(got) != 1 || got[0] != 0 {
		t.Errorf("Refresh = %v without a hook, want 0", got)
	}
	// Without PaceAtRefresh, the Refresh reported does not pace.
	r.l.opts.Refresh = func(*win) time.Duration { return 4 * time.Millisecond }
	a.RequestFrame()
	r.clock += time.Second
	r.expect("a frame 2s")
	a.RequestFrame()
	if d, ok := r.l.Pace(); !ok || d != 2*time.Second+10*time.Millisecond {
		t.Errorf("Pace = %v, %v; want the Interval deadline", d, ok)
	}
}

// With PaceAtRefresh, a window is paced at the Refresh of its last frame,
// each window at its own, and at Interval while it is unknown.
// TestPaceKeepsTheGrid checks that a frame woken late does not push the
// next one back: the interval counts from the deadline.
func TestPaceKeepsTheGrid(t *testing.T) {
	r := newRig(t, nil)
	r.l.opts.Refresh = func(*win) time.Duration { return 4 * time.Millisecond }
	r.l.opts.PaceAtRefresh = true
	a := r.window("a")
	r.l.Enqueue(a, platform.ConfigureEvent{Metrics: metrics})
	r.expect("a configure 10x10; a frame 0s")
	deadline := func(want time.Duration) {
		t.Helper()
		if d, ok := r.l.Pace(); !ok || d != want {
			t.Errorf("Pace = %v, %v; want %v", d, ok, want)
		}
	}
	a.RequestFrame()
	deadline(4 * time.Millisecond)
	r.clock = 4500 * time.Microsecond // the timer woke 0.5ms late
	r.expect("a frame 4.5ms")
	a.RequestFrame()
	deadline(8 * time.Millisecond) // not 8.5ms
	r.clock = 8500 * time.Microsecond
	r.expect("a frame 8.5ms")
	a.RequestFrame()
	deadline(12 * time.Millisecond)

	// Idle for long: the next frame is due at once and the count starts
	// again from it.
	r.clock = 50 * time.Millisecond
	r.expect("a frame 50ms")
	a.RequestFrame()
	deadline(54 * time.Millisecond)
}

func TestPaceAtRefresh(t *testing.T) {
	r := newRig(t, nil)
	refresh := map[string]time.Duration{"a": 4 * time.Millisecond, "b": 25 * time.Millisecond}
	r.l.opts.Refresh = func(w *win) time.Duration { return refresh[w.name] }
	r.l.opts.PaceAtRefresh = true
	a, b := r.window("a"), r.window("b")
	r.l.Enqueue(a, platform.ConfigureEvent{Metrics: metrics})
	r.l.Enqueue(b, platform.ConfigureEvent{Metrics: metrics})
	r.expect("a configure 10x10; b configure 10x10; a frame 0s; b frame 0s")

	deadline := func(want time.Duration) {
		t.Helper()
		if d, ok := r.l.Pace(); !ok || d != want {
			t.Errorf("Pace = %v, %v; want %v", d, ok, want)
		}
	}
	// a faster than Interval, b slower.
	a.RequestFrame()
	b.RequestFrame()
	deadline(4 * time.Millisecond)
	r.clock = 4 * time.Millisecond
	r.expect("a frame 4ms")
	deadline(25 * time.Millisecond) // b's, not 10ms
	r.clock = 10 * time.Millisecond
	if got := r.pass(); got != "" {
		t.Errorf("b is due at Interval, not at its refresh: %q", got)
	}
	r.clock = 25 * time.Millisecond
	r.expect("b frame 25ms")

	// The rate changes (another output): the next interval is the one
	// the last frame reported.
	refresh["a"] = 0
	a.RequestFrame()
	r.clock = 29 * time.Millisecond
	r.expect("a frame 29ms") // still due at 4ms; reports unknown
	a.RequestFrame()
	deadline(39 * time.Millisecond) // Interval
	r.clock = 38 * time.Millisecond
	if r.l.Ready() {
		t.Errorf("due before Interval with the rate unknown")
	}
	r.clock = 39 * time.Millisecond
	r.expect("a frame 39ms")
}

func TestRemoveDropsEvents(t *testing.T) {
	r := newRig(t, nil)
	a, b := r.window("a"), r.window("b")
	r.l.Enqueue(a, platform.ConfigureEvent{Metrics: metrics})
	r.l.Enqueue(b, platform.ConfigureEvent{Metrics: metrics})
	r.expect("a configure 10x10; b configure 10x10; a frame 0s; b frame 0s")

	r.l.Enqueue(a, platform.FocusEvent{})
	r.l.Enqueue(b, platform.FocusEvent{})
	r.l.Reconfigure(a, platform.Metrics{Size: platform.Size{W: 1, H: 1}, Scale: 1})
	r.l.Remove(a)
	a.RequestFrame()
	r.l.Enqueue(a, platform.FocusEvent{}) // dropped
	r.expect("b platform.FocusEvent")
	if !a.Closed() || len(r.l.Windows()) != 1 || a.FramePending() {
		t.Errorf("after Remove: closed %v, windows %d, frame pending %v", a.Closed(), len(r.l.Windows()), a.FramePending())
	}

	// Closing a window inside the pass skips its later events and frames.
	r.l.Enqueue(b, platform.CloseRequestedEvent{})
	r.l.Enqueue(b, platform.FocusEvent{})
	b.RequestFrame()
	r.on = func(w platform.Window, e platform.Event) {
		if _, ok := e.(platform.CloseRequestedEvent); ok {
			r.l.Remove(b)
		}
	}
	r.expect("b platform.CloseRequestedEvent")
}

func TestQueuePointer(t *testing.T) {
	r := newRig(t, nil)
	a, b := r.window("a"), r.window("b")
	move := func(x float32) platform.PointerEvent {
		return platform.PointerEvent{Action: platform.PointerMove, Pos: platform.Point{X: x}}
	}
	r.l.QueuePointer(a, move(1))
	r.l.QueuePointer(a, move(2)) // replaces 1
	r.l.QueuePointer(b, move(3)) // another window: appended
	r.l.QueuePointer(b, move(4)) // replaces 3
	r.l.Post(func() {})
	r.l.QueuePointer(b, move(5)) // after a callback: appended
	held := move(6)
	held.Buttons = platform.ButtonPrimary.Mask()
	r.l.QueuePointer(b, held) // other buttons: appended
	shift := move(7)
	shift.Buttons, shift.Mods = held.Buttons, platform.ModShift
	r.l.QueuePointer(b, shift) // other modifiers: appended
	up := func(x float32) platform.PointerEvent {
		return platform.PointerEvent{Action: platform.PointerUp, Pos: platform.Point{X: x}}
	}
	r.l.QueuePointer(b, up(8))
	r.l.QueuePointer(b, up(9))    // not a move: appended
	r.l.QueuePointer(b, move(10)) // after a release: appended
	var got []float32
	r.on = func(_ platform.Window, e platform.Event) {
		if p, ok := e.(platform.PointerEvent); ok {
			got = append(got, p.Pos.X)
		}
	}
	r.pass()
	if want := "[2 4 5 6 7 8 9 10]"; fmt.Sprint(got) != want {
		t.Errorf("queued pointer events = %v, want %s", got, want)
	}

	// Two fingers that move together: each keeps its last move, and a press ends
	// what the later ones may replace.
	got = nil
	for _, e := range []struct {
		id platform.PointerID
		a  platform.PointerAction
		x  float32
	}{{1, platform.PointerMove, 11}, {2, platform.PointerMove, 21}, {1, platform.PointerMove, 12}, {2, platform.PointerMove, 22},
		{3, platform.PointerDown, 31}, {1, platform.PointerMove, 13}, {2, platform.PointerMove, 23}, {1, platform.PointerMove, 14}} {
		r.l.QueuePointer(b, platform.PointerEvent{Action: e.a, Kind: platform.PointerTouch, ID: e.id, Pos: platform.Point{X: e.x}})
	}
	r.pass()
	if want := "[12 22 31 14 23]"; fmt.Sprint(got) != want {
		t.Errorf("the events of the fingers = %v, want %s", got, want)
	}
}

// TestQueuePointerMotion: joining moves loses none of a locked mouse's
// distance.
func TestQueuePointerMotion(t *testing.T) {
	r := newRig(t, nil)
	a := r.window("a")
	for _, m := range []platform.Point{{X: 1, Y: 2}, {X: 3, Y: -5}, {X: -0.5}} {
		r.l.QueuePointer(a, platform.PointerEvent{Action: platform.PointerMove, Motion: m})
	}
	var got []platform.Point
	r.on = func(_ platform.Window, e platform.Event) {
		if p, ok := e.(platform.PointerEvent); ok {
			got = append(got, p.Motion)
		}
	}
	r.pass()
	if want := "[{3.5 -3}]"; fmt.Sprint(got) != want {
		t.Errorf("the motion of three moves = %v, want %s", got, want)
	}
}

func TestQueueDrag(t *testing.T) {
	r := newRig(t, nil)
	a, b := r.window("a"), r.window("b")
	drag := func(act platform.DragAction, x float32) platform.DragEvent {
		return platform.DragEvent{Action: act, Pos: platform.Point{X: x}, Types: []string{platform.MIMEText}, Allowed: platform.DropCopy}
	}
	r.l.QueueDrag(a, drag(platform.DragEnter, 1))
	r.l.QueueDrag(a, drag(platform.DragOver, 2)) // after an enter: appended
	r.l.QueueDrag(a, drag(platform.DragOver, 3)) // replaces 2
	r.l.QueueDrag(b, drag(platform.DragOver, 4)) // another window: appended
	shift := drag(platform.DragOver, 5)
	shift.Mods = platform.ModShift
	r.l.QueueDrag(b, shift) // other modifiers: appended
	more := drag(platform.DragOver, 6)
	more.Mods, more.Allowed = platform.ModShift, platform.DropAll
	r.l.QueueDrag(b, more) // other effects: appended
	r.l.Post(func() {})
	r.l.QueueDrag(b, drag(platform.DragOver, 7)) // after a callback: appended
	r.l.QueueDrag(b, drag(platform.DragLeave, 8))
	r.l.QueueDrag(b, drag(platform.DragOver, 9)) // after a leave: appended
	r.l.QueuePointer(b, platform.PointerEvent{Action: platform.PointerMove})
	r.l.QueueDrag(b, drag(platform.DragOver, 10)) // after a pointer event: appended
	var got []string
	r.on = func(_ platform.Window, e platform.Event) {
		if d, ok := e.(platform.DragEvent); ok {
			got = append(got, fmt.Sprintf("%v%g", d.Action, d.Pos.X))
		}
	}
	r.pass()
	if want := "[enter1 over3 over4 over5 over6 over7 leave8 over9 over10]"; fmt.Sprint(got) != want {
		t.Errorf("queued drag events = %v, want %s", got, want)
	}
}

func TestExtractPointer(t *testing.T) {
	r := newRig(t, nil)
	a, b := r.window("a"), r.window("b")
	r.l.Enqueue(a, platform.FocusEvent{Focused: true})
	r.l.Enqueue(a, platform.PointerEvent{Action: platform.PointerMove})
	r.l.Enqueue(b, platform.PointerEvent{Action: platform.PointerUp})
	r.l.Enqueue(a, platform.PointerEvent{Action: platform.PointerUp, Kind: platform.PointerTouch, ID: 1})
	r.l.Post(func() {})
	r.l.Enqueue(a, platform.PointerEvent{Action: platform.PointerUp})
	got := r.l.ExtractPointer(a, platform.PointerMouse, 0)
	if len(got) != 2 || got[0].(platform.PointerEvent).Action != platform.PointerMove || got[1].(platform.PointerEvent).Action != platform.PointerUp {
		t.Errorf("ExtractPointer = %v", got)
	}
	var left []string
	r.on = func(w platform.Window, e platform.Event) { left = append(left, fmt.Sprintf("%s:%T", w.(*win).name, e)) }
	r.pass()
	if want := "[a:platform.FocusEvent b:platform.PointerEvent a:platform.PointerEvent]"; fmt.Sprint(left) != want {
		t.Errorf("left in the queue = %v, want %s", left, want)
	}
}

func TestQuitStopsThePass(t *testing.T) {
	r := newRig(t, nil)
	a := r.window("a")
	r.l.Enqueue(a, platform.ConfigureEvent{Metrics: metrics})
	r.l.Enqueue(a, platform.FocusEvent{})
	r.on = func(w platform.Window, e platform.Event) {
		if _, ok := e.(platform.ConfigureEvent); ok {
			r.l.Quit()
		}
	}
	r.expect("a configure 10x10")
	if !r.l.Ready() || !r.l.Quitting() {
		t.Errorf("Quit: ready %v, quitting %v", r.l.Ready(), r.l.Quitting())
	}
	r.l.Wake()
	r.expect("") // nothing after Quit, not even a WakeEvent
}

func TestDeliverIsNotReentrant(t *testing.T) {
	r := newRig(t, nil)
	a := r.window("a")
	r.l.Enqueue(a, platform.ConfigureEvent{Metrics: metrics})
	nested := -1
	r.on = func(w platform.Window, e platform.Event) {
		if _, ok := e.(platform.ConfigureEvent); ok {
			// A Win32 WndProc running inside SetWindowPos would do this.
			r.l.Enqueue(a, platform.FocusEvent{})
			nested = r.l.Deliver(r)
		}
	}
	r.expect("a configure 10x10; a frame 0s")
	if nested != 0 {
		t.Errorf("nested Deliver delivered %d events", nested)
	}
	r.on = nil
	r.expect("a platform.FocusEvent")
}

func TestLockIsReleasedAroundHandler(t *testing.T) {
	var mu sync.Mutex
	clock := time.Duration(0)
	l := New(Options[*win]{
		Now:    func() time.Duration { return clock }, // reads under mu
		Notify: func() {},
		Lock:   &mu,
	})
	a := &win{name: "a"}
	mu.Lock()
	l.Add(a)
	l.Enqueue(a, platform.ConfigureEvent{Metrics: metrics})
	l.Post(func() {
		if !mu.TryLock() {
			t.Errorf("the lock is held while a posted callback runs")
			return
		}
		mu.Unlock()
	})
	mu.Unlock()
	n := l.Deliver(platform.HandlerFunc(func(platform.Window, platform.Event) {
		if !mu.TryLock() {
			t.Errorf("the lock is held while the handler runs")
			return
		}
		mu.Unlock()
	}))
	if n != 3 {
		t.Errorf("Deliver = %d, want 3 (configure, callback, frame)", n)
	}
}

func TestRequestFull(t *testing.T) {
	r := newRig(t, nil)
	a := r.window("a")
	r.l.Enqueue(a, platform.ConfigureEvent{Metrics: platform.Metrics{Scale: 1}})
	r.expect("a configure 0x0")
	a.ClearNeedsFull()
	if a.NeedsFull() {
		t.Fatal("NeedsFull after ClearNeedsFull")
	}
	a.RequestFull()
	if !a.NeedsFull() {
		t.Error("RequestFull did not make the next Present full")
	}
}
