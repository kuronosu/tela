package core

import (
	"encoding/json"
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/testutil/chromium"
	"github.com/kuronosu/tela/internal/testutil/golden"
)

// A cssGallery is a stack of rows of Tailwind elements rendered here and,
// as HTML with Tailwind's compiled CSS, by headless Chromium (the same
// scheme as the inline gallery, inline_gallery_test.go). Each gallery has a
// directory under testdata/chromium with its page (gallery.html, which
// also holds the measuring script), its CSS, Chromium's geometry
// (geometry.json: Element.getClientRects of every element at device
// scales 1 and 2) and screenshots (x1.png, x2.png). The test compares the
// geometry of every element and the pixels of each row; a second test is
// the gallery's golden. Regenerate Chromium's files with
//
//	TELA_CHROMIUM=1 TELA_TAILWIND=/path/to/node_modules/.bin/tailwindcss \
//	  go test -run 'TestChromium<Gallery>' ./internal/core/
//
// Set TELA_CHROMIUM_DUMP to a directory to get Tela's renders there.
type cssGallery struct {
	// name is the directory under testdata/chromium and the golden's name.
	name  string
	width int
	rows  []cssRow
	// mean is the largest mean pixel difference of a row per scale; maxd
	// the largest single-channel difference (0: not bounded).
	mean [2]float64
	maxd [2]int
	// geom is the largest edge difference accepted, per scale, in logical
	// pixels.
	geom [2]float64
	// fontCSS replaces the page's @theme font and @font-face rules
	// (cssGalleryFonts with Inter as the sans font when empty).
	fontCSS string
	// theme is the tree's theme (nil: the default).
	theme *Theme
	// scales are the device scales compared, at most two, in the order of
	// the bounds above (nil: 1 and 2). Rows and widths should make whole
	// device pixels at each.
	scales []float32
}

// scaleList returns the device scales of the gallery.
func (g *cssGallery) scaleList() []float32 {
	if g.scales == nil {
		return []float32{1, 2}
	}
	return g.scales
}

// devRect returns the device pixels of the logical rect c at scale.
func devRect(c [4]int, scale float32) image.Rectangle {
	d := func(v int) int { return int(math.Round(float64(v) * float64(scale))) }
	return image.Rect(d(c[0]), d(c[1]), d(c[2]), d(c[3]))
}

// cssRow is one row of a gallery: height logical pixels tall, its
// elements laid out by flex with class (added to the row's own).
type cssRow struct {
	name   string
	height int
	class  string
	kids   []inode
}

// cssGalleryFonts loads the embedded fonts in the page, relative to
// testdata/chromium/<name>.
const cssGalleryFonts = `@font-face { font-family: "Inter"; src: url("../../../../assets/fonts/inter/InterVariable.ttf"); font-weight: 100 900; font-style: normal; }
@font-face { font-family: "Inter"; src: url("../../../../assets/fonts/inter/InterVariable-Italic.ttf"); font-weight: 100 900; font-style: italic; }
`

func (g *cssGallery) root() inode {
	var rows []inode
	for _, r := range g.rows {
		cls := fmt.Sprintf("flex h-[%dpx] shrink-0 items-center px-4", r.height)
		if r.class != "" {
			cls += " " + r.class
		}
		rows = append(rows, iel("div", cls, r.kids...))
	}
	return iel("div", fmt.Sprintf("w-[%dpx]", g.width), rows...)
}

func (g *cssGallery) size() (w, h float32) {
	for _, r := range g.rows {
		h += float32(r.height)
	}
	return float32(g.width), h
}

func (g *cssGallery) html() string {
	var sb strings.Builder
	sb.WriteString("<!doctype html>\n<html>\n<head>\n<meta charset=\"utf-8\">\n<link rel=\"stylesheet\" href=\"gallery.css\">\n</head>\n<body class=\"bg-white\">\n")
	id := 0
	root := g.root()
	root.html(&sb, &id)
	fmt.Fprintf(&sb, `
<pre id="out" style="display: none"></pre>
<script>
document.fonts.ready.then(() => Promise.all([...document.fonts].map(f => f.load()))).then(() => {
  const out = [];
  for (let i = 0; i < %d; i++) {
    const e = document.getElementById("e" + i);
    out.push([...e.getClientRects()].map(q => [q.left, q.top, q.width, q.height]));
  }
  document.getElementById("out").textContent = "BEGIN" + JSON.stringify(out) + "END";
});
</script>
</body>
</html>
`, id)
	return sb.String()
}

func (g *cssGallery) dir() string { return filepath.Join("testdata", "chromium", g.name) }

