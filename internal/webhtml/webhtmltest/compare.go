// Package webhtmltest compares the page that internal/webhtml writes of a
// screen with the screen as Tela lays it out and paints it, in Chromium. It
// is for tests, and runs only with TELA_CHROMIUM=1.
package webhtmltest

import (
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/internal/core"
	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/testutil/chromium"
	"github.com/kuronosu/tela/internal/webhtml"
	"github.com/kuronosu/tela/telatest"

	"github.com/kuronosu/tela/fonts/standard"
)

// Screen is what is compared.
type Screen struct {
	Name string
	App  tela.App // its Root is the screen
	// Path is where its router starts.
	Path   string
	Height int // of the window; 0 is 900
	Widths []int
	// Edge is the largest difference accepted between the edges of a box
	// in logical pixels, and Mean the largest mean difference of a color
	// channel in levels.
	Edge, Mean float64
	// Skip names boxes that are known to differ, by a part of their class.
	Skip []string
	// Served is for a page of a server (webhtml.Options).
	Served bool
}

// Widths are the windows that a screen is compared in: a phone, a tablet
// and a desktop.
var Widths = []int{390, 800, 1440}

// Result says how the two differ.
type Result struct {
	Width int
	Dark  bool
	Boxes int
	Worst float64 // the largest difference of an edge
	Over  int     // the boxes over Screen.Edge
	Mean  float64 // of the pixels
	Lines []string
}

// measure waits for the fonts and pictures of the page, and returns the box
// of each of its elements.
const measure = `(async () => {
  await Promise.all([...document.fonts].map(f => f.load().catch(() => 0)));
  await Promise.all([...document.images].map(i => i.decode().catch(() => 0)));
  await new Promise(ok => requestAnimationFrame(() => requestAnimationFrame(ok)));
  const out = [];
  for (const e of document.querySelectorAll("[data-n]")) {
    const r = e.getBoundingClientRect();
    out.push([+e.dataset.n, r.left + scrollX, r.top + scrollY, r.width, r.height, getComputedStyle(e).display == "inline" ? 1 : 0]);
  }
  return out;
})()`

