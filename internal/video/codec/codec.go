// Package codec holds what the decoder adapters of video/vp8, video/vp9 and
// video/av1 share (ADR-341): the queue of presentation times that follows a
// decoder's own picture counter, the thread count and the error wrapping.
// It imports only internal/video/media.
package codec

import (
	"errors"
	"fmt"
	"runtime"
	"time"

	"github.com/kuronosu/tela/internal/video/media"
)

// Threads is the number of goroutines that a decoder may use for one frame:
// half of GOMAXPROCS, between 1 and max. A player decodes while the app draws
// and while the sound plays, so the decoder leaves the other half of the
// cores to them; more threads than a frame has tiles or rows to share do
// nothing but wait.
func Threads(max int) int {
	return min(max, 1+(runtime.GOMAXPROCS(0)-1)/2)
}

// PTS maps the pictures a decoder returns to the packets that made them. The
// decoders count the calls of Send (or Decode) from zero and number every
// picture with the count of the call that showed it; a call that fails is
// counted too. Each call may carry a flag of the decoder's own.
type PTS struct {
	base int
	pts  []time.Duration
	flag []bool
}

// Push records the time of the next call, and the flag it comes with.
func (q *PTS) Push(t time.Duration, flag bool) {
	q.pts = append(q.pts, t)
	q.flag = append(q.flag, flag)
}

// At returns the time and the flag of the call number seq, and forgets those
// before it.
func (q *PTS) At(seq int) (time.Duration, bool) {
	if i := seq - q.base; i > 0 && i <= len(q.pts) {
		q.pts = q.pts[i:]
		q.flag = q.flag[i:]
		q.base = seq
	}
	if i := seq - q.base; i >= 0 && i < len(q.pts) {
		return q.pts[i], q.flag[i]
	}
	return 0, false
}

// Reset forgets the pending times, for a decoder whose counter goes on
// across a seek.
func (q *PTS) Reset() {
	q.base += len(q.pts)
	q.pts, q.flag = q.pts[:0], q.flag[:0]
}

// Wrap returns the error of a library as the error of a decoder: it wraps
// media.ErrUnsupported when the library says that the stream uses what it
// does not decode (unsupported) and media.ErrFormat otherwise, and it names
// the codec.
func Wrap(name string, err, unsupported error) error {
	if err == nil {
		return nil
	}
	kind := media.ErrFormat
	if errors.Is(err, unsupported) {
		kind = media.ErrUnsupported
	}
	return fmt.Errorf("video/%s: %w: %w", name, kind, err)
}

// ErrClosed is the error of a decoder used after Close.
var ErrClosed = errors.New("video: the decoder is closed")
