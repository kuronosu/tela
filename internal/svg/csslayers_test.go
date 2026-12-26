package svg

import (
	"fmt"
	"image"
	"math"
	"strings"
	"testing"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/gfx/raster"
)

// TestLayerDeclarations: which declarations Chromium 159 takes
// (CSS.supports).
func TestLayerDeclarations(t *testing.T) {
	valid := []string{
		`background: linear-gradient(red)`,
		`background: linear-gradient(red, 30%, blue)`,
		`background: linear-gradient(0, red, blue)`,
		`background: linear-gradient(to left top, red, blue)`,
		`background: linear-gradient(in oklab, red, blue)`,
		`background: linear-gradient(in oklab to right, red, blue)`,
		`background: linear-gradient(red calc(10px + 5%), blue)`,
		`background: conic-gradient(red 10deg, blue 50%)`,
		`background: conic-gradient(from 10deg at 10px 20%, red, 20deg, blue)`,
		`background: radial-gradient(circle 10px, red, blue)`,
		`background: radial-gradient(10px circle, red, blue)`,
		`background: radial-gradient(10px, red, blue)`,
		`background: radial-gradient(10px 20%, red, blue)`,
		`background: radial-gradient(0, red, blue)`,
		`background: radial-gradient(closest-side circle at left 10px top 20px, red, blue)`,
		`background: radial-gradient(at left 20px, red, blue)`,
		`background: repeating-linear-gradient(red, blue 10px)`,
		`background: url(a.png) center / 10px 20px no-repeat, red`,
		`background: url(a.png) 10px 20px / cover repeat-x border-box`,
		`background: 10px / cover url(a.png)`,
		`background: url(a.png) padding-box content-box fixed`,
		`background: url(a.png) border-box text`,
		`background: url(a.png) left 10px bottom 5px`,
		`background: url(a.png) left 10px bottom`,
		`background: url(a.png) left 10px center / auto 5px`,
		`background: scroll`,
		`background: red repeat no-repeat`,
		`background-position: left 10px`,
		`background-position: left 10px top 5px`,
		`background-position: top left 5px`,
		`background-size: 10px, cover`,
		`background-repeat: space round`,
		`background-origin: border-box`,
		`background-clip: text`,
		`background-image: linear-gradient(red, blue), none`,
		`mask-image: linear-gradient(red, blue), url(#a)`,
		`mask-origin: fill-box, stroke-box, view-box`,
		`mask-clip: fill-box, no-clip`,
		`mask-composite: add, subtract`,
		`-webkit-mask-composite: source-over`,
		`-webkit-mask: linear-gradient(red, blue)`,
		`-webkit-mask-image: linear-gradient(red, blue)`,
		`mask: linear-gradient(red, blue) add alpha`,
		`mask: linear-gradient(red, blue) 10px / 5px 5px fill-box view-box exclude luminance no-repeat, url(#m)`,
		`mask: linear-gradient(red, blue) fill-box no-clip`,
		`mask: linear-gradient(red, blue) no-clip fill-box`,
		`mask: linear-gradient(red, blue) no-clip`,
		`mask: none, linear-gradient(red, blue)`,
		`background-position: left 10px center`,
		`background-position: center left 10px`,
		`background-position: center center`,
		`mask-mode: alpha, luminance`,
		`mask-repeat: repeat-y, round`,
		`mask-size: contain, 10% auto`,
		`mask: url(#a) center / contain subtract, conic-gradient(red, blue) luminance view-box`,
		`mask: url("data:image/png;base64,ab(c)")`,
		`background: linear-gradient(RED 0, Blue 1EM)`,
		`background: radial-gradient(calc(1px - 5px), red, blue)`,
		`background: conic-gradient(red 0, blue .5turn 100%)`,
		`background: linear-gradient(1.5rad, red, blue)`,
	}
	invalid := []string{
		`background: linear-gradient(red, 30%, 40%, blue)`,
		`background: linear-gradient(red, 30%)`,
		`background: linear-gradient(red 10% 20% 30%, blue)`,
		`background: linear-gradient(45, red, blue)`,
		`background: linear-gradient(to left right, red, blue)`,
		`background: linear-gradient(to left left, red, blue)`,
		`background: linear-gradient(red, blue,)`,
		`background: linear-gradient(30% red, blue)`,
		`background: linear-gradient(red 10deg, blue)`,
		`background: conic-gradient(red 10px, blue 50%)`,
		`background: conic-gradient(at 10px 20% from 10deg, red, blue)`,
		`background: radial-gradient(circle 10%, red, blue)`,
		`background: radial-gradient(10%, red, blue)`,
		`background: radial-gradient(circle 10px 20px, red, blue)`,
		`background: radial-gradient(ellipse 10px, red, blue)`,
		`background: radial-gradient(-10px, red, blue)`,
		`background: radial-gradient(circle circle, red, blue)`,
		`background: radial-gradient(at top left 10px, red, blue)`,
		`background: radial-gradient(at left 10px 20px, red, blue)`,
		`background: radial-gradient(at 10px left, red, blue)`,
		`background: radial-gradient(circle closest-side 10px, red, blue)`,
		`background: url(a.png) / cover`,
		`background: url(a.png) no-repeat 10px 10px round`,
		`background: url(a.png) 10px red 20px`,
		`background: url(a.png) 0 0 / -5px`,
		`background: url(a.png) none`,
		`background: red repeat-x no-repeat`,
		`background-position: top 5px`,
		`background-size: 10px 20px 30px`,
		`background-origin: fill-box`,
		`mask-origin: no-clip`,
		`mask-composite: source-over`,
		`mask: linear-gradient(red, blue) no-clip no-clip`,
		`mask: element(#a)`,
		`background: cross-fade(red, blue)`,
		`background-position: center 10px left`,
		`background-position: 10px left 5px`,
		`background-position: calc(1) 5px`,
		`background-position: 5`,
		`mask-position: left 10px top`,
		`mask-mode: alpha luminance`,
		`mask: scroll`,
		`mask: red`,
		`mask: url(#a) margin-box`,
		`background: url(a b.png)`,
		`background: linear-gradient(turn, red, blue)`,
		`background: linear-gradient()`,
		`background: linear-gradient(to right)`,
		`background: repeating-conic-gradient(red, 10deg, 20deg, blue)`,
		`background: linear-gradient(red 5, blue)`,
		// Chromium takes these, and Tela does not draw them.
		`background: linear-gradient(red min(10px, 5%), blue)`,
		`background: linear-gradient(in hsl, red, blue)`,
		`background: image-set("a.png" 1x)`,
	}
	for i, list := range [][]string{valid, invalid} {
		for _, s := range list {
			name, value, _ := strings.Cut(s, ":")
			d := &decls{}
			d.declareAny(name, value)
			if got := d.mask != nil || d.background != nil; got != (i == 0) {
				t.Errorf("%s: declared %v", s, got)
			}
		}
	}
	long := func(n int) string { return "background:" + strings.Repeat("none,", n-1) + "none" }
	for s, want := range map[string]bool{long(maxCSSLayers): true, long(maxCSSLayers + 1): false,
		"background: linear-gradient(red" + strings.Repeat(",red", maxCSSLayerText/4) + ")":   false,
		"background: url(data:," + strings.Repeat("a", 2*maxCSSLayerText) + ") no-repeat red": true} {
		name, value, _ := strings.Cut(s, ":")
		d := &decls{}
		if d.declareAny(name, value); (d.background != nil) != want {
			t.Errorf("%.40s (%d bytes): declared %v", s, len(s), !want)
		}
	}
}

