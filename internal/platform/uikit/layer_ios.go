//go:build cgobindings

package uikit

import (
	"errors"

	"github.com/ebitengine/purego/objc"

	"github.com/kuronosu/tela/internal/platform"
)

// The CAMetalLayer that a GPU renderer draws the window's frames on
// (platform.LayerPresenter, ADR-384). This package knows it as a layer: its
// device and its drawables are the renderer's.
//
// It lies over the view's own layer, whose contents Present sets, and leaves
// in the transaction of Core Animation that sets them, so that either way of
// presenting shows its frame in the place of the other's.

// metalLayer is the window's side of it.
type metalLayer struct {
	id   objc.ID
	user platform.LayerUser
	// lacks: the layer may have lost what it showed, and wants a frame.
	lacks bool
	// settle counts the display's next frames that show the picture again. A
	// drawable presented on a layer that Core Animation does not show yet,
	// as while the app starts, never appears, and nothing tells.
	settle int
}

// settleFrames is enough for the layer to be on the screen, and a frame of it
// free.
const settleFrames = 3

var _ platform.LayerPresenter = (*Window)(nil)

// TakeLayer implements platform.LayerPresenter.
func (w *Window) TakeLayer(use func(layer uintptr) (platform.LayerUser, error)) error {
	if w.Closed() || w.b.layer == 0 {
		return errors.New("uikit: the window has no view")
	}
	c := class("CAMetalLayer")
	if c == 0 {
		return errors.New("uikit: no class CAMetalLayer")
	}
	w.dropLayer()
	l := send(send(c, "alloc"), "init")
	send(l, "setOpaque:", true)
	send(l, "setContentsGravity:", nsString("topLeft"))
	send(l, "setColorspace:", cgSRGB)
	// Without these, Core Animation blends each change in. And one made inside
	// a transaction of its own, the other way to say so, would show before the
	// frame that goes with it.
	still := send(send(class("NSMutableDictionary"), "alloc"), "init")
	for _, key := range []string{"bounds", "position", "contents", "contentsScale", "onOrderIn", "onOrderOut"} {
		send(still, "setObject:forKey:", send(class("NSNull"), "null"), nsString(key))
	}
	send(l, "setActions:", still)
	send(still, "release")
	user, err := use(uintptr(l))
	if err != nil {
		send(l, "release")
		return err
	}
	w.metal = metalLayer{id: l, user: user, settle: settleFrames}
	w.placeLayer()
	send(w.b.layer, "addSublayer:", l)
	return nil
}

// LayerPresented implements platform.LayerPresenter.
func (w *Window) LayerPresented() {
	w.metal.lacks = false
	w.ClearNeedsFull()
	if w.metal.settle > 0 {
		w.RequestFrame()
	}
}

// vsync lets the frame that waits for the display go. shown: the display gave
// the signal, and not the clock in its place.
func (w *Window) vsync(shown bool) {
	if m := &w.metal; m.settle > 0 {
		m.lacks = true
		if shown {
			m.settle--
		}
	}
	w.VsyncDone()
}

// LayerLacks implements platform.LayerPresenter.
func (w *Window) LayerLacks() bool { return w.metal.lacks }

// placeLayer gives the layer the view's place and scale.
func (w *Window) placeLayer() {
	if l := w.metal.id; l != 0 {
		send(l, "setFrame:", objc.Send[cgRect](w.b.layer, sel("bounds")))
		send(l, "setContentsScale:", objc.Send[float64](w.b.layer, sel("contentsScale")))
	}
}

// dropLayer takes the layer away.
func (w *Window) dropLayer() {
	m := w.metal
	if m.id == 0 {
		return
	}
	w.metal = metalLayer{}
	send(m.id, "removeFromSuperlayer")
	send(m.id, "release")
	m.user.Gone()
}

// suspendLayer tells the renderer that the app goes to the background, or is
// back from it: then what its layer shows is drawn again.
func (w *Window) suspendLayer(on bool) {
	if w.metal.id == 0 {
		return
	}
	w.metal.user.Suspend(on)
	if !on {
		w.metal.lacks, w.metal.settle = true, settleFrames
		w.RequestFrame()
	}
}
