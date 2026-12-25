package main

import (
	"image"
	"math"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/internal/core"
	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/testutil/idle"
	"github.com/kuronosu/tela/telatest"
)

// turned are cameras that look from elsewhere: around the planet, over its pole
// and from under its rings, along their plane, near and far; and to the ends of
// the mountains.
var turned = []struct {
	s   Scene
	cam camera
}{
	{Planet, camera{yaw: 0.8, pitch: 0.2}},
	{Planet, camera{yaw: 1.6, near: 0.9}},
	{Planet, camera{yaw: -40, pitch: -1.2, near: -0.7}},
	{Planet, camera{pitch: 1.4}},
	{Planet, camera{pitch: -0.275}},
	{Mountains, camera{yaw: 1.2, pitch: -0.35}},
	{Mountains, camera{yaw: -1.2, pitch: 0.15, near: 1.1, along: 3}},
}

// TestCamera: right and down are the user's, and each scene ends somewhere.
func TestCamera(t *testing.T) {
	front := [3]float64{0, 0, 1} // of the planet, toward the viewer
	if v := (camera{}).see(front); v != front {
		t.Errorf("the first camera sees the front at %v", v)
	}
	if v := (camera{yaw: 0.1, pitch: 0.1}).see(front); v[0] <= 0 || v[1] >= 0 {
		t.Errorf("turned to the right and down, the camera sees the front at %v, not to the right and down", v)
	}
	for s, r := range reaches {
		var c camera
		c.turn(s, 1e3, 1e3)
		c.move(s, 0, 1e3)
		if want := (camera{yaw: min(1e3, r.yaw), pitch: r.down, near: r.near}); c != want {
			t.Errorf("%s: %+v, want %+v", scenes[s].name, c, want)
		}
		c.turn(s, -1e6, -1e6)
		c.move(s, 0, -1e3)
		if c.pitch != -r.up || c.near != -r.far || !math.IsInf(r.yaw, 1) && c.yaw != -r.yaw {
			t.Errorf("%s: %+v, out of %+v", scenes[s].name, c, r)
		}
	}
}

// expectCamera checks that the window shows a scene, four seconds in, as cam
// sees it.
func expectCamera(t *testing.T, a *telatest.App, s Scene, cam camera) {
	t.Helper()
	at := a.Bounds(scene(s))
	u := sceneAt(s, 4*time.Second, cam, 766, 430)
	want := image.NewRGBA(image.Rect(0, 0, 766, 430))
	drawScene(want, &u)
	a.WaitFor("the camera", func() bool {
		shot := a.Screenshot()
		for _, p := range []image.Point{{383, 215}, {600, 60}, {100, 330}, {700, 300}} {
			if shot.RGBAAt(int(at.X+0.5)+p.X, int(at.Y+0.5)+p.Y) != want.RGBAAt(p.X, p.Y) {
				return false
			}
		}
		return true
	})
}

// asleep reports whether every loop waits for a change (controls.wait), not for
// a frame nor to draw one, and the frames of tex are on the screen.
func asleep(tex *tela.Texture) bool {
	buf := make([]byte, 1<<20)
	loops := 0
	for g := range strings.SplitSeq(string(buf[:runtime.Stack(buf, true)]), "\n\n") {
		if strings.Contains(g, ".stream(") {
			loops++
			if !strings.Contains(g, ".(*controls).wait(") || !strings.Contains(g, " [select") {
				return false
			}
		}
	}
	st := tex.Stats()
	return loops > 0 && st.Shown+st.Dropped == st.Submitted
}

const (
	freeHint = "Click to look around, or use W A S D and the arrows"
	heldHint = "Move the mouse to look around. Esc gives it back"
)

