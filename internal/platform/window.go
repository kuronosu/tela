package platform

import (
	"fmt"
	"image"
	"image/draw"
	"time"
)

// WindowState is the OS state of a window, reported by [WindowStateEvent]
// and returned by [Window.State]. The zero value is a normal, decorated
// window at an unknown position.
type WindowState struct {
	// Maximized: the window fills the work area of its output.
	Maximized bool
	// Fullscreen: the window covers its whole output without decorations.
	// A window can be both maximized and fullscreen (it returns to
	// maximized when it leaves fullscreen). A minimized window keeps
	// reporting the Maximized and Fullscreen state it returns to when it
	// is restored (what an app saves as its placement).
	Fullscreen bool
	// Minimized: the window is iconified. Known on Win32 (which also
	// reports an empty ConfigureEvent), X11 (WM_STATE Iconic or
	// _NET_WM_STATE_HIDDEN) and Cocoa; Wayland has no way to know, so it
	// stays false there.
	Minimized bool
	// Suspended: the OS shows nothing of the window and sends it no frame
	// callbacks, though it may not be minimized: the xdg_toplevel
	// suspended state of xdg-shell 6 on Wayland (minimized, on a hidden
	// workspace, occluded, the screen locked; ADR-233). The layers above
	// pause the window's frames as for Minimized and commit its work
	// without them (ADR-185), and apps see it (ADR-360). It is of this
	// window alone: a backend reports it on each window that it holds for,
	// children included (ADR-457). In a browser: the tab is hidden. False
	// on the other backends, whose Minimized covers what they know.
	Suspended bool
	// ClientSideDecorations: the OS draws no title bar or borders for the
	// window, so the app draws its own title bar and declares it with
	// Window.SetHitRegions. Always true for WindowOptions.Frameless and
	// TitleBarOverlay windows (the OS may still draw its window buttons
	// over the latter: TitleBarControls); also true on Wayland when the
	// compositor has no server-side decorations (no xdg-decoration, or it
	// chose client-side), which is why it is state and not only an
	// option.
	ClientSideDecorations bool
	// TitleBarControls is the rectangle the OS's window buttons cover in
	// a WindowOptions.TitleBarOverlay window (macOS: the traffic lights;
	// Windows 11: DWM's caption buttons at the top right),
	// in logical pixels, window coordinates (like HitRegion rectangles).
	// The app leaves it free in the title bar it draws. Empty when the OS
	// draws no buttons over the content: every other window, and every
	// window of a backend that treats TitleBarOverlay as Frameless.
	TitleBarControls Rect
	// Transparent: the OS composites the window's frames with their
	// alpha, so its transparent pixels show what is below it and take no
	// pointer input (a WindowOptions.Transparent window; see
	// "Transparent windows" in the package documentation). False for
	// every other window, and for a Transparent window the OS shows
	// opaque (X11 without a compositing manager, which may start or stop
	// while the window is open: the state changes with it).
	Transparent bool
	// HasPosition reports whether Position is known: on X11, Win32 and macOS,
	// for the boxes of a browser's page (and headless once the app placed the
	// window), never on Wayland.
	HasPosition bool
	// Position is the top-left of the content area in the OS's desktop
	// coordinates: physical pixels of the Win32 virtual screen and the X11
	// root window, points of the CoreGraphics global display space on
	// Cocoa (y down from the primary screen's top-left; every screen has
	// its own scale there). It is meant to be saved and given back to
	// WindowOptions.Position or Window.SetPosition, not to be mixed with
	// logical coordinates.
	Position image.Point
}

func (s WindowState) String() string {
	out := "{"
	add := func(f string) {
		if len(out) > 1 {
			out += " "
		}
		out += f
	}
	if s.Maximized {
		add("maximized")
	}
	if s.Fullscreen {
		add("fullscreen")
	}
	if s.Minimized {
		add("minimized")
	}
	if s.Suspended {
		add("suspended")
	}
	if s.ClientSideDecorations {
		add("csd")
	}
	if r := s.TitleBarControls; r != (Rect{}) {
		add(fmt.Sprintf("controls %g,%g %gx%g", r.X, r.Y, r.W, r.H))
	}
	if s.Transparent {
		add("transparent")
	}
	if s.HasPosition {
		add(fmt.Sprintf("at %d,%d", s.Position.X, s.Position.Y))
	}
	return out + "}"
}

