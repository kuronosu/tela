// Package pdftest renders PDF documents with poppler and Ghostscript and
// compares renderings, for the tests that check Tela's PDFs in real
// viewers (ADR-324, ADR-328): the writer's (internal/gfx/pdf), the
// documents of tela.ExportPDF and kit's pages. Only tests import it.
//
// The tools are found on the PATH: pdftoppm and pdftotext (poppler-utils)
// and gs (Ghostscript). A test skips when one it needs is missing.
package pdftest

import (
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Viewers reports which renderers are installed.
func Viewers() (poppler, gs bool) {
	_, e1 := exec.LookPath("pdftoppm")
	_, e2 := exec.LookPath("gs")
	return e1 == nil, e2 == nil
}

// SkipWithoutViewers skips t unless poppler and Ghostscript are both
// installed.
func SkipWithoutViewers(t testing.TB) {
	t.Helper()
	if poppler, gs := Viewers(); !poppler || !gs {
		t.Skip("needs pdftoppm (poppler-utils) and gs (Ghostscript)")
	}
}

// writeTemp writes doc into a new temporary directory of t.
func writeTemp(t testing.TB, doc []byte) (dir, in string) {
	t.Helper()
	dir = t.TempDir()
	in = filepath.Join(dir, "in.pdf")
	if err := os.WriteFile(in, doc, 0o644); err != nil {
		t.Fatal(err)
	}
	return dir, in
}

// Poppler renders page (from 1) of doc at dpi with pdftoppm.
func Poppler(t testing.TB, doc []byte, page, dpi int) *image.RGBA {
	t.Helper()
	dir, in := writeTemp(t, doc)
	out := filepath.Join(dir, "out")
	p := fmt.Sprint(page)
	if b, err := exec.Command("pdftoppm", "-r", fmt.Sprint(dpi), "-f", p, "-l", p, "-png", "-singlefile", in, out).CombinedOutput(); err != nil {
		t.Fatalf("pdftoppm: %v\n%s", err, b)
	}
	return ReadPNG(t, out+".png")
}

// Ghostscript renders page (from 1) of doc at dpi with Ghostscript,
// anti-aliased.
func Ghostscript(t testing.TB, doc []byte, page, dpi int) *image.RGBA {
	t.Helper()
	dir, in := writeTemp(t, doc)
	out := filepath.Join(dir, "out.png")
	cmd := exec.Command("gs", "-q", "-dNOPAUSE", "-dBATCH", "-dSAFER", "-sDEVICE=png16m",
		fmt.Sprintf("-r%d", dpi), "-dTextAlphaBits=4", "-dGraphicsAlphaBits=4",
		fmt.Sprintf("-dFirstPage=%d", page), fmt.Sprintf("-dLastPage=%d", page),
		"-sOutputFile="+out, in)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("gs: %v\n%s", err, b)
	}
	return ReadPNG(t, out)
}

// Text returns the text of doc as pdftotext extracts it, its pages
// separated by form feeds; it skips t when pdftotext is missing.
func Text(t testing.TB, doc []byte) string {
	t.Helper()
	if _, err := exec.LookPath("pdftotext"); err != nil {
		t.Skip("needs pdftotext (poppler-utils)")
	}
	_, in := writeTemp(t, doc)
	b, err := exec.Command("pdftotext", in, "-").CombinedOutput()
	if err != nil {
		t.Fatalf("pdftotext: %v\n%s", err, b)
	}
	return string(b)
}

// ReadPNG reads a PNG file as RGBA.
func ReadPNG(t testing.TB, name string) *image.RGBA {
	t.Helper()
	fh, err := os.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	defer fh.Close()
	img, err := png.Decode(fh)
	if err != nil {
		t.Fatal(err)
	}
	rgba := image.NewRGBA(img.Bounds())
	draw.Draw(rgba, rgba.Rect, img, img.Bounds().Min, draw.Src)
	return rgba
}