// TestCameraMouse: a click gives the mouse to the scene, here paused, which
// draws one frame for a motion and none at rest; Escape gives it back.
func TestCameraMouse(t *testing.T) {
	for _, s := range []Scene{Planet, Mountains} {
		a := mount(t, Demo{Scene: s, Paused: true, At: 4 * time.Second})
		a.ExpectText("766×430 at scale 1")
		tex := a.Texture(scene(s))
		still := func(what string) {
			t.Helper()
			a.WaitFor("the loop to sleep", func() bool { return asleep(tex) })
			before := tex.Stats().Submitted
			idle.Zero(t, what, idle.Watch(a))
			if n := tex.Stats().Submitted - before; n != 0 {
				t.Errorf("%s: %d frames", what, n)
			}
		}
		a.Click(scene(s))
		a.ExpectText(heldHint)
		still("the mouse at rest")

		var cam camera
		oneFrame(t, a, scene(s), "a motion", func() { a.MoveMouseBy(200, 30) })
		cam.turn(s, 200*mouseTurn, 30*mouseTurn)
		expectCamera(t, a, s, cam)
		oneFrame(t, a, scene(s), "the wheel", func() { a.Scroll(scene(s), 0, -53) })
		cam.move(s, 0, 53*wheelNear)
		expectCamera(t, a, s, cam)

		a.Press("Escape")
		a.ExpectText(freeHint)
		at := a.Bounds(scene(s))
		a.MouseMove(at.X+300, at.Y+200)
		a.MouseMove(at.X+500, at.Y+100)
		still("the pointer over the scene")
		a.Click(scene(s))
		a.ExpectText(heldHint)
		still("the mouse again")
		expectCamera(t, a, s, cam) // what it did in between is not for the camera
		a.ExpectReleases(1)
	}
}

// TestCameraRefused: where the system keeps the mouse, the window says so.
func TestCameraRefused(t *testing.T) {
	a := mount(t, Demo{Paused: true, At: 4 * time.Second})
	a.RefusePointerLock(true)
	a.Click(scene(Planet))
	a.ExpectText("The system keeps the mouse")
	a.RefusePointerLock(false)
	a.Click(scene(Planet))
	a.ExpectText(heldHint)
}

// TestCameraKeyboard: the scene is a stop of Tab, which leaves it, and gives the
// mouse back; its keys move the camera.
func TestCameraKeyboard(t *testing.T) {
	a := mount(t, Demo{Paused: true, At: 4 * time.Second})
	a.ExpectText("766×430 at scale 1")
	tex := a.Texture(scene(Planet))
	a.Press("Tab")
	a.ExpectFocused(scene(Planet))
	for _, key := range []string{"w", "a", "s", "d", "ArrowUp", "ArrowDown", "ArrowLeft", "ArrowRight"} {
		before := tex.Stats().Shown
		a.Press(key)
		a.WaitFor(key, func() bool { return tex.Stats().Shown > before })
	}
	a.Press("x")
	a.WaitFor("the loop to sleep", func() bool { return asleep(tex) })
	idle.Zero(t, "after the keys", idle.Watch(a))

	a.Click(scene(Planet))
	a.ExpectText(heldHint)
	a.Press("Tab")
	a.ExpectFocused(play)
	a.ExpectText(freeHint)
}

// TestNoCamera: a scene without a camera takes neither the mouse nor the focus.
func TestNoCamera(t *testing.T) {
	a := mount(t, Demo{Scene: Satin, Paused: true})
	a.ExpectNoText(freeHint)
	a.Click(scene(Satin))
	a.ExpectNoText(heldHint)
	a.MouseMove(5, 5) // fails while an element has the mouse
	a.Press("Tab")
	a.ExpectFocused(play)
}

// TestCameraScroll: in a narrow window, which scrolls, the wheel is the
// camera's only when the scene has the focus.
func TestCameraScroll(t *testing.T) {
	app := App
	app.Root, app.MinWidth, app.MinHeight = Demo{Paused: true}, 0, 0
	a := telatest.MountApp(t, app, telatest.Size(360, 400), telatest.Timeout(30*time.Second))
	at := a.Bounds(scene(Planet))
	a.Focus(scene(Planet))
	a.Scroll(scene(Planet), 0, 40)
	if got := a.Bounds(scene(Planet)); got != at {
		t.Errorf("with the focus the window scrolls: %v, was %v", got, at)
	}
	a.Focus(play)
	at = a.Bounds(scene(Planet))
	a.ScrollAt(180, 60, 0, 40)
	if a.Bounds(scene(Planet)) == at {
		t.Error("without it the window does not scroll")
	}
}

// TestCameraReducedMotion: a still turns with the mouse, and its clock stays.
func TestCameraReducedMotion(t *testing.T) {
	a := mount(t, Demo{At: 4 * time.Second}, telatest.ReducedMotion())
	a.Click(scene(Planet))
	a.ExpectText(heldHint)
	a.MoveMouseBy(-120, 40)
	var cam camera
	cam.turn(Planet, -120*mouseTurn, 40*mouseTurn)
	expectCamera(t, a, Planet, cam)
	a.ExpectText("Paused")
	a.WaitFor("the loop to sleep", func() bool { return asleep(a.Texture(scene(Planet))) })
	idle.Zero(t, "reduced motion, turned", idle.Watch(a))
}

