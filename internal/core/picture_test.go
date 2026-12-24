package core

import (
	"fmt"
	"image"
	"math"
	"slices"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/canvas"
	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/style"
)

// zoomView is the place of the board's middle in the window, and its scale.
type zoomView struct{ x, y, z, turn float32 }

// zoomed returns the views of a gesture that zooms in and out as it moves.
func zoomed(i int) zoomView {
	i++ // the first is where it is at first
	return zoomView{x: 100 + float32(i), y: 80, z: float32(math.Exp(.8 * math.Sin(float64(i)/9)))}
}

// pictureBoard draws shapes and text around the middle of 2000 by 2000 pixels.
func pictureBoard(c *canvas.Canvas) {
	for i := range 12 {
		for j := range 12 {
			x, y := float64(900+i*40), float64(900+j*30)
			c.FillStyle = gfx.RGB8(uint8(20*i), uint8(20*j), 120)
			c.FillRect(x, y, 24, 14)
			c.BeginPath()
			c.MoveTo(x, y+20)
			c.QuadraticCurveTo(x+20, y, x+34, y+22)
			c.Stroke()
			c.FillText(fmt.Sprint(i, j), x, y+12)
		}
	}
}

// crowdedBoard has far more shapes than a frame may draw (picMuch).
func crowdedBoard(c *canvas.Canvas) {
	c.LineWidth = 2
	for i := range 80 {
		for j := range 80 {
			x, y := float64(i*25), float64(j*25)
			c.StrokeStyle = gfx.RGB8(uint8(3*i), uint8(3*j), 120)
			c.BeginPath()
			c.MoveTo(x+2, y+20)
			c.QuadraticCurveTo(x+10, y, x+22, y+20)
			c.Stroke()
		}
	}
}

// zoomApp is a board that is zoomed, with something above it.
type zoomApp struct {
	In    *zoomAppState
	Class string
}

type zoomAppState struct {
	view *Value[zoomView]
	// draws is what the board has, which changes when more does.
	draws func(c *canvas.Canvas, more int)
	more  *Value[int]
	// inside is in the box, over the board.
	inside Node
	// slow is called while a frame is drawn that moves the board.
	slow func()
}

func (z zoomApp) Build() Node {
	in := z.In
	in.view, in.more = UseValue(zoomView{100, 80, 1, 0}), UseValue(0)
	view, more, draws := in.view, in.more, in.draws
	return div(Class("relative w-full h-full overflow-hidden bg-white dark:bg-slate-800"),
		div(Class("absolute left-0 top-0 w-[2000px] h-[2000px] origin-[1000px_1000px] "+z.Class),
			Style(style.TranslateFn(func() (float32, float32) { v := view.Get(); return v.x - 1000, v.y - 1000 }),
				style.ScaleFn(func() (float32, float32) {
					if in.slow != nil {
						in.slow()
					}
					z := view.Get().z
					return z, z
				})),
			canvasNode(func(c *canvas.Canvas) {
				if draws != nil {
					draws(c, more.Get())
				} else {
					pictureBoard(c)
				}
			}, Class("absolute inset-0 w-full h-full")),
			div(Class("absolute left-[1000px] top-[1000px] w-24 h-12 rounded-lg shadow-lg bg-white text-black dark:bg-slate-900 dark:text-white"), Text("Card")),
			in.inside),
		div(Class("absolute left-2 top-2 w-10 h-4 bg-red-500")))
}

// zoomPair is a board with will-change-transform (x) and the same without (y).
// Every frame of either is what drawing it from scratch gives (damageHarness).
type zoomPair struct {
	t    *testing.T
	x, y *damageHarness
	a, b zoomAppState
}

func newZoomPair(t *testing.T, w, h float32, scale float64, in zoomAppState) *zoomPair {
	t.Helper()
	p := &zoomPair{t: t, a: in, b: in}
	p.x = newDamageHarness(t, zoomApp{&p.a, "will-change-transform"}, w, h, scale, Config{}, 1)
	p.y = newDamageHarness(t, zoomApp{&p.b, ""}, w, h, scale, Config{}, 1)
	return p
}

