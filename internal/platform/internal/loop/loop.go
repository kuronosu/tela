// Package loop is the OS-independent half of a platform backend's event
// loop: the part of the platform contract (see package platform, "Loop
// contract" and "Frames and pacing") that does not depend on how the OS
// reports events. Every backend (wayland, x11, win32, headless and remote,
// and later cocoa) owns one Loop and keeps only its OS-specific I/O.
//
// # What the Loop owns
//
//   - The FIFO queue of window events, app events (nil window) and deferred
//     callbacks (asynchronous clipboard and desktop service replies), plus
//     coalesced ConfigureEvents and WindowStateEvents whose metrics and
//     state are taken when they are delivered, and coalesced motion
//     (QueuePointer for PointerMove, QueueDrag for DragOver). A window's queued state
//     goes before its coalesced ConfigureEvent, even when the state was
//     queued after it: the state goes before the size it comes with.
//   - Wake and Quit: atomic flags plus the backend's Notify hook that
//     unblocks the OS wait. Many Wake calls yield one WakeEvent per pass.
//   - Per-window state ([WindowState], embedded in the backend's window):
//     the metrics of the latest delivered ConfigureEvent, the state of the
//     latest delivered WindowStateEvent, closed, frame
//     requests, the last frame time, "the next Present is full", and an
//     optional display signal (vsync) gate.
//   - The delivery pass ([Loop.Deliver]): a WakeEvent, the queued items in
//     order with Quit checks between them, then one FrameEvent per window
//     whose frame is due. A ConfigureEvent updates the window's metrics
//     before the handler sees it and forces a frame. The pass is never
//     re-entered: a Deliver called from inside the handler (a Win32 WndProc
//     running during SetWindowPos) returns without delivering, and what it
//     queued waits for the next pass.
//   - Pacing: which windows get a FrameEvent now ([Loop.Ready]) and, for
//     requested frames that are not due yet, either a display signal the
//     backend arranges (its Pace hook) or a timer deadline ([Loop.Pace]).
//
// # Frame-due rule
//
// A window's frame is due when the window is visible (delivered metrics with
// a non-empty physical size, not closed, not hidden) and either a
// ConfigureEvent was delivered since its last FrameEvent (forced), or a
// frame was requested, no display signal is outstanding, and one of these
// holds: a display signal arrived since the last FrameEvent; the window never
// had a FrameEvent; the last one is at least one interval old ("has not drawn
// recently": deliver on the next pass). The interval is Options.Interval,
// or with Options.PaceAtRefresh the Refresh of the window's last FrameEvent
// when it was known.
//
// Backends without display signals (X11 core protocol, headless) get plain
// interval pacing from this rule. Wayland uses wl_surface.frame callbacks as
// the display signal: Present and its Pace hook call
// [WindowState.VsyncRequested] when they request a callback, and the done
// event calls [WindowState.VsyncDone]. A requested frame that is not due and
// whose Pace hook arranges no signal (Wayland before the first buffer, or
// while a configure waits for its buffer; every request on X11 and headless)
// becomes due at lastFrame + interval, the deadline Pace returns for the
// backend's poll timeout or timer. Nothing is armed while no frame is
// requested, so an idle loop never wakes up (0% CPU).
//
// # How Win32 and Cocoa plug in
//
// Win32: WndProc translates messages into Enqueue, QueuePointer and Reconfigure
// calls; Notify posts a private message to a message-only window; the
// GetMessageW loop (and WndProc itself inside modal move/resize loops)
// calls Deliver after dispatching, then Pace, whose hook starts a
// DwmFlush-paced post that ends in VsyncDone (the hook always arranges
// it, so no timer is armed). WM_SIZE becomes Reconfigure followed by a synchronous Deliver,
// which delivers the ConfigureEvent and its forced FrameEvent before
// DefWindowProc continues; if WM_SIZE arrives while the handler runs, the
// re-entrancy guard defers it to the next pass.
//
// Cocoa: the run loop source that Notify signals calls Deliver; the Pace
// hook starts the display link and calls VsyncRequested, and each link tick
// calls VsyncDone and signals the source. When Pace reports no outstanding
// request the link is stopped.
//
// # Threading
//
// Wake, Quit and Quitting are safe from any goroutine. Everything else runs
// on the UI thread. Backends whose state is also touched by other goroutines
// (headless, whose injection API is goroutine-safe) set Options.Lock: every
// method other than Wake, Quit, Quitting and Deliver must then be called
// with it held, and Deliver takes it itself and never holds it while the
// handler or a queued callback runs. The Now, Pace and Refresh hooks run
// with the lock held.
package loop

