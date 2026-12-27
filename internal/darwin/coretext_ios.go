package darwin

import (
	"errors"
	"fmt"
	"image"
	"math"
	"sync"
	"unsafe"
)

// CoreText on iOS, for the color glyphs whose images only it reads
// (ADR-455). Its fonts and the functions here may be used on any thread.

const (
	frameworkCT = "/System/Library/Frameworks/CoreText.framework/CoreText"

	alphaPremultipliedLast = 1 // kCGImageAlphaPremultipliedLast: R, G, B, A bytes
)

var ct struct {
	once sync.Once
	err  error

	arrayCount  func(array uintptr) int
	arrayValue  func(array uintptr, i int) uintptr
	urlFromPath func(allocator uintptr, path *byte, n int, isDir bool) uintptr

	descriptors func(url uintptr) uintptr
	fontCreate  func(descriptor uintptr, size CGFloat, matrix uintptr) uintptr
	bounds      func(font uintptr, orientation uint32, glyphs *uint16, rects *CGRect, count int) CGRect
	draw        func(font uintptr, glyphs *uint16, positions *CGPoint, count uint, context uintptr)

	bitmapCreate   func(data uintptr, width, height, bitsPerComponent, bytesPerRow int, space uintptr, info uint32) uintptr
	bitmapData     func(context uintptr) unsafe.Pointer
	contextRelease func(context uintptr)
	sRGB           uintptr
}

func loadCoreText() error {
	ct.once.Do(func() {
		if ct.err = Load(); ct.err != nil {
			return
		}
		ct.err = errors.Join(
			loadOptional(frameworkCF, func(lib uintptr) {
				bind(&ct.arrayCount, lib, "CFArrayGetCount")
				bind(&ct.arrayValue, lib, "CFArrayGetValueAtIndex")
				bind(&ct.urlFromPath, lib, "CFURLCreateFromFileSystemRepresentation")
			}),
			loadOptional(frameworkCG, func(lib uintptr) {
				bind(&ct.bitmapCreate, lib, "CGBitmapContextCreate")
				bind(&ct.bitmapData, lib, "CGBitmapContextGetData")
				bind(&ct.contextRelease, lib, "CGContextRelease")
				var space func(name uintptr) uintptr
				bind(&space, lib, "CGColorSpaceCreateWithName")
				ct.sRGB = space(symbolValue(lib, "kCGColorSpaceSRGB"))
			}),
			loadOptional(frameworkCT, func(lib uintptr) {
				bind(&ct.descriptors, lib, "CTFontManagerCreateFontDescriptorsFromURL")
				bind(&ct.fontCreate, lib, "CTFontCreateWithFontDescriptor")
				bind(&ct.bounds, lib, "CTFontGetBoundingRectsForGlyphs")
				bind(&ct.draw, lib, "CTFontDrawGlyphs")
			}))
	})
	return ct.err
}

// Glyphs draws glyphs of a font file with CoreText.
type Glyphs struct {
	descriptors uintptr // the CFArray that owns descriptor
	descriptor  uintptr

	mu    sync.Mutex
	fonts map[uint16]uintptr // by size; one per strike, kept with the font
}

// OpenGlyphs opens the font at index of a file.
func OpenGlyphs(file string, index int) (*Glyphs, error) {
	if err := loadCoreText(); err != nil {
		return nil, err
	}
	defer Pool()()
	path := []byte(file)
	if len(path) == 0 {
		return nil, errors.New("darwin: no font file")
	}
	url := ct.urlFromPath(0, &path[0], len(path), false)
	if url == 0 {
		return nil, fmt.Errorf("darwin: no URL for %s", file)
	}
	defer CFRelease(url)
	all := ct.descriptors(url)
	if all == 0 {
		return nil, fmt.Errorf("darwin: CoreText does not open %s", file)
	}
	if n := ct.arrayCount(all); index < 0 || index >= n {
		CFRelease(all)
		return nil, fmt.Errorf("darwin: CoreText finds %d fonts in %s, not the one at %d", n, file, index)
	}
	return &Glyphs{descriptors: all, descriptor: ct.arrayValue(all, index), fonts: map[uint16]uintptr{}}, nil
}

// font returns the CTFont of a size, where one point is one pixel.
func (f *Glyphs) font(ppem uint16) uintptr {
	f.mu.Lock()
	defer f.mu.Unlock()
	font, ok := f.fonts[ppem]
	if !ok {
		font = ct.fontCreate(f.descriptor, CGFloat(ppem), 0)
		f.fonts[ppem] = font
	}
	return font
}

// Box returns the rectangle that glyph g covers at ppem pixels per em, from
// the pen position with y down, in whole pixels.
func (f *Glyphs) Box(g, ppem uint16) image.Rectangle {
	defer Pool()()
	font := f.font(ppem)
	if font == 0 {
		return image.Rectangle{}
	}
	r := ct.bounds(font, 0, &g, nil, 1)
	x0, y0 := r.Origin.X, r.Origin.Y
	x1, y1 := x0+r.Size.Width, y0+r.Size.Height
	if !(x1 > x0 && y1 > y0 && math.Abs(x0)+math.Abs(x1)+math.Abs(y0)+math.Abs(y1) < 1<<20) {
		return image.Rectangle{} // nothing, or the null rectangle, at infinity
	}
	return image.Rect(int(math.Floor(x0)), int(math.Floor(-y1)), int(math.Ceil(x1)), int(math.Ceil(-y0)))
}

// Draw returns the premultiplied RGBA pixels of glyph g in box, one of
// Box's, or nil.
func (f *Glyphs) Draw(g, ppem uint16, box image.Rectangle) []byte {
	defer Pool()()
	font, w, h := f.font(ppem), box.Dx(), box.Dy()
	if font == 0 || w <= 0 || h <= 0 {
		return nil
	}
	// CoreGraphics makes the pixels, all clear: the rows from the top, with
	// the origin at the bottom left and y up.
	c := ct.bitmapCreate(0, w, h, 8, 4*w, ct.sRGB, alphaPremultipliedLast)
	if c == 0 {
		return nil
	}
	defer ct.contextRelease(c)
	pen := CGPoint{X: CGFloat(-box.Min.X), Y: CGFloat(box.Max.Y)}
	ct.draw(font, &g, &pen, 1, c)
	p := ct.bitmapData(c)
	if p == nil {
		return nil
	}
	return append([]byte(nil), unsafe.Slice((*byte)(p), 4*w*h)...)
}