// zoomFrame draws the next frame, after what waits for its time, which the timer
// of a Host does.
func zoomFrame(h *damageHarness, what string) {
	h.t.Helper()
	h.b.Advance(h.b.FrameInterval())
	if at, ok := h.tree().NextDeadline(); ok && at <= h.b.Now() {
		h.tree().TickGestures(h.b.Now())
	}
	h.b.Drain(h.h)
	h.check(what)
}

func (p *zoomPair) both(f func(*damageHarness, *zoomAppState)) {
	f(p.x, &p.a)
	f(p.y, &p.b)
}

// show draws a frame of the view v.
func (p *zoomPair) show(v zoomView) {
	p.t.Helper()
	p.both(func(h *damageHarness, in *zoomAppState) {
		in.view.Set(v)
		zoomFrame(h, fmt.Sprintf("zoom %.2f", v.z))
	})
}

func (p *zoomPair) picture() *boxPicture {
	if l := p.x.tree().lay.pics; len(l) > 0 {
		return l[0]
	}
	return nil
}

// diff returns how far the two are: the average of the channels, and the most.
func (p *zoomPair) diff() (mean float64, most int) {
	a, b := p.x.w.Frame(), p.y.w.Frame()
	if a.Rect != b.Rect {
		p.t.Fatalf("frames of %v and %v", a.Rect, b.Rect)
	}
	sum := 0
	for i := range a.Pix {
		d := int(a.Pix[i]) - int(b.Pix[i])
		d = max(d, -d)
		sum += d
		most = max(most, d)
	}
	return float64(sum) / float64(len(a.Pix)), most
}

// rest waits until the movement ends and checks that nothing is left of it:
// the pixels are those of a box without the class, and there are no pictures,
// frames or deadlines.
func (p *zoomPair) rest() {
	p.t.Helper()
	for range 40 {
		p.both(func(h *damageHarness, _ *zoomAppState) { zoomFrame(h, "rest") })
	}
	if mean, most := p.diff(); most != 0 {
		p.t.Errorf("at rest: %.3f levels of difference on average, %d at most, want none", mean, most)
	}
	tr := p.x.tree()
	if n := len(tr.lay.pics); n != 0 {
		p.t.Errorf("at rest: %d boxes with pictures", n)
	}
	if l := tr.Pending(p.x.b.Now()); len(l) != 0 {
		p.t.Errorf("at rest: pending %v", l)
	}
	n := p.x.w.Presents()
	for range 30 {
		p.x.b.Advance(p.x.b.FrameInterval())
		if _, ok := p.x.tree().NextDeadline(); ok {
			p.t.Fatal("at rest: something waits for its time")
		}
		p.x.b.Drain(p.x.h)
	}
	if m := p.x.w.Presents(); m != n {
		p.t.Errorf("at rest: %d frames", m-n)
	}
}

// TestPictureZoom: a gesture shows pictures, near what a box without the class
// shows, and the frame after it that box, exactly.
func TestPictureZoom(t *testing.T) {
	for _, scale := range []float64{1, 1.5, 2} {
		t.Run(fmt.Sprint(scale), func(t *testing.T) {
			p := newZoomPair(t, 400, 300, scale, zoomAppState{})
			if _, most := p.diff(); most != 0 {
				t.Errorf("before it moves: %d levels of difference", most)
			}
			for i := range 60 {
				p.show(zoomed(i))
				st := p.picture()
				if st == nil || !st.shown {
					t.Fatalf("frame %d shows no picture", i)
				}
				if mean, _ := p.diff(); mean > 6 {
					t.Errorf("frame %d: %.2f levels of difference on average", i, mean)
				}
			}
			p.rest()
			p.show(zoomed(61)) // and again
			p.rest()
		})
	}
}

