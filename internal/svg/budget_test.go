package svg

import (
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/kuronosu/tela/internal/gfx"
)

// nestedUses returns groups of fan uses of the next one, depth deep,
// around leaf: fan^depth copies of it.
func nestedUses(depth, fan int, leaf string) string {
	var b strings.Builder
	b.WriteString("<defs>")
	for i := range depth {
		fmt.Fprintf(&b, `<g id="u%d">%s</g>`, i, strings.Repeat(fmt.Sprintf(`<use href="#u%d"/>`, i+1), fan))
	}
	fmt.Fprintf(&b, `<g id="u%d">%s</g></defs><use href="#u0"/>`, depth, leaf)
	return b.String()
}

func svgURL(doc string) string {
	return "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(doc))
}

// TestHostile: documents of a few KB that ask for huge drawings are
// ErrTooComplex, whatever multiplies their content.
func TestHostile(t *testing.T) {
	pts := strings.Repeat("0,0 1,1 ", 11)
	markers := func(depth int) string {
		var b strings.Builder
		for i := range depth {
			fmt.Fprintf(&b, `<marker id="m%d" overflow="visible"><polyline points="%s" stroke="red" marker-mid="url(#m%d)"/></marker>`, i, pts, i+1)
		}
		return b.String() + `<polyline points="` + pts + `" marker-mid="url(#m0)"/>`
	}
	inner := svgURL(svgDoc(nestedUses(4, 10, `<rect width=".01" height=".01"/>`)))
	var distinct, masks strings.Builder
	for i := range 100 {
		fmt.Fprintf(&distinct, `<image width="1" height="1" href="%s"/>`,
			svgURL(svgDoc(nestedUses(4, 10, fmt.Sprintf(`<rect width=".01" height=".0%d"/>`, i+1)))))
	}
	for i := range 2000 {
		fmt.Fprintf(&masks, `<mask id="m%d" mask="url(#m%d)"><rect width="9" height="9" fill="#fff"/></mask>`, i, i+1)
	}
	full := `<rect width="100" height="100" fill-opacity=".5"/>`
	// used is defs with an element of id a, for 2000 uses.
	long := strings.Repeat(" ", 200000)
	used := func(defs string) string {
		return `<defs>` + defs + `</defs>` + strings.Repeat(`<use href="#a"/>`, 2000)
	}
	for _, c := range []struct{ name, body string }{
		{"markers in markers", markers(5)},
		{"markers in markers, deep", markers(30)},
		{"an SVG image many times", nestedUses(3, 10, `<image width="1" height="1" href="`+inner+`"/>`)},
		{"many SVG images", distinct.String()},
		{"uses of nothing", nestedUses(30, 10, "")},
		{"uses of a shape", nestedUses(30, 10, `<rect width="1" height="1"/>`)},
		{"many full fills", nestedUses(4, 10, full)},
		{"many full masks", `<mask id="m">` + full + `</mask>` + nestedUses(3, 10, `<rect width="100" height="100" mask="url(#m)"/>`)},
		{"a chain of masks", masks.String() + `<rect width="9" height="9" mask="url(#m0)"/>`},
		{"a long path with a marker", used(`<marker id="m"/><path id="a" d="M0 0H1` + long + `" marker-start="url(#m)"/>`)},
		{"a long viewBox", used(`<symbol id="a" viewBox="0 0 9 9` + long + `"><rect width="1" height="1"/></symbol>`)},
		{"a long transform of a gradient", used(`<linearGradient id="g" gradientTransform="scale(1)` + long + `"><stop/><stop offset="1"/></linearGradient><rect id="a" width="1" height="1" fill="url(#g)"/>`)},
		{"a long condition", used(`<switch id="a"><rect systemLanguage="es` + long + `"/></switch>`)},
		{"a long list of fonts", `<text font-family="` + strings.Repeat(strings.Repeat("a", 99)+",", 2000) + `a">` + strings.Repeat(`<tspan>a</tspan>`, 2000) + `</text>`},
		{"nested layers", strings.Repeat(`<g opacity=".9">`, 200) + full + strings.Repeat(`</g>`, 200)},
		{"nested filters", strings.Repeat(`<g filter="blur(1px)">`, 200) + `<rect width="9" height="9"/>` + strings.Repeat(`</g>`, 200)},
		{"dashes", `<path id="d" d="M0 0L100 100" stroke="red" stroke-dasharray=".003"/>` + nestedUses(3, 10, `<use href="#d"/>`)},
		{"patterns in patterns", func() string {
			var b strings.Builder
			for i := range 8 {
				fmt.Fprintf(&b, `<pattern id="p%d" width="50" height="50">%s</pattern>`, i,
					strings.Repeat(fmt.Sprintf(`<rect width="50" height="50" fill="url(#p%d)"/>`, i+1), 10))
			}
			return b.String() + `<pattern id="p8" width="1" height="1"><rect width="9" height="9"/></pattern><rect width="100" height="100" fill="url(#p0)"/>`
		}()},
	} {
		d, err := Parse([]byte(svgDoc(c.body)))
		if errors.Is(err, ErrTooComplex) {
			continue
		}
		t.Errorf("%s: err = %v, want ErrTooComplex", c.name, err)
		if err == nil {
			t.Logf("%s: cost %+v", c.name, d.cost)
		}
	}
}