// drawn records src drawn at 100 by 100.
func drawn(t testing.TB, src string, opts Options) string {
	t.Helper()
	b := gfx.NewBuilder()
	mustParse(t, src).Draw(b, gfx.Rect{X1: 100, Y1: 100}, opts)
	return b.Finish().String()
}

func rootSVG(style, body string) string {
	return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 50 50" style="` + style + `">` + body + `</svg>`
}

// TestBackgroundDrawing: the background is under everything, in the box of the
// drawing.
func TestBackgroundDrawing(t *testing.T) {
	red := gfx.MustParseHex("#ff0000")
	got := drawn(t, rootSVG("background:linear-gradient(currentColor, #00ff00) no-repeat #0000ff", `<path d="M0 0H9V9"/>`), Options{CurrentColor: red})
	if i, j := strings.Index(got, "paint=#0000ff"), strings.Index(got, "#ff0000"); i < 0 || j < i || strings.Index(got, "FillPath") < j {
		t.Errorf("a color, a gradient and the content:\n%s", got)
	}
	d := mustParse(t, rootSVG("background:linear-gradient(currentColor, #00ff00)", ""))
	if !d.UsesCurrentColor() {
		t.Error("the background uses currentColor")
	}
	// Without content, the list is empty and still has to be placed.
	l := d.Record(Options{CurrentColor: red})
	b := gfx.NewBuilder()
	d.DrawRecorded(b, gfx.Rect{X1: 100, Y1: 100}, l, Options{CurrentColor: red})
	if got := b.Finish().String(); !strings.Contains(got, "#ff0000") {
		t.Errorf("only a background:\n%s", got)
	}
	// The last valid declaration of each property wins.
	for style, want := range map[string]string{
		"background:linear-gradient(#ff0000,#ff0000);background:linear-gradient(#0000ff)foo": "#ff0000",
		"background:linear-gradient(#ff0000,#ff0000);background-image:none":                  "",
		"background-image:url(x.png)":                       "",
		"background:linear-gradient(#ff0000,#ff0000) 0 0/0": "",
	} {
		if got := drawn(t, rootSVG(style, ""), Options{}); (want == "") == strings.Contains(got, "Fill") || !strings.Contains(got, want) {
			t.Errorf("%s: want %q, got\n%s", style, want, got)
		}
	}
}

