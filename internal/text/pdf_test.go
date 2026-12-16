package text

import (
	"bytes"
	"image"
	"image/draw"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/gfx/pdf"
	"github.com/kuronosu/tela/internal/gfx/raster"
)

// pdfLines are the paragraphs of the PDF test: one per kind of font the
// PDF writer embeds.
var pdfLines = []struct {
	text string
	st   TextStyle
}{
	{"Variable Inter, regular", TextStyle{Families: []string{"Inter"}, Size: 18}},
	{"Variable Inter, bold italic", TextStyle{Families: []string{"Inter"}, Size: 18, Weight: 700, Style: StyleItalic}},
	{"JetBrains Mono: x := 42", TextStyle{Families: []string{"JetBrains Mono"}, Size: 16}},
	{"CFF 日本語のテキスト", TextStyle{Families: []string{"Noto Sans JP"}, Size: 18}},
	{"吾輩は猫である。名前はまだ無い。", TextStyle{Families: []string{"Noto Sans JP"}, Size: 18, Weight: 700, Style: StyleItalic}},
	{"مرحبا بالعالم", TextStyle{Families: []string{"Noto Sans Arabic"}, Size: 20}},
	{"Emoji 🎉🚀 done", TextStyle{Families: []string{"Inter", "emoji"}, Size: 20}},
	{"Ligatures: office ffi fl", TextStyle{Families: []string{"Inter"}, Size: 18}},
}

// pdfDoc lays out pdfLines and writes them as one PDF page; it returns the
// document and the list.
func pdfDoc(t *testing.T) ([]byte, *gfx.DisplayList, int, int) {
	t.Helper()
	const w, h = 420, 340
	b := gfx.NewBuilder()
	b.FillRect(gfx.RectXYWH(0, 0, w, h), gfx.White)
	y := float32(10)
	for _, ln := range pdfLines {
		st := ln.st
		st.Paint = gfx.MustParseHex("#0f172a")
		l := simple(t, ln.text, ParagraphStyle{}, st, w-20)
		l.Paint(b, gfx.Pt(10, y))
		y += l.Height() + 6
	}
	dl := b.Finish()
	var buf bytes.Buffer
	pw := pdf.New(&buf, pdf.Options{Title: "Fonts"})
	if err := pw.AddPage(pdf.Page{Size: gfx.Size{W: w * 0.75, H: h * 0.75}, List: dl}); err != nil {
		t.Fatal(err)
	}
	if err := pw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes(), dl, w, h
}

// The PDF of laid-out text keeps the text: pdftotext finds every
// paragraph, ligatures and emoji included, and pdffonts lists the fonts,
// embedded.
func TestPDFText(t *testing.T) {
	doc, _, _, _ := pdfDoc(t)
	file := filepath.Join(t.TempDir(), "fonts.pdf")
	if err := os.WriteFile(file, doc, 0o644); err != nil {
		t.Fatal(err)
	}
	// Both: Git for Windows has a pdftotext of its own, not poppler's.
	for _, tool := range []string{"pdftotext", "pdffonts"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip("needs pdftotext and pdffonts (poppler-utils)")
		}
	}
	out, err := exec.Command("pdftotext", file, "-").CombinedOutput()
	if err != nil {
		t.Fatalf("pdftotext: %v\n%s", err, out)
	}
	got := string(out)
	for _, ln := range pdfLines {
		if !strings.Contains(got, ln.text) {
			t.Errorf("pdftotext: no %q in\n%s", ln.text, got)
		}
	}
	out, err = exec.Command("pdffonts", file).CombinedOutput()
	if err != nil {
		t.Fatalf("pdffonts: %v\n%s", err, out)
	}
	for _, name := range []string{"Inter", "JetBrains-Mono", "Noto-Sans-JP", "Noto-Sans-JP-synthetic-bold-synthetic-oblique", "Noto-Sans-Arabic", "Noto-Color-Emoji"} {
		if !strings.Contains(string(out), name) {
			t.Errorf("pdffonts: no %s in\n%s", name, out)
		}
	}
	for _, line := range strings.Split(string(out), "\n")[2:] {
		if f := strings.Fields(line); len(f) > 5 && f[len(f)-5] != "yes" {
			t.Errorf("pdffonts: a font is not embedded: %s", line)
		}
	}
	testPDFArabic(t)
}