// SideBySide writes imgs next to each other into a PNG file, on black, for
// a look at a failure.
func SideBySide(name string, imgs ...*image.RGBA) {
	w, h := 0, 0
	for _, m := range imgs {
		w += m.Rect.Dx() + 4
		h = max(h, m.Rect.Dy())
	}
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(out, out.Rect, image.NewUniform(image.Black), image.Point{}, draw.Src)
	x := 0
	for _, m := range imgs {
		draw.Draw(out, m.Rect.Add(image.Pt(x, 0)), m, m.Rect.Min, draw.Src)
		x += m.Rect.Dx() + 4
	}
	fh, err := os.Create(name)
	if err != nil {
		return
	}
	_ = png.Encode(fh, out)
	_ = fh.Close()
}

// NearDiff compares two renderings of the same page allowing for the
// differences of anti-aliasing and of pixel snapping between renderers:
// a pixel's difference is the smallest between it and the pixels of the
// other image in its 3x3 neighborhood, both ways. It returns the share of
// the pixels whose difference exceeds 24 levels on some channel, and the
// mean difference in levels.
func NearDiff(a, b *image.RGBA) (over24, mean float64) {
	r := a.Rect.Intersect(b.Rect)
	if r.Empty() {
		return 1, 255
	}
	one := func(p, q *image.RGBA, x, y int) int {
		best := 1 << 30
		i := p.PixOffset(x, y)
		for dy := -1; dy <= 1; dy++ {
			for dx := -1; dx <= 1; dx++ {
				if !image.Pt(x+dx, y+dy).In(r) {
					continue
				}
				j := q.PixOffset(x+dx, y+dy)
				d := 0
				for c := 0; c < 3; c++ {
					d = max(d, abs(int(p.Pix[i+c])-int(q.Pix[j+c])))
				}
				best = min(best, d)
			}
		}
		return best
	}
	n, sum := 0, 0
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			d := max(one(a, b, x, y), one(b, a, x, y))
			sum += d
			if d > 24 {
				n++
			}
		}
	}
	px := float64(r.Dx() * r.Dy())
	return float64(n) / px, float64(sum) / px
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// Comparison is the result of Compare: the three renderings of a page and
// how far each pair is apart (NearDiff).
type Comparison struct {
	Tela, Poppler, Ghostscript *image.RGBA
	// Pairs are poppler/tela, ghostscript/tela and poppler/ghostscript.
	Pairs [3]Pair
}

// Pair is how far two renderings are apart.
type Pair struct {
	Name        string
	Share, Mean float64
}

// Compare renders page (from 1) of doc with poppler and Ghostscript at dpi
// and compares them two by two with tela, Tela's rendering of the same
// page at the same resolution, logging the measures. Call
// SkipWithoutViewers first.
func Compare(t testing.TB, doc []byte, page, dpi int, tela *image.RGBA) Comparison {
	t.Helper()
	c := Comparison{Tela: tela, Poppler: Poppler(t, doc, page, dpi), Ghostscript: Ghostscript(t, doc, page, dpi)}
	if c.Poppler.Rect != tela.Rect || c.Ghostscript.Rect != tela.Rect {
		t.Fatalf("page %d sizes: tela %v, poppler %v, Ghostscript %v", page, tela.Rect, c.Poppler.Rect, c.Ghostscript.Rect)
	}
	for i, p := range []struct {
		name string
		a, b *image.RGBA
	}{{"poppler/tela", c.Poppler, tela}, {"ghostscript/tela", c.Ghostscript, tela}, {"poppler/ghostscript", c.Poppler, c.Ghostscript}} {
		share, mean := NearDiff(p.a, p.b)
		c.Pairs[i] = Pair{p.name, share, mean}
		t.Logf("page %d %s: %.4f of the pixels over 24 levels, mean %.2f", page, p.name, share, mean)
	}
	return c
}

// Within reports the pairs that are further apart than share or mean, nil
// when none is.
func (c Comparison) Within(share, mean float64) (bad []string) {
	for _, p := range c.Pairs {
		if p.Share > share || p.Mean > mean {
			bad = append(bad, p.Name)
		}
	}
	return bad
}
