package win32

import (
	"image"
	"image/color"
	"math"
	"strconv"

	xdraw "golang.org/x/image/draw"
)

// The number on the task bar button (badge_windows.go): its text and picture.

// badgeColor is the red of Windows' own badges that want attention.
var badgeColor = color.NRGBA{0xC4, 0x2B, 0x1C, 0xFF}

// badgeText returns what the picture says for n: three characters are all that
// 16 pixels have room for.
func badgeText(n int) string {
	if n > 99 {
		return "99+"
	}
	return strconv.Itoa(n)
}

// badgeImage returns the picture of side pixels: the text, whose shape is ink at
// any size, white on a red disc, or on a rounded box when the text is wide. With
// no ink it is the disc.
func badgeImage(side int, ink *image.Alpha) *image.NRGBA {
	size := ink.Rect.Size()
	wide := size.X > size.Y*3/2
	s := float64(side)
	// The text has the room that the shape leaves: the square in the disc, or
	// nearly all of the box's width.
	roomW, roomH, high, radius := s*0.74, s*0.62, s, s/2
	if wide {
		roomW, high, radius = s*0.86, s*0.8, s*0.28
	}
	text := image.NewAlpha(image.Rect(0, 0, side, side))
	if !ink.Rect.Empty() {
		k := min(roomW/float64(size.X), roomH/float64(size.Y))
		w, h := max(1, int(math.Round(float64(size.X)*k))), max(1, int(math.Round(float64(size.Y)*k)))
		at := image.Pt((side-w)/2, (side-h)/2)
		xdraw.CatmullRom.Scale(text, image.Rectangle{Min: at, Max: at.Add(image.Pt(w, h))}, ink, ink.Rect, xdraw.Src, nil)
	}
	img := image.NewNRGBA(text.Rect)
	mix := func(c uint8, a int) uint8 { return uint8((int(c)*(255-a) + 255*a + 127) / 255) }
	for y := range side {
		for x := range side {
			// The distance to the edge of the rounded box, whose half sides are
			// s/2 and high/2, positive outside.
			dx := max(math.Abs(float64(x)+0.5-s/2)-(s/2-radius), 0)
			dy := max(math.Abs(float64(y)+0.5-s/2)-(high/2-radius), 0)
			cover := min(max(radius-math.Hypot(dx, dy)+0.5, 0), 1)
			a := int(text.AlphaAt(x, y).A)
			img.SetNRGBA(x, y, color.NRGBA{mix(badgeColor.R, a), mix(badgeColor.G, a), mix(badgeColor.B, a), uint8(cover*255 + 0.5)})
		}
	}
	return img
}
