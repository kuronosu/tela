package videotoolbox

import (
	"container/heap"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/kuronosu/tela/internal/video/codec"
	"github.com/kuronosu/tela/internal/video/media"
	"github.com/kuronosu/tela/internal/video/nal"
	"github.com/kuronosu/tela/internal/video/planes"
)

// system is VideoToolbox. The tests have one of their own.
type system interface {
	// hardware reports whether the chip decodes a codec.
	hardware(codec uint32) bool
	// open makes a session. It calls out for every packet that decode took,
	// from any thread and in any order: with a picture, which out has to
	// release, or nil and an OSStatus, 0 for a frame that is not to be seen.
	open(c config, out func(n uintptr, p picture, code int32)) (session, error)
}

// session is a VTDecompressionSession.
type session interface {
	// decode gives it a packet, which it copies, and returns before it is
	// decoded. After an error there is no call of out for it.
	decode(n uintptr, data []byte) error
	// flush makes it give out what it holds.
	flush()
	// close ends it. A call of out may be on its way.
	close()
}

// picture is a decoded picture in the memory of the system, held.
type picture interface {
	// copy fills m, whose size is the most it may have.
	copy(m *media.Frame, pool *planes.Pool) error
	release()
}

// status is an OSStatus that is not 0.
type status struct {
	call string
	code int32
}

func (e *status) Error() string {
	if name := names[e.code]; name != "" {
		return fmt.Sprintf("%s: %s", e.call, name)
	}
	return fmt.Sprintf("%s: OSStatus %d", e.call, e.code)
}

// The codes of VTErrors.h that a decoder gives.
const (
	invalidSession   = -12903
	noDecoder        = -12906
	badData          = -12909
	malfunction      = -12911
	notAvailable     = -12913
	decoderRemoved   = -17690
	sessionFailed    = -17691
	referenceMissing = -17694
)

var names = map[int32]string{
	invalidSession:   "the session is not valid any more",
	noDecoder:        "there is no decoder",
	-12907:           "the decoder could not be made",
	badData:          "the data is damaged",
	-12910:           "the format is not supported",
	malfunction:      "the decoder failed",
	notAvailable:     "the decoder is not available now",
	decoderRemoved:   "the decoder is gone",
	sessionFailed:    "the session failed",
	referenceMissing: "a reference is missing",
}

// gone reports whether the system took the decoder, as it does while the app is
// in the background: it is to be made again, and the packet is not to blame.
func gone(err error) bool {
	var s *status
	if !errors.As(err, &s) {
		return false
	}
	switch s.code {
	case invalidSession, notAvailable, decoderRemoved, sessionFailed:
		return true
	}
	return false
}

// platform is the media.Platform.
type platform struct{ sys system }

// Supports implements media.Platform. It makes a session: nothing else tells
// whether the size and the profile are those of a decoder.
func (p platform) Supports(t media.Track) error {
	d, err := p.newDecoder(t)
	if err != nil {
		return err
	}
	return d.Close()
}

// New implements media.Platform.
func (p platform) New(t media.Track) (media.Decoder, error) {
	d, err := p.newDecoder(t)
	if err != nil {
		return nil, err
	}
	return d, nil
}

func (p platform) newDecoder(t media.Track) (*decoder, error) {
	c, err := describe(t, nil)
	if err != nil {
		return nil, err
	}
	if c.hardware && !p.sys.hardware(c.codec) {
		return nil, media.ErrPlatform{Why: fmt.Sprintf("this device has no hardware decoder for %v", t.Codec)}
	}
	d := &decoder{sys: p.sys, track: t, config: c, key: true, wake: make(chan struct{}, 1),
		waiting: map[uintptr]time.Duration{}, results: map[uintptr]result{}}
	if err := d.open(); err != nil && !gone(err) {
		return nil, media.ErrPlatform{Why: fmt.Sprintf("this device has no decoder for %v of %dx%d in %d bits (%v)", t.Codec, c.width, c.height, c.depth, err)}
	}
	return d, nil
}

// inFlight is how many packets the system may work on when Decode returns:
// more than one, for it to decode while the caller does something else, and few,
// for each holds a picture.
const inFlight = 3