import (
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kuronosu/tela/internal/platform"
)

// Window is the constraint on a backend's window type: a comparable pointer
// that implements platform.Window and embeds a [WindowState] (which provides
// LoopState, Metrics and RequestFrame).
type Window interface {
	comparable
	platform.Window
	LoopState() *WindowState
}

// Options configures a Loop. Now and Notify are required.
type Options[W Window] struct {
	// Now is the backend clock, the time base of FrameEvent.Time.
	Now func() time.Duration
	// Notify unblocks the backend's OS wait (an eventfd write, a channel
	// send, PostMessageW, CFRunLoopSourceSignal). It is called by Wake and
	// Quit from any goroutine, must not block, and may coalesce.
	Notify func()
	// Interval is the refresh interval of timer pacing and of the "has not
	// drawn recently" rule. Zero means 1/60 s.
	Interval time.Duration
	// Pace, if set, is offered every requested frame that is not due yet
	// (visible, not forced, no display signal outstanding). It returns true
	// if it arranged a display signal for it (and called VsyncRequested), so
	// no timer is needed; false falls back to the timer deadline.
	Pace func(w W, now time.Duration) bool
	// Refresh, if set, returns FrameEvent.Refresh for w: the refresh
	// interval of the output the window is on, or 0 when unknown. It is
	// called right before each FrameEvent.
	Refresh func(w W) time.Duration
	// PaceAtRefresh makes the timer pacing of a window follow its output:
	// its interval is the Refresh of its latest FrameEvent, or Interval
	// while that is 0 (unknown, or no frame yet). A window that moves to
	// another output is paced at the new rate from the frame after the
	// first one that reports it. X11, whose timer is its only pacing, sets
	// it; headless, whose Refresh only describes, does not.
	PaceAtRefresh bool
	// Lock, if set, guards the loop state together with the backend's own;
	// see the package documentation.
	Lock sync.Locker
}

// item is a queued unit of work: a window event (w non-zero), an app event
// (w zero), a deferred callback (fn non-nil), a coalesced ConfigureEvent
// (configure; the metrics are in the window's state) or a coalesced
// WindowStateEvent (restate; the state is in the window's state).
type item[W Window] struct {
	w         W
	ev        platform.Event
	fn        func()
	configure bool
	restate   bool
	extracted bool // taken by Extract while its pass runs: skipped
}

// Loop is the shared event delivery and frame pacing state of one backend.
// Create it with New.
type Loop[W Window] struct {
	opts Options[W]

	wake atomic.Bool // a WakeEvent is owed
	quit atomic.Bool

	windows    []W // open windows in creation order
	queue      []item[W]
	delivering bool // a Deliver pass is running (re-entrancy guard)
	// inflight are the items of the running pass not delivered yet
	// (Extract reaches them too).
	inflight []item[W]
}

// DefaultInterval is the Interval used when Options.Interval is zero.
const DefaultInterval = time.Second / 60

// New returns a Loop. It panics if Now or Notify is nil.
func New[W Window](opts Options[W]) *Loop[W] {
	if opts.Now == nil || opts.Notify == nil {
		panic("loop: Options.Now and Options.Notify are required")
	}
	if opts.Interval <= 0 {
		opts.Interval = DefaultInterval
	}
	return &Loop[W]{opts: opts}
}

