package kit_test

import (
	"encoding/json"
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/internal/testutil/chromium"
	"github.com/kuronosu/tela/internal/testutil/golden"
	"github.com/kuronosu/tela/kit"
	"github.com/kuronosu/tela/telatest"
)

// The test harness every component of the kit uses (ADR-129, K3 and K11).
//
// A sheet is the gallery of one component: a list of cells, each the same
// thing twice. Tela is given a tela.Component (kit.Button{...}); Chromium
// is given the markup shadcn/ui's own component renders, with the classes
// of its registry (the pinned commit, kit.ShadcnCommit). Both are shown in
// a light panel and in a dark one. A sheet is used three ways:
//
//   - sheet.golden: the sheet in light at scales 1 and 2 and in dark at
//     scale 1, as testdata/<name>_{light_x1,light_x2,dark_x1}.png (look at
//     them: the goldens are how the look is reviewed; the scheme and the scale
//     do not depend on each other, ADR-347);
//   - sheet.chromium: the sheet against Chromium. With TELA_CHROMIUM=1 it
//     writes the page, compiles its CSS with the Tailwind CLI 4.3.3
//     (TELA_TAILWIND=/path/to/node_modules/.bin/tailwindcss) and takes
//     Chromium's geometry and screenshots at scales 1 and 2 into
//     testdata/chromium/<name>/; without it, it compares Tela with what is
//     committed, and fails when the committed page is not the one the sheet
//     makes now. It compares the boxes marked as probes (a cell's own box
//     and the ones its markup marks) and the pixels around each cell;
//   - the tests of the component, which use the same cells.
//
// A cell marks an element as a probe on both sides with the same name:
// Props: h.TestID("name") on Tela's and data-probe="name" in the markup. A
// name is used once per panel, light first, so it appears twice on a page.
//
// Regenerating needs chromium in PATH (or TELA_CHROMIUM_BIN), Node and
// the Tailwind CLI:
//
//	mkdir /tmp/tw && cd /tmp/tw && npm i @tailwindcss/cli@4.3.3 tailwindcss@4.3.3
//	TELA_CHROMIUM=1 TELA_TAILWIND=/tmp/tw/node_modules/.bin/tailwindcss go test -run Chromium ./kit/
//
// TELA_CHROMIUM_DUMP=dir writes Tela's rendering of every sheet there.
//
// Under -short, sheet.golden checks light at scale 2 and dark at scale 1,
// and sheet.chromium compares each sheet at one scale (shortScaleIndex).
//
// The tests run in parallel (t.Parallel), except those that set i18n's
// locale or fallback (process-wide state), and those of the files that
// measure time or use package variables (table_perf_test.go,
// table_sticky_test.go and the internal tests). A native context menu
// (desktop.PopupMenu), a toast's callbacks and a slider's value source
// reach their own app through tela.Post from the test's goroutine
// (ADR-292); a test whose app posts from another goroutine (a plain go
// statement) would reach the app mounted last, so it stays sequential
// too. Go runs the sequential tests first and the parallel ones after
// them, so the two never overlap. A new test that does one of those
// things leaves out t.Parallel.

// cell is one entry of a sheet.
type cell struct {
	// name identifies the cell; it is the probe of its box.
	name string
	// tela is the component under test.
	tela tela.Component
	// html is shadcn/ui's markup for the same thing.
	html string
	// width is the cell's width in px; 0 shrinks it to its content.
	width int
	// probes names the extra probes the cell's two sides mark.
	probes []string
}

