package svg

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/kuronosu/tela/internal/gfx"
)

// bounds returns the bounding boxes of the shapes that body draws, in a
// drawing of 100x100 with a font of 10 px.
func bounds(t *testing.T, body string) []gfx.Rect {
	t.Helper()
	d := mustParse(t, `<svg xmlns="http://www.w3.org/2000/svg" width="100" height="100" font-size="10">`+body+`</svg>`)
	var out []gfx.Rect
	m := []gfx.Affine{gfx.Identity}
	l := d.Record(Options{CurrentColor: gfx.Black})
	if l == nil {
		return nil
	}
	for i := range l.Len() {
		switch c := l.At(i).(type) {
		case gfx.PushTransform:
			m = append(m, m[len(m)-1].Mul(c.Affine))
		case gfx.PopTransform:
			m = m[:len(m)-1]
		case gfx.FillPath:
			out = append(out, m[len(m)-1].TransformRect(c.Path.Bounds()))
		}
	}
	return out
}

// TestLengthsAsChromium: the geometry properties and calc(), with the boxes
// that Chromium 159 draws.
func TestLengthsAsChromium(t *testing.T) {
	r := gfx.RectXYWH
	img := ` height="20" preserveAspectRatio="none" href="data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' width='4' height='4'%3E%3Crect width='4' height='4'/%3E%3C/svg%3E"`
	for _, c := range []struct {
		body string
		want gfx.Rect // empty: nothing is drawn
	}{
		{`<rect x="10" y="10" width="20" height="20" style="x:5;y:1em;width:40px;height:50%"/>`, r(5, 10, 40, 50)},
		{`<circle r="5" style="cx:30px;cy:calc(10px + 20%);r:10px"/>`, r(20, 20, 20, 20)},
		{`<ellipse rx="1" ry="1" style="cx:30px;cy:30px;rx:20px;ry:10px"/>`, r(10, 20, 40, 20)},
		{`<style>rect{width:30px} #a{width:50px}</style><rect id="a" width="5" height="20"/>`, r(0, 0, 50, 20)},
		{`<rect x="10" y="10" width="20" height="20" style="width:-5px"/>`, r(10, 10, 20, 20)},
		{`<rect x="10" y="10" width="20" height="20" style="width:foo"/>`, r(10, 10, 20, 20)},
		{`<rect width="20" height="20" style="width:calc(5px - 9px)"/>`, gfx.Rect{}},
		{`<rect width="20" height="20" style="width:auto"/>`, gfx.Rect{}},
		{`<style>path{d:path("M0 0H40V20H0Z")}</style><path/>`, r(0, 0, 40, 20)},
		{`<path d="M0 0H40V20H0Z" style="d:none"/>`, gfx.Rect{}},
		{`<path d="M0 0H40V20H0Z" style="d:path('M0 0H50V50 bogus')"/>`, r(0, 0, 40, 20)},
		{`<path d="M0 0H40V20H0Z" style="d:path('H50V50')"/>`, r(0, 0, 40, 20)},
		{`<path d="M0 0H40V20H0Z" style="d:path('')"/>`, gfx.Rect{}},
		{`<defs><rect width="20" height="20" id="a"/></defs><use href="#a" x="10" style="x:50px;y:5px;width:9px"/>`, r(50, 5, 20, 20)},
		{`<svg width="20" height="20" x="5" style="width:40px;x:30px"><rect width="100%" height="100%"/></svg>`, r(5, 0, 20, 20)},
		{`<image width="20" style="width:40px;x:30px"` + img + `/>`, r(30, 0, 40, 20)},
		{`<image width="20" style="width:auto"` + img + `/>`, r(0, 0, 20, 20)},

		{`<rect width="calc(10px + 30%)" height="20"/>`, r(0, 0, 40, 20)},
		{`<rect width="calc(1px + 1)" height="20"/>`, gfx.Rect{}},
		{`<rect width="CALC( (10px + (1em * 2)) / 2 )" height="20"/>`, r(0, 0, 15, 20)},
		{`<rect width="calc(10px - -5px)" height="20"/>`, r(0, 0, 15, 20)},
		{`<rect width="calc(10px -5px)" height="20"/>`, gfx.Rect{}},
		{`<rect width="calc(5px+1em)" height="20"/>`, gfx.Rect{}},
		{`<rect width="calc(10px * 2px)" height="20"/>`, gfx.Rect{}},
		{`<rect width="calc(2*(10px + 5px)*.5)" height="calc(30)"/>`, r(0, 0, 15, 30)},
		{`<rect width="20" height="20" style="width:calc(30);height:30;x:calc(5)"/>`, r(5, 0, 20, 30)},
		{`<rect width="1em" height="20" style="font-size:calc(30)"/>`, r(0, 0, 10, 20)},

		{`<rect width="min(30px, 50%)" height="max(30px, 50%)"/>`, r(0, 0, 30, 50)},
		{`<rect width="MIN( 90px , 4em, 50% )" height="20"/>`, r(0, 0, 40, 20)},
		{`<rect width="clamp(10px, 5%, 30px)" height="clamp(10px, 50%, 30px)"/>`, r(0, 0, 10, 30)},
		{`<rect width="clamp(40px, 50%, 30px)" height="20"/>`, r(0, 0, 40, 20)},
		{`<rect width="calc(2 * min(10px, 50%) - max(1px, 1%, .1em) * 3 + 1em)" height="20"/>`, r(0, 0, 27, 20)},
		{`<rect width="calc(50px - min(10px, 50%))" height="calc(min(6, 8) * 5px)"/>`, r(0, 0, 40, 30)},
		{`<rect width="min(calc(1em + 5%), max(1px, min(20px, 90%)))" height="20"/>`, r(0, 0, 15, 20)},
		{`<rect width="clamp(none, 5em, 30px)" height="clamp( 10px , 5% , none )"/>`, r(0, 0, 30, 10)},
		{`<rect width="min(20)" height="20"/>`, r(0, 0, 20, 20)},
		{`<rect width="20" height="20" style="width:min(30, 40);height:30px"/>`, r(0, 0, 20, 30)},
		{`<rect width="20" height="20" style="width:min(30px, 4);height:max(30px)"/>`, r(0, 0, 20, 30)},
		{`<rect width="20" height="20" style="width:min(10px, -5%)"/>`, gfx.Rect{}},
		{`<rect width="30" height="20" style="width:min(1em, 50%);font-size:min(2em, 300%)"/>`, r(0, 0, 20, 20)},
		{`<g style="font-size:20px"><rect style="width:max(1em, 1rem);height:min(1em, 1rem)"/></g>`, r(0, 0, 20, 10)},
		{`<rect width="20" height="20" style="transform:translate(min(50%, 30px), max(1em, 1px)) scale(min(2, 3), max(50%, 100%))"/>`, r(30, 10, 40, 20)},
		{`<rect width="20" height="20" style="transform:rotate(max(.25turn, 10deg))"/>`, r(-20, 0, 20, 20)},
		{`<rect width="20" height="20" style="transform:scale(min(2px, 3px))"/>`, r(0, 0, 20, 20)},
	} {
		got := bounds(t, c.body)
		if c.want.Empty() {
			if len(got) != 0 && !got[0].Empty() {
				t.Errorf("%s: draws %v", c.body, got)
			}
			continue
		}
		if len(got) != 1 || !near(got[0], c.want) {
			t.Errorf("%s: %v, want %v", c.body, got, c.want)
		}
	}
}

