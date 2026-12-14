package svg

import (
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/gfx/raster"
)

// Benchmarks of the costs ADR-095 records: parsing, drawing (recording
// commands) and placing a recorded list, for a typical 24x24 stroke icon
// (icon-stroke.svg: a Lucide-style house, three shapes) and an
// illustration (illustration.svg: gradients, a clip path, a mask, layers,
// dashes; 13 shapes).

func benchDoc(b *testing.B, name string) (*Doc, []byte) {
	data, err := os.ReadFile(filepath.Join("testdata", "chromium", "cells", name+".svg"))
	if err != nil {
		b.Fatal(err)
	}
	d, err := Parse(data)
	if err != nil {
		b.Fatal(err)
	}
	return d, data
}

func benchParse(b *testing.B, name string) {
	_, data := benchDoc(b, name)
	b.ReportAllocs()
	for b.Loop() {
		if _, err := Parse(data); err != nil {
			b.Fatal(err)
		}
	}
}

func benchDraw(b *testing.B, name string, size float32) {
	d, _ := benchDoc(b, name)
	bld := gfx.NewBuilder()
	opts := Options{CurrentColor: gfx.Black}
	b.ReportAllocs()
	for b.Loop() {
		d.Draw(bld, gfx.RectXYWH(0, 0, size, size), opts)
		bld.Finish()
	}
}

func benchDrawRecorded(b *testing.B, name string, size float32) {
	d, _ := benchDoc(b, name)
	bld := gfx.NewBuilder()
	list := d.Record(Options{CurrentColor: gfx.Black})
	b.ReportAllocs()
	for b.Loop() {
		d.DrawRecorded(bld, gfx.RectXYWH(0, 0, size, size), list)
		bld.Finish()
	}
}

func benchRaster(b *testing.B, name string, size float32, scale float32) {
	d, _ := benchDoc(b, name)
	bld := gfx.NewBuilder()
	d.Draw(bld, gfx.RectXYWH(0, 0, size, size), Options{CurrentColor: gfx.Black})
	list := bld.Finish()
	n := int(size * scale)
	img := image.NewRGBA(image.Rect(0, 0, n, n))
	r := raster.NewRenderer()
	b.ReportAllocs()
	for b.Loop() {
		r.Render(img, list, raster.Options{Scale: scale, Workers: 1})
	}
}

func BenchmarkParseIcon(b *testing.B)                { benchParse(b, "icon-stroke") }
func BenchmarkParseIllustration(b *testing.B)        { benchParse(b, "illustration") }
func BenchmarkDrawIcon(b *testing.B)                 { benchDraw(b, "icon-stroke", 24) }
func BenchmarkDrawIllustration(b *testing.B)         { benchDraw(b, "illustration", 200) }
func BenchmarkDrawRecordedIcon(b *testing.B)         { benchDrawRecorded(b, "icon-stroke", 24) }
func BenchmarkDrawRecordedIllustration(b *testing.B) { benchDrawRecorded(b, "illustration", 200) }
func BenchmarkRasterIcon(b *testing.B)               { benchRaster(b, "icon-stroke", 24, 2) }
func BenchmarkRasterIllustration(b *testing.B)       { benchRaster(b, "illustration", 200, 2) }

// textDoc is a text-heavy document (ADR-321): about 600 characters in
// paragraphs of tspans with spacing, decorations, a gradient, a textPath
// and a rotated line.
var textDoc = func() []byte {
	var b strings.Builder
	b.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 400 400" font-family="sans-serif" font-size="12">`)
	b.WriteString(`<linearGradient id="g"><stop stop-color="#08f"/><stop offset="1" stop-color="#f80"/></linearGradient>`)
	b.WriteString(`<path id="p" d="M20 360 C 120 300 280 420 380 340"/>`)
	for i := 0; i < 8; i++ {
		fmt.Fprintf(&b, `<text x="20" y="%d">The quick <tspan font-weight="bold" fill="url(#g)">brown fox</tspan> jumps over the <tspan text-decoration="underline" letter-spacing="1">lazy dog</tspan>, again.</text>`, 30+i*30)
	}
	b.WriteString(`<text><textPath href="#p" startOffset="10%">Text laid out along a curved path, glyph by glyph.</textPath></text>`)
	b.WriteString(`<text x="200" y="320" text-anchor="middle" rotate="0 10 20 30" stroke="#000" stroke-width="0.5" fill="none">Outlined and rotated</text>`)
	b.WriteString(`</svg>`)
	return []byte(b.String())
}()

func BenchmarkParseText(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		if _, err := Parse(textDoc); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkLayoutText is the first draw of a document with text with a
// font collection: the conversion with the fonts (shaping and layout) and
// the recording of the list.
func BenchmarkLayoutText(b *testing.B) {
	d, err := Parse(textDoc)
	if err != nil {
		b.Fatal(err)
	}
	opts := Options{CurrentColor: gfx.Black, Fonts: stdFonts()}
	d.Record(opts) // the fonts' tables
	b.ReportAllocs()
	for b.Loop() {
		opts.FontsGen++
		d.Record(opts)
	}
}

// BenchmarkDrawText is every later draw: the converted tree is cached.
func BenchmarkDrawText(b *testing.B) {
	d, err := Parse(textDoc)
	if err != nil {
		b.Fatal(err)
	}
	bld := gfx.NewBuilder()
	opts := Options{CurrentColor: gfx.Black, Fonts: stdFonts()}
	d.Record(opts)
	b.ReportAllocs()
	for b.Loop() {
		d.Draw(bld, gfx.RectXYWH(0, 0, 400, 400), opts)
		bld.Finish()
	}
}