// testPDFArabic: glyphs that show several letters (the forms of beh, teh
// and noon without their dots, lam and alef) keep each one's text, in
// logical order.
func testPDFArabic(t *testing.T) {
	t.Helper()
	for _, s := range []string{
		"لغة البرمجة جو هي لغة سريعة وبسيطة",
		"السلام عليكم ورحمة الله وبركاته",
		"مرحبا بالعالم هذا نص عربي للتجربة",
		"تثبيت بنت بيت ثلاث نبيل",
		"السلام عليكم لا إله abc",
	} {
		l := simple(t, s, ParagraphStyle{Direction: DirectionRTL}, TextStyle{Families: []string{"Noto Sans Arabic", "Inter"}, Size: 20, Paint: gfx.Black}, 500)
		b := gfx.NewBuilder()
		l.Paint(b, gfx.Pt(10, 10))
		var buf bytes.Buffer
		pw := pdf.New(&buf, pdf.Options{})
		if err := pw.AddPage(pdf.Page{Size: gfx.Size{W: 400, H: 60}, List: b.Finish()}); err != nil {
			t.Fatal(err)
		}
		if err := pw.Close(); err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(t.TempDir(), "a.pdf")
		if err := os.WriteFile(file, buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		out, err := exec.Command("pdftotext", file, "-").CombinedOutput()
		if err != nil {
			t.Fatalf("pdftotext: %v\n%s", err, out)
		}
		// pdftotext marks the directions.
		got := strings.Map(func(r rune) rune {
			if r >= 0x202A && r <= 0x202E || r == '\f' {
				return -1
			}
			return r
		}, string(out))
		if strings.TrimSpace(got) != s {
			t.Errorf("pdftotext: %q, want %q", strings.TrimSpace(got), s)
		}
	}
}

// poppler draws the text as Tela does: the TrueType programs the writer
// builds from the outlines (quadratic and cubic, variable instances and
// synthetic faces) give the same shapes.
func TestPDFTextPixels(t *testing.T) {
	if _, err := exec.LookPath("pdftoppm"); err != nil {
		t.Skip("needs pdftoppm (poppler-utils)")
	}
	doc, dl, w, h := pdfDoc(t)
	dir := t.TempDir()
	in := filepath.Join(dir, "fonts.pdf")
	if err := os.WriteFile(in, doc, 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("pdftoppm", "-r", "192", "-png", "-singlefile", in, filepath.Join(dir, "out")).CombinedOutput(); err != nil {
		t.Fatalf("pdftoppm: %v\n%s", err, out)
	}
	fh, err := os.Open(filepath.Join(dir, "out.png"))
	if err != nil {
		t.Fatal(err)
	}
	defer fh.Close()
	img, err := png.Decode(fh)
	if err != nil {
		t.Fatal(err)
	}
	pop := image.NewRGBA(img.Bounds())
	draw.Draw(pop, pop.Rect, img, img.Bounds().Min, draw.Src)
	tela := image.NewRGBA(image.Rect(0, 0, 2*w, 2*h))
	raster.Render(tela, dl, raster.Options{Scale: 2})
	if pop.Rect != tela.Rect {
		t.Fatalf("poppler %v, tela %v", pop.Rect, tela.Rect)
	}
	// Measured with poppler 26.11: 0.0029 of the pixels over 24 levels,
	// mean 0.27 (glyph edges anti-aliased differently).
	share, mean := pdfNearDiff(pop, tela)
	t.Logf("poppler/tela: %.4f of the pixels over 24 levels, mean %.2f", share, mean)
	if share > 0.01 || mean > 1 {
		name := filepath.Join(os.TempDir(), "tela-pdf-fonts.png")
		both := image.NewRGBA(image.Rect(0, 0, 2*tela.Rect.Dx(), tela.Rect.Dy()))
		draw.Draw(both, tela.Rect, tela, image.Point{}, draw.Src)
		draw.Draw(both, tela.Rect.Add(image.Pt(tela.Rect.Dx(), 0)), pop, image.Point{}, draw.Src)
		if f, err := os.Create(name); err == nil {
			png.Encode(f, both)
			f.Close()
		}
		t.Errorf("poppler and Tela differ beyond 0.01 / 1; side by side in %s", name)
	}
}

// pdfNearDiff is pdf's viewer comparison: the difference of a pixel is
// the smallest with the other image's 3x3 neighborhood, both ways; it
// returns the share over 24 levels and the mean.
func pdfNearDiff(a, b *image.RGBA) (over24, mean float64) {
	r := a.Rect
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
					d = max(d, int(p.Pix[i+c])-int(q.Pix[j+c]), int(q.Pix[j+c])-int(p.Pix[i+c]))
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

// Painting fills DrawGlyphRun.Text with the source text of the run and
// each glyph's Cluster with its cluster's offset in it; hyphens and
// ellipses that layout adds show no text.
func TestPaintText(t *testing.T) {
	src := "Hy\u00adphen\u00ada\u00adtion and office ligatures wrap over lines, مرحبا بالعالم"
	st := TextStyle{Families: []string{"Inter", "Noto Sans Arabic"}, Size: 16, Hyphens: HyphensManual}
	for _, ps := range []ParagraphStyle{{}, {LineClamp: 2}} {
		l := simple(t, src, ps, st, 120)
		b := gfx.NewBuilder()
		l.Paint(b, gfx.Pt(0, 0))
		dl := b.Finish()
		var all strings.Builder
		for i := range dl.Len() {
			run, ok := dl.At(i).(gfx.DrawGlyphRun)
			if !ok {
				continue
			}
			if run.Text == "" || !strings.Contains(src, run.Text) {
				t.Errorf("run text %q is not a part of the source", run.Text)
			}
			for _, g := range run.Glyphs {
				if g.Cluster < -1 || int(g.Cluster) >= len(run.Text) {
					t.Errorf("run %q: cluster %d out of the text", run.Text, g.Cluster)
				}
			}
			all.WriteString(run.Text)
		}
		for _, w := range []string{"office", "lines,"} {
			if ps.LineClamp == 0 && !strings.Contains(all.String(), w) {
				t.Errorf("no run shows %q: %q", w, all.String())
			}
		}
	}
}