// TestPicturePan: a movement without a change of scale by whole pixels shows
// the pixels of the box without the class, all along.
func TestPicturePan(t *testing.T) {
	p := newZoomPair(t, 400, 300, 1, zoomAppState{})
	for i := 1; i <= 40; i++ {
		p.show(zoomView{x: 100 - float32(9*i), y: 80 - float32(7*i), z: 1})
		if _, most := p.diff(); most > 2 {
			t.Errorf("frame %d: %d levels of difference", i, most)
		}
	}
	p.rest()
}

// TestPictureSettles: the sharp frame comes picSettle after the last change.
func TestPictureSettles(t *testing.T) {
	p := newZoomPair(t, 400, 300, 1, zoomAppState{})
	for i := range 5 {
		p.show(zoomed(i))
	}
	from := p.x.b.Now()
	if l := p.x.tree().Pending(from); !slices.ContainsFunc(l, func(i PendingItem) bool { return i.Kind == PendingAnimation && i.In == picSettle }) {
		t.Errorf("pending %v, want the rest of the picture in %v", l, picSettle)
	}
	for p.picture() != nil {
		if p.x.b.Now() > from+time.Second {
			t.Fatal("it never came to rest")
		}
		zoomFrame(p.x, "rest")
	}
	if d := p.x.b.Now() - from; d < picSettle || d > picSettle+50*time.Millisecond {
		t.Errorf("at rest after %v, want about %v", d, picSettle)
	}
	p.rest()
}

// TestPictureSlowFrames: the time that a frame takes is not a rest. The next one,
// in which nothing moved yet, does not end the movement, or on a slow machine
// every frame would begin anew.
func TestPictureSlowFrames(t *testing.T) {
	for _, takes := range []time.Duration{125 * time.Millisecond, 160 * time.Millisecond, 300 * time.Millisecond} {
		p := newZoomPair(t, 400, 300, 1, zoomAppState{})
		p.show(zoomed(0))
		drawing := false
		p.a.slow = func() {
			if drawing {
				drawing = false
				p.x.b.Advance(takes)
			}
		}
		for i := range 6 {
			drawing = true
			p.show(zoomed(i + 1))
			if drawing {
				t.Fatal("the frame took no time")
			}
			st := p.picture()
			if st == nil || st.cur == nil {
				t.Fatalf("frames of %v: number %d has no picture", takes, i)
			}
			cur := st.cur
			zoomFrame(p.x, "nothing moves")
			zoomFrame(p.x, "nothing moves")
			if st := p.picture(); st == nil || st.cur != cur {
				t.Fatalf("frames of %v: the picture of number %d is gone", takes, i)
			}
		}
		p.rest()
	}
}

// TestPictureSeam: where one picture ends and the next goes on, a plain colour
// stays plain.
func TestPictureSeam(t *testing.T) {
	ink := gfx.RGB8(40, 90, 200)
	p := newZoomPair(t, 400, 300, 1, zoomAppState{draws: func(c *canvas.Canvas, _ int) {
		c.FillStyle = ink
		c.FillRect(0, 0, 2000, 2000)
	}})
	two := 0
	for i := range 40 {
		p.show(zoomView{x: 150 + float32(i)/3, y: 150, z: float32(math.Exp2(-float64(i) / 23))})
		if st := p.picture(); st != nil && st.next != nil && !st.cur.covers(scale64(1).mul(a64(st.c)), rect64(gfx.Rect{X1: 400, Y1: 300})) {
			two++
		}
		img := p.x.w.Frame()
		for y := 40; y < 300; y++ { // under the mark in the corner
			for x := 0; x < 100; x++ {
				if c := img.RGBAAt(x, y); c.R != 40 || c.G != 90 || c.B != 200 {
					t.Fatalf("frame %d: %v at %d,%d", i, c, x, y)
				}
			}
		}
	}
	if two == 0 {
		t.Error("no frame showed two pictures")
	}
	p.rest()
}

