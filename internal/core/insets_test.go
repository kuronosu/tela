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

func init() { UsePhone() }

// TestDesktopWithoutPhone: without UsePhone, as in an app for a desktop, insets
// move the content and nothing calls what the linker left out.
func TestDesktopWithoutPhone(t *testing.T) {
	was := phoneOnly
	phoneOnly = nil
	defer func() { phoneOnly = was }()
	tr, _ := insetTree(t, div(Key("page"), Class("h-full bg-white")), 200, 300, 1, phone, phoneKeys, Config{})
	if a, want := tr.SafeArea(), (gfx.Rect{Y0: phone.Top, X1: 200, Y1: 300 - phoneKeys}); a != want {
		t.Errorf("the safe area is %v, want %v", a, want)
	}
	if el := tr.HitTest(10, phone.Top+1); keyName(el) != "page" {
		t.Errorf("the content does not start at the safe area: %q is there", keyName(el))
	}
}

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
					if x := i / 4 % want.Rect.Dx(); name == "page" && min(x, want.Rect.Dx()-1-x) < 12 {
						continue // the shadow of the header goes on beyond the sides
					}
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
		{"a header", div(Class("h-full bg-white"), div(Class("h-10 bg-black"))), black, white},
		{"a header under", div(Class("h-full bg-white"), div(Class("-mt-10 h-20 bg-black"))), black, white},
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
		{"a moved page", div(Class("h-full bg-black -translate-x-1")), black, black},
		{"a scaled page", div(Class("h-full bg-black scale-[1.01]")), white, white},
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

