//go:build cgobindings

package uikit

import (
	"errors"
	"fmt"
	"image"
	"unsafe"

	"github.com/ebitengine/purego/objc"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/internal/loop"
)

// Window is the app's window. What a desktop's window manager does (placing,
// sizing, minimizing) does nothing here.
type Window struct {
	loop.WindowState
	b       *Backend
	visible bool
	focused bool
	text    *platform.TextInputState
	metal   metalLayer // layer_ios.go
}

var _ platform.Window = (*Window)(nil)

func (w *Window) updateState() {
	w.b.loop.UpdateState(w, platform.WindowState{Fullscreen: true, Suspended: !w.b.shown})
	w.SetHidden(!w.visible || !w.b.shown)
}

// Present: see platform.Window. The layer gets a copy of the whole frame as
// an image, which it keeps until the next.
func (w *Window) Present(fb *image.RGBA, damage []image.Rectangle) error {
	if w.Closed() || w.b.layer == 0 {
		return nil
	}
	platform.CheckFramebuffer(fb, w.Metrics())
	if len(platform.ClipDamage(damage, fb.Rect, w.NeedsFull())) == 0 && w.metal.id == 0 {
		return nil
	}
	const noneSkipLast = 5 // CGImageAlphaInfo: RGBX, bytes in that order
	width, height := uintptr(fb.Rect.Dx()), uintptr(fb.Rect.Dy())
	data := cfDataCreate(0, unsafe.Pointer(&fb.Pix[0]), fb.Stride*(fb.Rect.Dy()-1)+4*fb.Rect.Dx())
	if data == 0 {
		return errors.New("uikit: no memory for a frame")
	}
	provider := cgProviderWithCF(data)
	cfRelease(data)
	img := cgImageCreate(width, height, 8, 32, uintptr(fb.Stride), cgSRGB, noneSkipLast, provider, 0, 0, 0)
	cgProviderRelease(provider)
	if img == 0 {
		return errors.New("uikit: CGImageCreate failed")
	}
	w.b.layer.Send(selSetContents, objc.ID(img))
	cgImageRelease(img)
	w.dropLayer()
	w.ClearNeedsFull()
	return nil
}

// SetTextInput: see platform.Window. A field brings the keyboard up.
func (w *Window) SetTextInput(st *platform.TextInputState) {
	platform.CheckTextInputState(st)
	if w.Closed() || st.Equal(w.text) {
		return
	}
	was := w.text
	w.text = st.Clone()
	switch {
	case st == nil:
		w.b.loop.Enqueue(w, platform.IMESessionEvent{})
	case was == nil:
		w.b.loop.Enqueue(w, platform.IMESessionEvent{Active: true})
	case was.Purpose == st.Purpose && was.Multiline == st.Multiline:
		return
	}
	// Later, outside the handler: UIKit answers at once with the keyboard's
	// frame, which lays the window out again.
	w.b.loop.Post(func() {
		switch v := w.b.view; {
		case v == 0:
		case w.text == nil:
			send(v, "resignFirstResponder")
		case objc.Send[bool](v, sel("isFirstResponder")):
			send(v, "reloadInputViews")
		default:
			send(v, "becomeFirstResponder")
		}
	})
}

// ResetTextInput: see platform.Window. There is no composition to end.
func (w *Window) ResetTextInput() {}

// Close: see platform.Window.
func (w *Window) Close() {
	if !w.Closed() {
		w.dropLayer()
		w.b.loop.Remove(w)
	}
}

// SetVisible: see platform.Window.
func (w *Window) SetVisible(visible bool) {
	if !w.Closed() && w.visible != visible {
		w.visible = visible
		w.SetHidden(!visible || !w.b.shown)
		w.b.signal()
	}
}

// SetCursor: see platform.Window. A finger has none.
func (w *Window) SetCursor(c platform.Cursor) {
	if !c.Valid() {
		panic(fmt.Sprintf("uikit: SetCursor(%d): invalid cursor; use one of the platform.Cursor constants", c))
	}
}

// The methods below check what they are given, as every backend does, and
// do nothing: iOS places and sizes the window.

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

// SetAccessibility: see platform.Window. VoiceOver is still to come.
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