// TestPictureContent: what changes in the board while it is zoomed shows in the
// frame that has it.
func TestPictureContent(t *testing.T) {
	red := func(p *zoomPair, x, y int) bool {
		c := p.x.w.Frame().RGBAAt(x, y)
		return c.R > 200 && c.G < 60 && c.B < 60
	}
	t.Run("a shape", func(t *testing.T) {
		p := newZoomPair(t, 400, 300, 1, zoomAppState{draws: func(c *canvas.Canvas, more int) {
			pictureBoard(c)
			for i := range more { // another person draws
				c.FillStyle = gfx.RGB8(255, 0, 0)
				c.FillRect(1100+float64(20*i), 1130, 16, 16)
			}
		}})
		for i := range 30 {
			v := zoomed(i)
			p.both(func(_ *damageHarness, in *zoomAppState) { in.more.Set(i / 6) })
			p.show(v)
			for k := range i / 6 {
				x, y := int(v.x+v.z*(108+float32(20*k))), int(v.y+v.z*138)
				if x < 398 && y < 298 && !red(p, x, y) {
					t.Errorf("frame %d: the square %d is not at %d,%d", i, k, x, y)
				}
			}
			if st := p.picture(); st == nil || !st.shown {
				t.Errorf("frame %d: the picture is gone", i)
			}
		}
		p.rest()
	})
	t.Run("all", func(t *testing.T) {
		p := newZoomPair(t, 400, 300, 1, zoomAppState{draws: func(c *canvas.Canvas, more int) {
			c.FillStyle = gfx.RGB8(uint8(255*(more%2)), 0, 0)
			for i := range 20 {
				for j := range 20 {
					c.FillRect(float64(100*i), float64(100*j), 100, 100)
				}
			}
		}})
		for i := range 30 {
			p.both(func(_ *damageHarness, in *zoomAppState) { in.more.Set(i / 5) })
			p.show(zoomed(i))
			if got := red(p, 20, 250); got != (i/5%2 == 1) {
				t.Errorf("frame %d: red %v", i, got)
			}
		}
		p.rest()
	})
	// The app draws the board at another place and moves the box back: what is
	// seen stays, and no frame may show one without the other.
	t.Run("and the transform", func(t *testing.T) {
		p := newZoomPair(t, 400, 300, 1, zoomAppState{draws: func(c *canvas.Canvas, more int) {
			c.Translate(float64(60*more), 0)
			pictureBoard(c)
		}})
		for i := range 30 {
			v, more := zoomed(i), i/7
			p.both(func(_ *damageHarness, in *zoomAppState) { in.more.Set(more) })
			v.x -= 60 * float32(more) * v.z
			p.show(v)
			if mean, _ := p.diff(); mean > 6 {
				t.Errorf("frame %d: %.2f levels of difference on average", i, mean)
			}
		}
		p.rest()
	})
}

// TestPictureScroll: a list that scrolls in the board while it moves shows its
// rows where they are. (Against a box without the class: the frame that is
// composed from scratch shows the same pictures.)
func TestPictureScroll(t *testing.T) {
	// Away from the card, over nothing, and with tiles far from its edges.
	rows := []Child{ID("list"), Class("absolute left-[1140px] top-[930px] w-[160px] h-[290px] overflow-y-auto bg-white")}
	for i := range 40 {
		rows = append(rows, div(Key(i), Class("h-[20px] w-full text-black odd:bg-red-500"), Text(fmt.Sprint("Row ", i))))
	}
	p := newZoomPair(t, 400, 300, 1, zoomAppState{inside: div(rows...), draws: func(*canvas.Canvas, int) {}})
	shown := 0
	for i := 1; i <= 24; i++ {
		if i > 5 && i%4 == 0 {
			p.both(func(h *damageHarness, _ *zoomAppState) {
				tr := h.tree()
				tr.walkAhead(tr.root, func(el *Element) {
					if s := el.box.scr; s != nil && el.node.d.id == "list" {
						tr.scrollDirect(s, gfx.Point{Y: float32(30 * (i / 4))})
					}
				})
			})
		}
		p.show(zoomView{x: 100 - float32(i), y: 80, z: 1})
		if st := p.picture(); st != nil && st.shown {
			shown++
		}
		if mean, most := p.diff(); most > 2 {
			t.Errorf("frame %d: %.2f levels of difference on average, %d at most", i, mean, most)
		}
	}
	if shown < 20 {
		t.Errorf("%d frames showed a picture", shown)
	}
}

