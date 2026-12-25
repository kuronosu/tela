package win32

import (
	"image"
	"strconv"
	"sync"
	"unsafe"

	"github.com/kuronosu/tela/internal/platform"
)

// The number on the app's icon (platform contract v22, ADR-375): a small picture
// over the task bar button of each window, ITaskbarList3's SetOverlayIcon
// (Windows 7).
//
//   - Which windows. All of the backend's that no other owns, since those are
//     what the task bar has buttons for; it ignores the others. A button is made
//     when its window shows, and again when Explorer restarts: the task bar says
//     so with TaskbarButtonCreated, and until then has nowhere to put it. That
//     covers the windows opened later too.
//   - Size. The picture is as large as a small icon at the DPI of the primary
//     monitor, as the tray's are, and is drawn again when that changes.
//   - Threads. The call goes to Explorer, which may be slow to take it, so a
//     goroutine makes it in an apartment of its own, as Chromium does
//     (taskbar_decorator_win.cc). It ends when nothing is left to send.
//   - Seen or not. A user may have the badges of the task bar turned off, and
//     Windows 10's small buttons have none: nobody tells.
//   - Texts. A screen reader gets the whole number, which needs no language.
//
// A packaged (MSIX) app could have the number on its tile and on the button of
// an app that does not run, with BadgeUpdateManager: Tela does not use it.

var (
	clsidTaskbarList = guid{0x56FDF344, 0xFD6D, 0x11D0, [8]byte{0x95, 0x8A, 0x00, 0x60, 0x97, 0xC9, 0xA0, 0x90}}
	iidTaskbarList3  = guid{0xEA1AFB91, 0x9E28, 0x4B86, [8]byte{0x90, 0xE9, 0x9E, 0x9F, 0x8A, 0x5E, 0xEF, 0xAF}}
)

// Vtable indices (shobjidl_core.h).
const (
	vtTaskbarHrInit         = 3
	vtTaskbarSetOverlayIcon = 18
)

// badge is the app's number.
type badge struct {
	n    int // UI thread, side too
	side int // of the pictures last asked for

	mu      sync.Mutex
	waiting map[uintptr]int // the number to send, by window
	sending bool            // a goroutine sends
}

var _ platform.BadgeDesktop = desktop{}

// SetBadge: see platform.BadgeDesktop. It is the running app's number,
// whatever app says.
func (d desktop) SetBadge(app platform.HandlerApp, n int) error {
	platform.CheckHandlerApp("SetBadge", app, false)
	platform.CheckBadge(n)
	desk := &d.b.desk
	if d.b.closed {
		return errClosed
	}
	g, _ := desk.badge.(*badge)
	if g == nil {
		if n == 0 {
			return nil
		}
		g = &badge{waiting: map[uintptr]int{}}
		desk.badge, desk.badgeButton = g, g.button
		desk.badgeDisplay = func() { g.display(d.b, smallIconSide()) }
		m, _, _ := procRegisterWindowMessageW.Call(uintptr(unsafe.Pointer(utf16("TaskbarButtonCreated"))))
		desk.badgeMessage = uint32(m)
		// To an elevated process Explorer's message comes only if it lets it in.
		const add = 1 // MSGFLT_ADD, for all the windows of the process
		if p := user32.NewProc("ChangeWindowMessageFilter"); m != 0 && available(p) {
			p.Call(m, add)
		}
	}
	if g.n != n {
		g.n, g.side = n, smallIconSide()
		for _, w := range d.b.loop.Windows() {
			g.send(w)
		}
	}
	return nil
}

// display handles a change of the monitors or of the settings, of which every
// window hears: the first one that finds another size of the small icons has
// the pictures drawn again.
func (g *badge) display(b *Backend, side int) {
	if g.n == 0 || side == g.side {
		return
	}
	g.side = side
	for _, w := range b.loop.Windows() {
		g.send(w)
	}
}

// button handles TaskbarButtonCreated: w has a new button, with nothing on it.
func (g *badge) button(w *Window) {
	if g.n != 0 {
		g.send(w)
	}
}

