package core

import (
	"image/color"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/headless"
	"github.com/kuronosu/tela/internal/style"
)

// Windows without frames (paused.go, ADR-185).

// expectFullRender fails unless window w shows exactly a full rendering
// of the tree's current frame: no stale pixels, no stale damage.
func expectFullRender(t *testing.T, w *headless.Window, tr *Tree) {
	t.Helper()
	if tr.Dirty() {
		t.Fatal("the tree still has work: the window shows an older state")
	}
	got := w.Frame()
	want := tr.Rasterize(tr.ReferenceFrame(false), tr.Scale())
	if got == nil || got.Rect != want.Rect {
		t.Fatalf("the window holds %v, a full rendering %v", got, want.Rect)
	}
	for y := got.Rect.Min.Y; y < got.Rect.Max.Y; y++ {
		for x := got.Rect.Min.X; x < got.Rect.Max.X; x++ {
			if g, e := got.RGBAAt(x, y), want.RGBAAt(x, y); g != e {
				t.Fatalf("pixel (%d, %d) is %v in the window, %v in a full rendering", x, y, g, e)
			}
		}
	}
}

// counterApp is a window content that shows n in its text and color and
// records its effects and layout effects.
type counterApp struct {
	w                      WindowHandle
	setN                   Setter[int]
	builds                 int
	effects, layoutEffects []int
}

func (c *counterApp) root() Node {
	return Component(func() Node {
		c.builds++
		c.w = UseWindow()
		n, set := UseState(0)
		c.setN = set
		UseEffect(func() func() { c.effects = append(c.effects, n); return nil }, n)
		UseLayoutEffect(func() func() { c.layoutEffects = append(c.layoutEffects, n); return nil }, n)
		bg := "bg-red-500"
		if n%2 == 1 {
			bg = "bg-blue-500"
		}
		return div(Class("w-40 h-20 "+bg), Textf("n=%d", n))
	})
}

// A hidden window applies its state updates, builds, lays out and runs
// its effects at once, without presenting; shown again, it presents the
// current state in full.
func TestHiddenWindowCommits(t *testing.T) {
	var c counterApp
	x := newWinHarness(t, Options{Window: WindowSpec{Title: "Main"}, Root: c.root()})
	main := x.windows()[0]
	c.w.Hide()
	x.drain()
	if main.Visible() || !c.w.State().Hidden {
		t.Fatal("Hide did not hide the window")
	}
	presents, frames := main.Presents(), x.h.Presents()

	c.setN.Set(1)
	x.b.Drain(x.h) // no clock moves: the commit runs after the update's wake
	if s := x.snapshot(main); !strings.Contains(s, "n=1") {
		t.Errorf("a hidden window did not build its state update: %q", s)
	}
	if !slices.Equal(c.effects, []int{0, 1}) || !slices.Equal(c.layoutEffects, []int{0, 1}) {
		t.Errorf("effects %v, layout effects %v; want [0 1] for both", c.effects, c.layoutEffects)
	}
	c.setN.Set(2)
	x.drain()
	if !slices.Equal(c.effects, []int{0, 1, 2}) {
		t.Errorf("effects %v after a second update, want [0 1 2]", c.effects)
	}
	if main.Presents() != presents || x.h.Presents() != frames {
		t.Errorf("a hidden window presented: %d presents, want %d", main.Presents(), presents)
	}
	if _, ok := x.h.PausedWork(); ok {
		t.Error("PausedWork reports work after the commits")
	}

	c.setN.Set(3) // blue again: the pixels differ from the last presented frame
	x.drain()
	c.w.Show()
	x.drain()
	if !main.Visible() || main.Presents() == presents {
		t.Fatalf("shown again: visible %v, %d presents (was %d)", main.Visible(), main.Presents(), presents)
	}
	if s := x.snapshot(main); !strings.Contains(s, "n=3") {
		t.Errorf("shown again, the window shows %q", s)
	}
	expectFullRender(t, main, x.h.Tree())

	// Damage tracking goes on from the full frame.
	c.setN.Set(4)
	x.drain()
	expectFullRender(t, main, x.h.Tree())
}