func (l *Loop[W]) lock() {
	if l.opts.Lock != nil {
		l.opts.Lock.Lock()
	}
}

func (l *Loop[W]) unlock() {
	if l.opts.Lock != nil {
		l.opts.Lock.Unlock()
	}
}

// Interval returns the pacing interval.
func (l *Loop[W]) Interval() time.Duration { return l.opts.Interval }

// interval returns the pacing interval of the window whose state is s.
func (l *Loop[W]) interval(s *WindowState) time.Duration {
	if s.pace > 0 {
		return s.pace
	}
	return l.opts.Interval
}

// --- any goroutine ---

// Wake makes the next pass deliver a WakeEvent and unblocks the OS wait.
// Safe from any goroutine; coalesces.
func (l *Loop[W]) Wake() {
	l.wake.Store(true)
	l.opts.Notify()
}

// Quit makes Deliver stop at the next handler boundary and Ready report
// true, and unblocks the OS wait. Safe from any goroutine; idempotent.
func (l *Loop[W]) Quit() {
	l.quit.Store(true)
	l.opts.Notify()
}

// Quitting reports whether Quit was called. Safe from any goroutine.
func (l *Loop[W]) Quitting() bool { return l.quit.Load() }

// --- windows ---

// Add registers a new window; FrameEvents are chosen in creation order.
func (l *Loop[W]) Add(w W) {
	l.windows = append(l.windows, w)
}

// Remove closes w for the loop: it is marked closed (its WindowState
// methods become no-ops and it is never delivered to again), it leaves the
// window list, and its queued events are dropped. Removing a window twice
// is harmless.
func (l *Loop[W]) Remove(w W) {
	s := w.LoopState()
	s.closed = true
	s.requested, s.forced = false, false
	l.windows = slices.DeleteFunc(l.windows, func(x W) bool { return x == w })
	l.queue = slices.DeleteFunc(l.queue, func(it item[W]) bool { return it.w == w })
}

// Windows returns the open windows in creation order. The slice is owned by
// the Loop: do not modify it, and do not keep it across Add or Remove.
func (l *Loop[W]) Windows() []W { return l.windows }

// --- queue ---

// Enqueue queues e for w, or an app-scoped event when w is the zero W (nil).
// Events for a closed window are dropped. Enqueue does not call Notify:
// the UI thread queues from its own I/O handling, and other goroutines
// notify themselves.
func (l *Loop[W]) Enqueue(w W, e platform.Event) {
	var zero W
	if w != zero && w.LoopState().closed {
		return
	}
	l.queue = append(l.queue, item[W]{w: w, ev: e})
}

// QueuePointer queues e for w like Enqueue, coalescing consecutive motion:
// a PointerMove that follows a queued PointerMove of the same pointer and
// window, with the same buttons and modifiers and with nothing but moves
// between, replaces it in place, with the Motion of both.
func (l *Loop[W]) QueuePointer(w W, e platform.PointerEvent) {
	// Fingers that move together take turns.
	for i := len(l.queue) - 1; i >= 0 && e.Action == platform.PointerMove; i-- {
		last := &l.queue[i]
		prev, ok := last.ev.(platform.PointerEvent)
		if !ok || last.w != w || last.fn != nil || last.configure || prev.Action != platform.PointerMove {
			break
		}
		if prev.Kind == e.Kind && prev.ID == e.ID {
			if prev.Buttons != e.Buttons || prev.Mods != e.Mods {
				break
			}
			e.Motion.X += prev.Motion.X
			e.Motion.Y += prev.Motion.Y
			last.ev = e
			return
		}
	}
	l.Enqueue(w, e)
}