// rig is a view whose keys can be held down, which telatest cannot do.
type rig struct {
	*idle.Host
	t   *testing.T
	ctl *controls
	tex *tela.Texture
}

func newRig(t *testing.T) *rig {
	r := &rig{t: t, ctl: newControls(0, picture{Planet, 25})}
	r.Host = idle.Mount(t, tela.C(func() tela.Node {
		r.tex = tela.UseTexture()
		in, camera, _ := useCamera(r.ctl, true, func() {})
		useFrames(r.tex, in, r.ctl, Demo{}, choice{pic: r.ctl.picture(), mode: Software, paused: true, speed: 1})
		return Texture(r.tex, Class("h-full w-full"), AutoFocus(true), camera)
	}), 160, 90, core.Config{})
	r.until("the first frame", func() bool { return r.tex.Stats().Shown > 0 })
	return r
}

func (r *rig) key(act platform.KeyAction, code platform.KeyCode, repeat bool) {
	r.Win.Inject(platform.KeyEvent{Action: act, Code: code, Key: "x", Repeat: repeat})
	r.B.Drain(r.H)
}

// until runs the window's frames until cond holds.
func (r *rig) until(what string, cond func() bool) {
	r.t.Helper()
	for end := time.Now().Add(30 * time.Second); !cond(); time.Sleep(100 * time.Microsecond) {
		if time.Now().After(end) {
			r.t.Fatalf("still waiting for %s", what)
		}
		r.B.Advance(r.B.FrameInterval())
		r.B.Wake()
		r.B.Drain(r.H)
	}
}

// rests checks that the camera stops, and the loop with it.
func (r *rig) rests(what string) {
	r.t.Helper()
	r.until(what+": the loop to sleep", func() bool { return asleep(r.tex) && len(r.Busy()) == 0 })
	cam, n := r.ctl.camera(), r.tex.Stats().Submitted
	r.Idle(what)
	if got := r.ctl.camera(); got != cam || r.tex.Stats().Submitted != n {
		r.t.Errorf("%s: the camera went from %+v to %+v, in %d frames", what, cam, got, r.tex.Stats().Submitted-n)
	}
}

// TestCameraHeldKey: a key moves the camera while it is down, up to its reach.
// What takes the mouse or the focus away stops it, until it is pressed again.
func TestCameraHeldKey(t *testing.T) {
	r := newRig(t)
	const d = platform.CodeKeyD
	turns := func(what string) {
		t.Helper()
		from := r.ctl.camera().yaw
		r.key(platform.KeyPress, d, false)
		r.until(what, func() bool { return r.ctl.camera().yaw < from-0.5 })
	}
	turns("D")
	r.key(platform.KeyRelease, d, false)
	r.rests("D let go")

	cam := r.ctl.camera()
	r.Win.Inject(platform.PointerEvent{Action: platform.PointerMove, Pos: platform.Point{X: 20, Y: 45}})
	r.Win.Inject(platform.PointerEvent{Action: platform.PointerMove, Pos: platform.Point{X: 80, Y: 45}})
	r.B.Drain(r.H)
	r.ctl.changed() // the loop reads it, as while the scene plays
	r.rests("the pointer over the scene")
	if got := r.ctl.camera(); got != cam {
		t.Errorf("the pointer over the scene turned the camera from %+v to %+v", cam, got)
	}
	r.Win.Inject(platform.PointerEvent{Action: platform.PointerDown, Pos: platform.Point{X: 80, Y: 45}, Button: platform.ButtonPrimary, Buttons: platform.ButtonPrimary.Mask()})
	r.Win.Inject(platform.PointerEvent{Action: platform.PointerUp, Pos: platform.Point{X: 80, Y: 45}, Button: platform.ButtonPrimary})
	r.until("the mouse", r.Win.PointerLocked)
	turns("D with the mouse")
	r.Win.Inject(platform.KeyEvent{Action: platform.KeyPress, Code: platform.CodeEscape, Key: platform.KeyEscape})
	r.B.Drain(r.H)
	r.rests("the mouse given back with D down")
	r.key(platform.KeyPress, d, true)
	r.rests("a repeat of D")
	r.key(platform.KeyRelease, d, false)

	turns("D again")
	r.Win.SetFocused(false)
	r.B.Drain(r.H)
	r.rests("another window with D down")
	r.Win.SetFocused(true)
	r.B.Drain(r.H)
	r.rests("the window again")

	r.key(platform.KeyPress, platform.CodeKeyW, false)
	r.until("the end of W", func() bool { return r.ctl.camera().near == reaches[Planet].near })
	r.rests("W down at the end")
}