// sheet is the gallery of a component.
type sheet struct {
	// name is the component's file name: "button".
	name  string
	cells []cell
	// width is the page's width in px (default 800: above Tailwind's md
	// breakpoint, where shadcn's text-sm applies).
	width int
	// slot is the width of the fixed slot each cell sits in, in px; 0 lets
	// the cells flow by their own widths. Use it for sheets of small cells.
	slot int
	// css is extra CSS for the Chromium page, for what cannot be the same
	// in a screenshot, such as a running animation.
	css string
	// edge is the largest difference accepted between a probe's edges and
	// Chromium's, in logical px, at scales 1 and 2 (default 0.06, 0.5).
	edge [2]float64
	// mean is the largest mean difference per channel accepted around a
	// cell, in levels, at scales 1 and 2 (default 3.5 at both scales: the text is
	// anti-aliased by Skia in Chromium and by Tela's rasterizer here, which
	// differ by about a level per channel over a cell of text).
	mean [2]float64
	// theme is the tree's theme (nil: kit.Theme()).
	theme *tela.Theme
	// rtl lays the panels out right to left (h.Dir("rtl") on Tela's, dir="rtl"
	// on Chromium's); its golden is the light panel at scale 1 only.
	rtl bool
	// except are the elements the audit of the golden leaves out; the sheet
	// says why.
	except []telatest.Locator
}

func (s *sheet) pageWidth() int {
	if s.width > 0 {
		return s.width
	}
	return 800
}

func (s *sheet) edgeBound(si int) float64 {
	if s.edge[si] > 0 {
		return s.edge[si]
	}
	return [2]float64{0.06, 0.5}[si]
}

func (s *sheet) meanBound(si int) float64 {
	if s.mean[si] > 0 {
		return s.mean[si]
	}
	return [2]float64{3.5, 3.5}[si]
}

// panelClass is the classes of a panel; the two sides write it the same.
const panelClass = "flex flex-wrap items-start gap-6 bg-background p-6 text-foreground"

func (c cell) wrapperClass() string {
	if c.width > 0 {
		return fmt.Sprintf("flex w-[%dpx]", c.width)
	}
	return "flex"
}

// rtlMarkup turns the physical classes of shadcn's markup (the pinned commit
// predates its right-to-left registry) into their logical equivalents, which
// is what its registry's right-to-left components are: the reference for a
// right-to-left render is shadcn's markup written for right to left.
var rtlMarkup = strings.NewReplacer(
	`dir="ltr"`, `dir="rtl"`, // what Radix writes under its DirectionProvider rtl
	"rounded-l-md", "rounded-s-md", "rounded-r-md", "rounded-e-md",
	"border-l-0", "border-s-0", "first:border-l", "first:border-s",
	"text-left", "text-start", "text-right", "text-end",
	"pr-8 pl-2", "pe-8 ps-2", "pr-2 pl-8", "pe-2 ps-8", "data-[inset]:pl-8", "data-[inset]:ps-8",
	"absolute left-2", "absolute start-2", "absolute right-2", "absolute end-2", "ml-auto", "ms-auto",
	"transform: translateX(-50%); position: absolute; left:", "transform: translateX(50%); position: absolute; right:", // Radix's slider thumb
	"transform: translateX(-", "transform: translateX(", // shadcn's progress indicator, filled from the right
	"absolute top-4 right-4", "absolute top-4 end-4", "after:-right-1", "after:-end-1",
	"data-[state=checked]:translate-x-[calc(100%-2px)]", "data-[state=checked]:translate-x-[calc(100%-2px)] rtl:data-[state=checked]:-translate-x-[calc(100%-2px)]",
)

var sliderRangeInset = regexp.MustCompile(`style="left: ([0-9.]+)%; right: ([0-9.]+)%;"`)

// slotClass is the class of the fixed-width slot a cell sits in when the
// sheet has a slot width ("" without one). Slots keep a cell where it is
// whatever the text widths before it are, which Chromium rounds to 1/64 px
// and Tela does not: without them the positions drift along a row by up to
// 0.1 px, and a box that straddles a device pixel is snapped to another
// one by each side.
func (s *sheet) slotClass() string {
	if s.slot > 0 {
		return fmt.Sprintf("flex-none w-[%dpx]", s.slot)
	}
	return ""
}

// cellNode is the Tela side of a cell: its wrapper, in a slot when the
// sheet has them; probe adds the cell's probe id.
func (s *sheet) cellNode(c cell, probe bool) tela.Node {
	kids := []tela.Child{h.Class(c.wrapperClass())}
	if probe {
		kids = append(kids, h.TestID(c.name))
	}
	// Under rtl the panel's h.Dir lays the cells out right to left, and the
	// components whose keys and drags depend on it read it with
	// tela.UseDirection (ADR-155).
	kids = append(kids, c.tela)
	w := h.Div(kids...)
	if s.slot > 0 {
		return h.Div(h.Class(s.slotClass()), w)
	}
	return w
}

