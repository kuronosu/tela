//go:build android && cgobindings

package android

import (
	"fmt"
	"image"
	"unsafe"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/internal/loop"
)

// Window is the Activity's window. What a desktop's window manager does
// (placing, sizing, minimizing) does nothing here.
type Window struct {
	loop.WindowState
	b       *Backend
	visible bool
	focused bool
	text    *platform.TextInputState
	preedit string
}

var _ platform.Window = (*Window)(nil)

func imagePoint(w, h int) image.Point { return image.Pt(w, h) }

func (w *Window) updateState() {
	w.b.loop.UpdateState(w, platform.WindowState{Fullscreen: true, Suspended: !w.b.shown})
	w.SetHidden(!w.visible || !w.b.shown)
}

// Present: see platform.Window. The system keeps two or three buffers and
// answers which part of this one is old, so what is copied is that part.
func (w *Window) Present(fb *image.RGBA, damage []image.Rectangle) error {
	if w.Closed() {
		return nil
	}
	platform.CheckFramebuffer(fb, w.Metrics())
	rects := platform.ClipDamage(damage, fb.Rect, w.NeedsFull())
	if len(rects) == 0 {
		return nil
	}
	all := rects[0]
	for _, r := range rects[1:] {
		all = all.Union(r)
	}

	host.surface.Lock()
	defer host.surface.Unlock()
	if host.win == nil {
		return nil // in the background; the next surface gets a full frame
	}
	var buf aBuffer
	dirty := aRect{int32(all.Min.X), int32(all.Min.Y), int32(all.Max.X), int32(all.Max.Y)}
	if r := aWindowLock(host.win, unsafe.Pointer(&buf), unsafe.Pointer(&dirty)); r != 0 {
		return fmt.Errorf("android: ANativeWindow_lock: error %d", r)
	}
	r := image.Rect(int(dirty.left), int(dirty.top), int(dirty.right), int(dirty.bottom)).
		Intersect(fb.Rect).Intersect(image.Rect(0, 0, int(buf.width), int(buf.height)))
	for y := r.Min.Y; y < r.Max.Y; y++ {
		src := fb.Pix[fb.PixOffset(r.Min.X, y):][:4*r.Dx()]
		dst := unsafe.Slice((*byte)(cptr(buf.bits+uintptr(4*(y*int(buf.stride)+r.Min.X)))), len(src))
		copy(dst, src)
	}
	if r := aWindowPost(host.win); r != 0 {
		return fmt.Errorf("android: ANativeWindow_unlockAndPost: error %d", r)
	}
	// After a resize the old size may still be on its way: draw all again.
	if int(buf.width) == fb.Rect.Dx() && int(buf.height) == fb.Rect.Dy() {
		w.ClearNeedsFull()
	}
	return nil
}

// cptr is the address p of memory that is not Go's.
func cptr(p uintptr) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&p)) }

// SetTextInput: see platform.Window. A field brings the keyboard up.
func (w *Window) SetTextInput(st *platform.TextInputState) {
	platform.CheckTextInputState(st)
	if w.Closed() || st.Equal(w.text) {
		return
	}
	was := w.text
	w.text = st.Clone()
	host.mu.Lock()
	host.purpose = 0
	if st != nil {
		host.purpose = 1 + int32(st.Purpose)
		if st.Multiline {
			host.purpose += 256
		}
	}
	host.mu.Unlock()
	switch {
	case st == nil:
		w.preedit = ""
		w.b.loop.Enqueue(w, platform.IMESessionEvent{})
		host.ask(flagHideKeys, flagShowKeys)
	case was == nil:
		w.b.loop.Enqueue(w, platform.IMESessionEvent{Active: true})
		host.ask(flagShowKeys|flagRestartKey, flagHideKeys)
	case was.Purpose != st.Purpose || was.Multiline != st.Multiline:
		host.ask(flagRestartKey, 0)
	}
}

// ResetTextInput: see platform.Window.
func (w *Window) ResetTextInput() {
	if !w.Closed() && w.text != nil {
		w.preedit = ""
		host.ask(flagRestartKey, 0)
	}
}

// Close: see platform.Window.
func (w *Window) Close() {
	if !w.Closed() {
		w.b.loop.Remove(w)
	}
}

// SetVisible: see platform.Window.
func (w *Window) SetVisible(visible bool) {
	if !w.Closed() && w.visible != visible {
		w.visible = visible
		w.SetHidden(!visible || !w.b.shown)
		host.signal()
	}
}

// SetCursor: see platform.Window. A finger has none.
func (w *Window) SetCursor(c platform.Cursor) {
	if !c.Valid() {
		panic(fmt.Sprintf("android: SetCursor(%d): invalid cursor; use one of the platform.Cursor constants", c))
	}
}

// The methods below check what they are given, as every backend does, and
// do nothing: Android places and sizes the window.

func (w *Window) SetTitle(string)               {}
func (w *Window) SetSize(size platform.Size)    { platform.CheckSize("SetSize size", size) }
func (w *Window) Minimize()                     {}
func (w *Window) SetMaximized(bool)             {}
func (w *Window) SetFullscreen(bool)            {}
func (w *Window) SetAlwaysOnTop(bool)           {}
func (w *Window) SetMinSize(size platform.Size) { platform.CheckSize("SetMinSize size", size) }
func (w *Window) SetMaxSize(size platform.Size) { platform.CheckSize("SetMaxSize size", size) }
func (w *Window) SetPosition(image.Point)       {}
func (w *Window) Activate()                     {}
func (w *Window) ActivateWithToken(string)      {}
func (w *Window) SetIcon(images []image.Image)  { platform.CheckIcon("SetIcon", images) }
func (w *Window) SetBackdrop(b platform.Backdrop) {
	platform.CheckBackdrop("SetBackdrop backdrop", b)
}
func (w *Window) SetTitleBarColors(platform.TitleBarColors) {}
func (w *Window) SetHitRegions(r []platform.HitRegion)      { platform.CheckHitRegions(r) }
func (w *Window) RestoreToken() string                      { return "" }
func (w *Window) SetDropEffect(effect platform.DropEffect, types ...string) {
	platform.CheckSetDropEffect(effect, types)
}

// SetAccessibility: see platform.Window. TalkBack is still to come.
func (w *Window) SetAccessibility(u platform.AccessUpdate) { platform.CheckAccessUpdate(&u) }

// StartDrag: see platform.Window.
func (w *Window) StartDrag(opts platform.DragOptions) error {
	platform.CheckDragOptions(opts)
	return platform.ErrUnsupported
}

// SetMenu: see platform.Window.
func (w *Window) SetMenu(menu []platform.MenuItem) error {
	platform.CheckMenu("SetMenu", menu)
	return platform.ErrUnsupported
}

// PopupMenu: see platform.Window. The layers above draw menus.
func (w *Window) PopupMenu(at platform.Point, menu []platform.MenuItem, done func(platform.MenuItemID, error)) error {
	platform.CheckPopupMenu(at, menu, done != nil)
	return platform.ErrUnsupported
}