// TestPictureChanges: what else can happen in the middle of a gesture.
func TestPictureChanges(t *testing.T) {
	for _, c := range []struct {
		name string
		do   func(*damageHarness, *zoomAppState)
	}{
		{"theme", func(h *damageHarness, _ *zoomAppState) { h.b.SetSettings(platform.SystemSettings{DarkMode: true}) }},
		{"larger", func(h *damageHarness, _ *zoomAppState) { h.w.Resize(platform.Size{W: 640, H: 500}) }},
		{"smaller", func(h *damageHarness, _ *zoomAppState) { h.w.Resize(platform.Size{W: 210, H: 160}) }},
		{"scale", func(h *damageHarness, _ *zoomAppState) { h.w.SetScale(1.75) }},
		{"trim", func(h *damageHarness, _ *zoomAppState) { h.tree().TrimRaster(&h.h.views[0].renderer) }},
		{"gone", func(_ *damageHarness, in *zoomAppState) { in.view.Set(zoomView{x: -9000, y: -9000, z: 1}) }},
		{"nothing", func(_ *damageHarness, in *zoomAppState) { in.view.Set(zoomView{x: 100, y: 80, z: 0}) }},
		{"mirrored", func(_ *damageHarness, in *zoomAppState) { in.view.Set(zoomView{x: 100, y: 80, z: -1}) }},
		{"far", func(_ *damageHarness, in *zoomAppState) { in.view.Set(zoomView{x: 100, y: 80, z: 60}) }},
		{"tiny", func(_ *damageHarness, in *zoomAppState) { in.view.Set(zoomView{x: 100, y: 80, z: .004}) }},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := newZoomPair(t, 400, 300, 1, zoomAppState{})
			for i := range 12 {
				p.show(zoomed(i))
			}
			p.both(c.do)
			p.both(func(h *damageHarness, _ *zoomAppState) { zoomFrame(h, c.name) })
			if mean, _ := p.diff(); mean > 8 {
				t.Errorf("the frame after it: %.2f levels of difference on average", mean)
			}
			for i := 12; i < 24; i++ {
				p.show(zoomed(i))
			}
			p.rest()
		})
		t.Run(c.name+" at the end", func(t *testing.T) {
			p := newZoomPair(t, 400, 300, 1, zoomAppState{})
			for i := range 12 {
				p.show(zoomed(i))
			}
			p.both(c.do)
			p.rest()
		})
	}
}

// zoomInner is a box that moves by itself, inside a board.
type zoomInner struct {
	X     **Value[float32]
	Class string
}

func (z zoomInner) Build() Node {
	x := UseValue(float32(0))
	*z.X = x
	return div(Class("absolute left-[1040px] top-[1070px] w-32 h-16 bg-emerald-500 rounded "+z.Class),
		Style(style.TranslateFn(func() (float32, float32) { return x.Get(), 0 })), Text("Inner"))
}

// TestPictureNested: a box with the class inside another is drawn in its
// picture, and has its own when only it moves.
func TestPictureNested(t *testing.T) {
	var a, b *Value[float32]
	p := &zoomPair{t: t}
	p.a.inside, p.b.inside = zoomInner{&a, "will-change-transform"}, zoomInner{&b, ""}
	p.x = newDamageHarness(t, zoomApp{&p.a, "will-change-transform"}, 400, 300, 1, Config{}, 1)
	p.y = newDamageHarness(t, zoomApp{&p.b, ""}, 400, 300, 1, Config{}, 1)
	for i := range 45 {
		if i < 30 {
			a.Set(float32(2 * i))
			b.Set(float32(2 * i))
		}
		v := zoomed(max(i-15, 0))
		p.show(v)
		if mean, _ := p.diff(); mean > 6 {
			t.Errorf("frame %d: %.2f levels of difference on average", i, mean)
		}
	}
	p.rest()
}

// zoomSix is six boards as large as the window that are zoomed at a time.
type zoomSix struct{ Z **Value[float32] }

