package core

import (
	"image"
	"image/color"
	"image/draw"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/style"
)

// phone is the insets of a phone held upright, phoneKeys the height of its
// keyboard, and side its insets when it is held sideways.
var (
	phone = platform.Insets{Top: 47, Bottom: 34}
	side  = platform.Insets{Right: 47, Bottom: 21, Left: 47}
)

const phoneKeys = 120

// insetTree returns a tree of root laid out in a w x h window with insets,
// after a frame, and what it paints.
func insetTree(t *testing.T, root Node, w, h, scale float32, in platform.Insets, keys float32, cfg Config) (*Tree, *image.RGBA) {
	t.Helper()
	cfg.Fonts, cfg.Flavor = testFonts, testFlavor
	tr := NewTree(cfg)
	tr.Mount(root)
	tr.SetViewport(gfx.Size{W: w, H: h})
	tr.SetScale(scale)
	tr.SetInsets(in, keys)
	dl := tr.Settle()
	img := tr.Rasterize(dl, scale)
	if dir := os.Getenv("TELA_DAMAGE_DIR"); dir != "" {
		save(filepath.Join(dir, filepath.Base(t.Name())+".png"), img)
	}
	return tr, img
}

// TestInsetsLayout: the containing block, h-full, h-screen, fixed boxes and
// the breakpoints are those of a window as large as the safe area, at its
// place; edge to edge only the keyboard is kept out.
func TestInsetsLayout(t *testing.T) {
	root := func() Node {
		return div(Key("page"), Class("h-full"),
			div(Key("screen"), Class("w-screen h-screen")),
			div(Key("fixed"), Class("fixed inset-0")),
			div(Key("abs"), Class("absolute right-0 bottom-0 size-4")),
			div(Key("wide"), Class("h-1 w-10 md:w-20")),
		)
	}
	for _, c := range []struct {
		name  string
		in    platform.Insets
		keys  float32
		edge  bool
		area  gfx.Rect
		wideW float32
	}{
		{"none", platform.Insets{}, 0, false, gfx.Rect{X1: 800, Y1: 400}, 80},
		{"upright", phone, 0, false, gfx.Rect{Y0: 47, X1: 800, Y1: 366}, 80},
		{"keyboard", phone, phoneKeys, false, gfx.Rect{Y0: 47, X1: 800, Y1: 280}, 80},
		{"sideways", side, 0, false, gfx.Rect{X0: 47, X1: 753, Y1: 379}, 40},
		{"edge to edge", side, 0, true, gfx.Rect{X1: 800, Y1: 400}, 80},
		{"edge to edge, keyboard", side, phoneKeys, true, gfx.Rect{X1: 800, Y1: 280}, 80},
		{"no room", platform.Insets{Top: 300, Bottom: 300}, 0, false, gfx.Rect{Y0: 300, X1: 800, Y1: 300}, 80},
	} {
		t.Run(c.name, func(t *testing.T) {
			tr, _ := insetTree(t, root(), 800, 400, 1, c.in, c.keys, Config{EdgeToEdge: c.edge})
			for _, k := range []string{"page", "screen", "fixed"} {
				if got := mustFind(t, tr, k).Rect; got != c.area {
					t.Errorf("%s: %v, want %v", k, got, c.area)
				}
			}
			if got, want := mustFind(t, tr, "abs").Rect, (gfx.Rect{X0: c.area.X1 - 16, Y0: c.area.Y1 - 16, X1: c.area.X1, Y1: c.area.Y1}); got != want {
				t.Errorf("abs: %v, want %v", got, want)
			}
			if got := mustFind(t, tr, "wide").Rect.Width(); got != c.wideW {
				t.Errorf("md: %v wide, want %v", got, c.wideW)
			}
			if got := tr.SafeArea(); got != c.area {
				t.Errorf("SafeArea: %v, want %v", got, c.area)
			}
		})
	}
}

