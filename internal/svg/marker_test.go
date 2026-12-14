package svg

import (
	"strings"
	"testing"

	"github.com/kuronosu/tela/internal/gfx"
)

func TestParsePaintOrder(t *testing.T) {
	F, S, M := orderFill, orderStroke, orderMarkers
	for in, want := range map[string][3]uint8{
		"":                    {F, S, M},
		"normal":              {F, S, M},
		"stroke":              {S, F, M},
		"markers":             {M, F, S},
		"markers stroke":      {M, S, F},
		"fill markers":        {F, M, S},
		"stroke fill markers": {S, F, M},
		"stroke stroke":       {F, S, M}, // a duplicate: the default
		"stroke x":            {F, S, M},
	} {
		if got, _ := parsePaintOrder(in); got != want {
			t.Errorf("paint-order %q: %v, want %v", in, got, want)
		}
	}
}

func TestParseOrient(t *testing.T) {
	for in, want := range map[string]float32{"30": 30, "30deg": 30, "100grad": 90, "0.5turn": 180, "x": 0, "30px": 0} {
		if k, got := parseOrient(in); k != 0 || got != want {
			t.Errorf("orient %q: %d %v, want %v", in, k, got, want)
		}
	}
	if k, _ := parseOrient("auto-start-reverse"); k != 2 {
		t.Error("auto-start-reverse")
	}
}

func TestVertexAngles(t *testing.T) {
	var p gfx.Path
	p.MoveTo(gfx.Pt(0, 0))
	p.LineTo(gfx.Pt(10, 0))
	p.LineTo(gfx.Pt(10, 10))
	p.LineTo(gfx.Pt(10, 10)) // zero length: takes its neighbors' direction
	got := vertexAngles(markerSegs(p))
	want := []float32{0, 45, 90, 90}
	for i := range want {
		if d := got[i] - want[i]; d > 1e-3 || d < -1e-3 {
			t.Errorf("angles %v, want %v", got, want)
			break
		}
	}
	// A closed square: the start and the close are bisected across the
	// closing corner.
	var q gfx.Path
	q.AddRect(gfx.RectXYWH(0, 0, 10, 10))
	if a := vertexAngles(markerSegs(q)); a[0] != a[len(a)-1] || a[0] != 315 {
		t.Errorf("closed square: %v, want 315 at both ends", a)
	}
}

func TestKurboArcs(t *testing.T) {
	// A quarter of a small circle is one cubic; a large one needs more.
	if n := kurboArcs(40, 40, 1.5707963); n != 1 {
		t.Errorf("r = 40: %d cubics, want 1", n)
	}
	if n := kurboArcs(2000, 2000, 1.5707963); n != 2 {
		t.Errorf("r = 2000: %d cubics, want 2", n)
	}
}

func TestMarkers(t *testing.T) {
	src := svgDoc(`<marker id="m" markerWidth="4" markerHeight="4" refX="2" refY="2" orient="auto">
		<rect width="4" height="4" fill="#ff0000"/></marker>
		<polyline points="10,10 20,10 30,20 40,20" fill="none" stroke="#000" stroke-width="2"
			marker-start="url(#m)" marker-mid="url(#m)" marker-end="url(#m)" paint-order="markers"/>`)
	got := dump(t, src, Options{})
	if n := strings.Count(got, "paint=#ff0000"); n != 4 {
		t.Errorf("%d marker instances, want 4:\n%s", n, got)
	}
	// paint-order: markers before the stroke.
	if strings.Index(got, "paint=#ff0000") > strings.Index(got, "StrokePath") {
		t.Errorf("markers drawn after the stroke:\n%s", got)
	}
	// Clipped to the marker's viewport (overflow hidden), scaled by the
	// stroke width.
	if !strings.Contains(got, "PushClipRect") || !strings.Contains(got, "[2,0,0,2,") {
		t.Errorf("no clip or no stroke-width scale:\n%s", got)
	}
	// The marker shorthand only in CSS.
	if got := dump(t, svgDoc(`<marker id="m"><rect width="4" height="4" fill="#ff0000"/></marker>
		<path d="M0 0 L9 9" stroke="#000" marker="url(#m)"/>`), Options{}); strings.Contains(got, "#ff0000") {
		t.Errorf("the marker attribute drew markers:\n%s", got)
	}
	if got := dump(t, svgDoc(`<marker id="m"><rect width="4" height="4" fill="#ff0000"/></marker>
		<path d="M0 0 L9 9" stroke="#000" style="marker: url(#m)"/>`), Options{}); strings.Count(got, "#ff0000") != 2 {
		t.Errorf("the marker property:\n%s", got)
	}
}