// HitKind is what a [HitRegion] of a custom title bar is to the OS.
type HitKind uint8

const (
	// HitClient is ordinary content. It is what lies outside every
	// region, and a HitClient region punches a hole into the regions
	// listed before it (a search field or a tab strip inside a caption
	// area).
	HitClient HitKind = iota
	// HitCaption is a drag area of the title bar: the OS handles presses
	// in it (move, double-click, window menu).
	HitCaption
	// HitMinimize, HitMaximize and HitClose are the window buttons drawn
	// by the app. Pointer events over them reach the app as usual (its
	// buttons perform the action); the region tells the OS what they are
	// (Windows 11 snap layouts open from the maximize button).
	HitMinimize
	HitMaximize
	HitClose
	// HitResizeTop to HitResizeBottomRight are resize handles the app
	// marks along its content's edges (h.WindowResize): a
	// press there is the OS's and starts an interactive
	// resize from that side or corner, and the backend shows its resize
	// cursor ([Edge.Cursor]), as over the backends' own band. Where the
	// window cannot be resized (FixedSize, maximized, fullscreen) they
	// are content. [KindEdge] gives a kind's edge, [HitResize] the kind
	// of an edge.
	HitResizeTop
	HitResizeBottom
	HitResizeLeft
	HitResizeRight
	HitResizeTopLeft
	HitResizeTopRight
	HitResizeBottomLeft
	HitResizeBottomRight
)

var hitKindNames = [...]string{"client", "caption", "minimize", "maximize", "close",
	"resize-top", "resize-bottom", "resize-left", "resize-right",
	"resize-top-left", "resize-top-right", "resize-bottom-left", "resize-bottom-right"}

// hitEdges are the edges of the resize kinds, from HitResizeTop on.
var hitEdges = [...]Edge{EdgeTop, EdgeBottom, EdgeLeft, EdgeRight,
	EdgeTop | EdgeLeft, EdgeTop | EdgeRight, EdgeBottom | EdgeLeft, EdgeBottom | EdgeRight}

// KindEdge returns the side or corner of a resize kind (HitResizeTop to
// HitResizeBottomRight), 0 for every other kind. (A function, not a
// method: telatest re-exports HitKind, whose methods would show this
// package's Edge type in its API.)
func KindEdge(k HitKind) Edge {
	if k >= HitResizeTop && k <= HitResizeBottomRight {
		return hitEdges[k-HitResizeTop]
	}
	return 0
}

// HitResize returns the resize kind of edge e, a side or a corner;
// HitClient for anything else (no edge, opposite sides).
func HitResize(e Edge) HitKind {
	for i, x := range hitEdges {
		if x == e {
			return HitResizeTop + HitKind(i)
		}
	}
	return HitClient
}

// HitEdge returns the edge of the resize region on top at p
// (KindEdge(HitTest(regions, p))), 0 when the region there is not a
// resize handle. Backends call it only for windows that can be resized.
func HitEdge(regions []HitRegion, p Point) Edge { return KindEdge(HitTest(regions, p)) }

func (k HitKind) String() string {
	if int(k) < len(hitKindNames) {
		return hitKindNames[k]
	}
	return fmt.Sprintf("HitKind(%d)", uint8(k))
}

// HitRegion is one rectangle of a custom title bar; see
// [Window.SetHitRegions].
type HitRegion struct {
	Kind HitKind
	// Rect is in logical pixels, window coordinates (like pointer
	// positions).
	Rect Rect
}

// HitTest returns the kind of the last region of regions that contains p
// (later regions are on top), or HitClient when none does. A rectangle
// contains the points from its top-left edge inclusive to its
// bottom-right edge exclusive. Backends use it to answer the OS (Win32
// WM_NCHITTEST) or to decide what a press does (Wayland, X11, headless).
func HitTest(regions []HitRegion, p Point) HitKind {
	for i := len(regions) - 1; i >= 0; i-- {
		r := regions[i].Rect
		if p.X >= r.X && p.X < r.X+r.W && p.Y >= r.Y && p.Y < r.Y+r.H {
			return regions[i].Kind
		}
	}
	return HitClient
}

// Edge is a set of window edges: the side or corner (two bits) of a
// window's resize band (ResizeEdge). The zero value is no edge.
type Edge uint8

const (
	EdgeTop Edge = 1 << iota
	EdgeBottom
	EdgeLeft
	EdgeRight
)