// TestMaskLayers: which layers count, as Chromium 159.
func TestMaskLayers(t *testing.T) {
	const all, none, some = "all", "none", "some"
	for mask, want := range map[string]string{
		"none":                             all,
		"none, none":                       all,
		"url(#x)":                          all,
		"url(x.png)":                       all,
		"none, url(#x)":                    none,
		"url(#x), url(x.png)":              none,
		"url(#empty)":                      none,
		"linear-gradient(red, blue)":       some,
		"linear-gradient(red, blue), none": some,
		"url(#x) intersect, url(#m)":       some,
		"url(#m), url(#empty)":             some,
		"url(#m) subtract, none":           some,
		"linear-gradient(red, blue) alpha 0 0 / 0": none,
	} {
		got := dump(t, svgDoc(`<mask id="m"><rect width="5" height="5" fill="#fff"/></mask><mask id="empty"/><rect width="9" height="9" style="mask:`+mask+`"/>`), Options{})
		is := all
		if got == "" {
			is = none
		} else if strings.Contains(got, "mask=") {
			is = some
		}
		if is != want {
			t.Errorf("%s: %s is drawn, want %s\n%s", mask, is, want, got)
		}
	}
	// A line has no box to position an image in.
	if got := dump(t, svgDoc(`<path d="M0 5H9" stroke="#000" style="mask:linear-gradient(red, blue)"/>`), Options{}); got == "" || strings.Contains(got, "mask=") {
		t.Errorf("a line:\n%s", got)
	}
	// currentColor of the root changes the list; and a cycle is cut.
	src := svgDoc(`<mask id="m"><rect width="9" height="9" style="mask:linear-gradient(red, blue), url(#m)"/></mask><rect width="9" height="9" style="mask:linear-gradient(currentColor, #000), url(#m)"/>`)
	d := mustParse(t, src)
	list := func(c gfx.Color) string {
		return d.Record(Options{CurrentColor: c}).At(0).(gfx.PushLayer).Mask.List.String()
	}
	if a, b := list(gfx.Black), list(gfx.White); a == b || !d.UsesCurrentColor() {
		t.Error("the color of the options does not reach the mask")
	}
	// mask: inherit takes all of the layers of the parent.
	got := dump(t, svgDoc(`<g style="mask:linear-gradient(red, blue) luminance"><rect width="9" height="9" style="mask:inherit"/></g>`), Options{})
	if strings.Count(got, "mask=") != 2 {
		t.Errorf("inherit:\n%s", got)
	}
}

