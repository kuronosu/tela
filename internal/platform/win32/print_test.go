package win32

import (
	"image"
	"slices"
	"testing"

	"github.com/kuronosu/tela/internal/platform"
)

func TestPrintOrder(t *testing.T) {
	for _, c := range []struct {
		pages   int
		ranges  []pageRange
		copies  int
		collate bool
		want    []int
	}{
		{3, nil, 1, false, []int{0, 1, 2}},
		{3, nil, 2, true, []int{0, 1, 2, 0, 1, 2}},
		{3, nil, 2, false, []int{0, 0, 1, 1, 2, 2}},
		{5, []pageRange{{3, 1}, {4, 9}}, 0, false, []int{1, 2, 3, 4}}, // reversed, clipped, at least one copy
		{2, []pageRange{{5, 6}}, 1, true, nil},
	} {
		if got := printOrder(c.pages, c.ranges, c.copies, c.collate); !slices.Equal(got, c.want) {
			t.Errorf("printOrder(%d, %v, %d, %v) = %v, want %v", c.pages, c.ranges, c.copies, c.collate, got, c.want)
		}
	}
}

// a4At600 is an A4 printer at 600 dpi with margins of 100 pixels
// (about 4 mm) on each side.
var a4At600 = deviceCaps{dpiX: 600, dpiY: 600, paperW: 4961, paperH: 7016, offX: 100, offY: 100, horzRes: 4761, vertRes: 6816}

func TestPlacePage(t *testing.T) {
	// An A4 page on A4 paper: its size, the device's resolution, the
	// printable area's offset taken off.
	p := placePage(platform.PrintSize{W: 595.28, H: 841.89}, a4At600)
	if p.dpi != 600 || p.src != image.Pt(4961, 7016) || p.dst != image.Rect(-100, -100, 4861, 6916) {
		t.Errorf("A4 on A4: %+v", p)
	}
	// A5 on A4: centered, not enlarged.
	p = placePage(platform.PrintSize{W: 419.53, H: 595.28}, a4At600)
	if p.dpi != 600 || p.src != image.Pt(3496, 4961) || p.dst.Dx() != 3496 || p.dst.Min.X != 632 {
		t.Errorf("A5 on A4: %+v", p)
	}
	// A3 on A4: shrunk to the paper, rasterized at the shrunk resolution.
	p = placePage(platform.PrintSize{W: 841.89, H: 1190.55}, a4At600)
	if p.dpi < 424 || p.dpi > 425 || p.dst.Dx() > a4At600.paperW || p.dst.Dy() > a4At600.paperH+1 || p.src.X != p.dst.Dx() {
		t.Errorf("A3 on A4: %+v", p)
	}
	// 1200 dpi: rasterized at 600, stretched by the device.
	hi := deviceCaps{dpiX: 1200, dpiY: 1200, paperW: 9922, paperH: 14032}
	p = placePage(platform.PrintSize{W: 595.28, H: 841.89}, hi)
	if p.dpi != 600 || p.src != image.Pt(4961, 7016) || p.dst != image.Rect(0, 0, 9921, 14032) {
		t.Errorf("A4 at 1200 dpi: %+v", p)
	}
	// Landscape paper: a portrait page shrinks to its height.
	land := deviceCaps{dpiX: 300, dpiY: 300, paperW: 3508, paperH: 2480}
	p = placePage(platform.PrintSize{W: 595.28, H: 841.89}, land)
	if p.dst.Dy() != 2480 || p.dst.Dx() >= 2480 {
		t.Errorf("portrait on landscape: %+v", p)
	}
}

func TestPageBands(t *testing.T) {
	p := pagePlacement{dpi: 600, src: image.Pt(100, 1000), dst: image.Rect(10, 20, 210, 2020)}
	bands := pageBands(p, 4*100*300) // 300 rows each
	if len(bands) != 4 || bands[3].src != image.Rect(0, 900, 100, 1000) {
		t.Fatalf("bands %+v", bands)
	}
	y := p.dst.Min.Y
	for _, b := range bands {
		if b.dst.Min.Y != y || b.dst.Min.X != 10 || b.dst.Max.X != 210 {
			t.Errorf("band %+v does not follow row %d", b, y)
		}
		y = b.dst.Max.Y
	}
	if y != p.dst.Max.Y {
		t.Errorf("bands end at row %d, want %d", y, p.dst.Max.Y)
	}
}

func TestDIB24(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 5, 2, 7)) // a band of rows 5 and 6
	copy(img.Pix, []byte{
		255, 0, 0, 255, 0, 0, 0, 0, // red, transparent
		0, 64, 0, 128, 10, 20, 30, 255, // half-transparent green, opaque
	})
	pix, stride := dib24(img)
	if stride != 8 || len(pix) != 16 {
		t.Fatalf("stride %d, %d bytes", stride, len(pix))
	}
	want := []byte{
		127, 191, 127, 30, 20, 10, 0, 0, // the last row first, BGR over white
		0, 0, 255, 255, 255, 255, 0, 0,
	}
	if !slices.Equal(pix, want) {
		t.Errorf("dib24 = %v, want %v", pix, want)
	}
}

func TestDevmodePaper(t *testing.T) {
	if code, _, _ := devmodePaper(platform.PrintSize{W: 595.28, H: 841.89}); code != 9 {
		t.Errorf("A4 is DMPAPER %d, want 9", code)
	}
	if code, _, _ := devmodePaper(platform.PrintSize{W: 792, H: 612}); code != 1 {
		t.Errorf("Letter turned is DMPAPER %d, want 1", code)
	}
	if code, w, h := devmodePaper(platform.PrintSize{W: 283.46, H: 425.2}); code != 0 || w != 1000 || h != 1500 {
		t.Errorf("100 × 150 mm = %d, %d × %d tenths", code, w, h)
	}
	if p := paperOf(deviceCaps{dpiX: 600, dpiY: 600, paperW: 7016, paperH: 4961}); p.W < 595 || p.W > 596 || p.H < 841 || p.H > 842 {
		t.Errorf("paperOf a landscape A4 = %v, want A4 portrait", p)
	}
}