// TestInsetsBars: which sides a bar goes on beyond, in a window with
// something over its four sides: the safe area is 20,40 to 180,270.
func TestInsetsBars(t *testing.T) {
	in := platform.Insets{Top: 40, Right: 20, Bottom: 30, Left: 20}
	// The marks are where the bars of the cases are: w is white, the page, b
	// black, the bar, and r red.
	const (
		bottom = "fixed inset-x-0 bottom-0 h-10 bg-black "
		rail   = "h-full w-10 bg-black "
	)
	page := func(kids ...Child) Node {
		return div(append([]Child{Class("h-full bg-white")}, kids...)...)
	}
	fill := func() Node { return div(Class("h-[190px]")) }
	corner := func(x, y int) image.Point { return image.Pt(x, y) }
	below, belowLeft, beside, above := corner(100, 290), corner(2, 298), corner(5, 250), corner(5, 200)
	top, topLeft, left := corner(100, 5), corner(2, 2), corner(5, 150)
	tabs := map[image.Point]string{below: "b", belowLeft: "b", beside: "b", above: "w", top: "w"}
	none := map[image.Point]string{below: "w", belowLeft: "w", beside: "w", above: "w", top: "w", left: "w"}
	with := func(m map[image.Point]string, more map[image.Point]string) map[image.Point]string {
		out := map[image.Point]string{}
		for _, m := range []map[image.Point]string{m, more} {
			for at, c := range m {
				out[at] = c
			}
		}
		return out
	}
	for _, c := range []struct {
		name string
		root Node
		want map[image.Point]string
	}{
		{"fixed", page(div(Class(bottom))), tabs},
		{"in flow", page(fill(), div(Class("h-10 bg-black"))), tabs},
		{"in a column", page(div(Class("flex h-full flex-col"), div(Class("grow")), div(Class("h-10 bg-black")))), tabs},
		{"a header", page(div(Class("h-10 bg-black"))), map[image.Point]string{top: "b", topLeft: "b", corner(5, 60): "b", corner(5, 90): "w", below: "w"}},
		{"round above", page(div(Class(bottom + "rounded-t-xl"))), with(tabs, map[image.Point]string{corner(0, 230): "w", corner(20, 230): "b", corner(179, 230): "b"})},
		{"round below", page(div(Class(bottom + "rounded-b-xl"))), none},
		{"round at one end", page(div(Class(bottom + "rounded-l-xl"))), none},
		{"a pill", page(div(Class(bottom + "rounded-full"))), none},
		{"a line", page(div(Class("fixed inset-x-0 bottom-0 h-1.5 bg-black"))), none},
		{"narrow", page(div(Class("fixed left-0 bottom-0 h-10 w-20 bg-black"))), none},
		{"higher", page(div(Class("fixed inset-x-0 bottom-2 h-10 bg-black"))), none},
		{"sticky", page(div(Class("sticky top-0 h-10 bg-black"))), none},
		{"a rail", page(div(Class(rail))), map[image.Point]string{left: "b", topLeft: "b", belowLeft: "b", corner(50, 5): "b", corner(50, 295): "b", corner(65, 5): "w", below: "w"}},
		{"a round rail", page(div(Class(rail + "rounded-r-xl"))), map[image.Point]string{left: "b", topLeft: "b", belowLeft: "b", corner(59, 0): "w", corner(59, 40): "b", corner(59, 299): "w"}},
		{"a column between", page(div(Class("absolute inset-y-0 left-1/3 w-20 bg-black"))), map[image.Point]string{top: "b", below: "b", left: "w", corner(175, 5): "w"}},
		{"a separator", page(div(Class("absolute inset-y-0 left-0 w-px bg-black"))), map[image.Point]string{left: "w", corner(20, 5): "b", topLeft: "w"}},
		{"at the end of a list", div(Class("h-full overflow-y-auto bg-white"), div(Class("h-96")), div(Class("h-10 bg-black"))), none},
		{"at the end of a short list", div(Class("h-full overflow-y-auto bg-white"), fill(), div(Class("h-10 bg-black"))), none},
		{"at the top of a page that scrolls", div(Class("min-h-full bg-white"), div(Class("h-10 bg-black")), div(Class("h-96"))), none},
		{"over a list", div(Class("h-full overflow-y-auto bg-white"), div(Class("h-96")), div(Class(bottom))), tabs},
		{"beside a list", page(div(Class("flex h-full flex-col"), div(Class("grow overflow-y-auto"), div(Class("h-96"))), div(Class("h-10 shrink-0 bg-black")))), tabs},
		{"in a page that clips", div(Class("h-full overflow-hidden bg-white"), fill(), div(Class("h-10 bg-black"))), tabs},
		{"in a page that clips, on its own", div(Class("relative h-full overflow-hidden bg-white"), div(Class("absolute inset-x-0 bottom-0 z-10 h-10 bg-black"))), tabs},
		{"in a round page", page(div(Class("h-full overflow-hidden rounded-xl"), fill(), div(Class("h-10 bg-black")))), none},
		{"in a page with a border", div(Class("h-full border border-white bg-white"), div(Class("absolute inset-x-0 bottom-0 h-10 bg-black"))), tabs},
		{"in the border of a page", div(Class("relative h-full border border-white bg-white"), div(Class("absolute inset-x-0 bottom-0 h-10 bg-black"))), none},
		{"in a page that fades", page(div(Class("relative w-20 opacity-50"), div(Class(bottom)))), none},
		{"its child", page(div(Class("fixed inset-x-0 bottom-0"), div(Class("h-10 bg-black")))), tabs},
		{"cut by its corners", page(div(Class("fixed inset-x-0 bottom-0 overflow-hidden rounded-t-xl"), div(Class("h-10 bg-black")))), with(tabs, map[image.Point]string{corner(0, 230): "w", corner(20, 230): "b"})},
		{"cut by its corners, on its own", page(div(Class("fixed inset-x-0 bottom-0 overflow-hidden rounded-t-xl"), div(Class("relative z-10 h-10 bg-black")))), with(tabs, map[image.Point]string{corner(0, 230): "w", corner(20, 230): "b"})},
		{"borders", page(div(Class(bottom + "border-4 border-[#ff0000]"))), with(tabs, map[image.Point]string{corner(5, 231): "r", corner(100, 231): "r", corner(195, 231): "r", corner(100, 268): "b", corner(21, 250): "b", corner(100, 299): "b"})},
		{"a border without a background", page(div(Class("fixed inset-x-0 bottom-0 h-10 border-t-4 border-[#ff0000]"))), map[image.Point]string{corner(5, 231): "r", below: "w"}},
		{"moved", page(div(Class(bottom + "translate-y-2"))), with(tabs, map[image.Point]string{corner(5, 235): "w", corner(5, 239): "b"})},
		{"scaled", page(div(Class(bottom + "scale-105"))), none},
		{"over glass", page(div(Class(bottom + "backdrop-blur-md"))), tabs},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, img := insetTree(t, c.root, 200, 300, 1, in, 0, Config{})
			for at, want := range c.want {
				if got, want := img.RGBAAt(at.X, at.Y), map[string]color.RGBA{"w": {255, 255, 255, 255}, "b": {A: 255}, "r": {R: 255, A: 255}}[want]; got != want {
					t.Errorf("%v: %v, want %v", at, got, want)
				}
			}
		})
	}
}