// Compare compares s in each window, light and dark. It writes the pages
// and the pictures into TELA_CHROMIUM_DUMP, when that names a folder.
func Compare(t *testing.T, s Screen) []Result {
	t.Helper()
	if s.Height == 0 {
		s.Height = 900
	}
	if len(s.Widths) == 0 {
		s.Widths = Widths
	}
	if s.Edge == 0 {
		s.Edge = 1
	}
	if s.Mean == 0 {
		s.Mean = 3.5
	}
	dir := t.TempDir()
	if d := os.Getenv("TELA_CHROMIUM_DUMP"); d != "" {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		dir = d
	}
	fonts := append([]tela.Font(nil), s.App.Fonts...)
	fonts = append(fonts, standard.Fonts...)
	var coreFonts []core.Font
	for _, f := range fonts {
		coreFonts = append(coreFonts, core.Font(f))
	}
	coll, err := core.NewFontCollection(coreFonts, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	tab := chromium.Launch(t, chromium.Options{Flags: []string{"--hide-scrollbars"}})
	var out []Result
	for _, w := range s.Widths {
		for _, dark := range []bool{false, true} {
			if s.App.ColorScheme == tela.Light && dark || s.App.ColorScheme == tela.Dark && !dark {
				continue
			}
			cfg := core.Config{RootClass: s.App.RootClass, ClassAliases: s.App.ClassAliases,
				Theme: (*core.Theme)(s.App.Theme), Fonts: coll}
			switch s.App.ColorScheme {
			case tela.Light:
				cfg.ColorScheme = core.ColorSchemeLight
			case tela.Dark:
				cfg.ColorScheme = core.ColorSchemeDark
			}
			r := webhtml.New(webhtml.Options{Config: cfg, Fonts: coreFonts, Size: gfx.Size{W: float32(w), H: float32(s.Height)}, Probe: true, Served: s.Served})
			page, err := r.Render(core.NodeOf(s.App.Root), s.Path)
			if err != nil {
				t.Fatal(err)
			}
			name := fmt.Sprintf("%s_%d", s.Name, w)
			if dark {
				name += "_dark"
			}
			res := compare(t, tab, s, page, dir, name, w, dark)
			img, err := telatest.Render(s.App.Root, telatest.FromApp(s.App), telatest.Size(float32(w), float32(s.Height)), schemeOf(dark), telatest.NoDev())
			if err != nil {
				t.Fatal(err)
			}
			save(t, filepath.Join(dir, name+"_tela.png"), img)
			res.Mean = mean(img, load(t, filepath.Join(dir, name+"_html.png")))
			t.Logf("%-28s boxes %4d  worst edge %7.3f px  over %g px: %d  pixels %.2f  (html %d B, css %d B)", name, res.Boxes, res.Worst, s.Edge, res.Over, res.Mean, len(page.Body), len(page.CSS))
			if res.Over > 0 || res.Mean > s.Mean {
				t.Errorf("%s: %d boxes differ by more than %g px, and the pixels by %.2f levels\n%s", name, res.Over, s.Edge, res.Mean, strings.Join(res.Lines, "\n"))
			}
			if w == s.Widths[0] && !dark {
				for _, m := range page.Needs {
					t.Log("needs a program: " + m)
				}
				for _, m := range page.Warnings {
					t.Log("warning: " + m)
				}
			}
			out = append(out, res)
		}
	}
	return out
}

func schemeOf(dark bool) telatest.Option {
	if dark {
		return telatest.Dark()
	}
	return telatest.Scale(1)
}

const maxLines = 12

func compare(t *testing.T, tab *chromium.Page, s Screen, page *webhtml.Page, dir, name string, w int, dark bool) Result {
	t.Helper()
	for _, a := range page.Assets {
		if err := os.WriteFile(filepath.Join(dir, a.Name), a.Data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(dir, name+".html")
	if err := os.WriteFile(path, page.Document("<title>"+name+"</title>"), 0o644); err != nil {
		t.Fatal(err)
	}
	scheme := "light"
	if dark {
		scheme = "dark"
	}
	tab.Resize(w, s.Height, 1, false)
	tab.Call("Emulation.setEmulatedMedia", map[string]any{"features": []map[string]string{{"name": "prefers-color-scheme", "value": scheme}}}, nil)
	tab.Open("file://" + path)
	var boxes [][6]float64
	tab.Eval(measure, &boxes)
	if err := os.WriteFile(filepath.Join(dir, name+"_html.png"), tab.Screenshot(), 0o644); err != nil {
		t.Fatal(err)
	}

	res := Result{Width: w, Dark: dark, Boxes: len(boxes)}
	type line struct {
		d    float64
		text string
	}
	var lines []line
	for _, b := range boxes {
		n := page.Probes[int(b[0])]
		r := n.Bounds
		if b[3] == 0 && b[4] == 0 || r.Width() == 0 && r.Height() == 0 {
			continue // not shown, or display: contents
		}
		d := math.Max(math.Max(math.Abs(b[1]-float64(r.X0)), math.Abs(b[2]-float64(r.Y0))),
			math.Max(math.Abs(b[1]+b[3]-float64(r.X1)), math.Abs(b[2]+b[4]-float64(r.Y1))))
		if b[5] == 1 {
			// The box of an inline element: Tela's is as high as its lines,
			// and has the space that hangs at the end of one.
			d = math.Max(math.Abs(b[1]-float64(r.X0)), math.Max(float64(r.Y0)-b[2]-2, b[2]+b[4]-float64(r.Y1)-2))
		}
		class := classOf(n)
		skip := false
		for _, k := range s.Skip {
			skip = skip || strings.Contains(class, k)
		}
		if skip {
			continue
		}
		res.Worst = math.Max(res.Worst, d)
		if d > s.Edge {
			res.Over++
			lines = append(lines, line{d, fmt.Sprintf("%7.2f <%v> #%d tela [%.2f %.2f %.2f %.2f] html [%.2f %.2f %.2f %.2f] %q in %s", d, n.Kind, int(b[0]),
				r.X0, r.Y0, r.Width(), r.Height(), b[1], b[2], b[3], b[4], class, n.Component[strings.LastIndexByte(n.Component, '/')+1:])})
		}
	}
	// The first in the page is the cause of those after it.
	for i, l := range lines {
		if i == maxLines {
			res.Lines = append(res.Lines, "...")
			break
		}
		res.Lines = append(res.Lines, l.text)
	}
	return res
}

func classOf(n *core.MarkupNode) string {
	var c []string
	for _, x := range n.Classes {
		c = append(c, x.Source)
	}
	return strings.Join(c, " | ")
}

func save(t *testing.T, path string, img image.Image) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

func load(t *testing.T, path string) image.Image {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	return img
}

// mean is the mean difference of the channels of a and b, in levels.
func mean(a, b image.Image) float64 {
	r := a.Bounds().Intersect(b.Bounds())
	var sum float64
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			r0, g0, b0, _ := a.At(x, y).RGBA()
			r1, g1, b1, _ := b.At(x, y).RGBA()
			for _, d := range [3]float64{float64(r0) - float64(r1), float64(g0) - float64(g1), float64(b0) - float64(b1)} {
				sum += math.Abs(d) / 257
			}
		}
	}
	return sum / float64(3*r.Dx()*r.Dy())
}