// TestInsetsContentUnchanged: inside the safe area, a window with insets
// shows what a window of that size without them does.
func TestInsetsContentUnchanged(t *testing.T) {
	scenes := map[string]func(*sceneState) Node{
		"rows":  func(st *sceneState) Node { return rowScene(st, 40, "grow overflow-y-auto bg-white") },
		"page":  plainPageScene,
		"board": boardScene,
		"scrim": func(*sceneState) Node {
			return div(Class("h-full bg-white p-4"), Text("Page"),
				div(Class("fixed inset-0 bg-black/50 backdrop-blur-sm"), div(Class("m-8 rounded-lg bg-white p-4 shadow-lg"), Text("Dialog"))))
		},
	}
	for name, root := range scenes {
		for _, in := range []platform.Insets{phone, side} {
			t.Run(name+in.String(), func(t *testing.T) {
				state := func() *sceneState {
					return &sceneState{refs: make([]ElementRef, 4), setters: make([]Setter[int], 200), values: make([]*Value[float32], 4)}
				}
				const w, h = 360, 280
				_, want := insetTree(t, root(state()), w, h, 2, platform.Insets{}, 0, Config{})
				_, all := insetTree(t, root(state()), w+in.Left+in.Right, h+in.Top+in.Bottom, 2, in, 0, Config{})
				got := image.NewRGBA(want.Rect)
				draw.Draw(got, got.Rect, all, image.Pt(int(in.Left)*2, int(in.Top)*2), draw.Src)
				if name == "scrim" {
					// The blur reads what is beyond the edge of the safe area.
					in := want.Rect.Inset(40)
					got, want = got.SubImage(in).(*image.RGBA), want.SubImage(in).(*image.RGBA)
					for y := in.Min.Y; y < in.Max.Y; y++ {
						for x := in.Min.X; x < in.Max.X; x++ {
							if got.RGBAAt(x, y) != want.RGBAAt(x, y) {
								t.Fatalf("pixel %d,%d: %v, want %v", x, y, got.RGBAAt(x, y), want.RGBAAt(x, y))
							}
						}
					}
					return
				}
				for i := range got.Pix { // a shadow elsewhere rounds otherwise
					if d := int(got.Pix[i]) - int(want.Pix[i]); d < -1 || d > 1 {
						t.Fatalf("byte %d: %d, want %d", i, got.Pix[i], want.Pix[i])
					}
				}
			})
		}
	}
}

// TestInsetsBands: what the bands show.
func TestInsetsBands(t *testing.T) {
	const w, h = 200, 300
	rgb := func(r, g, b uint8) color.RGBA { return color.RGBA{r, g, b, 255} }
	white, black, red := rgb(255, 255, 255), rgb(0, 0, 0), rgb(255, 0, 0)
	gray := rgb(127, 127, 127)
	for _, c := range []struct {
		name        string
		root        Node
		top, bottom color.RGBA
	}{
		{"nothing", div(), white, white},
		{"a page", div(Class("h-full bg-black")), black, black},
		{"a tall page", div(Class("h-[900px] bg-black")), black, black},
		{"a card", div(Class("h-full p-4"), div(Class("h-full bg-black"))), white, white},
		{"a header", div(Class("h-full bg-white"), div(Class("h-10 bg-black"))), white, white},
		{"a header under", div(Class("h-full bg-white"), div(Class("-mt-10 h-20 bg-black"))), white, white},
		{"content below", div(Class("h-full bg-white"), div(Class("h-full")), div(Class("h-20 bg-black"))), white, white},
		{"a page inside", div(Class("h-full bg-black"), div(Class("size-full bg-[#ff0000]"))), red, red},
		{"a page that scrolls", div(Class("h-full overflow-y-auto"), div(Class("h-[900px] bg-black"))), black, black},
		{"pages of a carousel", div(Class("h-full overflow-y-auto"), div(Class("h-full bg-black")), div(Class("h-full bg-[#ff0000]"))), black, white},
		{"positioned", div(Class("relative h-full bg-white"), div(Class("absolute inset-0 bg-black"))), black, black},
		{"behind", div(Class("isolate h-full bg-white"), div(Class("absolute inset-0 -z-10 bg-black"))), black, black},
		{"in the order of z", div(Class("relative h-full"), div(Class("absolute inset-0 z-10 bg-black")), div(Class("absolute inset-0 bg-[#ff0000]"))), black, black},
		{"a scrim", div(Class("h-full bg-white"), div(Class("fixed inset-0 bg-black/50"))), gray, gray},
		{"a scrim over a scrolled page", div(Class("h-full overflow-y-auto bg-white"), div(Class("h-[900px]")), div(Class("fixed inset-0 bg-black/50"))), gray, gray},
		{"a page half there", div(Class("h-full bg-black opacity-50")), gray, gray},
		{"a page half there inside", div(Class("h-full"), div(Class("h-full bg-black opacity-50"))), gray, gray},
		{"a scrim in a card", div(Class("h-full bg-white"), div(Class("w-20 overflow-hidden"), div(Class("fixed inset-0 bg-black")))), black, black},
		{"a scrim in a card of its own", div(Class("h-full bg-white"), div(Class("relative z-10 w-20"), div(Class("fixed inset-0 bg-black")))), black, black},
		{"a scrim in a card that fades", div(Class("h-full bg-white"), div(Class("w-20 opacity-50"), div(Class("fixed inset-0 bg-black")))), white, white},
		{"a scrim in a page that clips", div(Class("relative h-full overflow-hidden bg-white"), div(Class("absolute inset-0 bg-black opacity-50"))), gray, gray},
		{"a hidden page", div(Class("h-full bg-black invisible")), white, white},
		{"a rounded page", div(Class("h-full bg-black rounded-xl")), white, white},
		{"a moved page", div(Class("h-full bg-black translate-x-1")), white, white},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, img := insetTree(t, c.root, w, h, 1, phone, 0, Config{})
			for _, p := range []struct {
				at   image.Point
				want color.RGBA
			}{{image.Pt(100, 2), c.top}, {image.Pt(3, 46), c.top}, {image.Pt(100, 298), c.bottom}, {image.Pt(3, 267), c.bottom}} {
				if got := img.RGBAAt(p.at.X, p.at.Y); got != p.want {
					t.Errorf("%v: %v, want %v", p.at, got, p.want)
				}
			}
		})
	}
}

