package win32

import (
	"image"
	"image/color"
	"testing"
)

func TestBadgeText(t *testing.T) {
	for n, want := range map[int]string{1: "1", 42: "42", 99: "99", 100: "99+", 12345: "99+"} {
		if got := badgeText(n); got != want {
			t.Errorf("badgeText(%d) = %q, want %q", n, got, want)
		}
	}
}

// TestBadgeImage paints a bar as the text: a tall one on the disc and a wide one
// on the box.
func TestBadgeImage(t *testing.T) {
	bar := func(w, h int) *image.Alpha {
		ink := image.NewAlpha(image.Rect(7, 3, 7+w, 3+h)) // as a SubImage has it
		for i := range ink.Pix {
			ink.Pix[i] = 0xFF
		}
		return ink
	}
	white := color.NRGBA{0xFF, 0xFF, 0xFF, 0xFF}
	for _, side := range []int{16, 20, 24, 32, 48} {
		for _, tc := range []struct {
			name string
			ink  *image.Alpha
			mid  color.NRGBA
			top  uint8 // the alpha of the middle of the first row
		}{
			{"digit", bar(20, 70), white, 0xF0},
			{"99+", bar(150, 70), white, 0},
			{"no font", bar(0, 0), badgeColor, 0xF0},
		} {
			img := badgeImage(side, tc.ink)
			if got := img.NRGBAAt(side/2, side/2); got != tc.mid {
				t.Errorf("%s at %d: the middle is %v, want %v", tc.name, side, got, tc.mid)
			}
			if got := img.NRGBAAt(side/2, 0).A; got < tc.top || tc.top == 0 && got > 0x80 {
				t.Errorf("%s at %d: the alpha of the top is %d, want about %d", tc.name, side, got, tc.top)
			}
			for _, p := range []image.Point{{0, 0}, {side - 1, 0}, {0, side - 1}, {side - 1, side - 1}} {
				if got := img.NRGBAAt(p.X, p.Y).A; got != 0 {
					t.Errorf("%s at %d: the corner %v has alpha %d", tc.name, side, p, got)
				}
			}
			// The same on both sides, up to the pixel that a text of odd width
			// is off the middle by.
			for y := range side {
				l, r := img.NRGBAAt(0, y).A, img.NRGBAAt(side-1, y).A
				if l != r {
					t.Errorf("%s at %d: row %d has alpha %d left and %d right", tc.name, side, y, l, r)
				}
			}
		}
	}
}