// limit is how long the system may do nothing before it is taken for stuck. A
// packet takes a few milliseconds. It is a variable for the tests.
var limit = 500 * time.Millisecond

// An iPhone 17 (iOS 27.2) did not call out for one packet of some hundred
// thousand, and went on with those after it: a frame that is not shown. It is so
// when later ones came and then nothing for a while. When that many came, Decode
// gives the system no more and waits for it, since each of them holds a picture.
// The last one before a Flush has none after it, and only the while.
const (
	lateAfter = 2 * inFlight
	lateRest  = 100 * time.Millisecond
)

// decoder is a media.Decoder over a session.
//
// The system decodes on threads of its own and calls out with each picture,
// which only keeps it. Decode gives the system a packet, waits while it works
// on more than inFlight, and returns the frames that are ready to be shown: the
// system gives them in the order of the file, so they wait here for those that
// are shown before (config.reorder). Their planes are copied then, on the
// goroutine of the caller.
//
// A session does not survive the background, nor some damaged files. The
// decoder makes another at the next key frame, and says that it lost the place
// (media.ErrLost, codec.Losses).
type decoder struct {
	sys    system
	track  media.Track
	config config
	s      session // nil after a failure, until the next key frame
	key    bool    // the next packet has to be a key frame
	// leading is whether the packets may be of pictures from before the key
	// frame that it started at (nal.Skipped).
	leading bool
	closed  bool
	losses  codec.Losses
	pool    planes.Pool
	ready   pictures
	wake    chan struct{}

	mu      sync.Mutex
	last    uintptr                   // the number of the last packet
	next    uintptr                   // that of the first one whose result was not taken
	waiting map[uintptr]time.Duration // the times of the packets that the system has
	results map[uintptr]result
	came    bool // the session gave something
}

// result is what came of a packet.
type result struct {
	pts  time.Duration
	p    picture // nil for none
	code int32
}

// open makes the session.
func (d *decoder) open() error {
	s, err := d.sys.open(d.config, d.out)
	if err == nil {
		d.s = s
	}
	return err
}

// out takes the picture of a packet, on a thread of the system.
func (d *decoder) out(n uintptr, p picture, code int32) {
	d.mu.Lock()
	pts, ok := d.waiting[n]
	d.came = d.came || ok
	if ok {
		delete(d.waiting, n)
		d.results[n] = result{pts, p, code}
	}
	d.mu.Unlock()
	if !ok { // a Reset came, or the end
		if p != nil {
			p.release()
		}
		return
	}
	select {
	case d.wake <- struct{}{}:
	default:
	}
}

func (d *decoder) Decode(p media.Packet) ([]media.Frame, error) {
	if d.closed {
		return nil, codec.ErrClosed
	}
	if d.key && !p.Key || len(p.Data) == 0 {
		return nil, nil
	}
	if d.key && d.track.Codec == media.VP9 {
		// The file may not say the profile, but the frame does.
		c, err := describe(d.track, p.Data)
		if err != nil {
			return nil, err
		}
		if d.s != nil && string(c.box) != string(d.config.box) {
			d.s.close()
			d.s = nil
		}
		d.config = c
	}
	if d.s == nil {
		if err := d.open(); err != nil {
			return d.failure(nil, p.PTS, err)
		}
	}
	switch {
	case p.Key:
		d.leading = d.key
	case d.leading && d.config.lengthSize > 0 && nal.Skipped(p.Data, d.config.lengthSize):
		return nil, nil
	}
	d.key = false
	d.mu.Lock()
	d.last++
	n := d.last
	d.waiting[n] = p.PTS
	d.mu.Unlock()
	if err := d.s.decode(n, p.Data); err != nil {
		var s *status
		code := int32(malfunction)
		if errors.As(err, &s) {
			code = s.code
		}
		d.out(n, nil, code)
	}
	return d.take(inFlight, false)
}

func (d *decoder) Flush() ([]media.Frame, error) {
	if d.closed {
		return nil, codec.ErrClosed
	}
	if d.key {
		return nil, nil
	}
	d.s.flush()
	d.key = true
	return d.take(0, true)
}