// alphaAt draws src at 100 x 100 px and returns the alpha of the pixel (x, y).
func alphaAt(t *testing.T, src string, x, y int) uint8 {
	t.Helper()
	b := gfx.NewBuilder()
	mustParse(t, src).Draw(b, gfx.Rect{X1: 100, Y1: 100}, Options{CurrentColor: gfx.Black, Fonts: stdFonts()})
	img := image.NewRGBA(image.Rect(0, 0, 100, 100))
	raster.Render(img, b.Finish(), raster.Options{Scale: 1})
	return img.RGBAAt(x, y).A
}

// TestRootMaskComposite: the operators of a mask of the root, whose top layer
// covers the left half and the other one all of it.
func TestRootMaskComposite(t *testing.T) {
	for op, want := range map[string][2]uint8{"add": {255, 255}, "subtract": {0, 0}, "intersect": {255, 0}, "exclude": {0, 255}} {
		src := rootSVG("mask:linear-gradient(to right, #000 50%, transparent 50%) "+op+", linear-gradient(#000)", `<rect width="50" height="50"/>`)
		if got := [2]uint8{alphaAt(t, src, 25, 50), alphaAt(t, src, 75, 50)}; got != want {
			t.Errorf("%s: %v, want %v", op, got, want)
		}
	}
}

// TestTextOfImagesInLists: the text of an SVG image is drawn wherever the
// image is recorded beforehand.
func TestTextOfImagesInLists(t *testing.T) {
	url := svgURL(`<svg xmlns="http://www.w3.org/2000/svg" width="50" height="50"><text x="-20" y="50" font-size="90">M</text></svg>`)
	image := `<image width="50" height="50" href="` + url + `"/>`
	for name, body := range map[string]string{
		"image":      image,
		"mask-image": `<rect width="50" height="50" style="mask-image:url(&quot;` + url + `&quot;)"/>`,
		"mask":       `<mask id="m" style="mask-type:alpha">` + image + `</mask><rect width="50" height="50" mask="url(#m)"/>`,
		"pattern":    `<pattern id="p" width="1" height="1">` + image + `</pattern><rect width="50" height="50" fill="url(#p)"/>`,
	} {
		n := 0
		for y := 5; y < 100; y += 10 {
			for x := 5; x < 100; x += 10 {
				if alphaAt(t, rootSVG("", body), x, y) > 0 {
					n++
				}
			}
		}
		if n == 0 {
			t.Errorf("%s: no text", name)
		}
	}
}

// TestLayerBudget: what asks for too much is refused, not drawn for long.
func TestLayerBudget(t *testing.T) {
	big := "linear-gradient(red, blue)" + strings.Repeat(", linear-gradient(red, blue)", maxCSSLayers-1)
	body := strings.Repeat(`<rect width="100" height="100" style="mask:`+big+`"/>`, 20)
	if _, err := Parse([]byte(svgDoc(body))); err != ErrTooComplex {
		t.Errorf("%d masks: %v", 20*maxCSSLayers, err)
	}
	many := `<style>rect{mask:` + big + `}</style>` + strings.Repeat(`<rect width="1" height="1"/>`, 2000)
	if _, err := Parse([]byte(svgDoc(many))); err != ErrTooComplex {
		t.Errorf("%d masks of a unit: %v", 2000*maxCSSLayers, err)
	}
	stops := `<style>rect{mask:repeating-conic-gradient(red, blue 1e-3deg)}</style>` + strings.Repeat(`<rect width="1" height="1"/>`, 2000)
	if _, err := Parse([]byte(svgDoc(stops))); err != ErrTooComplex {
		t.Errorf("2000 masks with thousands of stops: %v", err)
	}
	// Tiny tiles and huge numbers are drawn at once.
	for _, l := range []string{
		"linear-gradient(red, blue) 0 0/1e-6px 1e-6px", "linear-gradient(red, blue) 0 0/1e9px 1e-9px space",
		"repeating-linear-gradient(red, blue 1e-5px)", "repeating-conic-gradient(red, blue 1e-5deg)", "repeating-radial-gradient(red 1e9px, blue calc(1e9px + 1px))",
		"radial-gradient(0px 1e9px, red, blue)", "linear-gradient(red -1e9%, blue 1e9%)", "conic-gradient(from 1e9turn, red -1e9%, blue 1e9%)",
	} {
		for _, p := range []string{"background", "mask"} {
			src := rootSVG(p+":"+l, `<rect width="50" height="50"/><rect width="50" height="50" style="mask:`+l+`"/>`)
			if n := len(drawn(t, src, Options{})); n > 1<<20 {
				t.Errorf("%s: %s: %d bytes of commands", p, l, n)
			}
		}
	}
}

