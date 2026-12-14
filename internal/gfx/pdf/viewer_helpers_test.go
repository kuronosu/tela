package pdf

import (
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/gfx/raster"
)

// The viewer test's renderings: poppler (pdftoppm) and Ghostscript render
// the documents the Writer produces, and Tela's CPU rasterizer renders
// the same lists, all on white at the same resolution.

// viewers lists the renderers that are installed.
func viewers() (poppler, gs bool) {
	_, e1 := exec.LookPath("pdftoppm")
	_, e2 := exec.LookPath("gs")
	return e1 == nil, e2 == nil
}

// renderPoppler renders page 1 of doc at dpi with pdftoppm.
func renderPoppler(t testing.TB, doc []byte, dpi int) *image.RGBA {
	t.Helper()
	dir := t.TempDir()
	in := filepath.Join(dir, "in.pdf")
	if err := os.WriteFile(in, doc, 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "out")
	if b, err := exec.Command("pdftoppm", "-r", fmt.Sprint(dpi), "-png", "-singlefile", in, out).CombinedOutput(); err != nil {
		t.Fatalf("pdftoppm: %v\n%s", err, b)
	}
	return readPNG(t, out+".png")
}

// renderGS renders page 1 of doc at dpi with Ghostscript, anti-aliased.
func renderGS(t testing.TB, doc []byte, dpi int) *image.RGBA {
	t.Helper()
	dir := t.TempDir()
	in := filepath.Join(dir, "in.pdf")
	if err := os.WriteFile(in, doc, 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "out.png")
	cmd := exec.Command("gs", "-q", "-dNOPAUSE", "-dBATCH", "-dSAFER", "-sDEVICE=png16m",
		fmt.Sprintf("-r%d", dpi), "-dTextAlphaBits=4", "-dGraphicsAlphaBits=4", "-dFirstPage=1", "-dLastPage=1",
		"-sOutputFile="+out, in)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("gs: %v\n%s", err, b)
	}
	return readPNG(t, out)
}

func readPNG(t testing.TB, name string) *image.RGBA {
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

// renderTela renders a list on white at scale, over w x h logical pixels.
func renderTela(dl *gfx.DisplayList, w, h int, scale float32) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, int(float32(w)*scale+0.5), int(float32(h)*scale+0.5)))
	white := gfx.White
	raster.Render(img, dl, raster.Options{Scale: scale, Clear: &white})
	return img
}

// sideBySide writes a, b and c next to each other into a PNG.
func sideBySide(name string, imgs ...*image.RGBA) {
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
	fh, _ := os.Create(name)
	png.Encode(fh, out)
	fh.Close()
}

// nearDiff compares two renderings of the same page allowing for the
// differences of anti-aliasing and of pixel snapping between renderers:
// a pixel's difference is the smallest between it and the pixels of the
// other image in its 3x3 neighborhood, both ways. It returns the share of
// the pixels whose difference exceeds 24 levels on some channel, and the
// mean difference in levels.
func nearDiff(a, b *image.RGBA) (over24, mean float64) {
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