// cellHTML is the Chromium side of a cell.
func (s *sheet) cellHTML(c cell) string {
	markup := strings.TrimSpace(c.html)
	if s.rtl {
		markup = rtlMarkup.Replace(markup)
		// Radix's slider range is inset from the side it starts at.
		markup = sliderRangeInset.ReplaceAllString(markup, `style="right: $1%; left: $2%;"`)
	}
	w := fmt.Sprintf("<div data-probe=%q class=%q>\n%s\n</div>\n", c.name, c.wrapperClass(), markup)
	if s.slot > 0 {
		return fmt.Sprintf("<div class=%q>\n%s</div>\n", s.slotClass(), w)
	}
	return w
}

// panel is the Tela side of a panel; dark puts it under a dark Scheme.
func (s *sheet) panel(dark bool) tela.Node {
	kids := []tela.Child{h.Class(panelClass), h.TestID("panel")}
	if s.rtl {
		kids = append(kids, h.Dir("rtl"))
	}
	if dark {
		kids = append(kids, h.Scheme(tela.Dark))
	}
	for _, c := range s.cells {
		kids = append(kids, s.cellNode(c, true))
	}
	return h.Div(kids...)
}

// themeOf returns the theme the sheet is mounted with.
func (s *sheet) themeOf() tela.Theme {
	if s.theme != nil {
		return *s.theme
	}
	return kit.Theme()
}

// heights returns the heights of the light and dark panels in logical
// px, rounded up, measured on Tela's layout.
func (s *sheet) heights(t testing.TB) (light, dark int) {
	t.Helper()
	w := s.pageWidth()
	app := telatest.MountFunc(t, func() tela.Node {
		return h.Div(h.Class(fmt.Sprintf("w-[%dpx]", w)), s.panel(false), s.panel(true))
	}, telatest.Size(float32(w), 4000), telatest.Theme(s.themeOf()))
	light = int(math.Ceil(float64(app.Bounds(telatest.ByTestID("panel").Nth(0)).Height)))
	dark = int(math.Ceil(float64(app.Bounds(telatest.ByTestID("panel").Nth(1)).Height)))
	return light, dark
}

// schemeScales are the display scales a golden is checked at in a color
// scheme: light at 1 and 2, dark at 1 (ADR-347).
func schemeScales(scheme string) []float64 {
	if scheme == "dark" {
		return []float64{1}
	}
	return []float64{1, 2}
}

// golden checks the sheet's golden images: light at scales 1 and 2, dark at
// scale 1 (ADR-347).
func (s *sheet) golden(t *testing.T) {
	t.Helper()
	w := s.pageWidth()
	light, _ := s.heights(t)
	schemes := []string{"light", "dark"}
	if s.rtl {
		schemes = schemes[:1]
	}
	for _, scheme := range schemes {
		scales := []float64{1}
		if scheme == "light" && !s.rtl {
			scales = []float64{1, 2}
			if testing.Short() {
				// Under -short, light at scale 2 and dark at scale 1: both
				// schemes and both scales, half the goldens.
				scales = scales[1:]
			}
		}
		opts := []telatest.Option{telatest.Size(float32(w), float32(light)), telatest.Theme(s.themeOf()),
			telatest.RootClass("bg-background text-foreground")}
		if scheme == "dark" {
			opts = append(opts, telatest.Dark())
		}
		app := telatest.MountFunc(t, func() tela.Node {
			kids := []tela.Child{h.Class(panelClass)}
			if s.rtl {
				kids = append(kids, h.Dir("rtl"))
			}
			for _, c := range s.cells {
				kids = append(kids, s.cellNode(c, false))
			}
			return h.Div(kids...)
		}, opts...)
		app.GoldenScales(s.name+"_"+scheme, scales...)
		s.audit(t, app, scheme)
	}
}