// TestInsetsGradient: the gradient of a page has no seam where the safe area
// ends: it is that of a page as large as the window.
func TestInsetsGradient(t *testing.T) {
	const w, h = 200, 300
	for _, bg := range []string{
		"bg-radial-[at_25%_15%] from-violet-950/70 to-black to-70% bg-black",
		"bg-linear-to-b from-black to-white",
		"bg-conic from-red-500 to-blue-500",
	} {
		_, want := insetTree(t, div(Class("h-full "+bg)), w, h, 2, platform.Insets{}, 0, Config{})
		for name, root := range map[string]Node{
			"page":     div(Class("h-full " + bg)),
			"tall":     div(Class("min-h-screen " + bg)),
			"root":     div(),
			"absolute": div(Class("relative h-full"), div(Class("absolute inset-0 "+bg))),
			"fixed":    div(div(Class("fixed inset-0 " + bg))),
			"deep":     div(Class("flex h-full flex-col"), div(Class("grow "+bg))),
		} {
			for _, in := range []platform.Insets{phone, side} {
				cfg := Config{}
				if name == "root" {
					cfg.RootClass = bg
				}
				_, got := insetTree(t, root, w, h, 2, in, 0, cfg)
				if name == "root" {
					continue // the root is the window
				}
				if p, ok := firstDiff(got, want); !ok {
					t.Errorf("%s, %s, %v: pixel %v: %v, want %v", bg, name, in, p, got.RGBAAt(p.X, p.Y), want.RGBAAt(p.X, p.Y))
				}
			}
		}
	}
}

// TestInsetsClip: nothing but backgrounds is painted in the bands, nor hit.
func TestInsetsClip(t *testing.T) {
	x := newKeys(t, div(Key("page"), Class("relative h-full bg-white"),
		div(Key("out"), Class("absolute -top-10 -bottom-10 left-0 w-20 bg-black"))), 200, 300)
	x.w.SetInsets(phone, 0)
	x.frame()
	img := x.w.Frame()
	for _, p := range []image.Point{{10, 20}, {10, 290}} {
		if got := img.RGBAAt(p.X, p.Y); got != (color.RGBA{255, 255, 255, 255}) {
			t.Errorf("%v: %v", p, got)
		}
		if el := x.tree().HitTest(float32(p.X), float32(p.Y)); el != x.tree().root {
			t.Errorf("%v: hit %v", p, el)
		}
	}
	if got := img.RGBAAt(10, 60); got != (color.RGBA{0, 0, 0, 255}) {
		t.Errorf("inside: %v", got)
	}
	if got := keyName(x.tree().HitTest(10, 60)); got != "out" {
		t.Errorf("inside: hit %q", got)
	}
}

// TestBarColors: the colors the window is told are those of the bands, and
// it is told again only when they change.
func TestBarColors(t *testing.T) {
	set := Setter[bool]{}
	x := newKeys(t, Component(func() Node {
		on, s := UseState(false)
		set = s
		cls := "h-full bg-white"
		if on {
			cls = "h-full bg-linear-to-b from-black to-white"
		}
		return div(Class(cls))
	}), 200, 300)
	if top, _ := x.w.BarColors(); top != (color.NRGBA{}) {
		t.Errorf("a window without insets: %v", top)
	}
	x.w.SetInsets(phone, 0)
	x.frame()
	if top, bottom := x.w.BarColors(); !platform.LightColor(top) || !platform.LightColor(bottom) {
		t.Errorf("a white page: %v, %v", top, bottom)
	}
	set.Set(true)
	x.frame()
	if top, bottom := x.w.BarColors(); platform.LightColor(top) || !platform.LightColor(bottom) {
		t.Errorf("a gradient from black to white: %v, %v", top, bottom)
	}
}