// take waits until the system works on so many packets at most, and returns the
// frames that do not wait for others that may still come, or all of them.
func (d *decoder) take(working int, all bool) (frames []media.Frame, err error) {
	var timer *time.Timer
	quiet := false // nothing came for lateRest
	for {
		d.mu.Lock()
		first, later := d.oldest()
		at := d.waiting[first]
		missing := later > 0 || all && len(d.waiting) == 1 && d.came
		if missing && quiet {
			delete(d.waiting, first)
			d.results[first] = result{pts: at}
			quiet = false
			d.mu.Unlock()
			continue
		}
		n := len(d.waiting)
		d.mu.Unlock()
		if n <= working && later < lateAfter {
			break
		}
		rest := limit
		if missing {
			rest = lateRest
		}
		if timer == nil {
			timer = time.NewTimer(rest)
			defer timer.Stop()
		} else {
			timer.Reset(rest)
		}
		quiet = false
		select {
		case <-d.wake:
		case <-timer.C:
			if !missing {
				return d.failure(nil, at, errors.New("it does not answer"))
			}
			quiet = true
		}
	}
	for {
		d.mu.Lock()
		r, ok := d.results[d.next+1]
		if ok {
			d.next++
			delete(d.results, d.next)
		}
		d.mu.Unlock()
		if !ok {
			break
		}
		if r.p == nil {
			if r.code != 0 && r.code != referenceMissing {
				return d.failure(frames, r.pts, &status{"decoding", r.code})
			}
			continue
		}
		heap.Push(&d.ready, r)
		if frames, err = d.show(frames, d.config.reorder); err != nil {
			return frames, err
		}
	}
	if all {
		return d.show(frames, 0)
	}
	return frames, nil
}

// oldest returns the first packet that the system has, and how many of those
// after it came. The lock is held.
func (d *decoder) oldest() (first uintptr, later int) {
	for n := range d.waiting {
		if first == 0 || n < first {
			first = n
		}
	}
	for n := range d.results {
		if first != 0 && n > first {
			later++
		}
	}
	return first, later
}

// show copies the first of the pictures that are ready, all but the last so
// many.
func (d *decoder) show(frames []media.Frame, but int) ([]media.Frame, error) {
	for len(d.ready) > but {
		r := heap.Pop(&d.ready).(result)
		m := media.Frame{Width: d.config.width, Height: d.config.height, FullRange: d.config.fullRange, Matrix: d.config.matrix, PTS: r.pts}
		err := r.p.copy(&m, &d.pool)
		r.p.release()
		if err != nil {
			return d.failure(frames, r.pts, err)
		}
		d.losses.Frame(r.pts)
		frames = append(frames, m)
	}
	return frames, nil
}

// failure ends the session, which failed at the packet of a time.
func (d *decoder) failure(frames []media.Frame, at time.Duration, err error) ([]media.Frame, error) {
	d.drop()
	if d.s != nil {
		d.s.close()
		d.s = nil
	}
	kind := media.ErrFormat
	if d.losses.Failed(at, gone(err)) {
		kind = media.ErrLost
	}
	return frames, fmt.Errorf("%w: the %v decoder of this device: %w", kind, d.track.Codec, err)
}

// drop forgets the packets that the system has and their pictures.
func (d *decoder) drop() {
	d.mu.Lock()
	old := d.results
	d.results = map[uintptr]result{}
	clear(d.waiting)
	d.next, d.came = d.last, false
	d.mu.Unlock()
	for _, r := range old {
		if r.p != nil {
			r.p.release()
		}
	}
	for _, r := range d.ready {
		r.p.release()
	}
	d.ready, d.key = nil, true
}

func (d *decoder) Reset() { d.drop() }

func (d *decoder) Close() error {
	d.drop()
	d.closed = true
	if d.s != nil {
		d.s.close()
		d.s = nil
	}
	return nil
}

// pictures is a heap of them by their time.
type pictures []result

func (h pictures) Len() int           { return len(h) }
func (h pictures) Less(i, j int) bool { return h[i].pts < h[j].pts }
func (h pictures) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *pictures) Push(x any)        { *h = append(*h, x.(result)) }
func (h *pictures) Pop() any {
	old := *h
	r := old[len(old)-1]
	old[len(old)-1] = result{}
	*h = old[:len(old)-1]
	return r
}