// audit checks the text contrast and the size of the targets of every cell
// of the sheet (WCAG 2.2 AA: 1.4.3 and 2.5.8) with the rules of `tela check`.
func (s *sheet) audit(t *testing.T, app *telatest.App, scheme string) {
	t.Helper()
	opts := []telatest.AuditOption{telatest.WithRules("color-contrast", "target-size")}
	for _, l := range s.except {
		opts = append(opts, telatest.Exclude(l))
	}
	for _, v := range app.Audit(opts...) {
		t.Errorf("%s: %s", scheme, v)
	}
}

// html returns the Chromium page: the sheet's cells in a light panel and a
// dark one, the measuring script, and the sheet's extra CSS.
func (s *sheet) html() string {
	var sb strings.Builder
	sb.WriteString("<!doctype html>\n<html>\n<head>\n<meta charset=\"utf-8\">\n<link rel=\"stylesheet\" href=\"gallery.css\">\n")
	if s.css != "" {
		sb.WriteString("<style>\n" + s.css + "\n</style>\n")
	}
	sb.WriteString("</head>\n<body class=\"bg-white\">\n")
	fmt.Fprintf(&sb, "<div data-probe=\"page\" class=\"w-[%dpx]\">\n", s.pageWidth())
	for _, dark := range []bool{false, true} {
		cls := panelClass
		if dark {
			cls = "dark " + cls
		}
		attrs := ""
		if s.rtl {
			attrs = " dir=\"rtl\""
		}
		fmt.Fprintf(&sb, "<div data-probe=\"panel\"%s class=%q>\n", attrs, cls)
		for _, c := range s.cells {
			sb.WriteString(s.cellHTML(c))
		}
		sb.WriteString("</div>\n")
	}
	sb.WriteString(`</div>
<pre id="out" style="display: none"></pre>
<script>
document.fonts.ready.then(() => Promise.all([...document.fonts].map(f => f.load()))).then(() => {
  const out = [];
  for (const e of document.querySelectorAll("[data-probe]")) {
    const r = e.getBoundingClientRect();
    out.push([e.dataset.probe, r.left + scrollX, r.top + scrollY, r.width, r.height]);
  }
  document.getElementById("out").textContent = "BEGIN" + JSON.stringify(out) + "END";
});
</script>
</body>
</html>
`)
	return sb.String()
}

// geometry is Chromium's boxes: per scale ("x1", "x2"), per probe name, the
// rectangles [left, top, width, height] in document order.
type geometry map[string]map[string][][4]float64

func (s *sheet) dir() string { return filepath.Join("testdata", "chromium", s.name) }

