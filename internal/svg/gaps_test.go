package svg

import (
	"math"
	"strings"
	"testing"

	"github.com/kuronosu/tela/internal/gfx"
)

// Tests of the gaps the resvg cases showed (ADR-329); TestResvg checks the
// pixels.

func TestTransformOrigin(t *testing.T) {
	cases := []struct {
		in   string
		want [3]length
		ok   bool
	}{
		{"center", [3]length{{v: 50, u: uPercent}, {v: 50, u: uPercent}}, true},
		{"top", [3]length{{v: 50, u: uPercent}, {v: 0, u: uPercent}}, true},
		{"left", [3]length{{v: 0, u: uPercent}, {v: 50, u: uPercent}}, true},
		{"right bottom", [3]length{{v: 100, u: uPercent}, {v: 100, u: uPercent}}, true},
		{"bottom right", [3]length{{v: 100, u: uPercent}, {v: 100, u: uPercent}}, true},
		{"calc(10px + 5px) 1em", [3]length{{v: 15, u: uCalc}, {v: 1, u: uEm}}, true},
		{"25% top", [3]length{{v: 25, u: uPercent}, {v: 0, u: uPercent}}, true},
		{"100px 10px 5px", [3]length{{v: 100, u: uPx}, {v: 10, u: uPx}, {v: 5, u: uPx}}, true},
		{"bottom left 1em", [3]length{{v: 0, u: uPercent}, {v: 100, u: uPercent}, {v: 1, u: uEm}}, true},
		{"10px 10px 5%", [3]length{}, false},
		{"10 20", [3]length{{v: 10, u: uNone}, {v: 20, u: uNone}}, true},
		{"top 10px", [3]length{}, false},
		{"left right", [3]length{}, false},
		{"", [3]length{}, false},
		{"1 2 3 4", [3]length{}, false},
	}
	for _, c := range cases {
		got, ok := parseTransformOrigin(c.in)
		if ok != c.ok || (ok && got != c.want) {
			t.Errorf("%q: %v %v, want %v %v", c.in, got, ok, c.want, c.ok)
		}
	}
}

func TestCSSTransform(t *testing.T) {
	cases := []struct {
		in   string
		want gfx.Affine
		ok   bool
	}{
		{"scale(2)", gfx.Scale(2, 2), true},
		{"none", gfx.Identity, true},
		{"translate(10px, 20px)", gfx.Translate(10, 20), true},
		{"translateX(5px) translateY(6px)", gfx.Translate(5, 6), true},
		{"rotate(0.25turn)", gfx.Affine{0, 1, -1, 0, 0, 0}, true},
		{"rotate(90deg)", gfx.Affine{0, 1, -1, 0, 0, 0}, true},
		{"rotate(-90 10 10)", gfx.Affine{0, -1, 1, 0, 0, 20}, true},
		{"scale(2px)", gfx.Identity, false},
		{"translate(1em)", gfx.Translate(16, 0), true},
		{"bogus(1)", gfx.Identity, false},
		{"translate3d(10px, 20px, 5%)", gfx.Identity, false},
		{"translate3d(10px, 20px)", gfx.Identity, false},
		{"rotateZ(30)", gfx.Identity, false},
		{"scaleZ(2, 3)", gfx.Identity, false},
		{"rotate(10%)", gfx.Identity, false},
		{"rotateX(60)", gfx.Identity, false},
		{"rotateX(0)", gfx.Identity, true},
		{"perspective(-1px)", gfx.Identity, false},
		{"translateX(calc(1px + 1))", gfx.Identity, false},
		{"rotate3d(1, 1px, 0, 9deg)", gfx.Identity, false},
		{strings.Repeat("scale(1)", 300), gfx.Identity, false},
	}
	for _, c := range cases {
		ct, ok := parseCSSTransform(c.in)
		got := ct.about(origin{}, viewport{200, 100}, fonts{16, 16})
		if ok != c.ok {
			t.Errorf("%q: ok %v", c.in, ok)
			continue
		}
		for i := range got {
			if math.Abs(float64(got[i]-c.want[i])) > 1e-5 {
				t.Errorf("%q: %v, want %v", c.in, got, c.want)
				break
			}
		}
	}
}