func near(a, b gfx.Rect) bool {
	d := func(x, y float32) bool { return x-y < 1e-2 && y-x < 1e-2 }
	return d(a.X0, b.X0) && d(a.Y0, b.Y0) && d(a.X1, b.X1) && d(a.Y1, b.Y1)
}

func TestCalcLimits(t *testing.T) {
	for _, s := range []string{
		"calc(", "calc()", "calc(1px", "calc(1px +", "calc(1px + )", "calc(1px / 0)", "calc(1 / 1px)", "calc(1px + 1deg)",
		"calc(1e30px * 1e30)", "min()", "min(1px,)", "min(1px 2px)", "max(1px, 1)", "clamp(1px, 2px)", "clamp(1px, none, 2px)", "clamp(none, 1px)", "min(none, 1px)", "clamp(1px, 2px, none", "clamp(1px, 2px, 3px, 4px)", "min(1px, 2deg)", "calc(1px, 2px)", "calc((1px, 2px))", "round(1px, 2px)", "min(1px",
		"calc(1px) x",
		strings.Repeat("calc(", 1000) + "1px" + strings.Repeat(")", 1000),
		"calc(" + strings.Repeat("1px + ", maxCalcLen/6) + "1px)",
	} {
		if l, ok := parseLength(s); ok {
			t.Errorf("%.40q: %v, want none", s, l)
		}
	}
	got := dump(t, svgDoc(`<path d="M0 0L9 9" stroke="#000" stroke-width="calc(5px * 2 - 3px)" fill="none"/>`), Options{})
	if !strings.Contains(got, "width=7") {
		t.Errorf("stroke-width:\n%s", got)
	}
	// Fonts are those of the element that declares it, the viewport that of the
	// one that draws.
	got = dump(t, svgDoc(`<g font-size="20" stroke-width="min(1em, 50%, 300px)"><path d="M0 0L9 9" stroke="#000" fill="none" font-size="1"/></g>`), Options{})
	if !strings.Contains(got, "width=20") {
		t.Errorf("stroke-width:\n%s", got)
	}
	got = dump(t, svgDoc(`<path d="M0 0L9 9H9" fill="#000" opacity="max(calc(1 / 4), .1)" style="fill-opacity:clamp(10%, 50%, 90%);opacity:min(1px, 1);opacity:clamp(10%, 50%, 1)"/>`), Options{})
	if !strings.Contains(got, "#00000020") {
		t.Errorf("opacity:\n%s", got)
	}
	// Products inside functions do not reach the infinite.
	l, ok := parseLength(strings.Repeat("calc(1e9 * min(1%, ", 8) + "9px" + strings.Repeat("))", 8))
	if v := l.resolve(axisX, viewport{1e9, 1e9}, fonts{}); !ok || v != v || v > 1e20 {
		t.Errorf("nested products: %v %v", v, ok)
	}
	// A negative result is 0 where negative values are not allowed.
	if got := dump(t, svgDoc(`<path d="M0 0L9 9" stroke="#000" stroke-width="calc(1px - 9px)" fill="none"/>`), Options{}); got != "" {
		t.Errorf("a negative stroke width is drawn:\n%s", got)
	}
}