// TestBarColorsMove: a bar that gets taller is over other pixels, though none
// of them changes.
func TestBarColorsMove(t *testing.T) {
	x := newInputCfg(t, div(Class("h-full bg-white"), div(Class("h-10 bg-black"))), Config{EdgeToEdge: true})
	for _, c := range []struct {
		top   float32
		light bool
	}{{20, false}, {120, true}, {20, false}} {
		x.w.SetInsets(platform.Insets{Top: c.top}, 0)
		x.frame()
		if top, _ := x.w.BarColors(); platform.LightColor(top) != c.light {
			t.Errorf("a bar of %g: %v", c.top, top)
		}
	}
}

// insetScene is a page of kind v (with the radial background of
// examples/player, in flow, that scrolls, positioned) and a scrim over it
// that fades and slides.
func insetScene(st *sceneState) Node {
	comp := func() Node {
		st.refs[0] = UseElementRef()
		st.values[0], st.values[1] = UseValue[float32](0), UseValue[float32](1)
		v, set := UseState(0)
		w, setW := UseState(0)
		st.setters[0], st.setters[1] = set, setW
		x, o := st.values[0], st.values[1]
		const bg = "bg-black bg-radial-[at_25%_15%] from-violet-700 to-black to-70% transition-all duration-100 "
		var rows []Child
		for i := range 20 {
			rows = append(rows, div(Key(i), Class("m-2 h-10 rounded bg-white/20 px-2 text-white hover:bg-white/40"), Textf("Row %d", i)))
		}
		var page Node
		switch v % 5 {
		case 0:
			page = div(append([]Child{Class("min-h-screen " + bg)}, rows...)...)
		case 1:
			page = div(Class("h-full"), div(append([]Child{AttachRef(st.refs[0]), Class("h-full overflow-y-auto " + bg)}, rows...)...))
		case 2:
			page = div(AttachRef(st.refs[0]), Class("h-screen overflow-y-auto"), div(append([]Child{Class("relative " + bg)}, rows...)...))
		case 3:
			page = div(Class("relative h-full rounded-none p-2 "+bg), div(Class("absolute inset-0 -z-10 bg-sky-500")), rows[0], rows[1])
		case 4:
			page = div(Class("relative h-full rounded-2xl "+bg), rows[0], rows[1])
		}
		var scrim Child = Fragment()
		switch w % 4 {
		case 1:
			scrim = div(Class("fixed inset-0 bg-black/50 backdrop-blur-sm"), Style(style.OpacityFn(func() float32 { return o.Get() })),
				div(Class("m-6 rounded-lg bg-white p-4 shadow-xl"), Text("Dialog")))
		case 2:
			scrim = div(Class("fixed inset-0 bg-emerald-600 p-4"), Style(style.TranslateFn(func() (float32, float32) { return max(x.Get(), 0), 0 })), Text("Sheet"))
		case 3:
			scrim = div(Class("fixed inset-0 overflow-y-auto bg-white/60"), div(Class("h-[600px] bg-linear-to-b from-rose-500/50 to-white")))
		}
		return div(Class("h-full"), page, scrim)
	}
	return Component(comp)
}

// TestInsetsDamage: with insets that come, change and go, what a window
// shows is what a tree painted from scratch does.
func TestInsetsDamage(t *testing.T) {
	t.Parallel()
	steps := 120
	if testing.Short() {
		steps = 40
	}
	if n, err := strconv.Atoi(os.Getenv("TELA_DAMAGE_STEPS")); err == nil {
		steps = n
	}
	ops := func(x *damageHarness, st *sceneState) string {
		if x.rng.IntN(5) > 0 {
			return commonOps(x, st)
		}
		in := []platform.Insets{phone, side, {Top: 20.4, Bottom: 10.7}, {}}[x.rng.IntN(4)]
		keys := float32(max(x.rng.IntN(150)-50, 0))
		x.w.SetInsets(in, keys)
		x.b.Drain(x.h)
		return "insets " + in.String()
	}
	setup := func(x *damageHarness) { x.w.SetInsets(phone, 0) }
	i := 0
	run := func(name string, root func(*sceneState) Node, cfg Config) {
		runSceneWith(t, name, root, ops, cfg, steps, sceneScales(i), setup)
		i++
	}
	run("insets", insetScene, Config{InstantScroll: true})
	run("insets_edge", insetScene, Config{EdgeToEdge: true})
	run("rows", func(st *sceneState) Node { return rowScene(st, 120, "grow overflow-y-auto bg-white") }, Config{})
	run("page", pageScene, Config{InstantScroll: true})
	run("plainpage", plainPageScene, Config{InstantScroll: true})
	run("glass", glassScene, Config{InstantScroll: true})
	run("board", boardScene, Config{InstantScroll: true})
}