// TestInsetsBarSlides: a sheet at the bottom that slides in has what it has
// below the safe area all the way, so nothing appears at the end.
func TestInsetsBarSlides(t *testing.T) {
	var y *Value[float32]
	tr, _ := insetTree(t, Component(func() Node {
		y = UseValue[float32](40)
		return div(Class("h-full bg-white"), div(Class("fixed inset-x-0 bottom-0 h-20 rounded-t-xl bg-black"),
			Style(style.TranslateFn(func() (float32, float32) { return 0, y.Get() }))))
	}), 200, 300, 1, phone, 0, Config{})
	for _, at := range []float32{40, 12, 1, 0.25, 0} {
		y.Set(at)
		img := tr.Rasterize(tr.Settle(), 1)
		top := int(266 - 80 + at + 0.75)
		for y := range 300 {
			c := img.RGBAAt(100, y)
			if y < top-1 && c.R != 255 || y > top && c.R != 0 {
				t.Errorf("moved by %g: %d has %v", at, y, c)
				break
			}
		}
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

// TestInsetsClip: nothing but the backgrounds of edge boxes is painted in the
// bands, nor is anything hit there.
func TestInsetsClip(t *testing.T) {
	x := newKeys(t, div(Key("page"), Class("relative h-full bg-white"),
		div(Key("out"), Class("absolute -top-10 left-0 h-40 w-20 bg-black")),
		div(Class("absolute -bottom-10 left-0 h-20 w-20 bg-black"))), 200, 300)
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

// barScene has a header, tabs that change, come and go and slide, a rail, and
// a list between them that scrolls.
func barScene(st *sceneState) Node {
	comp := func() Node {
		st.refs[0] = UseElementRef()
		st.values[0], st.values[1] = UseValue[float32](0), UseValue[float32](1)
		v, set := UseState(0)
		w, setW := UseState(0)
		st.setters[0], st.setters[1] = set, setW
		x, o := st.values[0], st.values[1]
		rows := []Child{AttachRef(st.refs[0]), Class("min-h-0 grow overflow-y-auto")}
		for i := range 20 {
			rows = append(rows, div(Key(i), Class("h-10 border-b bg-white/20 px-2 hover:bg-white/60"), Textf("Row %d", i)))
		}
		header := []string{"bg-sky-200", "bg-linear-to-r from-sky-300 to-rose-300", "bg-white/60 backdrop-blur-sm", "z-10 bg-sky-500"}[v%4]
		var tabs Child = Fragment()
		const at = "fixed inset-x-0 bottom-0 flex h-14 border-t shadow-lg transition-all duration-100 "
		switch w % 7 {
		case 1:
			tabs = div(Class(at + "rounded-t-2xl bg-rose-300"))
		case 2:
			tabs = div(Class(at+"rounded-t-2xl bg-white/50 backdrop-blur-md"), Style(style.TranslateFn(func() (float32, float32) { return 0, max(x.Get(), 0) })), Text("Tabs"))
		case 3:
			tabs = div(Class(at+"bg-emerald-300"), Style(style.OpacityFn(func() float32 { return o.Get() })))
		case 4:
			tabs = div(Class(at+"overflow-hidden rounded-t-2xl"), div(Class("grow bg-violet-300")), div(Class("absolute inset-x-0 bottom-0 h-6 bg-violet-500")))
		case 5:
			tabs = div(Class(at + "bottom-2 rounded-2xl bg-rose-300"))
		case 6:
			tabs = div(Class(at + "h-2 bg-rose-300"))
		}
		return div(Class("flex h-full bg-linear-to-br from-amber-100 to-lime-200"),
			div(Class("w-14 shrink-0 border-r bg-slate-200 transition-colors hover:bg-slate-400")),
			div(Class("flex grow flex-col"), div(rows...)),
			div(Class("absolute inset-x-0 top-0 h-12 border-b transition-colors duration-100 "+header)), tabs)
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
	run("bars", barScene, Config{InstantScroll: true})
	run("bars_smooth", barScene, Config{})
	run("rows", func(st *sceneState) Node { return rowScene(st, 120, "grow overflow-y-auto bg-white") }, Config{})
	run("page", pageScene, Config{InstantScroll: true})
	run("plainpage", plainPageScene, Config{InstantScroll: true})
	run("glass", glassScene, Config{InstantScroll: true})
	run("board", boardScene, Config{InstantScroll: true})
}