// TestMaskShorthand: which values name the mask, as Chromium 159.
func TestMaskShorthand(t *testing.T) {
	for _, c := range []struct {
		attrs string
		want  bool
	}{
		{`mask="url(#m) no-repeat"`, true},
		{`style="mask:no-repeat url(#m) center/cover add border-box"`, true},
		{`style="mask-image:url(#m)"`, true},
		{`mask-image="url(#m)"`, false},
		{`style="mask:url(#m);mask-image:none"`, false},
		{`style="mask:url(#m);mask-image:url(#m) foo"`, true},
		{`style="mask:url(#m) foo"`, false},
		{`style="mask:url(#m) url(#m)"`, false},
		{`style="mask:url(#m) repeat no-repeat round"`, false},
		{`mask="url(#m)" style="mask:repeat-x"`, false},
	} {
		d := mustParse(t, svgDoc(`<mask id="m"><rect width="5" height="5" fill="#fff"/></mask><rect width="9" height="9" `+c.attrs+`/>`))
		if got := masked(d); got != c.want {
			t.Errorf("%s: masked %v, want %v", c.attrs, got, c.want)
		}
	}
	for s, want := range map[string]uint8{"url(#m) alpha": maskModeAlpha, "luminance none": maskModeLuminance, "url(#m)": maskModeSource} {
		if _, mode, ok := parseMask(s); !ok || mode != want {
			t.Errorf("%s: mode %d %v, want %d", s, mode, ok, want)
		}
	}
}

func masked(d *Doc) bool {
	l := d.Record(Options{CurrentColor: gfx.Black})
	for i := range l.Len() {
		if p, ok := l.At(i).(gfx.PushLayer); ok && p.Mask.List != nil {
			return true
		}
	}
	return false
}

// TestBackgroundShorthand: the root's background as Chromium 159 draws it.
func TestBackgroundShorthand(t *testing.T) {
	for style, want := range map[string]string{
		"background:#ff0000":                            "#ff0000",
		"background:#0000ff no-repeat":                  "#0000ff",
		"background:url(x.png) #ff0000 center/cover":    "#ff0000",
		"background:none, #0000ff":                      "#0000ff",
		"background:rgb(255 0 0 / 1) fixed":             "#ff0000",
		"background:#ff0000, #0000ff":                   "",
		"background:#ff0000 #0000ff":                    "",
		"background:#ff0000 foo":                        "",
		"background-color:#ff0000;background:none":      "",
		"background:#ff0000;background-color:foo":       "#ff0000",
		"background:#ff0000;background:url(a.png)":      "",
		"color:#ff0000;background:currentColor":         "#ff0000",
		"background:linear-gradient(red, blue) #ff0000": "#ff0000",
	} {
		got := dump(t, `<svg xmlns="http://www.w3.org/2000/svg" width="50" height="50" style="`+style+`"/>`, Options{})
		if (got != "") != (want != "") || !strings.Contains(got, want) {
			t.Errorf("%s: want %q, got\n%s", style, want, got)
		}
	}
}