// QueueDrag queues e for w like Enqueue, coalescing drag motion as
// QueuePointer does: a DragOver that directly follows a queued DragOver of
// the same window with the same modifiers and allowed effects replaces it
// in place (the app answers the latest position; Win32's synchronous
// answers are delivered at once and never wait here). Any other drag
// event (enter, leave, drop) is queued as is, so a session's order is
// kept.
func (l *Loop[W]) QueueDrag(w W, e platform.DragEvent) {
	if n := len(l.queue); n > 0 && e.Action == platform.DragOver {
		last := &l.queue[n-1]
		if prev, ok := last.ev.(platform.DragEvent); ok && last.w == w && last.fn == nil && !last.configure && !last.restate &&
			prev.Action == platform.DragOver && prev.Mods == e.Mods && prev.Allowed == e.Allowed {
			last.ev = e
			return
		}
	}
	l.Enqueue(w, e)
}

// Reconfigure queues a coalesced ConfigureEvent for w with metrics m. Until
// it is delivered, later calls only update m, so a burst of OS resizes
// becomes one ConfigureEvent with the latest metrics, delivered at the
// position of the first. It is dropped if m equals the metrics already
// delivered.
func (l *Loop[W]) Reconfigure(w W, m platform.Metrics) {
	s := w.LoopState()
	if s.closed {
		return
	}
	s.configure = m
	if s.configureQueued {
		return
	}
	s.configureQueued = true
	l.queue = append(l.queue, item[W]{w: w, configure: true})
}

// UpdateState queues a coalesced WindowStateEvent for w with state st,
// like Reconfigure: until it is delivered, later calls only update st, so
// a burst of OS notifications (a window being dragged) becomes one event
// with the latest state at the position of the first; it is dropped if st
// equals the state already delivered. The backend must have queued the
// window's first ConfigureEvent before (platform contract). After the
// first, a coalesced ConfigureEvent queued before this state is delivered
// after it (Deliver), so its metrics never precede the state they come
// with.
func (l *Loop[W]) UpdateState(w W, st platform.WindowState) {
	s := w.LoopState()
	if s.closed || (!s.stateQueued && st == s.state) {
		return
	}
	s.nextState = st
	if s.stateQueued {
		return
	}
	s.stateQueued = true
	l.queue = append(l.queue, item[W]{w: w, restate: true})
}

// PendingState returns the state of w as last given to UpdateState, or
// the delivered state when nothing is queued: what the window's state is
// about to be.
func (l *Loop[W]) PendingState(w W) platform.WindowState {
	s := w.LoopState()
	if s.stateQueued {
		return s.nextState
	}
	return s.state
}

// Post queues fn to run on the UI thread during a later pass, in queue
// order (asynchronous replies such as Clipboard.ReadText).
func (l *Loop[W]) Post(fn func()) {
	l.queue = append(l.queue, item[W]{fn: fn})
}

// Extract removes the queued events of w for which match returns true and
// returns them in queue order (coalesced configures and states and
// callbacks stay). The headless backend uses it when its simulated OS
// takes a pointer sequence whose rest the test already injected (a drag
// started while a release is queued).
func (l *Loop[W]) Extract(w W, match func(platform.Event) bool) []platform.Event {
	var out []platform.Event
	take := func(it *item[W]) bool {
		if it.extracted || it.w != w || it.fn != nil || it.configure || it.restate || !match(it.ev) {
			return false
		}
		out = append(out, it.ev)
		return true
	}
	// The rest of the running pass comes first: it was queued earlier.
	for i := range l.inflight {
		if take(&l.inflight[i]) {
			l.inflight[i].extracted = true
		}
	}
	l.queue = slices.DeleteFunc(l.queue, func(it item[W]) bool { return take(&it) })
	return out
}

// Discard drops every queued item (the backend is shutting down).
func (l *Loop[W]) Discard() {
	clear(l.queue)
	l.queue = nil
}

// --- pass ---

