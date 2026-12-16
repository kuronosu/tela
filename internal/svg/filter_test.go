package svg

import (
	"fmt"
	"image"
	"strings"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/gfx/raster"
)

func TestFilters(t *testing.T) {
	rect := `<rect x="10" y="10" width="40" height="40" fill="#08f"`
	for _, c := range []struct {
		name, body string
		graphs     int // the graphs of the one filtered layer; 0: no layer
	}{
		{"element", `<filter id="f"><feGaussianBlur stdDeviation="2"/><feOffset dx="3"/></filter>` + rect + ` filter="url(#f)"/>`, 1},
		{"functions", rect + ` filter="blur(2px) drop-shadow(2px 2px 1px red) grayscale(50%)"/>`, 3},
		{"list", `<filter id="f"><feFlood flood-color="red"/></filter>` + rect + ` filter="url(#f) invert(1) url(#f)"/>`, 3},
		{"quoted references", `<filter id="f"><feFlood flood-color="red"/></filter>` + rect + ` style="filter:url('#f') url( &quot;#f&quot; )"/>`, 2},
		{"empty group", `<filter id="f" filterUnits="userSpaceOnUse"><feFlood flood-color="red"/></filter><g filter="url(#f)"/>`, 1},
		{"empty group, bounding box units", `<filter id="f"><feFlood flood-color="red"/></filter><g filter="url(#f)"/>`, 0},
		{"missing reference", rect + ` filter="url(#nothing)"/>`, 0},
		{"not a filter", `<g id="g"/>` + rect + ` filter="url(#g)"/>`, 0},
		{"invalid function", rect + ` filter="blur(-2px)"/>`, 0},
		{"none", rect + ` filter="none"/>`, 0},
		{"circular", `<filter id="f"><feImage href="#r"/></filter><rect id="r" width="9" height="9" filter="url(#f)"/>`, 0},
	} {
		got := dump(t, svgDoc(c.body), Options{})
		if n := strings.Count(got, "graph("); n != c.graphs {
			t.Errorf("%s: %d graphs, want %d:\n%s", c.name, n, c.graphs, got)
		}
	}
}

func TestFilterLimits(t *testing.T) {
	// The filters of a document past the budget are left out, not the
	// document; the others stay.
	flood := strings.Repeat(`<feFlood/>`, 100)
	many := `<filter id="f">` + strings.Repeat(flood, 11) + `</filter><rect width="1" height="1" filter="url(#f)"/>`
	if got := dump(t, svgDoc(many), Options{}); strings.Contains(got, "graph(") || !strings.Contains(got, "FillPath") {
		t.Errorf("a filter of many primitives:\n%s", got)
	}
	full := `<filter id="f"><feGaussianBlur stdDeviation="1"/></filter>` + strings.Repeat(`<rect width="100" height="100" filter="url(#f)"/>`, 300)
	got := dump(t, svgDoc(full), Options{})
	if n, k := strings.Count(got, "graph("), strings.Count(got, "FillPath"); n < 50 || n > 150 || k != 300 {
		t.Errorf("300 blurs over the whole document: %d filters on %d shapes", n, k)
	}
	// Huge values render, in bounded time, without panicking.
	var sb strings.Builder
	for i, fe := range []string{
		`<feGaussianBlur stdDeviation="1e30"/>`,
		`<feGaussianBlur stdDeviation="1e30 0"/>`,
		`<feMorphology radius="1e9" operator="dilate"/>`,
		`<feTurbulence baseFrequency="1e9" numOctaves="1000000000" seed="-1e30" stitchTiles="stitch"/>`,
		`<feConvolveMatrix order="64" kernelMatrix="` + strings.Repeat("1 ", 64*64) + `" targetX="1e9"/>`,
		`<feOffset dx="1e30" dy="-1e30"/><feTile/>`,
		`<feDisplacementMap in2="SourceGraphic" scale="1e30"/>`,
		`<feDiffuseLighting surfaceScale="1e30"><feSpotLight x="1e30" z="-1e30" specularExponent="1e9" limitingConeAngle="1e9"/></feDiffuseLighting>`,
		`<feSpecularLighting specularExponent="128" kernelUnitLength="1e-30"><fePointLight z="1e-30"/></feSpecularLighting>`,
		`<feComponentTransfer><feFuncR type="table" tableValues="` + strings.Repeat("1e30 -1e30 ", 3000) + `"/></feComponentTransfer>`,
		`<feDropShadow dx="1e9" stdDeviation="1e9"/>`,
		`<feImage href="#r0"/>`,
	} {
		fmt.Fprintf(&sb, `<filter id="f%d" x="-1e30" y="-1e30" width="1e31" height="1e31" filterUnits="userSpaceOnUse">%s</filter>`, i, fe)
		fmt.Fprintf(&sb, `<rect id="r%d" x="%d" y="0" width="8" height="1e9" fill="#08f" filter="url(#f%d)" transform="rotate(%d)"/>`, i, 8*i, i, 7*i)
	}
	d, err := Parse([]byte(svgDoc(sb.String())))
	if err != nil {
		t.Fatal(err)
	}
	b := gfx.NewBuilder()
	d.Draw(b, gfx.RectXYWH(0, 0, 100, 100), Options{})
	start := time.Now()
	raster.Render(image.NewRGBA(image.Rect(0, 0, 100, 100)), b.Finish(), raster.Options{Scale: 2, Workers: 1})
	if el := time.Since(start); el > 20*time.Second {
		t.Errorf("hostile filters: %v", el)
	}
}
