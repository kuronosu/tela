package cocoa

import (
	"math"
	"testing"

	"github.com/kuronosu/tela/internal/platform"
)

func TestFitPage(t *testing.T) {
	a4 := platform.PrintSize{W: 595, H: 842}
	for _, c := range []struct {
		page        platform.PrintSize
		w, h        float64
		x, y, scale float64
	}{
		{a4, 595, 842, 0, 0, 1}, // the same paper
		{platform.PrintSize{W: 420, H: 595}, 595, 842, 87.5, 123.5, 1}, // A5 on A4: centered
		{a4, 842, 595, (842 - 595*595.0/842) / 2, 0, 595.0 / 842},      // A4 on landscape A4: shrunk to the height
	} {
		x, y, s := fitPage(c.page, c.w, c.h)
		if math.Abs(x-c.x) > 1e-9 || math.Abs(y-c.y) > 1e-9 || math.Abs(s-c.scale) > 1e-9 {
			t.Errorf("fitPage(%v, %v, %v) = %v, %v, %v; want %v, %v, %v", c.page, c.w, c.h, x, y, s, c.x, c.y, c.scale)
		}
	}
}
