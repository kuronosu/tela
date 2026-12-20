package video

import (
	"context"
	"sync"
	"sync/atomic"
	"time"
)

// gateLimit is the longest that the sound of a seek waits for its frame: a
// decoder that does not keep up does not stop the sound.
const gateLimit = time.Second

// gate holds the sound of a seek until the frame of its place is shown, so
// that both start together: the sound decoder waits in its first Read after
// the seek, and the frames' engine opens it when it showed the frame of that
// time, or has none to show (show).
//
// It also tells the sound decoder whether the player loops: the start of the
// next time around is no seek to wait for, since the engine decodes its
// frames before the end.
type gate struct {
	mu      sync.Mutex
	at      time.Duration // the place of the last seek
	shown   time.Duration // the time whose frame was shown last, -1 for none
	open    bool          // no frame to wait for: no video, or it failed
	loop    bool          // the player loops
	changed chan struct{} // closed at each change
	poke    func()        // wakes the engine, which shows the frame
}

func newGate(poke func()) *gate { return &gate{shown: -1, changed: make(chan struct{}), poke: poke} }

// change wakes the waits. g.mu is held.
func (g *gate) change() {
	close(g.changed)
	g.changed = make(chan struct{})
}

// want says that the sound goes to t.
func (g *gate) want(t time.Duration) {
	g.mu.Lock()
	g.at = t
	g.change()
	g.mu.Unlock()
	g.poke()
}

// show says that the frame of t is on screen, or that none will be: the
// video has no frame there.
func (g *gate) show(t time.Duration) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.shown != t {
		g.shown = t
		g.change()
	}
}

// reset forgets what was shown, for another source; open says whether there
// is nothing to wait for.
func (g *gate) reset(open bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.shown, g.open = -1, open
	g.change()
}

// setOpen says whether there is nothing to wait for.
func (g *gate) setOpen(open bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.open != open {
		g.open = open
		g.change()
	}
}

// setLoop says whether the player loops, and loops whether it does.
func (g *gate) setLoop(loop bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.loop = loop
}

func (g *gate) loops() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.loop
}

// wait returns when the frame of t is shown, there is none to wait for,
// another seek came, ctx is done, or after gateLimit.
func (g *gate) wait(ctx context.Context, t time.Duration) {
	limit := time.NewTimer(gateLimit)
	defer limit.Stop()
	for {
		g.mu.Lock()
		done := g.open || g.at != t || near(g.shown, t)
		ch := g.changed
		g.mu.Unlock()
		if done {
			return
		}
		select {
		case <-ch:
		case <-ctx.Done():
			return
		case <-limit.C:
			gateTimeouts.Add(1)
			return
		}
	}
}

// gateTimeouts counts the waits that gateLimit ended, for the tests.
var gateTimeouts atomic.Int64

// near reports whether a shown frame's time is that of a seek.
func near(shown, t time.Duration) bool {
	return shown >= 0 && shown >= t-time.Millisecond && shown <= t+time.Millisecond
}