// shadcnCSS is shadcn/ui's v4 theme for the neutral base color (the
// theming docs, apps/v4) with its base layer: every border takes the
// border color, outlines the ring's.
const shadcnCSS = `@custom-variant dark (&:is(.dark *));
@theme inline {
  --color-background: var(--background);
  --color-foreground: var(--foreground);
  --color-card: var(--card);
  --color-card-foreground: var(--card-foreground);
  --color-popover: var(--popover);
  --color-popover-foreground: var(--popover-foreground);
  --color-primary: var(--primary);
  --color-primary-foreground: var(--primary-foreground);
  --color-secondary: var(--secondary);
  --color-secondary-foreground: var(--secondary-foreground);
  --color-muted: var(--muted);
  --color-muted-foreground: var(--muted-foreground);
  --color-accent: var(--accent);
  --color-accent-foreground: var(--accent-foreground);
  --color-destructive: var(--destructive);
  --color-border: var(--border);
  --color-input: var(--input);
  --color-ring: var(--ring);
  --color-chart-1: var(--chart-1);
  --color-chart-2: var(--chart-2);
  --color-chart-3: var(--chart-3);
  --color-chart-4: var(--chart-4);
  --color-chart-5: var(--chart-5);
  --radius-sm: calc(var(--radius) * 0.6);
  --radius-md: calc(var(--radius) * 0.8);
  --radius-lg: var(--radius);
  --radius-xl: calc(var(--radius) * 1.4);
  --radius-2xl: calc(var(--radius) * 1.8);
  --radius-3xl: calc(var(--radius) * 2.2);
  --radius-4xl: calc(var(--radius) * 2.6);
}
:root {
  --radius: 0.625rem;
  --background: oklch(1 0 0);
  --foreground: oklch(0.145 0 0);
  --card: oklch(1 0 0);
  --card-foreground: oklch(0.145 0 0);
  --popover: oklch(1 0 0);
  --popover-foreground: oklch(0.145 0 0);
  --primary: oklch(0.205 0 0);
  --primary-foreground: oklch(0.985 0 0);
  --secondary: oklch(0.97 0 0);
  --secondary-foreground: oklch(0.205 0 0);
  --muted: oklch(0.97 0 0);
  --muted-foreground: oklch(0.556 0 0);
  --accent: oklch(0.97 0 0);
  --accent-foreground: oklch(0.205 0 0);
  --destructive: oklch(0.577 0.245 27.325);
  --border: oklch(0.922 0 0);
  --input: oklch(0.922 0 0);
  --ring: oklch(0.708 0 0);
  --chart-1: oklch(0.646 0.222 41.116);
  --chart-2: oklch(0.6 0.118 184.704);
  --chart-3: oklch(0.398 0.07 227.392);
  --chart-4: oklch(0.828 0.189 84.429);
  --chart-5: oklch(0.769 0.188 70.08);
}
.dark {
  --background: oklch(0.145 0 0);
  --foreground: oklch(0.985 0 0);
  --card: oklch(0.205 0 0);
  --card-foreground: oklch(0.985 0 0);
  --popover: oklch(0.205 0 0);
  --popover-foreground: oklch(0.985 0 0);
  --primary: oklch(0.922 0 0);
  --primary-foreground: oklch(0.205 0 0);
  --secondary: oklch(0.269 0 0);
  --secondary-foreground: oklch(0.985 0 0);
  --muted: oklch(0.269 0 0);
  --muted-foreground: oklch(0.708 0 0);
  --accent: oklch(0.269 0 0);
  --accent-foreground: oklch(0.985 0 0);
  --destructive: oklch(0.704 0.191 22.216);
  --border: oklch(1 0 0 / 10%);
  --input: oklch(1 0 0 / 15%);
  --ring: oklch(0.556 0 0);
  --chart-1: oklch(0.488 0.243 264.376);
  --chart-2: oklch(0.696 0.17 162.48);
  --chart-3: oklch(0.769 0.188 70.08);
  --chart-4: oklch(0.627 0.265 303.9);
  --chart-5: oklch(0.645 0.246 16.439);
}
@layer base {
  * {
    @apply border-border outline-ring/50;
  }
}
`

// fontCSS loads the embedded Inter, relative to testdata/chromium/<name>.
const fontCSS = `@theme { --font-sans: "Inter"; }
@font-face { font-family: "Inter"; src: url("../../../../internal/assets/fonts/inter/InterVariable.ttf"); font-weight: 100 900; font-style: normal; }
@font-face { font-family: "Inter"; src: url("../../../../internal/assets/fonts/inter/InterVariable-Italic.ttf"); font-weight: 100 900; font-style: italic; }
`