func (e Edge) String() string {
	if e == 0 {
		return "none"
	}
	if e >= 1<<4 {
		return fmt.Sprintf("Edge(%d)", uint8(e))
	}
	var s string
	for i, n := range [...]string{"top", "bottom", "left", "right"} {
		if e&(1<<i) != 0 {
			if s != "" {
				s += "-"
			}
			s += n
		}
	}
	return s
}

// Cursor returns the resize cursor of edge e (CursorDefault for no edge).
func (e Edge) Cursor() Cursor {
	switch e {
	case EdgeTop:
		return CursorNResize
	case EdgeBottom:
		return CursorSResize
	case EdgeLeft:
		return CursorWResize
	case EdgeRight:
		return CursorEResize
	case EdgeTop | EdgeLeft:
		return CursorNWResize
	case EdgeTop | EdgeRight:
		return CursorNEResize
	case EdgeBottom | EdgeLeft:
		return CursorSWResize
	case EdgeBottom | EdgeRight:
		return CursorSEResize
	}
	return CursorDefault
}

const (
	// resizeBand is the width, in logical pixels, of the resize band of
	// a window with client-side decorations on the backends that draw it
	// themselves (Wayland, X11): inside the content, as Tela draws no
	// shadow outside the window to put it in (unlike GTK), like the 4-8
	// px borders window managers draw. resizeCorner is how far along an
	// edge from a corner the band resizes diagonally, so corners are
	// easier to hit than the band is wide. Chromium's Linux frame uses
	// the same 5 and 16.
	resizeBand   = 5
	resizeCorner = 16
)

// ResizeEdge returns the edge whose resize band contains p, in a window
// of the given logical size with client-side decorations, or 0: within 5
// logical pixels of a side, and a corner where that is within 16 of the
// neighbouring side. In a window too small for both bands of an axis, the
// nearer side wins. Wayland and X11 map it to their resize requests and
// show Edge.Cursor over it; Win32 answers WM_NCHITTEST with the OS's own
// frame width instead.
func ResizeEdge(p Point, size Size) Edge {
	w, h := size.W, size.H
	if p.X < 0 || p.Y < 0 || p.X >= w || p.Y >= h {
		return 0
	}
	top, bottom := p.Y < resizeBand, p.Y >= h-resizeBand
	left, right := p.X < resizeBand, p.X >= w-resizeBand
	if !top && !bottom && !left && !right {
		return 0
	}
	if top || bottom {
		left = left || p.X < resizeCorner
		right = right || p.X >= w-resizeCorner
	}
	if left || right {
		top = top || p.Y < resizeCorner
		bottom = bottom || p.Y >= h-resizeCorner
	}
	if top && bottom {
		top, bottom = p.Y < h/2, p.Y >= h/2
	}
	if left && right {
		left, right = p.X < w/2, p.X >= w/2
	}
	var e Edge
	if top {
		e |= EdgeTop
	}
	if bottom {
		e |= EdgeBottom
	}
	if left {
		e |= EdgeLeft
	}
	if right {
		e |= EdgeRight
	}
	return e
}

// CaptionDragThreshold is how far, in logical pixels, a primary press in a
// HitCaption region moves before it is a drag of the window rather than a
// click: GTK's drag threshold. The backends that wait for it before the
// OS's move starts (Wayland, X11, Cocoa, headless) and Win32, which
// checks it after the move loop, report a click within it as a
// [CaptionClickEvent].
const CaptionDragThreshold = 8

// CaptionDragged reports whether a press at from is a drag once it is at to.
func CaptionDragged(from, to Point) bool {
	dx, dy := to.X-from.X, to.Y-from.Y
	return dx*dx+dy*dy >= CaptionDragThreshold*CaptionDragThreshold
}

// CaptionClicks detects the double clicks of primary presses in a
// HitCaption region, for the backends that toggle maximize themselves
// (Wayland, X11, headless), with the double-click rule of content clicks
// (ADR-192). The zero value has no previous press.
type CaptionClicks struct {
	last time.Duration
	pos  Point
	has  bool
}

// Press records a primary caption press at time t and position pos and
// reports whether it completes a double click: the previous press was at
// most s.DoubleClickTime() earlier and at most DoubleClickSlop logical
// pixels away. A press that completes a double click is not recorded, so a
// third press starts over.
func (c *CaptionClicks) Press(t time.Duration, pos Point, s SystemSettings) bool {
	return c.press(t, pos, s.DoubleClickTime(), DoubleClickSlop)
}

