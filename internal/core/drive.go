package core

import (
	"sync/atomic"
	"time"
)

// running is the Host of the last Run.
var running atomic.Pointer[Host]

// Running returns the Host of the app that Run runs, nil before its window is
// made. It is for examples/selftest, which acts on its own window.
func Running() *Host { return running.Load() }

// Between runs f on the UI thread and waits for it, after the updates queued
// before it and with no event being handled in the tree: f may look at the tree
// and give events to HandleEvent, as a backend does. It is not for the UI thread.
func (h *Host) Between(f func()) {
	done := make(chan struct{})
	h.tree.enqueue(update{postTree: func(*Tree) {
		h.later = append(h.later, func() {
			defer close(done)
			f()
		})
		h.backend.Wake()
	}})
	<-done
}

// Now is the clock of the backend, for the events given to HandleEvent.
func (h *Host) Now() time.Duration { return h.backend.Now() }
