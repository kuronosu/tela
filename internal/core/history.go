package core

import (
	"github.com/kuronosu/tela/internal/platform"
)

// pageHistory is the claim of a component on the page's history.
type pageHistory struct {
	h       platform.History
	mounted bool
	f       func(platform.HistoryEvent)
}

// UseHistory gives the component the address and the session history of the
// page the app runs in, and nil where there is none: on a desktop, in a
// window other than the main one, and in a second component that asks, since
// two would fight for one address. f is called, on the UI thread, when the
// user moves in it (platform.HistoryEvent); it is the latest build's.
func UseHistory(f func(platform.HistoryEvent)) platform.History {
	w := UseWindow()
	ref := UseRef[*pageHistory](nil)
	c := ref.Current
	if c == nil {
		c = &pageHistory{h: w.t.claimHistory()}
		ref.Current = c
		if c.h != nil {
			d := Desktop{w.t.wv.host}
			d.h.desktop().history = c
			// A component whose first build failed never mounts.
			d.Post(func() {
				if !c.mounted {
					d.releaseHistory(c)
				}
			})
		}
	}
	c.f = f
	UseLayoutEffect(func() func() {
		if c.h == nil {
			return nil
		}
		c.mounted = true
		d := Desktop{w.t.wv.host}
		stop := d.Listen(func(e platform.Event) {
			if e, ok := e.(platform.HistoryEvent); ok {
				c.f(e)
			}
		})
		return func() { stop(); d.releaseHistory(c) }
	}, Once)
	return c.h
}

// claimHistory returns the history that the tree's window has and nobody
// uses, or nil.
func (t *Tree) claimHistory() platform.History {
	if t.wv == nil || t.wv.host.main != t.wv || t.wv.host.desktop().history != nil {
		return nil
	}
	if b, ok := t.wv.host.backend.(platform.HistoryBackend); ok {
		return b.History()
	}
	return nil
}

func (d Desktop) releaseHistory(c *pageHistory) {
	if dk := d.h.desktop(); dk.history == c {
		dk.history = nil
	}
}