// TestNormalDocuments: what normal exports hold stays within the limits,
// and is drawn whole.
func TestNormalDocuments(t *testing.T) {
	var shadows, defs strings.Builder
	for i := range 130 { // as Figma writes a drop shadow
		x, y := i%12*8, i/12*8
		fmt.Fprintf(&shadows, `<g filter="url(#f%d)"><rect x="%d" y="%d" width="6" height="6" fill="#fff"/></g>`, i, x, y)
		fmt.Fprintf(&defs, `<filter id="f%d" x="%d" y="%d" width="14" height="14" filterUnits="userSpaceOnUse"><feFlood flood-opacity="0" result="b"/>`+
			`<feColorMatrix in="SourceAlpha" values="0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 127 0" result="h"/><feOffset dy="4"/><feGaussianBlur stdDeviation="2"/>`+
			`<feComposite in2="h" operator="out"/><feColorMatrix values="0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0.25 0"/><feBlend in2="b" result="e"/>`+
			`<feBlend in="SourceGraphic" in2="e"/></filter>`, i, x-4, y-4)
	}
	blurs := `<filter id="b"><feGaussianBlur stdDeviation="2"/></filter>` + strings.Repeat(`<rect x="5" width="2" height="2" filter="url(#b)"/>`, 1100)
	icon := svgURL(svgDoc(strings.Repeat(`<path d="M0 0h50v50z"/>`, 20)))
	for _, c := range []struct {
		name, body    string
		graphs, fills int
	}{
		{"a drop shadow per layer", shadows.String() + defs.String(), 130, 130},
		{"a blur for many shapes", blurs, 1100, 1100},
		{"an icon many times", nestedUses(2, 20, `<image width="5" height="5" href="`+icon+`"/>`), 0, 8000},
		{"groups with opacity", strings.Repeat(`<g opacity=".9">`, 40) + `<path d="M0 0h9v9z"/>` + strings.Repeat(`</g>`, 40), 0, 1},
	} {
		d, err := Parse([]byte(svgDoc(c.body)))
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		b := gfx.NewBuilder()
		d.Draw(b, gfx.RectXYWH(0, 0, 100, 100), Options{})
		got := b.Finish().String()
		if n, k := strings.Count(got, "graph("), strings.Count(got, "FillPath"); n != c.graphs || k != c.fills {
			t.Errorf("%s: %d filters and %d fills, want %d and %d", c.name, n, k, c.graphs, c.fills)
		}
	}
}
