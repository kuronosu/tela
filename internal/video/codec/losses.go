package codec

import "time"

// Losses tells what to do when a system's decoder fails (videotoolbox,
// mediacodec). It is one that the system takes back when the app goes to the
// background or another one needs it, and that a damaged file stops: the first
// is to be tried again until it is back, the second is not, or the player would
// go back to the same key frame for ever.
type Losses struct {
	at     time.Duration // the packet that failed last
	failed bool
	ever   bool // it gave a frame, some time
	fresh  bool // and none since it failed
	far    time.Duration
	mark   time.Duration // far when it failed
	tries  int
}

// patience is how often a decoder that worked may fail at once, for a reason
// that may be in the file. The player tries at once, and then about once a second.
const patience = 40

// Frame says that the frame of a time came.
func (l *Losses) Frame(pts time.Duration) {
	if !l.ever || pts > l.far {
		l.far = pts
	}
	l.ever, l.fresh, l.tries = true, false, 0
}

// Failed reports whether to try the packet of a time again (media.ErrLost),
// with a decoder made again. gone is whether the system took the decoder, which
// is no fault of the packet.
//
// The second failure at a place is the last. A decoder that works on several
// packets at once tells of one at any of those that come after, so it is the
// same place too when no frame went further than those before the first.
func (l *Losses) Failed(at time.Duration, gone bool) (again bool) {
	twice := l.failed && (l.at == at || l.fresh || l.far <= l.mark)
	fresh := l.fresh
	l.at, l.failed, l.fresh, l.mark = at, true, true, l.far
	switch {
	case gone:
		// The packet is not to blame.
		l.failed = false
		return true
	case !twice:
		return true
	case fresh && l.ever && l.tries < patience:
		// It fails before its first frame, where another one gave some: in the
		// background, not every system says that it took it.
		l.tries++
		return true
	}
	l.failed = false
	return false
}
