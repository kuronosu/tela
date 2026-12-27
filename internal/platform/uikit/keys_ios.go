//go:build cgobindings

package uikit

import (
	"time"

	"github.com/ebitengine/purego/objc"

	"github.com/kuronosu/tela/internal/platform"
)

// A keyboard with keys. UIKit gives a key to the responders as a press, and to
// the text input when no responder kept it. So the controller, the last of
// the app's, keeps those that the app gets as keys and passes the ones that
// write (hidkeys.go, typed).

// The system repeats the keys it types; those of the app repeat here.
const (
	repeatDelay = 400 * time.Millisecond
	repeatEvery = 50 * time.Millisecond
)

// repeating is the key that repeats, with the time of the next.
type repeating struct {
	on bool
	e  platform.KeyEvent
	at time.Duration
}

// presses queues the keys of a set of UIPress and returns the set of those
// that UIKit must get, nil without any.
func (b *Backend) presses(set objc.ID, down bool) (pass objc.ID) {
	w := b.open()
	all := set.Send(selAllObjects)
	for i := range objc.Send[int](all, selCount) {
		p := all.Send(selObjectAtIndex, i)
		if w == nil || !b.press(w, send(p, "key"), down) {
			if pass == 0 {
				pass = send(class("NSMutableSet"), "set")
			}
			send(pass, "addObject:", p)
		}
	}
	b.pump()
	return pass
}

// press queues a UIKey and reports whether the app has it for itself.
func (b *Backend) press(w *Window, key objc.ID, down bool) bool {
	if key == 0 {
		return false // a button that is not of a keyboard
	}
	e := hidKey(objc.Send[int](key, sel("keyCode")), goString(send(key, "characters")),
		goString(send(key, "charactersIgnoringModifiers")), objc.Send[uint64](key, sel("modifierFlags")), down)
	e.Time = b.Now()
	if down && typed(e, w.text != nil, b.typing.doc.Composing()) || !b.held.Accept(e) {
		return false
	}
	b.loop.Enqueue(w, e)
	switch {
	case !down && e.Code == b.repeat.e.Code:
		b.repeat.on = false
	case down && modifierBit(e.Key) == 0 && e.Key != platform.KeyCapsLock:
		e.Repeat = true
		b.repeat = repeating{on: true, e: e, at: e.Time + repeatDelay}
	}
	return modifierBit(e.Key) == 0 // UIKit follows the modifiers too
}

// repeatKey queues the key that is down when its time comes, and returns the
// time of the next.
func (b *Backend) repeatKey() (at time.Duration, ok bool) {
	r := &b.repeat
	w := b.open()
	if !r.on || w == nil {
		return 0, false
	}
	if now := b.Now(); now >= r.at {
		r.e.Time, r.at = now, now+repeatEvery
		if b.held.Accept(r.e) {
			b.loop.Enqueue(w, r.e)
		}
	}
	return r.at, true
}

// releaseKeys releases what is down: the app stops hearing of its keys.
func (b *Backend) releaseKeys() {
	b.repeat.on = false
	for _, e := range b.held.ReleaseAll(b.Now()) {
		if w := b.open(); w != nil {
			b.loop.Enqueue(w, e)
		}
	}
}
