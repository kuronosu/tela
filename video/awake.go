package video

import (
	"sync/atomic"

	"github.com/kuronosu/tela/internal/core"
)

// awake keeps the screen on while a video plays, as browsers do for theirs: the
// user watches and touches nothing. One that is muted and loops is part of the
// page's look, and would keep it on forever.
type awake struct {
	d       core.Desktop
	watched func() bool // it plays, for someone who watches it
	queued  atomic.Bool
	release func() // nil while it holds nothing
}

// poke looks at the player again, on the UI thread. Any goroutine.
func (a *awake) poke() {
	if a.queued.CompareAndSwap(false, true) {
		a.d.Post(func() {
			a.queued.Store(false)
			if a.watched != nil && !a.d.Ended() {
				a.sync(a.watched())
			}
		})
	}
}

func (a *awake) sync(on bool) {
	switch {
	case on == (a.release != nil):
	case on:
		a.release, _ = a.d.KeepAwake(nil) // without it the screen goes off, as always
	default:
		a.release()
		a.release = nil
	}
}

// close lets the screen go off, for good.
func (a *awake) close() {
	a.sync(false)
	a.watched = nil
}