// Tap is Press for a finger, with the limits of a double tap.
func (c *CaptionClicks) Tap(t time.Duration, pos Point) bool {
	return c.press(t, pos, DoubleTapTime, DoubleTapSlop)
}

func (c *CaptionClicks) press(t time.Duration, pos Point, within time.Duration, slop float64) bool {
	dx, dy := float64(pos.X-c.pos.X), float64(pos.Y-c.pos.Y)
	if c.has && t >= c.last && t-c.last <= within && float64(dx*dx)+float64(dy*dy) <= slop*slop {
		c.has = false
		return true
	}
	c.has, c.last, c.pos = true, t, pos
	return false
}

// Reset forgets the last press (one that became a drag is not half of a
// double click).
func (c *CaptionClicks) Reset() { c.has = false }

// CheckHitRegions panics with an actionable message if a region has an
// invalid kind or a rectangle with a negative, NaN or infinite component.
func CheckHitRegions(regions []HitRegion) {
	for i, r := range regions {
		if r.Kind > HitResizeBottomRight {
			panicf("platform: SetHitRegions: region %d has invalid kind %d; use one of the platform.Hit… constants", i, r.Kind)
		}
		for _, v := range [4]float32{r.Rect.X, r.Rect.Y, r.Rect.W, r.Rect.H} {
			if v != v || v > 1e7 || v < -1e7 {
				panicf("platform: SetHitRegions: region %d has invalid rectangle %v; coordinates must be finite", i, r.Rect)
			}
		}
		if r.Rect.W < 0 || r.Rect.H < 0 {
			panicf("platform: SetHitRegions: region %d has a negative size %v", i, r.Rect)
		}
	}
}

// EqualHitRegions reports whether a and b are the same list (nil and empty
// are equal). Backends use it to ignore repeated SetHitRegions calls.
func EqualHitRegions(a, b []HitRegion) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// MaxIconSide bounds the side of an icon image in pixels (window, tray and
// notification icons). X11 sends every size in one property, so huge
// images are a mistake.
const MaxIconSide = 1024

// CheckIcon panics with an actionable message if images, an icon given at
// several sizes, has a nil image, an empty one or one with a side above
// MaxIconSide. what names the value in the message. An empty list is
// valid (no icon / the default icon).
func CheckIcon(what string, images []image.Image) {
	for i, img := range images {
		if img == nil {
			panicf("platform: %s: image %d is nil", what, i)
		}
		b := img.Bounds()
		if b.Empty() {
			panicf("platform: %s: image %d is empty (%v)", what, i, b)
		}
		if b.Dx() > MaxIconSide || b.Dy() > MaxIconSide {
			panicf("platform: %s: image %d is %dx%d; icon images must be at most %dx%d (give the sizes the OS uses: 16 to 256)", what, i, b.Dx(), b.Dy(), MaxIconSide, MaxIconSide)
		}
	}
}

// PickIcon returns the image of images best suited to a square slot of
// side pixels: the smallest one whose shorter side is at least side, or
// the largest one when none is big enough; the first on ties. It returns
// nil for an empty list.
func PickIcon(images []image.Image, side int) image.Image {
	var best, largest image.Image
	bestSide, largestSide := 0, 0
	for _, img := range images {
		b := img.Bounds()
		s := min(b.Dx(), b.Dy())
		if s >= side && (best == nil || s < bestSide) {
			best, bestSide = img, s
		}
		if largest == nil || s > largestSide {
			largest, largestSide = img, s
		}
	}
	if best != nil {
		return best
	}
	return largest
}

// IconNRGBA returns a copy of img as non-premultiplied RGBA with its
// top-left at (0, 0): the layout closest to what every OS icon format
// wants (X11 _NET_WM_ICON and StatusNotifierItem ARGB32, the
// notification image-data hint, Win32 32-bit icon DIBs).
func IconNRGBA(img image.Image) *image.NRGBA {
	b := img.Bounds()
	out := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(out, out.Rect, img, b.Min, draw.Src)
	return out
}

// CopyIcon returns a copy of images (each as IconNRGBA), so a backend can
// keep an icon the caller may modify afterwards. nil for an empty list.
func CopyIcon(images []image.Image) []image.Image {
	if len(images) == 0 {
		return nil
	}
	out := make([]image.Image, len(images))
	for i, img := range images {
		out[i] = IconNRGBA(img)
	}
	return out
}
