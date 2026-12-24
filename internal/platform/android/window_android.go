//go:build android && cgobindings

package android

import (
	"fmt"
	"image"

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
	release func() // has the renderer give the surface back; see TakeSurface
}

var _ platform.Window = (*Window)(nil)

func imagePoint(w, h int) image.Point { return image.Pt(w, h) }

func (w *Window) updateState() {
	w.b.loop.UpdateState(w, platform.WindowState{Fullscreen: true, Suspended: !w.b.shown})
	w.SetHidden(!w.visible || !w.b.shown)
}

// Present: see platform.Window. Without a surface (in the background) it
// draws nothing: the next one gets a full frame.
func (w *Window) Present(fb *image.RGBA, damage []image.Rectangle) error {
	if w.Closed() {
		return nil
	}
	platform.CheckFramebuffer(fb, w.Metrics())
	if len(platform.ClipDamage(damage, fb.Rect, w.NeedsFull())) == 0 {
		return nil
	}

	size, err := host.surface.draw(fb)
	if err != nil {
		return err
	}
	// After a resize the old size may still be on its way: draw all again.
	if size == fb.Rect.Size() {
		w.ClearNeedsFull()
	}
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
		w.releaseSurface()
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