// TestGradientStops: hints, stops outside the line and repetitions, on a line
// of 100 px.
func TestGradientStops(t *testing.T) {
	for s, want := range map[string]string{
		"linear-gradient(90deg, #000, #fff)":                            "0..100 0:0 1:1",
		"linear-gradient(90deg, #000 50px, #fff 20px)":                  "0..100 0:0 0.5:0 0.5:1 1:1",
		"linear-gradient(90deg, #000 -100%, #fff)":                      "-100..100 0:0 1:1",
		"linear-gradient(90deg, #000, 50%, #fff)":                       "0..100 0:0 1:1",
		"linear-gradient(90deg, #000, 0%, #fff)":                        "0..100 0:1 1:1",
		"linear-gradient(90deg, #000 0 20%, #888 , #888, #fff 80%)":     "0..100 0:0 0.2:0 0.4:0.53 0.6:0.53 0.8:1 1:1",
		"repeating-linear-gradient(90deg, #000 10px, #fff 30px)":        "10..30 repeat 0:0 1:1",
		"repeating-linear-gradient(90deg, #000 10px, #fff 10px)":        "solid 1",
		"repeating-radial-gradient(circle 100px, #000 10px, #fff 30px)": "r20 repeat 0:0.5 0.5:1 0.5:0 1:0.5",
		"radial-gradient(circle 100px, #000 -100%, #fff)":               "r100 0:0.5 1:1",
		"radial-gradient(circle 100px, #000, #fff 200%)":                "r200 0:0 1:1",
		"radial-gradient(circle 100px, #000 100%, #fff 100%)":           "r100 0:0 1:0 1:1",
		"radial-gradient(circle 0px, #000, #fff)":                       "solid 1",
		"conic-gradient(#000 -90deg, #fff 270deg)":                      "conic 0:0.25 0.75:1 1:1",
		"repeating-conic-gradient(#000, #fff 50%)":                      "conic 0:0 0.5:1 0.5:0 1:1",
		// So far that a span more is the same number.
		"repeating-radial-gradient(circle 9.313225746154785e-10px, #000 -536870912px, #fff calc(6400% - 536870912px))": "r0 repeat 0:0 1:1",
	} {
		a, repeat, err := parseLayerGradient(s, layerEnv{})
		if err != nil {
			t.Fatalf("%s: %v", s, err)
		}
		num := func(v float32) string {
			return strings.TrimSuffix(strings.TrimRight(fmt.Sprintf("%.2f", v+0), "0"), ".")
		}
		var got string
		var stops []gfx.GradientStop
		spread := func(s gfx.SpreadMode) string {
			if s == gfx.SpreadRepeat {
				return " repeat"
			}
			return ""
		}
		switch p := a.Paint(gfx.Rect{X1: 100, Y1: 100}, repeat).(type) {
		case gfx.Color:
			got = "solid " + num(p.R)
		case gfx.LinearGradient:
			got, stops = num(p.Start.X)+".."+num(p.End.X)+spread(p.Spread), p.Stops
		case gfx.RadialGradient:
			got, stops = "r"+num(p.Radius.X)+spread(p.Spread), p.Stops
		case gfx.ConicGradient:
			got, stops = "conic", p.Stops
		}
		for _, s := range stops {
			got += " " + num(s.Offset) + ":" + num(s.Color.R)
		}
		if got != want {
			t.Errorf("%s:\n got %s\nwant %s", s, got, want)
		}
	}
	// A hint puts the middle color where it is.
	a, _, _ := parseLayerGradient("linear-gradient(90deg, #000, 25%, #fff)", layerEnv{})
	for _, s := range a.Paint(gfx.Rect{X1: 100, Y1: 100}, false).(gfx.LinearGradient).Stops {
		if want := math.Sqrt(float64(s.Offset)); math.Abs(float64(s.Color.R)-want) > 1e-5 {
			t.Errorf("hint: %v at %v, want %v", s.Color.R, s.Offset, want)
		}
	}
}