// A minimized window commits like a hidden one; restored, it presents
// the current state.
func TestMinimizedWindowCommits(t *testing.T) {
	var c counterApp
	x := newWinHarness(t, Options{Window: WindowSpec{Title: "Main"}, Root: c.root()})
	main := x.windows()[0]
	c.w.Minimize()
	x.drain()
	if !main.OSState().Minimized || !c.w.State().Minimized {
		t.Fatal("Minimize did not minimize the window")
	}
	presents := main.Presents()
	c.setN.Set(1)
	x.drain()
	if s := x.snapshot(main); !strings.Contains(s, "n=1") || !slices.Equal(c.effects, []int{0, 1}) {
		t.Errorf("a minimized window: snapshot %q, effects %v", s, c.effects)
	}
	if main.Presents() != presents {
		t.Errorf("a minimized window presented (%d presents, want %d)", main.Presents(), presents)
	}
	c.w.Focus() // the fake window manager restores it
	x.drain()
	if main.OSState().Minimized || main.Presents() == presents {
		t.Fatalf("restored: minimized %v, %d presents", main.OSState().Minimized, main.Presents())
	}
	expectFullRender(t, main, x.h.Tree())
}

// A suspended window (Wayland's xdg-shell 6 state: a hidden workspace, a
// locked screen) commits like a minimized one, without appearing
// minimized to the app; when the state clears it presents the current
// state.
func TestSuspendedWindowCommits(t *testing.T) {
	var c counterApp
	x := newWinHarness(t, Options{Window: WindowSpec{Title: "Main"}, Root: c.root()})
	main := x.windows()[0]
	main.Suspend(true)
	x.drain()
	if st := c.w.State(); !main.OSState().Suspended || st.Minimized || !st.Suspended {
		t.Fatalf("suspended: OS state %v, the app's %+v", main.OSState(), st)
	}
	presents := main.Presents()
	c.setN.Set(1)
	x.drain()
	if s := x.snapshot(main); !strings.Contains(s, "n=1") || !slices.Equal(c.effects, []int{0, 1}) {
		t.Errorf("a suspended window: snapshot %q, effects %v", s, c.effects)
	}
	if main.Presents() != presents {
		t.Errorf("a suspended window presented (%d presents, want %d)", main.Presents(), presents)
	}
	main.Suspend(false)
	x.drain()
	if main.Presents() == presents {
		t.Fatal("no present after the suspended state cleared")
	}
	if c.w.State().Suspended {
		t.Error("the app's state is still suspended")
	}
	expectFullRender(t, main, x.h.Tree())
}

// A hook of another package (web's RefetchInterval) hears that nobody sees its
// window, and that somebody does again.
func TestOwnerPaused(t *testing.T) {
	var o Owner
	x := newWinHarness(t, Options{Window: WindowSpec{Title: "Main"}, Root: Component(func() Node {
		o = CurrentOwner()
		return div()
	})})
	main := x.windows()[0]
	var heard []bool
	defer o.OnWindowState(func(WindowState) { heard = append(heard, o.Paused()) })()
	for _, on := range []bool{true, false} {
		heard = nil
		main.Suspend(on)
		x.drain()
		if o.Paused() != on || !slices.Contains(heard, on) {
			t.Errorf("suspended %v: Paused is %v, and was %v as the state changed", on, o.Paused(), heard)
		}
	}
	if (Owner{t: NewTree(Config{})}).Paused() {
		t.Error("a tree without a window is paused")
	}
}

// A window whose parent is minimized counts as one without frames
// (Windows hides owned windows with their owner).
func TestChildOfMinimizedWindowIsPaused(t *testing.T) {
	var w WindowHandle
	root := Component(func() Node {
		w = UseWindow()
		return div(win(ChildWindowSpec{WindowSpec: WindowSpec{Title: "C"}, OnClose: func() {}, Root: div(Text("child"))}))
	})
	x := newWinHarness(t, Options{Root: root})
	cv := x.h.viewOf(x.child(0))
	if cv.paused() {
		t.Fatal("a visible child of a visible window is paused")
	}
	w.Minimize()
	x.drain()
	if !cv.paused() {
		t.Error("a child of a minimized window is not paused")
	}
	w.Focus()
	x.drain()
	if cv.paused() {
		t.Error("a child of a restored window is still paused")
	}
}