// Deliver runs one delivery pass and returns how many events and callbacks
// it delivered: a WakeEvent if Wake was called, the items queued before the
// pass (FIFO), then one FrameEvent per window whose frame is due, in
// creation order, all with the same Time. Items queued while the pass runs
// wait for the next one, except frame requests, which are evaluated after
// the items (an input event that requests a frame gets it in the same pass).
// It stops as soon as Quit is called, and returns 0 at once when called
// from inside its own handler.
func (l *Loop[W]) Deliver(h platform.Handler) int {
	if l.delivering || l.quit.Load() {
		return 0
	}
	l.delivering = true
	defer func() { l.delivering = false }()

	var zero W
	n := 0
	if l.wake.Swap(false) {
		h.HandleEvent(nil, platform.WakeEvent{})
		n++
	}

	l.lock()
	items := l.queue
	l.queue = nil
	l.unlock()
	defer func() {
		l.lock()
		l.inflight = nil
		l.unlock()
	}()
	for i := range items {
		if l.quit.Load() {
			return n
		}
		l.lock()
		it := items[i]
		l.inflight = items[i+1:]
		l.unlock()
		if it.extracted {
			continue
		}
		switch {
		case it.fn != nil:
			it.fn()
		case it.w == zero:
			h.HandleEvent(nil, it.ev)
		default:
			if it.configure {
				// The state goes before the size it comes with: a
				// state queued after this configure (or while the pass
				// runs) is the window's latest, as these metrics are,
				// so it is delivered first, here.
				l.lock()
				ev, ok := it.w.LoopState().prepareStateFirst()
				l.unlock()
				if ok {
					h.HandleEvent(it.w, ev)
					n++
					if l.quit.Load() {
						return n
					}
				}
			}
			l.lock()
			ev, ok := it.w.LoopState().prepare(it.ev, it.configure, it.restate)
			l.unlock()
			if !ok {
				continue
			}
			h.HandleEvent(it.w, ev)
		}
		n++
	}

	// Frames: decide which are due once, then deliver.
	l.lock()
	now := l.opts.Now()
	var due []W
	for _, w := range l.windows {
		if s := w.LoopState(); s.due(now, l.interval(s)) {
			s.framed(now, l.interval(s), l.opts.PaceAtRefresh)
			due = append(due, w)
		}
	}
	l.unlock()
	for _, w := range due {
		if l.quit.Load() {
			return n
		}
		ev := platform.FrameEvent{Time: now}
		l.lock()
		closed := w.LoopState().closed
		if !closed && l.opts.Refresh != nil {
			ev.Refresh = l.opts.Refresh(w)
			if l.opts.PaceAtRefresh {
				w.LoopState().pace = ev.Refresh
			}
		}
		l.unlock()
		if closed {
			continue
		}
		h.HandleEvent(w, ev)
		n++
	}
	return n
}

// Ready reports whether a pass would deliver something now (or Quit was
// called): the backend's OS wait must not block.
func (l *Loop[W]) Ready() bool {
	if l.quit.Load() || l.wake.Load() || len(l.queue) > 0 {
		return true
	}
	now := l.opts.Now()
	for _, w := range l.windows {
		if s := w.LoopState(); s.due(now, l.interval(s)) {
			return true
		}
	}
	return false
}

// Pace arranges for every requested frame that is not due yet to become due
// without busy-looping: it offers the frame to the Pace hook (a display
// signal), and otherwise returns the earliest time a frame becomes due by
// the interval rule, for the backend's poll timeout or timer. ok is false
// when no timer is needed, which is always the case while no frame is
// requested.
func (l *Loop[W]) Pace() (deadline time.Duration, ok bool) {
	now := l.opts.Now()
	for _, w := range l.windows {
		s := w.LoopState()
		if !s.visible() || s.forced || !s.requested || s.vsyncPending || s.due(now, l.interval(s)) {
			continue
		}
		if l.opts.Pace != nil && l.opts.Pace(w, now) {
			continue
		}
		if t := s.grid + l.interval(s); !ok || t < deadline {
			deadline, ok = t, true
		}
	}
	return deadline, ok
}