func TestElementTransforms(t *testing.T) {
	cases := []struct{ name, body, want string }{
		{"origin", `<rect width="10" height="10" transform="scale(2)" transform-origin="50 50" fill="#00ff00"/>`, "affine=[2,0,0,2,-50,-50]"},
		{"css beats the attribute", `<rect width="10" height="10" transform="scale(3)" style="transform: translate(4px, 5px)" fill="#00ff00"/>`, "affine=[1,0,0,1,4,5]"},
		{"nested svg", `<svg x="1" y="2" width="10" height="10" transform="scale(2)"><rect width="10" height="10" fill="#00ff00"/></svg>`, "affine=[2,0,0,2,2,4]"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := dump(t, svgDoc(c.body), Options{})
			if !strings.Contains(got, c.want) {
				t.Errorf("want %s in\n%s", c.want, got)
			}
		})
	}
}

// TestTransformsAsChromium: CSS transforms, transform-box and its
// percentages, with the matrices of Chromium 159 (getScreenCTM) for a
// rectangle in a viewBox of 200x100.
func TestTransformsAsChromium(t *testing.T) {
	cases := []struct {
		attrs string
		want  gfx.Affine
	}{
		{`style="transform:rotateZ(30deg)"`, gfx.Affine{.866, .5, -.5, .866, 0, 0}},
		{`style="transform:ROTATEZ(30DEG)"`, gfx.Affine{.866, .5, -.5, .866, 0, 0}},
		{`style="transform:rotate3d(0,0,1,30deg)"`, gfx.Affine{.866, .5, -.5, .866, 0, 0}},
		{`style="transform:rotate3d(0,0,-2,30deg)"`, gfx.Affine{.866, -.5, .5, .866, 0, 0}},
		{`style="transform:rotate3d(0,0,0,30deg) translateX(3px)"`, gfx.Translate(3, 0)},
		{`style="transform:translate3d(10px,20px,5px)"`, gfx.Translate(10, 20)},
		{`style="transform:translate3d(10%,20%,5px)"`, gfx.Translate(20, 20)},
		{`style="transform:translateZ(5px) translateX(3px)"`, gfx.Translate(3, 0)},
		{`style="transform:scaleZ(3) translateX(3px)"`, gfx.Translate(3, 0)},
		{`style="transform:scale3d(2,3,4)"`, gfx.Scale(2, 3)},
		{`style="transform:scale3d(50%,2,1)"`, gfx.Scale(.5, 2)},
		{`style="transform:scale(calc(50%),calc(50% + 25%))"`, gfx.Scale(.5, .75)},
		{`style="transform:scale(calc(50% + 1px))" transform="scale(3)"`, gfx.Scale(3, 3)},
		{`style="transform:scale(50%)"`, gfx.Scale(.5, .5)},
		{`style="transform:matrix3d(1,2,0,0,3,4,0,0,0,0,9,0,5,6,8,1)"`, gfx.Affine{1, 2, 3, 4, 5, 6}},
		// 3D: the flat part of the product with the origin, its perspective dropped.
		{`style="transform:rotateX(60deg)"`, gfx.Scale(1, .5)},
		{`style="transform:perspective(100px) rotateY(60deg)"`, gfx.Scale(.5, 1)},
		{`style="transform:perspective(100px) translateZ(50px)"`, gfx.Identity},
		{`style="transform:rotateY(60deg) translate3d(20px,0,20px)"`, gfx.Affine{.5, 0, 0, 1, 27.32, 0}},
		{`style="transform:rotateX(180deg) translateY(-50px)"`, gfx.Affine{1, 0, 0, -1, 0, 50}},
		{`style="transform:rotateY(180deg) rotateY(180deg)"`, gfx.Identity},
		{`style="font-size:20px;transform:rotateY(60deg) translateZ(2em)"`, gfx.Affine{.5, 0, 0, 1, 34.641, 0}},
		{`style="transform:scale3d(1,1,2) rotateY(60deg) translateZ(10px)"`, gfx.Affine{.5, 0, 0, 1, 8.66, 0}},
		{`style="transform:rotateX(60deg);transform-origin:center"`, gfx.Affine{1, 0, 0, .5, 0, 25}},
		{`style="transform:perspective(100px) rotateY(60deg);transform-origin:50px 50px"`, gfx.Affine{.933, .433, 0, 1, 3.349, -21.651}},
		{`style="transform:translate(50px,50px) perspective(100px) rotateY(60deg) translate(-50px,-50px)"`, gfx.Affine{.933, .433, 0, 1, 3.349, -21.651}},
		{`style="transform:translate(50px,50px) perspective(100px) translateZ(50px) translate(-50px,-50px)"`, gfx.Translate(-25, -25)},
		// calc() and the units of the font.
		{`style="font-size:20px;transform:translate(1em,.5ex)"`, gfx.Translate(20, 5)},
		{`style="transform:translateX(calc(10% - 5px))"`, gfx.Translate(15, 0)},
		{`style="transform:rotate(calc(45deg*2)) scale(calc(1 + 1))"`, gfx.Affine{0, 2, -2, 0, 0, 0}},
		{`style="transform:translate(10%,20%)"`, gfx.Translate(20, 20)},
		{`style="transform:translate(50%)"`, gfx.Translate(100, 0)},
		{`style="transform:translateX(10%) scale(2) translateY(10%)"`, gfx.Affine{2, 0, 0, 2, 20, 20}},
		{`style="transform:scale(2) translate(10%,10%)"`, gfx.Affine{2, 0, 0, 2, 40, 20}},
		{`style="transform:rotate(30deg);transform-origin:center"`, gfx.Affine{.866, .5, -.5, .866, 38.397, -43.301}},
		{`style="transform:rotate(30deg);transform-box:fill-box"`, gfx.Affine{.866, .5, -.5, .866, 17.679, -5.981}},
		{`style="transform:rotate(30deg);transform-box:fill-box;transform-origin:center"`, gfx.Affine{.866, .5, -.5, .866, 25.359, -14.641}},
		{`style="transform:rotate(30deg);transform-box:fill-box;transform-origin:5px 100%"`, gfx.Affine{.866, .5, -.5, .866, 28.349, -5.801}},
		{`style="transform:translate(50%,10%);transform-box:fill-box"`, gfx.Translate(20, 2)},
		{`style="transform-box:fill-box;transform-origin:center" transform="rotate(30)"`, gfx.Affine{.866, .5, -.5, .866, 25.359, -14.641}},
		{`style="transform-box:fill-box;transform-origin:right bottom" transform="scale(2)"`, gfx.Affine{2, 0, 0, 2, -60, -50}},
		{`transform-box="fill-box" transform-origin="center" transform="rotate(30)"`, gfx.Affine{.866, .5, -.5, .866, 38.397, -43.301}},
		// translate, rotate and scale, before transform.
		{`style="translate:10px"`, gfx.Affine{1, 0, 0, 1, 10, 0}},
		{`style="translate:10% 20%"`, gfx.Affine{1, 0, 0, 1, 20, 20}},
		{`style="translate:10% 20% 5px"`, gfx.Affine{1, 0, 0, 1, 20, 20}},
		{`style="translate:10px, 20px"`, gfx.Affine{1, 0, 0, 1, 0, 0}},
		{`style="translate:0 5px"`, gfx.Affine{1, 0, 0, 1, 0, 5}},
		{`style="translate:3 5px" transform="translate(7)"`, gfx.Affine{1, 0, 0, 1, 7, 0}},
		{`style="translate:min(1em, 50%) calc(10% + 1px);font-size:20px"`, gfx.Affine{1, 0, 0, 1, 20, 11}},
		{`style="rotate:90deg"`, gfx.Affine{0, 1, -1, 0, 0, 0}},
		{`style="rotate:.25turn z"`, gfx.Affine{0, 1, -1, 0, 0, 0}},
		{`style="rotate:60deg x"`, gfx.Affine{1, 0, 0, 0.5, 0, 0}},
		{`style="rotate:Y 60deg"`, gfx.Affine{0.5, 0, 0, 1, 0, 0}},
		{`style="rotate:0 0 2 90deg"`, gfx.Affine{0, 1, -1, 0, 0, 0}},
		{`style="rotate:90deg 0 0 -1"`, gfx.Affine{0, -1, 1, 0, 0, 0}},
		{`style="rotate:90"`, gfx.Affine{1, 0, 0, 1, 0, 0}},
		{`style="scale:2"`, gfx.Affine{2, 0, 0, 2, 0, 0}},
		{`style="scale:50% 3"`, gfx.Affine{0.5, 0, 0, 3, 0, 0}},
		{`style="scale:2 3 4"`, gfx.Affine{2, 0, 0, 3, 0, 0}},
		{`style="scale:2px"`, gfx.Affine{1, 0, 0, 1, 0, 0}},
		{`style="scale:2;scale:none"`, gfx.Affine{1, 0, 0, 1, 0, 0}},
		{`style="scale:2;scale:none foo"`, gfx.Affine{2, 0, 0, 2, 0, 0}},
		{`style="translate:10px;rotate:90deg;scale:2 3;transform:translateX(5px)"`, gfx.Affine{0, 2, -3, 0, 10, 10}},
		{`style="transform:translateX(5px);scale:2 3;rotate:90deg;translate:10px"`, gfx.Affine{0, 2, -3, 0, 10, 10}},
		{`style="translate:10px;scale:2" transform="translate(5)"`, gfx.Affine{2, 0, 0, 2, 20, 0}},
		{`style="translate:10px;scale:2;transform:none" transform="translate(5)"`, gfx.Affine{2, 0, 0, 2, 10, 0}},
		{`style="translate:10px;rotate:30deg;scale:2 3;transform-origin:center"`, gfx.Affine{1.732, 1, -1.5, 2.598, 11.795, -179.904}},
		{`style="translate:50%;rotate:30deg;scale:2 3;transform-origin:center;transform-box:fill-box"`, gfx.Affine{1.732, 1, -1.5, 2.598, 50.718, -103.923}},
		{`style="translate:50% 10%;scale:2;transform:rotate(30deg);transform-origin:right 25%;transform-box:fill-box"`, gfx.Affine{1.732, 1, -1, 1.732, 11.077, -83.622}},
		{`style="rotate:x 60deg;transform:rotateX(60deg)"`, gfx.Affine{1, 0, 0, -0.5, 0, 0}},
		{`style="translate:0 0 20px;rotate:y 60deg;transform:translateZ(20px)"`, gfx.Affine{0.5, 0, 0, 1, 17.321, 0}},
		{`translate="10px" rotate="90deg" scale="2"`, gfx.Affine{1, 0, 0, 1, 0, 0}},
	}
	check := func(body string, want gfx.Affine) {
		d := mustParse(t, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="-10 -20 200 100">`+body+`</svg>`)
		l := d.Record(Options{})
		got := gfx.Identity
		for i := range l.Len() {
			if p, ok := l.At(i).(gfx.PushTransform); ok {
				got = got.Mul(p.Affine)
			}
		}
		for i := range got {
			if math.Abs(float64(got[i]-want[i])) > 2e-3 {
				t.Errorf("%s: %v, want %v", body, got, want)
				break
			}
		}
	}
	for _, c := range cases {
		check(`<rect x="20" y="30" width="40" height="20" `+c.attrs+`/>`, c.want)
	}
	center := ` style="transform-box:fill-box;transform-origin:center" transform="rotate(30)"`
	check(`<g`+center+`><rect x="20" y="30" width="40" height="20"/><circle cx="80" cy="60" r="5"/></g>`, gfx.Affine{.866, .5, -.5, .866, 30.784, -19.886})
	check(`<g style="rotate:30deg;transform-box:fill-box;transform-origin:center"><rect x="20" y="30" width="40" height="20"/><circle cx="80" cy="60" r="5"/></g>`, gfx.Affine{.866, .5, -.5, .866, 30.784, -19.886})
	check(`<defs><rect id="r" width="40" height="20"/></defs><use href="#r"`+center+`/>`, gfx.Affine{.866, .5, -.5, .866, 7.679, -8.66})
}

func TestRootTransform(t *testing.T) {
	d := mustParse(t, `<svg xmlns="http://www.w3.org/2000/svg" width="200" height="100" viewBox="0 0 100 50" transform="scale(0.5)"><rect width="1" height="1"/></svg>`)
	got := d.Transform(gfx.RectXYWH(0, 0, 200, 100))
	// The viewBox scales by 2; the root's scale(0.5) about the center of
	// its 200x100 size.
	want := gfx.Affine{1, 0, 0, 1, 50, 25}
	if got != want {
		t.Errorf("Transform = %v, want %v", got, want)
	}
}

func TestConditionsOutsideSwitch(t *testing.T) {
	got := dump(t, svgDoc(`<rect systemLanguage="ru-RU" fill="#ff0000" width="1" height="1"/><rect systemLanguage="en-US" fill="#00ff00" width="1" height="1"/>`), Options{})
	if strings.Contains(got, "#ff0000") || !strings.Contains(got, "#00ff00") {
		t.Errorf("systemLanguage:\n%s", got)
	}
}

func TestMarkupEntities(t *testing.T) {
	src := `<!DOCTYPE svg [
	<!ENTITY R "<rect width='1' height='1' fill='#00ff00'/>">
	<!ENTITY c "#0000ff">
]>
<svg xmlns="http://www.w3.org/2000/svg"><g>&R;&R;</g><rect width="2" height="2" fill="&c;"/></svg>`
	got := dump(t, src, Options{})
	if strings.Count(got, "paint=#00ff00") != 2 || !strings.Contains(got, "paint=#0000ff") {
		t.Errorf("entities:\n%s", got)
	}
	// White space before the DOCTYPE's end; brackets in values and comments.
	src = `<!DOCTYPE svg [ <!-- it's ]> --> <!ENTITY b "a]>b"> <!ENTITY R "<rect width='1' height='1' fill='#00ff00'/>"> ] >
<svg xmlns="http://www.w3.org/2000/svg">&R;&R;</svg>`
	if got := dump(t, src, Options{}); strings.Count(got, "paint=#00ff00") != 2 {
		t.Errorf("white space before the end of the DOCTYPE:\n%s", got)
	}
	big := `<!DOCTYPE svg [<!ENTITY R "<g>` + strings.Repeat("<g/>", 1000) + `</g>">]><svg xmlns="http://www.w3.org/2000/svg">` +
		strings.Repeat("&R;", 300) + `</svg>`
	if _, err := Parse([]byte(big)); err != ErrTooComplex {
		t.Errorf("expansion beyond the budget: err = %v", err)
	}
}

func TestMaskModeAndBackground(t *testing.T) {
	m := `<mask id="m"><rect width="10" height="10" fill="#000000"/></mask>`
	for _, c := range []struct{ style, want string }{
		{"", "mask=luminance"},
		{"mask-mode: alpha", "mask=alpha"},
		{"mask-mode: alpha, luminance", "mask=alpha"},
		{"mask-mode: alpha, bogus", "mask=luminance"},
	} {
		got := dump(t, svgDoc(m+`<rect width="10" height="10" mask="url(#m)" style="`+c.style+`"/>`), Options{})
		if !strings.Contains(got, c.want) {
			t.Errorf("%q: want %s in\n%s", c.style, c.want, got)
		}
	}
	got := drawn(t, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="-5 -5 10 10" style="background-color: #0000ff"/>`, Options{})
	if !strings.Contains(got, "paint=#0000ff") || !strings.Contains(got, "FillRect") {
		t.Errorf("background:\n%s", got)
	}
}

// TestPaintTransformCSS: CSS transforms a gradient or a pattern, and beats its
// attribute (Chromium 159).
func TestPaintTransformCSS(t *testing.T) {
	for style, want := range map[string]string{
		"": "(10,0)->(110,0)", "transform:scale(.5)": "(0,0)->(50,0)", "translate:20px": "(30,0)->(130,0)", "transform:bogus": "(10,0)->(110,0)",
	} {
		got := dump(t, svgDoc(`<linearGradient id="g" gradientTransform="translate(10)" gradientUnits="userSpaceOnUse" style="`+style+`"><stop/><stop offset="1" stop-color="red"/></linearGradient><rect width="9" height="9" fill="url(#g)"/>`), Options{})
		if !strings.Contains(got, want) {
			t.Errorf("%q: want %s in\n%s", style, want, got)
		}
	}
	got := dump(t, svgDoc(`<pattern id="p" width="9" height="9" patternUnits="userSpaceOnUse" patternTransform="scale(3)" style="scale:2"><path d="M0 0H5V5"/></pattern><rect width="9" height="9" fill="url(#p)"/>`), Options{})
	if !strings.Contains(got, "[6,0,0,6,0,0]") {
		t.Errorf("pattern:\n%s", got)
	}
}

func TestLinearRGBStops(t *testing.T) {
	stops := linearRGBStops([]gfx.GradientStop{{Offset: 0, Color: gfx.Color{R: 1, A: 1}}, {Offset: 1, Color: gfx.Color{G: 1, A: 1}}})
	if len(stops) < 10 {
		t.Fatalf("%d stops", len(stops))
	}
	// The midpoint of red to green in linearRGB is about 0.735 in sRGB.
	for _, s := range stops {
		if s.Offset == 0.5 && math.Abs(float64(s.Color.R)-0.7354) > 0.002 {
			t.Errorf("midpoint %v", s.Color)
		}
	}
	got := dump(t, svgDoc(`<mask id="m" color-interpolation="linearRGB"><rect width="10" height="10" fill="#808080"/></mask><rect width="10" height="10" mask="url(#m)"/>`), Options{})
	if !strings.Contains(got, "luminance(5 cmds") {
		t.Errorf("a linearRGB mask converts its content:\n%s", got)
	}
}

func TestStrokeLinear(t *testing.T) {
	var p gfx.Path
	p.MoveTo(gfx.Pt(20, 160))
	p.CubicTo(gfx.Pt(20.1, 160), gfx.Pt(160, 20), gfx.Pt(160.1, 20))
	got, ok := strokeLinear(p)
	if !ok {
		t.Fatal("a cubic along a line is not stroked as lines")
	}
	for _, v := range got.Verbs() {
		if v == gfx.CubicTo {
			t.Errorf("a cubic is left: %v", got)
		}
	}
	var c gfx.Path
	c.MoveTo(gfx.Pt(0, 0))
	c.CubicTo(gfx.Pt(0, 50), gfx.Pt(100, 50), gfx.Pt(100, 0))
	if _, ok := strokeLinear(c); ok {
		t.Error("a curved cubic is stroked as lines")
	}
}

func TestPathLengthDashes(t *testing.T) {
	got := dump(t, svgDoc(`<path d="M0 0H100" stroke="#000000" stroke-dasharray="1 1" stroke-dashoffset="1" pathLength="10"/>`), Options{})
	if !strings.Contains(got, "dashes=[10,10] dashOffset=10") {
		t.Errorf("pathLength scales the dashes:\n%s", got)
	}
	got = dump(t, svgDoc(`<path d="M0 0H100" stroke="#000000" stroke-dasharray="1 1" pathLength="0"/>`), Options{})
	if strings.Contains(got, "dashes") {
		t.Errorf("pathLength 0 drops the dashes:\n%s", got)
	}
}

func TestBlendAndIsolation(t *testing.T) {
	got := dump(t, svgDoc(`<rect width="1" height="1" style="mix-blend-mode: multiply"/><g style="isolation: isolate"><rect width="1" height="1"/></g><rect width="1" height="1" mix-blend-mode="screen" isolation="isolate"/>`), Options{})
	if strings.Count(got, "PushLayer") != 2 || !strings.Contains(got, "blend=multiply") || strings.Contains(got, "screen") {
		t.Errorf("mix-blend-mode and isolation in CSS only:\n%s", got)
	}
	d := mustParse(t, svgDoc(`<rect width="1" height="1" style="mix-blend-mode: multiply"/>`))
	b := gfx.NewBuilder()
	d.Draw(b, gfx.RectXYWH(0, 0, 10, 10), Options{})
	if l := b.Finish().String(); strings.Count(l, "PushLayer") != 2 {
		t.Errorf("a document with blend modes is drawn isolated:\n%s", l)
	}
}

func TestMarkerCycleThroughUse(t *testing.T) {
	// usvg copies a use's target: the copy in marker1 draws marker2,
	// whose copy draws no marker (its references close cycles).
	src := `<marker id="m1" markerWidth="6" markerHeight="6"><use href="#p1"/></marker>
<marker id="m2" markerWidth="6" markerHeight="6"><use href="#p1"/></marker>
<defs><path id="p1" d="M1 1 5 3" stroke="#0000ff" marker-start="url(#m1)" marker-end="url(#m2)"/></defs>
<path d="M10 10 L90 90" stroke="#008000" marker-start="url(#m1)" marker-end="url(#m2)"/>`
	got := dump(t, svgDoc(src), Options{})
	if n := strings.Count(got, "paint=#0000ff"); n != 3 {
		t.Errorf("the marker path is stroked %d times, want 3:\n%s", n, got)
	}
}

func TestDecorationPaintOrder(t *testing.T) {
	got := dump(t, svgDoc(`<text x="10" y="50" fill="#008000" stroke="#0000ff" paint-order="stroke" text-decoration="underline">T</text>`), Options{Fonts: stdFonts()})
	// The underline is the first part: stroked, then filled.
	s, f := strings.Index(got, "StrokePath"), strings.Index(got, "FillPath")
	if s < 0 || f < 0 || s > f {
		t.Errorf("the underline takes the paint-order of the text:\n%s", got)
	}
}

func TestMarkerCycleThroughNestedUses(t *testing.T) {
	// The copies of p1 under ua and under ub (both through u2) are
	// different copies, as in usvg: marker1 is visited first, and its copy
	// of p1 closes a cycle, so it draws no marker; marker2's copy of p1
	// draws marker1, whose copy of p1 draws no marker. A cut keyed by the
	// innermost use (u2) alone would cut both copies.
	src := `<marker id="m1" markerWidth="6" markerHeight="6"><use id="ua" href="#g1"/></marker>
<marker id="m2" markerWidth="6" markerHeight="6"><use id="ub" href="#g1"/></marker>
<defs><g id="g1"><use id="u2" href="#p1"/></g>
<path id="p1" d="M1 1 5 3" stroke="#0000ff" marker-start="url(#m1)"/></defs>
<path d="M10 10 L90 90" stroke="#008000" marker-start="url(#m2)"/>`
	got := dump(t, svgDoc(src), Options{})
	if n := strings.Count(got, "paint=#0000ff"); n != 2 {
		t.Errorf("the marker path is stroked %d times, want 2:\n%s", n, got)
	}
}

func TestMaskCycleThroughNestedUses(t *testing.T) {
	// As TestMarkerCycleThroughNestedUses, with masks: mask1's copy of r1
	// closes a cycle and is not masked; mask2's copy of r1 is masked by
	// mask1, whose copy of r1 is not.
	src := `<mask id="k1"><use id="ua" href="#g1"/></mask>
<mask id="k2"><use id="ub" href="#g1"/></mask>
<defs><g id="g1"><use id="u2" href="#r1"/></g>
<rect id="r1" width="50" height="50" fill="#0000ff" mask="url(#k1)"/></defs>
<rect width="100" height="100" fill="#008000" mask="url(#k2)"/>`
	// Count the fills of r1 through the masks' lists.
	blue := gfx.MustParseHex("#0000ff")
	var count func(l *gfx.DisplayList) int
	count = func(l *gfx.DisplayList) int {
		n := 0
		for i := 0; l != nil && i < l.Len(); i++ {
			switch c := l.At(i).(type) {
			case gfx.FillPath:
				if c.Paint == gfx.Paint(blue) {
					n++
				}
			case gfx.PushLayer:
				n += count(c.Mask.List)
			}
		}
		return n
	}
	l := mustParse(t, svgDoc(src)).Record(Options{})
	if n := count(l); n != 2 {
		t.Errorf("the masked rect is filled %d times, want 2:\n%s", n, l)
	}
}
