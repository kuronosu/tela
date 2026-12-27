//go:build cgobindings

package uikit

import (
	"time"

	"github.com/ebitengine/purego/objc"
)

// keysMove follows the on-screen keyboard on its way in or out, so that the
// content moves with it and does not jump to its new size.
//
// UIKit tells where the keyboard will be, for how long it moves and with a
// curve that has no public description. So a view that shows nothing makes the
// same movement, and each of the display's frames reads where it is.
type keysMove struct {
	on     bool
	view   objc.ID
	from   float64 // where it started
	top    float64 // where it ends
	bottom float64 // of the root view
	end    time.Duration
}

// newKeysView adds the view to root. It comes with the window and not with the
// first keyboard: until the screen has shown a view, its movement cannot be
// read.
func (b *Backend) newKeysView(root objc.ID) {
	b.keys.view = send(send(class("UIView"), "alloc"), "init")
	send(b.keys.view, "setUserInteractionEnabled:", false)
	send(root, "addSubview:", b.keys.view)
}

// moveKeys has the keyboard's top at top, after seconds with an animation
// curve of UIKit.
func (b *Backend) moveKeys(top, seconds float64, curve int) {
	root := send(b.controller, "view")
	k := &b.keys
	k.top, k.bottom = top, objc.Send[cgRect](root, sel("bounds")).H
	view := class("UIView")
	if k.from = b.keysTop; k.from == 0 {
		k.from = k.bottom
	}
	if !k.on {
		// From where it is now, without a movement.
		send(view, "setAnimationsEnabled:", false)
		send(k.view, "setFrame:", cgRect{Y: k.from, W: 1, H: 1})
		send(view, "setAnimationsEnabled:", true)
	}
	if k.on = seconds > 0 && !b.look.ReducedMotion && b.shown && b.link != 0; !k.on {
		b.setKeys(top)
		return
	}
	k.end = b.Now() + time.Duration(seconds*float64(time.Second))
	send(view, "beginAnimations:context:", objc.ID(0), uintptr(0))
	send(view, "setAnimationBeginsFromCurrentState:", true)
	send(view, "setAnimationDuration:", seconds)
	send(view, "setAnimationCurve:", curve)
	send(k.view, "setFrame:", cgRect{Y: top, W: 1, H: 1})
	send(view, "commitAnimations")
	b.link.Send(selSetPaused, false)
}

// followKeys is a frame of the movement.
func (b *Backend) followKeys() {
	k := &b.keys
	if !k.on {
		return
	}
	at := k.top
	if b.Now() < k.end {
		p := send(send(k.view, "layer"), "presentationLayer")
		if p == 0 {
			return
		}
		at = objc.Send[cgRect](p, sel("frame")).Y
		if at < min(k.from, k.top) || at > max(k.from, k.top) {
			return // where the view was before: the screen has yet to take it to from
		}
	} else {
		k.on = false
	}
	b.setKeys(at)
}

func (b *Backend) setKeys(top float64) {
	if b.keysTop = top; top >= b.keys.bottom {
		b.keysTop = 0
	}
	b.layout()
}