func TestMarkerLimits(t *testing.T) {
	// A marker whose content draws the marker: the cycle is cut.
	src := svgDoc(`<marker id="m"><path d="M0 0 L1 1 L2 2" stroke="#000" marker-mid="url(#m)"/></marker>
		<path d="M0 0 L1 1 L2 2 L3 3" stroke="#000" marker-mid="url(#m)"/>`)
	if got := dump(t, src, Options{}); strings.Count(got, "StrokePath") != 3 {
		t.Errorf("want the path and its two mid markers without nested markers:\n%s", got)
	}
	// Many vertices times a large marker is too complex, not a huge list.
	var pts strings.Builder
	for i := range 3000 {
		pts.WriteString(" 1,")
		pts.WriteString(string(rune('0' + i%10)))
	}
	var content strings.Builder
	for range 200 {
		content.WriteString(`<rect width="1" height="1"/>`)
	}
	_, err := Parse([]byte(svgDoc(`<marker id="m">` + content.String() + `</marker><polyline points="` + pts.String() + `" marker-mid="url(#m)"/>`)))
	if err != ErrTooComplex {
		t.Errorf("err = %v, want ErrTooComplex", err)
	}
}

func TestContextPaint(t *testing.T) {
	src := svgDoc(`<defs><path id="p" d="M0 0 L9 0 L9 9 Z" fill="context-stroke" stroke="context-fill"/></defs>
		<use href="#p" fill="#ff0000" stroke="#00ff00"/>
		<path d="M0 0 L9 0 L9 9 Z" fill="context-fill"/>`)
	got := dump(t, src, Options{})
	if !strings.Contains(got, "FillPath path={M0,0 L9,0 L9,9 Z} rule=nonzero paint=#00ff00") ||
		!strings.Contains(got, "paint=#ff0000") {
		t.Errorf("context paints of the use:\n%s", got)
	}
	if strings.Count(got, "FillPath") != 1 {
		t.Errorf("context-fill outside a context element is none:\n%s", got)
	}
	// A pattern from the context lives in the context's space.
	src = svgDoc(`<pattern id="pat" patternUnits="userSpaceOnUse" width="4" height="4"><rect width="2" height="2"/></pattern>
		<marker id="m" markerUnits="userSpaceOnUse" refX="0" refY="0"><rect width="3" height="3" fill="context-fill"/></marker>
		<path d="M10 10 L20 20" fill="url(#pat)" stroke="#000" marker-start="url(#m)"/>`)
	got = dump(t, src, Options{})
	if !strings.Contains(got, "tile(4x4 1 commands [1,0,0,1,-10,-10])") {
		t.Errorf("the marker's pattern is not mapped from the path's space:\n%s", got)
	}
}

func TestPatterns(t *testing.T) {
	src := svgDoc(`<pattern id="a" href="#b" width=".5" height=".25" patternTransform="rotate(90)"/>
		<pattern id="b" patternContentUnits="objectBoundingBox" x=".1"><rect width=".5" height=".5" fill="#0000ff"/></pattern>
		<rect x="10" y="20" width="40" height="80" fill="url(#a)" fill-opacity=".5"/>`)
	got := dump(t, src, Options{})
	// Tile 20 x 20 at (10 + 4, 20), rotated; its content scaled by the box
	// and in a layer for the opacity.
	if !strings.Contains(got, "tile(20x20 5 commands [0,1,-1,0,-20,14])") {
		t.Errorf("pattern:\n%s", got)
	}
	tile := mustParse(t, src).Record(Options{}).At(0).(gfx.FillPath).Paint.(gfx.ListPattern).Tile
	if s := tile.List().String(); !strings.Contains(s, "PushLayer opacity=0.5") || !strings.Contains(s, "[40,0,0,80,0,0]") {
		t.Errorf("tile content:\n%s", s)
	}
	// An href to an element that is not a pattern: the fallback.
	got = dump(t, svgDoc(`<pattern id="a" href="#g" width="1" height="1"/><g id="g"/>
		<rect width="9" height="9" fill="url(#a) #00ff00"/>`), Options{})
	if !strings.Contains(got, "paint=#00ff00") {
		t.Errorf("fallback:\n%s", got)
	}
}