// A window whose parent is suspended still shows: Wayland suspends each window
// by itself, and the main window may be on a hidden workspace while its child
// is on the one that is shown. Only its own state pauses it.
func TestChildOfSuspendedWindowShows(t *testing.T) {
	var tex *Texture
	root := Component(func() Node {
		tex = UseTexture()
		return div(win(ChildWindowSpec{WindowSpec: WindowSpec{Title: "C", Width: 200, Height: 100}, OnClose: func() {},
			Root: div(texture(tex, Class("w-full h-full")))}))
	})
	x := newWinHarness(t, Options{Root: root})
	main, c := x.windows()[0], x.child(0)
	show := func(col color.RGBA) color.RGBA {
		t.Helper()
		if err := tex.SubmitImage(solid(8, 4, col), nil); err != nil {
			t.Fatal(err)
		}
		x.drain()
		return c.Frame().RGBAAt(20, 20)
	}
	if got := show(texRed); got != texRed {
		t.Fatalf("the child shows %v, want red", got)
	}
	main.Suspend(true)
	x.drain()
	if got := show(texGreen); got != texGreen {
		t.Errorf("with its parent suspended the child shows %v, want green", got)
	}
	c.Suspend(true)
	x.drain()
	if got := show(texBlue); got != texGreen {
		t.Errorf("a suspended child shows %v, want green, its last frame", got)
	}
	c.Suspend(false)
	x.drain()
	if got := c.Frame().RGBAAt(20, 20); got != texBlue {
		t.Errorf("once shown again the child shows %v, want blue", got)
	}
}

// A hidden window opens the Windows its builds declare (a tray menu's
// Preferences while the main window is hidden), and closes them.
func TestHiddenWindowOpensChildWindow(t *testing.T) {
	var w WindowHandle
	var setOpen Setter[bool]
	mounts, cleanups := 0, 0
	content := Component(func() Node {
		UseMount(func() func() {
			mounts++
			return func() { cleanups++ }
		})
		return div(Text("preferences"))
	})
	root := Component(func() Node {
		w = UseWindow()
		open, set := UseState(false)
		setOpen = set
		return div(Text("main"), If(open, win(ChildWindowSpec{
			WindowSpec: WindowSpec{Title: "Prefs", Width: 200, Height: 100},
			OnClose:    func() { set.Set(false) }, Root: content,
		})))
	})
	x := newWinHarness(t, Options{Window: WindowSpec{Title: "Main"}, Root: root})
	main := x.windows()[0]
	w.Hide()
	x.drain()
	presents := main.Presents()

	setOpen.Set(true)
	x.drain()
	if len(x.windows()) != 2 {
		t.Fatalf("%d windows open, want the main window and Prefs", len(x.windows()))
	}
	c := x.child(0)
	if c.Title() != "Prefs" || !c.Visible() || c.Presents() == 0 || mounts != 1 {
		t.Errorf("Prefs: title %q, visible %v, %d presents, %d mounts", c.Title(), c.Visible(), c.Presents(), mounts)
	}
	if s := x.snapshot(c); !strings.Contains(s, "preferences") {
		t.Errorf("Prefs shows %q", s)
	}

	// Its close button runs OnClose, which sets the hidden window's state.
	c.RequestClose()
	x.drain()
	if !c.Closed() || cleanups != 1 || len(x.h.Windows()) != 1 {
		t.Errorf("after the close request: closed %v, %d cleanups, %d windows", c.Closed(), cleanups, len(x.h.Windows()))
	}
	if main.Presents() != presents || main.Visible() {
		t.Errorf("the hidden main window presented or showed (%d presents, visible %v)", main.Presents(), main.Visible())
	}
}

// State set in a visible window reaches a hidden window's tree: its
// components build and its effects run (a context and a Value of the
// main window read by a hidden child window).
func TestHiddenChildWindowFollowsParent(t *testing.T) {
	ctx := CreateContext("light")
	var setTheme, setHidden Setter[string]
	var val *Value[int]
	var seen []string
	content := Component(func() Node {
		th, n := UseContext(ctx), val.Get()
		label := th + "/" + string(rune('0'+n))
		UseEffect(func() func() { seen = append(seen, label); return nil }, label)
		bg := "bg-white"
		if th == "dark" {
			bg = "bg-black text-white"
		}
		return div(Class("w-full h-full "+bg), Text("child "+label))
	})
	root := Component(func() Node {
		th, set := UseState("light")
		setTheme = set
		hid, setH := UseState("hidden")
		setHidden = setH
		val = UseValue(1)
		return ctx.Provider(th, div(win(ChildWindowSpec{
			WindowSpec: WindowSpec{Title: "C", Width: 200, Height: 100, Hidden: hid == "hidden"},
			OnClose:    func() {}, Root: content,
		})))
	})
	x := newWinHarness(t, Options{Root: root})
	c := x.child(0)
	if c.Visible() || c.Presents() != 0 {
		t.Fatalf("hidden child: visible %v, %d presents", c.Visible(), c.Presents())
	}
	if !slices.Equal(seen, []string{"light/1"}) {
		t.Fatalf("effects of the hidden child at open: %q, want [light/1]", seen)
	}
	setTheme.Set("dark")
	x.drain()
	val.Set(2)
	x.drain()
	if s := x.snapshot(c); !strings.Contains(s, "child dark/2") {
		t.Errorf("hidden child shows %q, want dark/2", s)
	}
	if !slices.Equal(seen, []string{"light/1", "dark/1", "dark/2"}) {
		t.Errorf("effects of the hidden child %q", seen)
	}
	if c.Presents() != 0 {
		t.Errorf("the hidden child presented %d frames", c.Presents())
	}
	setHidden.Set("shown")
	x.drain()
	if !c.Visible() || c.Presents() == 0 {
		t.Fatalf("shown child: visible %v, %d presents", c.Visible(), c.Presents())
	}
	expectFullRender(t, c, x.h.TreeOf(c))
}

