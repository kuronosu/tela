package main

import (
	"fmt"
	"image/color"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"github.com/kuronosu/tela/internal/core"
	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/keycombo"
	"github.com/kuronosu/tela/internal/semantics"
)

// What a check does to the window and asks of it. An element is named by its
// h.TestID ("#save") or by its role and accessible name ("button Save").

// ui runs f on the UI thread between two events, and waits for it.
func (r *runner) ui(f func(h *core.Host)) {
	h := r.host()
	h.Between(func() { f(h) })
}

// send gives the window an event, as its backend does. One of a pointer may bring
// its time.
func (t *T) send(e platform.Event) {
	t.ui(func(h *core.Host) {
		switch p := e.(type) {
		case platform.PointerEvent:
			if p.Time == 0 {
				p.Time = h.Now()
			}
			e = p
		case platform.KeyEvent:
			p.Time = h.Now()
			e = p
		case platform.ScrollEvent:
			p.Time = h.Now()
			e = p
		}
		h.HandleEvent(h.Window(), e)
	})
}

// frame waits until what changed is on the screen and nothing moves: no update,
// box to lay out or paint, animation that ends or scroll is left.
func (t *T) frame() {
	var left string
	limit := t.atMost(5 * time.Second)
	for end := time.Now().Add(limit); time.Now().Before(end); time.Sleep(4 * time.Millisecond) {
		left = ""
		t.ui(func(h *core.Host) {
			if h.NeedsFrame() {
				left = "a frame that did not come"
			}
			for _, p := range h.Tree().Pending(h.Now()) {
				switch p.Kind {
				case core.PendingUpdate, core.PendingChange, core.PendingAnimation, core.PendingScroll:
					left = p.What
				}
			}
		})
		if left == "" {
			return
		}
	}
	t.fatalf("the window is not at rest after %v: %s", limit, left)
}

// presents is how many frames the window has shown.
func (t *T) presents() (n int) {
	t.ui(func(h *core.Host) { n = h.Presents() })
	return n
}

// wait waits until ok, for at most 5 s.
func (t *T) wait(what string, ok func() bool) {
	t.waitFor(what, 5*time.Second, ok)
}

func (t *T) waitFor(what string, limit time.Duration, ok func() bool) {
	limit = t.atMost(limit)
	for end := time.Now().Add(limit); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.fatalf("%s: not in %v", what, limit)
		}
	}
}

// elem is what the tree says of an element.
type elem struct {
	*semantics.Node
	// field is the value of a text field.
	field string
}

// find returns the elements that spec names.
func (t *T) find(spec string) (out []elem) {
	id, byID := strings.CutPrefix(spec, "#")
	role, name, _ := strings.Cut(spec, " ")
	t.ui(func(h *core.Host) {
		tree := h.Tree()
		tree.Semantics().Walk(func(n *semantics.Node) bool {
			if n.Has(semantics.StateHidden) && !n.Decorative {
				return false
			}
			if n.Kind != semantics.KindElement {
				return true
			}
			if byID && tree.NodeTestID(n.ID) == id || !byID && n.Role == role && (name == "" || n.Name == name) {
				e := elem{Node: n}
				e.field, _ = tree.FieldValue(n.ID)
				out = append(out, e)
			}
			return true
		})
	})
	return out
}

// el returns the one element that spec names.
func (t *T) el(spec string) elem {
	found := t.find(spec)
	if len(found) != 1 {
		t.fatalf("%d elements are %q, want 1", len(found), spec)
	}
	return found[0]
}

// box is the border box of an element, in logical pixels of the window.
type box struct{ X, Y, W, H float32 }

func (t *T) box(spec string) box {
	b := t.el(spec).Bounds
	return box{b.X0, b.Y0, b.Width(), b.Height()}
}

// text returns the text inside an element.
func (t *T) text(spec string) string {
	var b strings.Builder
	t.el(spec).Walk(func(n *semantics.Node) bool {
		b.WriteString(n.Text)
		return true
	})
	return b.String()
}

// expect waits until an element has this text.
func (t *T) expect(spec, want string) {
	var got string
	for end := time.Now().Add(t.atMost(3 * time.Second)); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if got = t.text(spec); got == want {
			return
		}
	}
	t.errorf("%s says %q, want %q", spec, got, want)
}

// at returns the center of an element, which must get what lands there.
func (t *T) at(spec string) platform.Point {
	e := t.el(spec)
	c := e.Bounds.Center()
	t.ui(func(h *core.Host) {
		h.Tree().Semantics()
		if hit := h.Tree().HitNode(c.X, c.Y); hit != e.ID && e.Find(hit) == nil {
			t.errorf("%s at %v is covered", spec, e.Bounds)
		}
	})
	return platform.Point{X: c.X, Y: c.Y}
}

// finger is a finger on the glass.
type finger struct {
	t  *T
	id platform.PointerID
	at platform.Point
	// time is when the glass felt the event; 0 is when the window gets it.
	time time.Duration
}

func (t *T) finger(id int, at platform.Point) *finger {
	f := &finger{t: t, id: platform.PointerID(id), at: at}
	f.send(platform.PointerDown, platform.ButtonPrimary, platform.ButtonPrimary.Mask())
	return f
}

func (f *finger) send(a platform.PointerAction, b platform.PointerButton, held platform.Buttons) {
	f.t.send(platform.PointerEvent{Action: a, Kind: platform.PointerTouch, ID: f.id, Pos: f.at, Button: b, Buttons: held, Time: f.time})
}