func (g *cssGallery) regenerate(t *testing.T) {
	dir := g.dir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	htmlPath, err := filepath.Abs(filepath.Join(dir, "gallery.html"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(htmlPath, []byte(g.html()), 0o644); err != nil {
		t.Fatal(err)
	}
	fonts := g.fontCSS
	if fonts == "" {
		fonts = "@theme { --font-sans: \"Inter\"; }\n" + cssGalleryFonts
	}
	chromium.Tailwind(t, htmlPath, filepath.Join(dir, "gallery.css"), fonts)
	w, h := g.size()
	geom := inlineGeometry{}
	var keys []string
	for _, scale := range g.scaleList() {
		var rects [][][4]float64
		chromium.DumpJSONAt(t, "file://"+htmlPath, int(w), int(h), float64(scale), &rects)
		keys = append(keys, fmt.Sprintf("x%g", scale))
		geom[fmt.Sprintf("x%g", scale)] = rects
		shot, err := filepath.Abs(filepath.Join(dir, fmt.Sprintf("x%g.png", scale)))
		if err != nil {
			t.Fatal(err)
		}
		chromium.ScreenshotAt(t, "file://"+htmlPath, shot, int(w), int(h), float64(scale), "--allow-file-access-from-files", "--virtual-time-budget=10000")
		golden.WriteBestPNG(t, shot, golden.ReadRGBA(t, shot))
	}
	var sb strings.Builder
	sb.WriteString("{\n")
	for k, key := range keys {
		fmt.Fprintf(&sb, "%q: [\n", key)
		for i, r := range geom[key] {
			b, _ := json.Marshal(r)
			sep := ","
			if i == len(geom[key])-1 {
				sep = ""
			}
			fmt.Fprintf(&sb, "  %s%s\n", b, sep)
		}
		sep := ","
		if k == len(keys)-1 {
			sep = ""
		}
		fmt.Fprintf(&sb, "]%s\n", sep)
	}
	sb.WriteString("}\n")
	if err := os.WriteFile(filepath.Join(dir, "geometry.json"), []byte(sb.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}

// render renders the gallery at scale and returns the image and the
// rects of every element (window coordinates, document order).
func (g *cssGallery) render(t *testing.T, scale float32) (*image.RGBA, [][]gfx.Rect) {
	t.Helper()
	return g.renderFrom(t, scale, scale)
}

// renderFrom is render for a tree that renders a frame at scale from
// first and then changes to scale (Tree.SetScale).
func (g *cssGallery) renderFrom(t *testing.T, from, scale float32) (*image.RGBA, [][]gfx.Rect) {
	t.Helper()
	var logs []string
	cfg := Config{Fonts: testFonts, RootClass: "bg-white", IDPrefix: "r-", Theme: g.theme, Log: func(m string) { logs = append(logs, m) }}
	w, h := g.size()
	tr := NewTree(cfg)
	tr.SetViewport(gfx.Size{W: w, H: h})
	tr.SetScale(from)
	id := 0
	tr.Mount(g.root().node(&id))
	dl, _ := tr.Frame()
	if from != scale {
		tr.SetScale(scale)
		dl, _ = tr.Frame()
	}
	img := tr.Rasterize(dl, scale)
	for _, m := range logs {
		t.Errorf("dev message: %s", m)
	}
	byKey := map[int]*Element{}
	var walk func(el *Element)
	walk = func(el *Element) {
		if k, ok := el.key.(int); ok && el.keyed && el.kind == elemPrimitive {
			byKey[k] = el
		}
		for _, c := range el.children {
			walk(c)
		}
	}
	walk(tr.root)
	rects := make([][]gfx.Rect, id)
	for k := range id {
		el := byKey[k]
		if el == nil {
			t.Fatalf("no element %d", k)
		}
		if p := el.box.inPara; p != nil {
			l := p.ld.Layout()
			o := tr.semOrigin(p).Add(gfx.Point{X: l.Border.Left + l.Padding.Left, Y: l.Border.Top + l.Padding.Top})
			for _, r := range p.para.inlineRects(el, nil) {
				rects[k] = append(rects[k], r.Translate(o.X, o.Y))
			}
			continue
		}
		rects[k] = []gfx.Rect{tr.boxWindowRect(el.box)}
	}
	tr.Unmount()
	return img, rects
}

// cells returns each row's cell (logical px).
func (g *cssGallery) cells() [][4]int {
	var out [][4]int
	y := 0
	for _, r := range g.rows {
		out = append(out, [4]int{0, y, g.width, y + r.height})
		y += r.height
	}
	return out
}

// rowOf returns the row that element k is in.
func (g *cssGallery) rowOf(k int) string {
	id := 1 // the root
	for _, r := range g.rows {
		n := 1
		for _, c := range r.kids {
			n += countElements(c)
		}
		if k < id+n {
			return r.name
		}
		id += n
	}
	return "?"
}

// compare runs the comparison with Chromium, regenerating its files first
// when TELA_CHROMIUM=1.
func (g *cssGallery) compare(t *testing.T) {
	dir := g.dir()
	if os.Getenv("TELA_CHROMIUM") == "1" {
		g.regenerate(t)
	}
	if h, err := os.ReadFile(filepath.Join(dir, "gallery.html")); err != nil || string(h) != g.html() {
		t.Fatalf("%s/gallery.html is out of date: the gallery changed; regenerate with TELA_CHROMIUM=1", dir)
	}
	data, err := os.ReadFile(filepath.Join(dir, "geometry.json"))
	if err != nil {
		t.Fatal(err)
	}
	var geom inlineGeometry
	if err := json.Unmarshal(data, &geom); err != nil {
		t.Fatal(err)
	}
	dump := os.Getenv("TELA_CHROMIUM_DUMP")
	cells := g.cells()
	skip := map[int]bool{}
	sid := 0
	g.root().skipped(&sid, skip)
	var report strings.Builder
	for si, scale := range g.scaleList() {
		img, rects := g.render(t, scale)
		if dump != "" {
			golden.WritePNG(t, filepath.Join(dump, fmt.Sprintf("%s_x%g_tela.png", g.name, scale)), img)
		}
		want := geom[fmt.Sprintf("x%g", scale)]
		if len(want) != len(rects) {
			t.Fatalf("x%g: %d elements here, %d in Chromium", scale, len(rects), len(want))
		}
		worst, worstAt := 0.0, ""
		for k := range rects {
			if skip[k] {
				continue // left out (inode.noGeom)
			}
			got := make([][4]float64, len(rects[k]))
			for i, r := range rects[k] {
				got[i] = [4]float64{float64(r.X0), float64(r.Y0), float64(r.Width()), float64(r.Height())}
			}
			sortRects(got)
			ws := slices.Clone(want[k])
			sortRects(ws)
			if len(ws) == 0 && len(got) == 1 && got[0] == [4]float64{} {
				continue // display: none: Chromium has no rects, we have an empty one
			}
			if len(got) != len(ws) {
				t.Errorf("x%g element %d (%s): %d rects %v, Chromium %d %v", scale, k, g.rowOf(k), len(got), got, len(ws), ws)
				continue
			}
			for i := range got {
				d := 0.0
				for c := range 2 {
					d = math.Max(d, math.Max(math.Abs(got[i][c]-ws[i][c]), math.Abs(got[i][c]+got[i][c+2]-ws[i][c]-ws[i][c+2])))
				}
				if d > worst {
					worst, worstAt = d, fmt.Sprintf("element %d (%s): %v, Chromium %v", k, g.rowOf(k), got[i], ws[i])
				}
				if d > g.geom[si] {
					t.Errorf("x%g element %d (%s) rect %d: %.3f %.3f %.3f %.3f, Chromium %.3f %.3f %.3f %.3f", scale, k, g.rowOf(k), i,
						got[i][0], got[i][1], got[i][2], got[i][3], ws[i][0], ws[i][1], ws[i][2], ws[i][3])
				}
			}
		}
		fmt.Fprintf(&report, "x%g: largest edge difference %.3f px (%s)\n", scale, worst, worstAt)
		shot := golden.ReadRGBA(t, filepath.Join(dir, fmt.Sprintf("x%g.png", scale)))
		if shot.Rect != img.Rect {
			t.Fatalf("x%g: render %v, Chromium %v", scale, img.Rect, shot.Rect)
		}
		for i, c := range cells {
			d := diffRegion(img, shot, devRect(c, scale))
			fmt.Fprintf(&report, "  %-18s max %3d mean %.3f >16 %d\n", g.rows[i].name, d.max, d.mean, d.over)
			if d.mean > g.mean[si] || (g.maxd[si] > 0 && d.max > g.maxd[si]) {
				t.Errorf("x%g %s: pixels differ from Chromium by max %d mean %.3f (bounds %d, %.3f)", scale, g.rows[i].name, d.max, d.mean, g.maxd[si], g.mean[si])
			}
		}
	}
	t.Log("difference from Chromium:\n" + report.String())
}

// golden checks the gallery's render against its golden images.
func (g *cssGallery) golden(t *testing.T) {
	for _, scale := range g.scaleList() {
		img, _ := g.render(t, scale)
		golden.Image(t, fmt.Sprintf("%s_x%g", g.name, scale), img)
	}
}
