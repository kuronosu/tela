package cocoa

import "github.com/kuronosu/tela/internal/platform"

// The pure half of printing (print_darwin.go runs the operation), tested
// on every OS.

// fitPage returns where a page of size points is drawn on a sheet of w ×
// h points: its offset from the sheet's corner and its scale, centered,
// shrunk to fit a smaller sheet and never enlarged (the placement of
// Win32's spooler and of CGPDFPageGetDrawingTransform).
func fitPage(size platform.PrintSize, w, h float64) (x, y, scale float64) {
	scale = 1
	if size.W > 0 && size.H > 0 && w > 0 && h > 0 {
		scale = min(1, w/size.W, h/size.H)
	}
	return (w - size.W*scale) / 2, (h - size.H*scale) / 2, scale
}