// regenerate writes the page and takes Chromium's geometry and screenshots.
func (s *sheet) regenerate(t *testing.T) {
	t.Helper()
	dir := s.dir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	page, err := filepath.Abs(filepath.Join(dir, "page.html"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(page, []byte(s.html()), 0o644); err != nil {
		t.Fatal(err)
	}
	chromium.Tailwind(t, page, filepath.Join(dir, "gallery.css"), fontCSS+shadcnCSS)
	light, dark := s.heights(t)
	w, hgt := s.pageWidth(), light+dark
	geo := geometry{}
	for _, scale := range []int{1, 2} {
		var rows [][]any
		chromium.DumpJSON(t, "file://"+page, w, hgt, scale, &rows)
		g := map[string][][4]float64{}
		for _, r := range rows {
			g[r[0].(string)] = append(g[r[0].(string)], [4]float64{r[1].(float64), r[2].(float64), r[3].(float64), r[4].(float64)})
		}
		geo[fmt.Sprintf("x%d", scale)] = g
		shot := filepath.Join(dir, fmt.Sprintf("x%d.png", scale))
		abs, err := filepath.Abs(shot)
		if err != nil {
			t.Fatal(err)
		}
		chromium.Screenshot(t, "file://"+page, abs, w, hgt, scale, "--allow-file-access-from-files", "--virtual-time-budget=10000")
		golden.WriteBestPNG(t, shot, golden.ReadRGBA(t, shot))
	}
	// One probe per line, so that the diff of a regeneration is readable.
	var sb strings.Builder
	sb.WriteString("{\n")
	for k, key := range []string{"x1", "x2"} {
		fmt.Fprintf(&sb, "%q: {\n", key)
		names := make([]string, 0, len(geo[key]))
		for n := range geo[key] {
			names = append(names, n)
		}
		sort.Strings(names)
		for i, n := range names {
			b, _ := json.Marshal(geo[key][n])
			sep := ","
			if i == len(names)-1 {
				sep = ""
			}
			fmt.Fprintf(&sb, "  %q: %s%s\n", n, b, sep)
		}
		sep := ","
		if k == 1 {
			sep = ""
		}
		fmt.Fprintf(&sb, "}%s\n", sep)
	}
	sb.WriteString("}\n")
	if err := os.WriteFile(filepath.Join(dir, "geometry.json"), []byte(sb.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}

// chromium compares the sheet with Chromium.
func (s *sheet) chromium(t *testing.T) {
	t.Helper()
	dir := s.dir()
	if os.Getenv("TELA_CHROMIUM") == "1" {
		s.regenerate(t)
	}
	if got, err := os.ReadFile(filepath.Join(dir, "page.html")); err != nil || string(got) != s.html() {
		t.Fatalf("%s/page.html is not the page of this sheet: regenerate it with TELA_CHROMIUM=1 (see harness_test.go)", dir)
	}
	data, err := os.ReadFile(filepath.Join(dir, "geometry.json"))
	if err != nil {
		t.Fatal(err)
	}
	var geo geometry
	if err := json.Unmarshal(data, &geo); err != nil {
		t.Fatal(err)
	}
	light, dark := s.heights(t)
	w, hgt := s.pageWidth(), light+dark
	dump := os.Getenv("TELA_CHROMIUM_DUMP")
	var report strings.Builder
	for si, scale := range []int{1, 2} {
		if testing.Short() && si != shortScaleIndex(s.name) {
			continue
		}
		app := telatest.MountFunc(t, func() tela.Node {
			return h.Div(h.Class(fmt.Sprintf("w-[%dpx]", w)), s.panel(false), s.panel(true))
		}, telatest.Size(float32(w), float32(hgt)), telatest.Scale(float64(scale)), telatest.Theme(s.themeOf()))
		img := app.Screenshot()
		if dump != "" {
			golden.WriteBestPNG(t, filepath.Join(dump, fmt.Sprintf("kit_%s_x%d_tela.png", s.name, scale)), img)
		}
		want := geo[fmt.Sprintf("x%d", scale)]
		shot := golden.ReadRGBA(t, filepath.Join(dir, fmt.Sprintf("x%d.png", scale)))
		if shot.Rect != img.Rect {
			t.Fatalf("x%d: Tela's render is %v, Chromium's %v", scale, img.Rect, shot.Rect)
		}
		// Probes: every name Chromium measured must be on Tela's page too.
		names := make([]string, 0, len(want))
		for n := range want {
			names = append(names, n)
		}
		sort.Strings(names)
		worst, worstAt := 0.0, ""
		for _, n := range names {
			if n == "page" {
				continue
			}
			for k, r := range want[n] {
				got := app.Bounds(telatest.ByTestID(n).Nth(k))
				d := edgeDiff([4]float64{float64(got.X), float64(got.Y), float64(got.Width), float64(got.Height)}, r)
				scheme := [2]string{"light", "dark"}[min(k, 1)]
				if n == "panel" {
					scheme = [2]string{"light", "dark"}[k]
				}
				if d > worst {
					worst, worstAt = d, fmt.Sprintf("%s (%s): Tela %.3f %.3f %.3f %.3f, Chromium %.3f %.3f %.3f %.3f", n, scheme, got.X, got.Y, got.Width, got.Height, r[0], r[1], r[2], r[3])
				}
				if d > s.edgeBound(si) {
					t.Errorf("x%d %s (%s): an edge is %.3f px from Chromium's (bound %.2f): Tela %.3f %.3f %.3f %.3f, Chromium %.3f %.3f %.3f %.3f",
						scale, n, scheme, d, s.edgeBound(si), got.X, got.Y, got.Width, got.Height, r[0], r[1], r[2], r[3])
				}
			}
		}
		fmt.Fprintf(&report, "x%d: largest edge difference %.3f px (%s)\n", scale, worst, worstAt)
		// Pixels: the area of each cell, grown by 8 px for its shadow and
		// ring.
		for k, scheme := range []string{"light", "dark"} {
			for _, c := range s.cells {
				b := app.Bounds(telatest.ByTestID(c.name).Nth(k))
				r := image.Rect(int(math.Floor(float64(b.X)-8))*scale, int(math.Floor(float64(b.Y)-8))*scale,
					int(math.Ceil(float64(b.X+b.Width)+8))*scale, int(math.Ceil(float64(b.Y+b.Height)+8))*scale).Intersect(img.Rect)
				d := diffRegion(img, shot, r)
				fmt.Fprintf(&report, "  %-24s %-5s max %3d mean %.3f\n", c.name, scheme, d.max, d.mean)
				if d.mean > s.meanBound(si) {
					t.Errorf("x%d %s (%s): the pixels differ from Chromium's by %.3f levels per channel on average (bound %.2f), at most %d", scale, c.name, scheme, d.mean, s.meanBound(si), d.max)
				}
			}
		}
	}
	t.Log("difference from Chromium:\n" + report.String())
}

// shortScaleIndex is the one scale (0 for 1, 1 for 2) at which a sheet is
// compared with Chromium under -short: a hash of its name (FNV-1a), the
// same in every run, which splits the sheets about evenly between both
// scales. Without -short every sheet is compared at both.
func shortScaleIndex(name string) int {
	h := uint32(2166136261)
	for i := 0; i < len(name); i++ {
		h = (h ^ uint32(name[i])) * 16777619
	}
	return int(h % 2)
}

// edgeDiff is the largest difference between the edges of two rectangles
// given as left, top, width, height.
func edgeDiff(a, b [4]float64) float64 {
	d := 0.0
	for c := range 2 {
		d = math.Max(d, math.Max(math.Abs(a[c]-b[c]), math.Abs(a[c]+a[c+2]-b[c]-b[c+2])))
	}
	return d
}

type regionDiff struct {
	max  int
	mean float64
}

// diffRegion compares the pixels of two images inside r.
func diffRegion(a, b *image.RGBA, r image.Rectangle) regionDiff {
	var d regionDiff
	sum, n := 0, 0
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			pa, pb := a.RGBAAt(x, y), b.RGBAAt(x, y)
			for _, v := range [3]int{int(pa.R) - int(pb.R), int(pa.G) - int(pb.G), int(pa.B) - int(pb.B)} {
				v = max(v, -v)
				sum += v
				d.max = max(d.max, v)
			}
			n += 3
		}
	}
	if n > 0 {
		d.mean = float64(sum) / float64(n)
	}
	return d
}

// cn is shadcn's cn(): the classes joined and merged by tailwind-merge, so
// that a later class replaces an earlier one that sets the same property
// (a size's gap-1 drops the button's gap-2). It is what makes the markup of
// a cell the one a browser gets from shadcn's component. This is a small
// version of tailwind-merge that knows the groups shadcn's components
// conflict on; add a group when a component needs one.
func cn(classes ...string) string {
	var toks []string
	for _, c := range classes {
		toks = append(toks, splitClasses(c)...)
	}
	keep := make([]bool, len(toks))
	seen := map[string]bool{}
	for i := len(toks) - 1; i >= 0; i-- {
		mods, util := splitModifiers(toks[i])
		keep[i] = true
		groups := mergeGroups(util)
		if len(groups) == 0 {
			continue
		}
		conflict := false
		for _, g := range groups {
			if seen[mods+"|"+g] {
				conflict = true
			}
		}
		if conflict {
			keep[i] = false
			continue
		}
		seen[mods+"|"+groups[0]] = true
		// size-* also replaces an earlier w-* and h-*.
		if groups[0] == "size" {
			seen[mods+"|w"] = true
			seen[mods+"|h"] = true
		}
	}
	var out []string
	for i, t := range toks {
		if keep[i] {
			out = append(out, t)
		}
	}
	return strings.Join(out, " ")
}

// splitClasses splits a class string at spaces that are outside brackets.
func splitClasses(s string) []string {
	var out []string
	depth, start := 0, -1
	for i := 0; i <= len(s); i++ {
		if i == len(s) || (s[i] == ' ' && depth == 0) {
			if start >= 0 {
				out = append(out, s[start:i])
				start = -1
			}
			continue
		}
		if start < 0 {
			start = i
		}
		switch s[i] {
		case '[':
			depth++
		case ']':
			depth--
		}
	}
	return out
}

// splitModifiers splits "dark:hover:bg-x" into "dark:hover:" and "bg-x",
// ignoring the colons inside brackets.
func splitModifiers(tok string) (mods, util string) {
	depth, last := 0, -1
	for i := 0; i < len(tok); i++ {
		switch tok[i] {
		case '[':
			depth++
		case ']':
			depth--
		case ':':
			if depth == 0 {
				last = i
			}
		}
	}
	return tok[:last+1], tok[last+1:]
}

var mergeGroupPatterns = []struct {
	group string
	re    *regexp.Regexp
}{
	{"gap", regexp.MustCompile(`^gap-[\d.\[]`)},
	{"px", regexp.MustCompile(`^px-`)},
	{"py", regexp.MustCompile(`^py-`)},
	{"pt", regexp.MustCompile(`^pt-`)},
	{"pb", regexp.MustCompile(`^pb-`)},
	{"h", regexp.MustCompile(`^h-`)},
	{"w", regexp.MustCompile(`^w-`)},
	{"max-w", regexp.MustCompile(`^max-w-`)},
	{"justify", regexp.MustCompile(`^justify-`)},
	{"size", regexp.MustCompile(`^size-`)},
	{"rounded", regexp.MustCompile(`^rounded(-|$)`)},
	{"text-align", regexp.MustCompile(`^text-(left|center|right)$`)},
	{"font-size", regexp.MustCompile(`^text-(xs|sm|base|lg|xl|[2-9]xl)$`)},
	{"font-weight", regexp.MustCompile(`^font-(thin|light|normal|medium|semibold|bold)$`)},
	{"leading", regexp.MustCompile(`^leading-`)},
	{"min-h", regexp.MustCompile(`^min-h-`)},
	{"min-w", regexp.MustCompile(`^min-w-`)},
	{"bg", regexp.MustCompile(`^bg-`)},
	{"border-color", regexp.MustCompile(`^border-(transparent|current|white|black|border|input|ring|background|foreground|primary|secondary|destructive|muted|accent|card|popover|[a-z]+-\d{2,3})(/\d+)?$`)},
	{"text-color", regexp.MustCompile(`^text-(white|black|current|foreground|background|primary|secondary|destructive|muted|accent|card|popover|[a-z]+-\d{2,3})(-foreground)?(/\d+)?$`)},
}

// mergeGroups returns the property groups a utility sets, or none.
func mergeGroups(util string) []string {
	// A group is written on the utility without a leading "-" (negative
	// values) or "!" (important).
	util = strings.TrimLeft(util, "-!")
	for _, p := range mergeGroupPatterns {
		if p.re.MatchString(util) {
			return []string{p.group}
		}
	}
	return nil
}