// A window hidden from the start (App.Hidden) runs its effects: a tray
// icon it shows appears before the window does.
func TestHiddenAtStartRunsEffects(t *testing.T) {
	mounts := 0
	root := Component(func() Node {
		UseMount(func() func() {
			mounts++
			return nil
		})
		return div(Text("x"))
	})
	x := newWinHarness(t, Options{Window: WindowSpec{Hidden: true}, Root: root})
	main := x.windows()[0]
	if main.Visible() || main.Presents() != 0 {
		t.Fatalf("hidden at start: visible %v, %d presents", main.Visible(), main.Presents())
	}
	if mounts != 1 {
		t.Errorf("%d mount effects in a window hidden from the start, want 1", mounts)
	}
}

// The commits of a window without frames are paced like frames: the
// first runs at once, the next one a pausedInterval later (the Host's
// timer wakes the loop then), so a tree that sets state in a loop does
// not spin while hidden.
func TestPausedCommitsArePaced(t *testing.T) {
	var w WindowHandle
	var setN Setter[int]
	var built []int
	root := Component(func() Node {
		w = UseWindow()
		n, set := UseState(0)
		setN = set
		built = append(built, n)
		UseEffect(func() func() {
			if n > 0 && n < 4 {
				set.Set(n + 1)
			}
			return nil
		}, n)
		return div(Textf("n=%d", n))
	})
	x := newWinHarness(t, Options{Root: root})
	w.Hide()
	x.drain()
	built = nil

	setN.Set(1)
	x.b.Drain(x.h)
	if !slices.Equal(built, []int{1}) {
		t.Fatalf("builds %v at once, want [1]", built)
	}
	now := x.b.Now()
	if at, ok := x.h.PausedWork(); !ok || at != now+pausedInterval {
		t.Fatalf("PausedWork = %v, %v; want %v (one pace later)", at, ok, now+pausedInterval)
	}
	if at, ok := x.h.TimerArmed(); !ok || at != now+pausedInterval {
		t.Errorf("timer armed %v at %v, want at %v", ok, at, now+pausedInterval)
	}
	for want := 2; want <= 4; want++ {
		x.b.Advance(pausedInterval / 2)
		x.b.Wake()
		x.b.Drain(x.h)
		if len(built) != want-1 {
			t.Fatalf("builds %v half a pace later, want %d", built, want-1)
		}
		x.b.Advance(pausedInterval - pausedInterval/2)
		x.b.Wake()
		x.b.Drain(x.h)
		if built[len(built)-1] != want {
			t.Fatalf("builds %v a pace later, want %d last", built, want)
		}
	}
	if _, ok := x.h.PausedWork(); ok {
		t.Error("PausedWork reports work after the loop ended")
	}
	if !slices.Equal(built, []int{1, 2, 3, 4}) {
		t.Errorf("builds %v, want [1 2 3 4]", built)
	}
}

// A window the OS reports with an empty size (Win32 minimizes to a 0x0
// client area) keeps its tree's size.
func TestEmptyConfigureKeepsViewport(t *testing.T) {
	x := newWinHarness(t, Options{Root: div(Text("x"))})
	main := x.windows()[0]
	x.h.HandleEvent(main, platform.ConfigureEvent{Metrics: platform.Metrics{Scale: 1}})
	if v := x.h.Tree().Viewport(); v != (gfx.Size{W: 400, H: 300}) {
		t.Errorf("viewport %v after an empty configure, want 400x300", v)
	}
}