// move takes the finger to a point in steps of 10 ms. The events say so, as those
// of a glass do, also where a slow frame makes the window get them later.
func (f *finger) move(to platform.Point, steps int) {
	f.steps(to, steps)
	f.time = 0
}

// flick moves the finger and lifts it without a stop.
func (f *finger) flick(to platform.Point, steps int) {
	f.steps(to, steps)
	f.up()
	f.time = 0
}

func (f *finger) steps(to platform.Point, steps int) {
	from := f.at
	f.t.ui(func(h *core.Host) { f.time = h.Now() })
	for i := 1; i <= steps; i++ {
		time.Sleep(10 * time.Millisecond)
		f.time += 10 * time.Millisecond
		k := float32(i) / float32(steps)
		f.at = platform.Point{X: from.X + (to.X-from.X)*k, Y: from.Y + (to.Y-from.Y)*k}
		f.send(platform.PointerMove, platform.ButtonNone, platform.ButtonPrimary.Mask())
	}
}

func (f *finger) up() {
	f.send(platform.PointerUp, platform.ButtonPrimary, 0)
	f.send(platform.PointerLeave, platform.ButtonNone, 0)
}

// tap touches an element.
func (t *T) tap(spec string) {
	t.finger(1, t.at(spec)).up()
	t.frame()
}

// mouse gives an event of the mouse.
func (t *T) mouse(a platform.PointerAction, b platform.PointerButton, held platform.Buttons, at platform.Point) {
	t.send(platform.PointerEvent{Action: a, Kind: platform.PointerMouse, Pos: at, Button: b, Buttons: held})
}

// click moves the mouse to a point, presses a button and lets go.
func (t *T) click(b platform.PointerButton, at platform.Point) {
	t.mouse(platform.PointerMove, platform.ButtonNone, 0, at)
	t.mouse(platform.PointerDown, b, b.Mask(), at)
	t.mouse(platform.PointerUp, b, 0, at)
	t.frame()
}

// press presses keys: "Enter", "ControlOrMeta+a".
func (t *T) press(combos ...string) {
	for _, c := range combos {
		var evs []platform.KeyEvent
		var err error
		t.ui(func(h *core.Host) { evs, err = keycombo.Press(c, h.Tree().Flavor()) })
		if err != nil {
			t.fatalf("press: %v", err)
		}
		for _, e := range evs {
			t.send(e)
		}
	}
	t.frame()
}

// typeText types on a keyboard.
func (t *T) typeText(s string) {
	for _, e := range keycombo.Type(s) {
		t.send(e)
	}
	t.frame()
}

// pixel returns the color of the frame at a point of the window.
func (t *T) pixel(x, y float32) color.RGBA {
	var c color.RGBA
	t.ui(func(h *core.Host) {
		img := h.FramePixels(h.Window())
		if img == nil {
			t.errorf("the window has no frame to look at")
			return
		}
		s := float32(h.Window().Metrics().Scale)
		c = img.RGBAAt(int(x*s), int(y*s))
	})
	return c
}

// painted wants a color at a place of an element, given in parts of its box
// (0.5, 0.5 is the center), with a tolerance of 3 for each channel: the GPU does
// not round as the CPU does.
func (t *T) painted(spec string, fx, fy float32, want color.RGBA) {
	t.paintedNear(spec, fx, fy, want, 3)
}

func (t *T) paintedNear(spec string, fx, fy float32, want color.RGBA, tolerance int) {
	b := t.box(spec)
	got := t.pixel(b.X+b.W*fx, b.Y+b.H*fy)
	if !near(got, want, tolerance) {
		t.errorf("%s at (%v, %v) is %s, want %s", spec, fx, fy, hex(got), hex(want))
	}
}

func near(a, b color.RGBA, tolerance int) bool {
	for _, d := range [...]int{int(a.R) - int(b.R), int(a.G) - int(b.G), int(a.B) - int(b.B)} {
		if d < -tolerance || d > tolerance {
			return false
		}
	}
	return true
}

func hex(c color.RGBA) string { return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B) }

func rgb(v uint32) color.RGBA {
	return color.RGBA{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v), A: 255}
}

// ink counts the pixels of an element that are not of the color of its corner:
// more than none where something is drawn.
func (t *T) ink(spec string) (n int) {
	b := t.box(spec)
	t.ui(func(h *core.Host) {
		img := h.FramePixels(h.Window())
		if img == nil {
			return
		}
		s := float32(h.Window().Metrics().Scale)
		x0, y0, x1, y1 := int(b.X*s)+1, int(b.Y*s)+1, int((b.X+b.W)*s)-1, int((b.Y+b.H)*s)-1
		ground := img.RGBAAt(x0, y0)
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				if !near(img.RGBAAt(x, y), ground, 24) {
					n++
				}
			}
		}
	})
	return n
}

func (t *T) metrics() (m platform.Metrics) {
	t.ui(func(h *core.Host) { m = h.Window().Metrics() })
	return m
}

// stillInsets waits until the keyboard on the screen stops, on its way in or
// out, and returns the metrics of the window.
func (t *T) stillInsets() platform.Metrics {
	m, since := t.metrics(), time.Now()
	t.wait("the keyboard stops", func() bool {
		if now := t.metrics(); now != m {
			m, since = now, time.Now()
		}
		return time.Since(since) > 300*time.Millisecond
	})
	return m
}

// coarse is whether the system's pointer is a finger; screen writes it.
var coarse atomic.Bool

// phone reports whether this is Android or iOS.
func phone() bool { return runtime.GOOS == "android" || runtime.GOOS == "ios" }
