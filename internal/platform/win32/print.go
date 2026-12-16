package win32

import (
	"image"
	"math"
	"structs"
	"unsafe"

	"github.com/kuronosu/tela/internal/platform"
)

// The pure half of printing (platform contract v19, ADR-327;
// print_windows.go shows PrintDlgExW and spools): the order of the pages
// and copies, where a page lies on the device, its bands, and the DIB a
// band is sent as.

// maxPrintDPI caps the resolution pages are rasterized at: a printer of
// 1200 dpi gets 600-dpi pixels, which the device stretches (StretchDIBits)
// at a quarter of the memory and rasterizing time.
const maxPrintDPI = 600

// PrintDlgEx flags (commdlg.h) of the calls that newPrintDlg and askPrint
// prepare.
const (
	pdNoSelection      = 0x00000004
	pdNoWarning        = 0x00000080
	pdReturnDefault    = 0x00000400
	pdHidePrintToFile  = 0x00100000
	pdNoCurrentPage    = 0x00800000
	startPageGeneral   = 0xffffffff
	maxPrintPageRanges = 64
)

// printDlgEx is PRINTDLGEXW. Its fields are 4 bytes or pointers, so Go's
// layout is C's on 32 and 64 bits (commdlg.h packs it by bytes on 32-bit
// Windows, where nothing needs padding).
type printDlgEx struct {
	_              structs.HostLayout
	structSize     uint32
	hwndOwner      uintptr
	devMode        uintptr
	devNames       uintptr
	dc             uintptr
	flags          uint32
	flags2         uint32
	exclusionFlags uint32
	nPageRanges    uint32
	nMaxPageRanges uint32
	pageRanges     *printPageRange
	minPage        uint32
	maxPage        uint32
	copies         uint32
	instance       uintptr
	printTemplate  *uint16
	callback       uintptr
	nPropertyPages uint32
	propertyPages  uintptr
	startPage      uint32
	resultAction   uint32
}

// printPageRange is PRINTPAGERANGE: 1-based pages.
type printPageRange struct {
	_        structs.HostLayout
	from, to uint32
}

// newPrintDlg returns the PRINTDLGEXW of the call that reads the default
// printer's settings (PD_RETURNDEFAULT: no dialog), for a dialog owned by
// the window owner, over pages pages. PrintDlgEx checks the whole structure
// also then: without PD_NOPAGENUMS it answers E_INVALIDARG unless there is
// room for page ranges. PD_NOWARNING: without a printer, only the dialog's
// own call says so.
func newPrintDlg(owner uintptr, pages int) printDlgEx {
	pd := printDlgEx{
		hwndOwner:      owner,
		flags:          pdReturnDefault | pdNoWarning,
		nMaxPageRanges: maxPrintPageRanges,
		pageRanges:     &make([]printPageRange, maxPrintPageRanges)[0],
		minPage:        1,
		maxPage:        uint32(pages),
		copies:         1,
		startPage:      startPageGeneral,
	}
	pd.structSize = uint32(unsafe.Sizeof(pd))
	return pd
}

// askPrint makes pd, after the call of newPrintDlg, the structure of the
// one that shows the dialog, on the DEVMODE and DEVNAMES that call returned.
func (pd *printDlgEx) askPrint() {
	pd.flags = pdNoSelection | pdNoCurrentPage | pdHidePrintToFile
	pd.nPageRanges, pd.copies, pd.resultAction = 0, 1, 0
}

// pageRange is a range of pages, 0-based, both ends included.
type pageRange struct{ from, to int }

// printOrder returns the pages to print, 0-based, in order: the ranges
// (all pages when there is none; pages outside 0..pages-1 dropped, a
// reversed range read forward), copies times, collated (1 2 3 1 2 3) or
// not (1 1 2 2 3 3).
func printOrder(pages int, ranges []pageRange, copies int, collate bool) []int {
	if len(ranges) == 0 {
		ranges = []pageRange{{0, pages - 1}}
	}
	var one []int
	for _, r := range ranges {
		if r.from > r.to {
			r.from, r.to = r.to, r.from
		}
		for p := max(r.from, 0); p <= min(r.to, pages-1); p++ {
			one = append(one, p)
		}
	}
	copies = max(copies, 1)
	out := make([]int, 0, len(one)*copies)
	if collate {
		for range copies {
			out = append(out, one...)
		}
		return out
	}
	for _, p := range one {
		for range copies {
			out = append(out, p)
		}
	}
	return out
}

// deviceCaps is what GetDeviceCaps reports of a printer's DC: its
// resolution (LOGPIXELSX, LOGPIXELSY), the paper (PHYSICALWIDTH,
// PHYSICALHEIGHT) and the printable area's offset on it
// (PHYSICALOFFSETX, PHYSICALOFFSETY), in device pixels. Device
// coordinates start at the printable area's corner.
type deviceCaps struct {
	dpiX, dpiY int
	paperW     int
	paperH     int
	offX, offY int
	horzRes    int // HORZRES, the printable area's width
	vertRes    int // VERTRES
}

// pagePlacement is where a page is printed: rasterized at dpi into src
// pixels, sent to dst in device coordinates.
type pagePlacement struct {
	dpi float64
	src image.Point
	dst image.Rectangle
}