func (s zoomSix) Build() Node {
	z := UseValue(float32(1))
	*s.Z = z
	boxes := []Child{Class("relative w-full h-full overflow-hidden")}
	for i := range 6 {
		boxes = append(boxes, div(Key(i), Class("absolute inset-0 opacity-50 will-change-transform"),
			Style(style.ScaleFn(func() (float32, float32) { return z.Get(), z.Get() })),
			canvasNode(pictureBoard, Class("absolute -left-[900px] -top-[900px] w-[2000px] h-[2000px]"))))
	}
	return div(boxes...)
}

// TestPictureMemory: a box keeps two pictures at most, and all of them together
// no more than picRoom windows need.
func TestPictureMemory(t *testing.T) {
	const w, h = 400, 300
	pixels := func(tr *Tree) (n int) {
		for _, st := range tr.lay.pics {
			for _, p := range []*picture{st.cur, st.next} {
				if p != nil {
					n += p.rect.Dx() * p.rect.Dy()
				}
			}
		}
		return n
	}
	one := int(2*picSpare*picSpare*w*h) + 4*(w+h)*picSpare // and what rounding adds
	p := newZoomPair(t, w, h, 1, zoomAppState{})
	for i := range 150 {
		p.show(zoomView{x: 100 + float32(37*(i%11)), y: 80, z: float32(math.Exp2(2.5 * math.Sin(float64(i)/7)))})
		if n := pixels(p.x.tree()); n > one {
			t.Fatalf("frame %d: pictures of %d pixels, want at most %d", i, n, one)
		}
	}
	p.rest()

	var z *Value[float32]
	x := newDamageHarness(t, zoomSix{&z}, w, h, 1, Config{}, 1)
	some := false
	for i := range 40 {
		z.Set(float32(math.Exp(.8 * math.Sin(float64(i)/6))))
		x.frame("six boxes")
		n := pixels(x.tree())
		some = some || n > 0
		if n > picRoom*one {
			t.Fatalf("frame %d: pictures of %d pixels, want at most %d", i, n, picRoom*one)
		}
	}
	if !some {
		t.Error("no box had a picture")
	}
}

// TestPictureCrowded zooms out until thousands of shapes come into view: the
// frames show what they have, and the rest comes in the next ones.
func TestPictureCrowded(t *testing.T) {
	p := newZoomPair(t, 400, 300, 1, zoomAppState{draws: func(c *canvas.Canvas, _ int) { crowdedBoard(c) }})
	late := 0
	for i := range 31 {
		p.show(zoomView{x: 200, y: 150, z: float32(math.Exp2(-float64(i) / 10))})
		if st := p.picture(); st != nil {
			late = max(late, st.late)
		}
	}
	if late == 0 || late > picLate {
		t.Errorf("%d frames in a row lacked something, want 1 to %d", late, picLate)
	}
	p.rest()
}

// TestPictureNewShapesCost: shapes that a change of the content brings cost
// what they cost the first time, in the tiles that were drawn too.
func TestPictureNewShapesCost(t *testing.T) {
	list := func(more bool) *gfx.DisplayList {
		b := gfx.NewBuilder()
		b.FillRect(gfx.Rect{X1: 200, Y1: 200}, gfx.RGB8(9, 9, 9))
		if more {
			var p gfx.Path
			p.MoveTo(gfx.Point{X: 10, Y: 10})
			p.LineTo(gfx.Point{X: 190, Y: 180})
			b.StrokePath(p, gfx.StrokeStyle{Width: 3}, gfx.RGB8(200, 0, 0))
		}
		return b.Finish()
	}
	r := image.Rect(0, 0, 200, 200)
	L := layerState{rasGPU: true}
	p := L.newPicture(list(false), scale64(1), 1, r, r)
	defer p.release()
	p.draw(&L, math.MaxInt, r)
	if p.left != 0 {
		t.Fatalf("%d tiles left after all were drawn", p.left)
	}
	p.renew(list(true), []image.Rectangle{r})
	if got, line := p.todo(r), 180; got < line {
		t.Errorf("a new line costs %d, want at least %d", got, line)
	}
}