// send has the number put on w's button.
func (g *badge) send(w *Window) {
	if w.parent != nil {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.waiting[w.hwnd] = g.n
	if !g.sending {
		g.sending = true
		go func() {
			if err := inSTA(g.sendAll); err != nil {
				g.take(err) // it may not have run at all
			}
		}()
	}
}

// take returns what waits; with nothing, or after an error, the sending ends.
func (g *badge) take(err error) map[uintptr]int {
	g.mu.Lock()
	defer g.mu.Unlock()
	w := g.waiting
	g.waiting = map[uintptr]int{}
	if g.sending = len(w) > 0 && err == nil; !g.sending {
		return nil
	}
	return w
}

// sendAll sends what waits until nothing does, on a thread of its own.
func (g *badge) sendAll() error {
	list, err := create(&clsidTaskbarList, &iidTaskbarList3, "TaskbarList")
	if err == nil {
		defer list.release()
		if hr := list.call(vtTaskbarHrInit); hr < 0 {
			err = hresultError("ITaskbarList.HrInit", hr)
		}
	}
	for {
		windows := g.take(err)
		if windows == nil {
			return err
		}
		side := smallIconSide()
		for hwnd, n := range windows {
			// Errors are for a window that closed, or has no button yet.
			if n == 0 {
				list.call(vtTaskbarSetOverlayIcon, hwnd, 0, 0)
				continue
			}
			icon := badgeIcon(n, side)
			list.call(vtTaskbarSetOverlayIcon, hwnd, icon, uintptr(unsafe.Pointer(utf16(strconv.Itoa(n)))))
			procDestroyIcon.Call(icon) // the task bar has a copy
		}
	}
}

// badgeIcon returns the picture of n as an icon of side pixels, which the caller
// destroys.
func badgeIcon(n, side int) uintptr {
	return createIcon(iconBGRA(badgeImage(side, textInk(badgeText(n))), side), side)
}

// textInk draws s large with the system's font, and returns the coverage of its
// ink, cut to it; it is empty where there is no font. Any thread.
func textInk(s string) *image.Alpha {
	const (
		w, h, em    = 256, 128, 96
		bold        = 700
		antialiased = 4 // ANTIALIASED_QUALITY: gray, not ClearType's colors
		white       = 0xFFFFFF
		transparent = 1
	)
	none := image.NewAlpha(image.Rectangle{})
	dc, _, _ := gdi32.NewProc("CreateCompatibleDC").Call(0)
	if dc == 0 {
		return none
	}
	defer gdi32.NewProc("DeleteDC").Call(dc)
	bmi := bitmapInfo{bitmapInfoHeader: bitmapInfoHeader{
		size: bitmapInfoHeaderSize, width: w, height: -h, planes: 1, bitCount: 32, compression: biRGB,
	}}
	var bits uintptr
	dib, _, _ := procCreateDIBSection.Call(dc, uintptr(unsafe.Pointer(&bmi)), dibRGBColors, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if dib == 0 || bits == 0 {
		return none
	}
	defer procDeleteObject.Call(dib)
	font, _, _ := gdi32.NewProc("CreateFontW").Call(em, 0, 0, 0, bold, 0, 0, 0, 0, 0, 0, antialiased, 0,
		uintptr(unsafe.Pointer(utf16("Segoe UI"))))
	defer procDeleteObject.Call(font)
	selectObject := gdi32.NewProc("SelectObject")
	oldFont, _, _ := selectObject.Call(dc, font)
	oldDIB, _, _ := selectObject.Call(dc, dib)
	gdi32.NewProc("SetTextColor").Call(dc, white)
	gdi32.NewProc("SetBkMode").Call(dc, transparent)
	u := utf16(s)
	gdi32.NewProc("TextOutW").Call(dc, em/4, 0, uintptr(unsafe.Pointer(u)), uintptr(len(s))) // ASCII
	gdi32.NewProc("GdiFlush").Call()
	ink := image.NewAlpha(image.Rect(0, 0, w, h))
	var box image.Rectangle
	for i, px := range unsafe.Slice((*[4]byte)(ptrFromUintptr(bits)), w*h) {
		if px[1] != 0 {
			ink.Pix[i] = px[1]
			box = box.Union(image.Rect(i%w, i/w, i%w+1, i/w+1))
		}
	}
	selectObject.Call(dc, oldFont)
	selectObject.Call(dc, oldDIB)
	return ink.SubImage(box).(*image.Alpha)
}