// placePage centers a page of size points on the paper, at its size, or
// shrunk to fit a smaller paper (never enlarged). It is rasterized at the
// device's horizontal resolution, at most maxPrintDPI, times the shrink.
func placePage(size platform.PrintSize, c deviceCaps) pagePlacement {
	dpiX, dpiY := float64(max(c.dpiX, 1)), float64(max(c.dpiY, 1))
	w, h := size.W/72*dpiX, size.H/72*dpiY // device pixels
	scale := 1.0
	if c.paperW > 0 && c.paperH > 0 {
		scale = min(1, float64(c.paperW)/w, float64(c.paperH)/h)
	}
	w, h = w*scale, h*scale
	x := (float64(c.paperW)-w)/2 - float64(c.offX)
	y := (float64(c.paperH)-h)/2 - float64(c.offY)
	// The size is rounded apart from the corner, so that a page at the
	// device's resolution maps its pixels one to one.
	x0, y0 := int(math.Round(x)), int(math.Round(y))
	dst := image.Rect(x0, y0, x0+max(1, int(math.Round(w))), y0+max(1, int(math.Round(h))))
	dpi := min(dpiX, maxPrintDPI) * scale
	return pagePlacement{dpi: dpi, src: platform.PagePixels(size, dpi), dst: dst}
}

// band is a slice of rows of a page: src rows, sent to dst rows.
type band struct {
	src image.Rectangle
	dst image.Rectangle
}

// pageBands splits a placed page into bands of at most maxBytes RGBA
// pixels, each mapped to the device rows it covers; the bands' device
// rows meet without gaps or overlaps.
func pageBands(p pagePlacement, maxBytes int) []band {
	rows := max(1, maxBytes/(4*max(p.src.X, 1)))
	dstRow := func(y int) int {
		return p.dst.Min.Y + int(int64(y)*int64(p.dst.Dy())/int64(max(p.src.Y, 1)))
	}
	var out []band
	for y := 0; y < p.src.Y; y += rows {
		y1 := min(y+rows, p.src.Y)
		out = append(out, band{
			src: image.Rect(0, y, p.src.X, y1),
			dst: image.Rect(p.dst.Min.X, dstRow(y), p.dst.Max.X, dstRow(y1)),
		})
	}
	return out
}

// dib24 returns the pixels of img (premultiplied RGBA) flattened over
// white paper as a bottom-up 24-bit DIB: BGR, rows padded to 4 bytes,
// the last row first. Printer drivers take this form most widely; some
// refuse top-down (negative height) or 32-bit DIBs in StretchDIBits.
func dib24(img *image.RGBA) (pix []byte, stride int) {
	r := img.Rect
	stride = (3*r.Dx() + 3) &^ 3
	pix = make([]byte, stride*r.Dy())
	for y := r.Min.Y; y < r.Max.Y; y++ {
		row := pix[(r.Max.Y-1-y)*stride:]
		s := img.Pix[img.PixOffset(r.Min.X, y):]
		for x := 0; x < r.Dx(); x++ {
			cr, cg, cb, a := s[4*x], s[4*x+1], s[4*x+2], s[4*x+3]
			white := 255 - a // premultiplied over white: c + (1-a)·255
			row[3*x] = sat(cb, white)
			row[3*x+1] = sat(cg, white)
			row[3*x+2] = sat(cr, white)
		}
	}
	return pix, stride
}

func sat(c, add uint8) uint8 {
	if s := int(c) + int(add); s < 255 {
		return uint8(s)
	}
	return 255
}

// paperOf returns the paper of a printer's DC as the setup names it:
// portrait, in points.
func paperOf(c deviceCaps) platform.PrintSize {
	if c.dpiX <= 0 || c.dpiY <= 0 || c.paperW <= 0 || c.paperH <= 0 {
		return platform.PrintSize{}
	}
	return platform.PortraitPaper(platform.PrintSize{
		W: float64(c.paperW) / float64(c.dpiX) * 72,
		H: float64(c.paperH) / float64(c.dpiY) * 72,
	})
}

// DEVMODE paper sizes (wingdi.h DMPAPER_*) of the common papers, portrait,
// in tenths of a millimeter.
var devmodePapers = []struct {
	code int16
	w, h int
}{
	{1, 2159, 2794},  // DMPAPER_LETTER
	{5, 2159, 3556},  // DMPAPER_LEGAL
	{8, 2970, 4200},  // DMPAPER_A3
	{9, 2100, 2970},  // DMPAPER_A4
	{11, 1480, 2100}, // DMPAPER_A5
}

// devmodePaper returns the DEVMODE paper of a setup's paper: a DMPAPER
// code for a common paper (within half a millimeter), else 0 and its
// width and length in tenths of a millimeter (portrait).
func devmodePaper(p platform.PrintSize) (code int16, w, h int16) {
	p = platform.PortraitPaper(p)
	tw := int(math.Round(p.W / platform.PointsPerMM * 10))
	th := int(math.Round(p.H / platform.PointsPerMM * 10))
	for _, d := range devmodePapers {
		if abs(d.w-tw) <= 5 && abs(d.h-th) <= 5 {
			return d.code, 0, 0
		}
	}
	return 0, int16(min(tw, math.MaxInt16)), int16(min(th, math.MaxInt16))
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