// runTimers plays the timer of the host until the clock is at end: it wakes the
// loop once each time that armTimer arms it.
func (x *winHarness) runTimers(end time.Duration) {
	x.t.Helper()
	last := time.Duration(-1)
	for range 1000 {
		at, ok := x.h.TimerArmed()
		if !ok || at == last || at > end {
			return // none, or one that has fired
		}
		last = at
		x.b.Advance(max(at-x.b.Now(), 0))
		x.b.Wake()
		x.b.Drain(x.h)
	}
	x.t.Fatal("the timer does not stop waking the loop")
}

// TestPausedWindowTimers: what waits for a frame that a window without frames
// does not get (the rest of a picture, the fade of the scrollbars) does not keep
// the timers of the app from running, nor the loop awake.
func TestPausedWindowTimers(t *testing.T) {
	const ticks = 10
	pauses := []struct {
		name string
		do   func(*winHarness, WindowHandle)
	}{
		{"minimized", func(_ *winHarness, w WindowHandle) { w.Minimize() }},
		{"suspended", func(x *winHarness, _ WindowHandle) { x.windows()[0].Suspend(true) }},
		{"hidden", func(_ *winHarness, w WindowHandle) { w.Hide() }},
	}
	for _, pause := range pauses {
		for _, c := range []struct {
			name, class string
			// scroll the box, not scale it; build: the interval scales it.
			scroll, build bool
		}{
			{name: "a box that is scaled"},
			{name: "a picture", class: "will-change-transform"},
			{name: "a picture made without frames", class: "will-change-transform", build: true},
			{name: "scrollbars", scroll: true},
		} {
			t.Run(pause.name+"/"+c.name, func(t *testing.T) {
				var w WindowHandle
				var zoom *Value[float32]
				n := 0
				x := newWinHarness(t, Options{Window: WindowSpec{Title: "Main"}, Root: Component(func() Node {
					w = UseWindow()
					zoom = UseValue(float32(1))
					by, set := UseState(float32(1))
					UseInterval(time.Second, func() {
						n++
						if c.build {
							set.Set(1 + float32(n)/20)
						}
					})
					return div(Class("w-40 h-20 overflow-auto bg-red-500 "+c.class),
						Style(style.ScaleFn(func() (float32, float32) { z := zoom.Get() * by; return z, z })),
						div(Class("h-[400px]"), Text("Radar")))
				})})
				for i := range 5 {
					if c.scroll {
						x.windows()[0].Inject(platform.ScrollEvent{Pos: platform.Point{X: 20, Y: 20}, Delta: platform.Point{Y: 5}, Time: x.b.Now()})
					} else {
						zoom.Set(1 + float32(i+1)/10)
					}
					x.b.Advance(x.b.FrameInterval())
					x.b.Drain(x.h)
				}
				tr := x.h.Tree()
				if got := tr.hasPictures(); got != (c.class != "") {
					t.Fatalf("pictures: %v", got)
				}
				if _, ok := tr.scrollDeadline(); ok != c.scroll {
					t.Fatalf("scrollbars that wait to fade: %v", ok)
				}
				pause.do(x, w)
				x.b.Drain(x.h)
				if tr.hasPictures() {
					t.Error("the pictures stay")
				}
				x.runTimers(ticks*time.Second + time.Second/2)
				if n != ticks {
					t.Errorf("the interval ran %d times in %v, want %d", n, x.b.Now(), ticks)
				}
				if tr.hasPictures() {
					t.Error("a commit without frames left pictures")
				}
				x.windows()[0].Suspend(false)
				w.Show()
				w.Focus()
				x.drain()
				expectFullRender(t, x.windows()[0], tr)
			})
		}
	}
}

// TestTimerFiredEarly: a timer that wakes the loop before its deadline, by the
// backend's clock, is armed again.
func TestTimerFiredEarly(t *testing.T) {
	x := newWinHarness(t, Options{Window: WindowSpec{Title: "Main"}, Root: Component(func() Node {
		UseInterval(time.Hour, func() {})
		return div()
	})})
	x.h.timerMu.Lock()
	timer, at := x.h.timer, x.h.timerAt
	x.h.timerMu.Unlock()
	if timer == nil {
		t.Fatal("no timer")
	}
	timer.Reset(0)
	for end := time.Now().Add(10 * time.Second); !x.b.Pending(); time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the timer did not fire")
		}
	}
	x.b.Drain(x.h)
	x.h.timerMu.Lock()
	defer x.h.timerMu.Unlock()
	if x.h.timer == nil || x.h.timer == timer || x.h.timerAt != at {
		t.Errorf("the timer is not armed again for %v", at)
	}
}
