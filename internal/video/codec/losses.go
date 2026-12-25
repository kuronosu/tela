package codec

import "time"

// Losses tells what to do when a system's decoder fails. A system may take one
// back, as macOS does with a GPU that goes away, and a damaged file stops one: the
// first is to be tried again until it is back, the second is not, or the player
// would go back to the same key frame for ever.
type Losses struct {
	at     time.Duration // the packet that failed last
	failed bool          // and it may be to blame
	ever   bool          // it gave a frame, some time
	fresh  bool          // and none since it failed
	far    time.Duration
	mark   time.Duration // far when it failed
	tries  int           // failures in a row before the first frame
	taken  int           // times in a row that the system took it at the same place, after frames
}

// patience is how often a decoder that worked may fail at the same place, for a reason
// that may be in the file. The player tries at once, and then about once a second.
const patience = 40

// Frame says that the frame of a time came.
func (l *Losses) Frame(at time.Duration) {
	if !l.ever || at > l.far {
		l.far = at
	}
	l.ever, l.fresh, l.tries = true, false, 0
}

// Failed reports whether to try the packet of a time again (media.ErrLost),
// with a decoder made again. gone is whether the system took the decoder, which
// is no fault of the packet, unless it does so at every try.
//
// The second failure at a place is the last. A decoder that works on several
// packets at once tells of one at any of those that come after, so it is the
// same place too when no frame went further than those before the first.
func (l *Losses) Failed(at time.Duration, gone bool) (again bool) {
	same := l.at == at || l.fresh || l.far <= l.mark
	twice, fresh := l.failed && same, l.fresh
	l.at, l.failed, l.fresh, l.mark = at, !gone, true, l.far
	if !same {
		l.taken = 0
	}
	switch {
	case gone && fresh:
		return true // the system has it, for as long as it wants
	case gone:
		if l.taken++; l.taken <= patience {
			return true
		}
		l.taken = 0
		return false
	case !twice:
		return true
	case fresh && l.ever && l.tries < patience:
		// It fails before its first frame, where another one gave some: not
		// every system says that it took it.
		l.tries++
		return true
	}
	l.failed = false
	return false
}