func TestNestedEntities(t *testing.T) {
	dtd := func(s, body string) string {
		return `<!DOCTYPE svg [` + s + `]><svg xmlns="http://www.w3.org/2000/svg" width="100" height="100">` + body + `</svg>`
	}
	for _, c := range []struct{ name, src, want string }{
		{"nested", dtd(`<!ENTITY c "&b;0"><!ENTITY b "&a;0"><!ENTITY a "1">`, `<rect width="&b;" height="&c;" fill="#00ff00"/>`), "#00ff00"},
		{"in markup", dtd(`<!ENTITY e "<rect width='9' height='9' fill='&f;'/>"><!ENTITY f "#00ff00">`, `&e;`), "#00ff00"},
		{"markup in markup", dtd(`<!ENTITY g "<g>&e;</g>"><!ENTITY e "<rect width='9' height='9' fill='#00ff00'/>">`, `&g;`), "#00ff00"},
		{"character references", dtd(`<!ENTITY e "&#60;rect width='9' height='9' fill='&#x23;00ff00'/>">`, `&e;`), "#00ff00"},
		{"after a comment", `<!-- <!DOCTYPE svg [ -->` + dtd(`<!ENTITY e "<rect width='9' height='9' fill='&f;'/>"><!ENTITY f "#00ff00">`, `&e;`), "#00ff00"},
		{"a cycle that nothing uses", dtd(`<!ENTITY a "&b;"><!ENTITY b "&a;">`, `<rect width="9" height="9" fill="#00ff00"/>`), "#00ff00"},
	} {
		if got := dump(t, c.src, Options{}); !strings.Contains(got, c.want) {
			t.Errorf("%s: want %s, got\n%s", c.name, c.want, got)
		}
	}
	if m, _, err := declareEntities(`DOCTYPE svg [<!ENTITY a "x &#38;amp; y"><!ENTITY b "&#65;&#38;#66;&amp;lt;">]`, nil); err != nil || m["a"] != "x & y" || m["b"] != "AB&lt;" {
		t.Errorf("references: %q, %v", m, err)
	}
	if _, err := Parse([]byte(dtd(`<!ENTITY a "&b;"><!ENTITY b "&a;">`, `<desc>&a;</desc>`))); err == nil {
		t.Error("an entity that contains itself is accepted")
	}

	// The billion laughs, of text, of elements and of nothing.
	laughs := func(first string, fan int) string {
		var b strings.Builder
		fmt.Fprintf(&b, `<!ENTITY l0 "%s">`, first)
		for i := range 30 {
			fmt.Fprintf(&b, `<!ENTITY l%d "%s">`, i+1, strings.Repeat(fmt.Sprintf("&l%d;", i), fan))
		}
		return b.String()
	}
	for _, first := range []string{"lol", "<g/>"} {
		if _, err := Parse([]byte(dtd(laughs(first, 10), `<desc>&l30;</desc>`))); !errors.Is(err, ErrTooComplex) {
			t.Errorf("laughs of %q: err = %v, want ErrTooComplex", first, err)
		}
	}
	if _, err := Parse([]byte(dtd(laughs("", 500), `<desc>&l30;</desc>`))); err != nil {
		t.Errorf("laughs of nothing: %v", err)
	}
}

// TestManySiblings: selectors about the siblings before cost what the
// siblings are, not their square.
func TestManySiblings(t *testing.T) {
	const n = 6000
	for _, sel := range []string{"circle ~ rect", "circle ~ rect + rect", "rect ~ rect ~ rect", "g > circle ~ rect", ":first-child ~ rect"} {
		src := svgDoc(`<style>` + sel + `{fill:#00ff00}</style><g>` + strings.Repeat(`<rect width="1" height="1"/>`, n) + `</g>`)
		if _, err := Parse([]byte(src)); err != nil {
			t.Errorf("%s: %v", sel, err)
		}
	}
	got := dump(t, svgDoc(`<style>.a ~ .b ~ rect{fill:#00ff00}</style><g><rect class="b" width="1" height="1" fill="#000001"/><rect class="a" width="1" height="1" fill="#000002"/><rect width="1" height="1" fill="#000003"/><rect class="b" width="1" height="1" fill="#000004"/><rect width="1" height="1" fill="#000005"/><rect width="1" height="1" fill="#000006"/></g><rect width="1" height="1" fill="#000007"/>`), Options{})
	if strings.Count(got, "#00ff00") != 2 || strings.Contains(got, "#000005") || strings.Contains(got, "#000006") {
		t.Errorf("siblings:\n%s", got)
	}
}
