// Package videotoolbox decodes H.264, H.265, VP9 and AV1 with the VideoToolbox of macOS
// (ADR-415, ADR-422) and iOS (ADR-398), as a driver of package sysdec. macOS has a decoder
// of VP9 since version 11, that of AV1 is in the hardware of some Macs, and there is none
// of VP8. An iPhone has those of VP9 and AV1 that its chip has.
//
// Nothing of it is loaded until a track is opened. On other systems the package is all but
// the calls of the system, for its tests. What it says of macOS is so on iOS too, but for
// onPhone.
package videotoolbox

import (
	"bytes"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"sync"
	"time"

	"github.com/kuronosu/tela/internal/video/head"
	"github.com/kuronosu/tela/internal/video/media"
	"github.com/kuronosu/tela/internal/video/nal"
	"github.com/kuronosu/tela/internal/video/planes"
	"github.com/kuronosu/tela/internal/video/sysdec"
)

// ref is an object of macOS that is held, until release. 0 is none.
type ref uintptr

// system is the calls of macOS. The tests have one that counts what is held.
type system interface {
	// register asks for the decoders of VP9 and AV1, which a program has only then. It
	// reports false for a system that is older than that: before macOS 11 and iOS 26.2.
	register() (bool, error)
	// hardware reports whether this Mac, or iPhone, has hardware that decodes a codec.
	hardware(media.Codec) bool
	// describe returns the description of a stream, held: of its Box, or of its Sets
	// if there is none.
	describe(sysdec.Stream) (ref, error)
	// open returns a session, held, which gives pictures of some pixels to came, with
	// the number id.
	open(format ref, pixels uint32, id uintptr) (ref, error)
	// accepts reports whether a session goes on with another description.
	accepts(session, format ref) bool
	// decode gives a session a packet, which it copies, and may return before it is
	// decoded. After an error came is not called for it.
	decode(session, format ref, n uintptr, data []byte) error
	// finish makes a session give what it holds. It does not wait for it.
	finish(session ref)
	// invalidate ends a session, which is still held. A call of came may be on its way.
	invalidate(session ref)
	// read calls f with a picture, whose memory is there until f returns.
	read(picture ref, f func(pixels) error) error
	hold(ref)
	release(ref)
}

// pixels is a picture in the memory of macOS: NV12, or P010 for 10 bits.
type pixels struct {
	format        uint32
	width, height int
	planes        [2][]byte
	stride        [2]int
}

// The formats (kCVPixelFormatType_420YpCbCr…BiPlanar…Range, CVPixelBuffer.h): two
// planes, with the 10 bits in the high ones of 16.
const (
	video8  = '4'<<24 | '2'<<16 | '0'<<8 | 'v'
	full8   = '4'<<24 | '2'<<16 | '0'<<8 | 'f'
	video10 = 'x'<<24 | '4'<<16 | '2'<<8 | '0'
	full10  = 'x'<<24 | 'f'<<16 | '2'<<8 | '0'
)

// pixelsOf is the format of the pictures of a stream: that of the stream, so that
// nothing is converted.
func pixelsOf(p nal.Params) uint32 {
	switch {
	case p.BitDepth > 8 && p.FullRange:
		return full10
	case p.BitDepth > 8:
		return video10
	case p.FullRange:
		return full8
	}
	return video8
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

// The codes of a decoder (VTErrors.h). The two that begin with -89 are those of the
// decoders in software (MacErrors.h).
const (
	invalidSession   = -12903
	noDecoder        = -12906
	badData          = -12909
	malfunction      = -12911
	notAvailable     = -12913
	decoderRemoved   = -17690
	sessionFailed    = -17691
	referenceMissing = -17694
	otherEnds        = -19092 // in no header: see ending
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
	otherEnds:        "the decoder is not available while another one ends",
	-8960:            "the decoder failed",
	-8969:            "the data is damaged",
}

// onPhone is whether this is iOS. It is a variable for the tests.
var onPhone = runtime.GOOS == "ios"

// gone reports whether macOS took the decoder, as after sleep or with an external GPU
// that goes: another is to be made, and the packet is not to blame. Apple's header has
// only the names of the codes. A malfunction of the session is not one: it may be the
// packet's doing, and is tried again as other failures are. On iOS it is one, for so it
// may tell an app in the background, which is there for as long as the user wants.
func gone(err error) bool {
	var s *status
	if !errors.As(err, &s) {
		return false
	}
	switch s.code {
	case invalidSession, notAvailable, decoderRemoved, otherEnds:
		return true
	case sessionFailed:
		return onPhone
	}
	return false
}

func driver(sys system) sysdec.Driver {
	register := sync.OnceValues(sys.register)
	return sysdec.Driver{Gone: gone, FromKey: true, Open: func(s sysdec.Stream) (sysdec.Codec, error) {
		switch s.Codec {
		case media.H264, media.HEVC:
			return open(sys, s)
		case media.VP9, media.AV1:
			switch ok, err := register(); {
			case err != nil:
				return nil, err
			case onPhone && !sys.hardware(s.Codec):
				return nil, none(s.Codec)
			case !ok && !onPhone: // the chip of an iPhone needs none registered
				return nil, media.ErrPlatform{Why: fmt.Sprintf("this version of macOS has no decoder of %v", s.Codec)}
			}
			c, err := open(sys, s)
			// Whatever the status says, a Mac without the hardware just has none, and so
			// does a virtual one that says it has it.
			var no *status
			if err != nil && (!sys.hardware(s.Codec) || errors.As(err, &no) && no.code == noDecoder) {
				return nil, none(s.Codec)
			}
			return c, err
		}
		return nil, noVP8()
	}}
}

// noVP8 is the error of every Mac, and iPhone.
func noVP8() error {
	name := "macOS"
	if onPhone {
		name = "iOS"
	}
	return media.ErrPlatform{Why: name + " has no decoder of VP8"}
}

// none is the error of a Mac, or an iPhone, without a decoder that others have.
func none(c media.Codec) error {
	name := "Mac"
	if onPhone {
		name = "iPhone"
	}
	return media.ErrPlatform{Why: fmt.Sprintf("this %s has no decoder of %v", name, c)}
}

// inFlight is how many packets macOS may work on when Decode returns: more than one,
// for it to decode while the caller does something else, and few, for each holds a
// picture.
const inFlight = 3

// How long macOS may give nothing before it is taken for stuck: a packet takes a few
// milliseconds, but the first one may wait for the decoder to start. They are
// variables for the tests.
var (
	limit    = 500 * time.Millisecond
	starting = 2 * time.Second
)

// An iPhone (iOS 27.2) did not call out for one packet of some hundred thousand, and
// went on with those after it: a frame that is not shown. It is so when later ones came
// and then nothing for a while. When that many came, Decode gives no more packets and
// waits for it, since each of them holds a picture. The last one before a Flush has none
// after it, and only the while.
const (
	lateAfter = 2 * inFlight
	lateRest  = 100 * time.Millisecond
)

// decoder is a sysdec.Codec over sessions, one at a time: another takes over when the
// parameters change.
//
// macOS decodes on threads of its own and calls out with each picture, which is only
// kept. Decode gives it a packet, waits while it works on more than inFlight, and copies
// the pictures that came, in the order of the packets, on the goroutine of the caller.
type decoder struct {
	sys  system
	id   uintptr // in decoders
	file sysdec.Stream
	now  sysdec.Stream // with the parameter sets that came in the packets
	// fresh is whether the next packet starts again with the parameters of the file.
	fresh bool
	// busy is whether the session got packets since it began, or since a Flush.
	busy            bool
	format, session ref // 0 until there are parameter sets
	pool            planes.Pool
	last            uintptr // the number of the last packet
	wake            chan struct{}
	hidden          [][]byte // packets of VP9 that wait for the one that is shown

	mu    sync.Mutex
	queue []*packet // whose pictures were not returned, in order
	heard bool      // something came since the start, or since a Reset
	// owed are the packets that the session took and did not call out for.
	owed map[uintptr]bool
}

// packet is one that macOS has, or had.
type packet struct {
	n      uintptr // for macOS: never used again, for a call may come after a Reset
	at     int64   // for sysdec
	params nal.Params
	done   bool
	image  ref // 0 for a frame that is not to be seen
	err    error
}

// decoders are those that a session may call, by the number that it was made with:
// macOS holds no pointer of Go's, and may call after the end.
var decoders struct {
	sync.Mutex
	last uintptr
	all  map[uintptr]*decoder
}

func open(sys system, s sysdec.Stream) (sysdec.Codec, error) {
	d := &decoder{sys: sys, file: s, now: s, fresh: true, wake: make(chan struct{}, 1), owed: map[uintptr]bool{}}
	decoders.Lock()
	decoders.last++
	d.id = decoders.last
	if decoders.all == nil {
		decoders.all = map[uintptr]*decoder{}
	}
	decoders.all[d.id] = d
	decoders.Unlock()
	if d.units() && len(s.Sets) == 0 {
		return d, nil // they are in the packets (avc3, hev1)
	}
	if s.Codec == media.AV1 && s.Box == nil {
		// A session needs the sequence header. The key frame has it, and sysdec makes
		// another decoder with it.
		if !sys.hardware(s.Codec) {
			d.Close()
			return nil, none(s.Codec)
		}
		return d, nil
	}
	format, err := sys.describe(s)
	if err == nil {
		err = d.start(format)
	}
	if err != nil {
		d.Close()
		return nil, err
	}
	return d, nil
}

// units reports whether the packets are of NAL units.
func (d *decoder) units() bool { return d.file.Codec == media.H264 || d.file.Codec == media.HEVC }

// ending are the sessions of VP9 that are on their way to their end. On Macs of Apple
// (seen on virtual ones, macOS 15 and 26) it takes 2 seconds, and what another session is
// asked for in the meantime fails with otherEnds, after as long.
var ending struct {
	sync.Mutex
	n    int
	none chan struct{} // closed when there is none left
}

// afterEnds waits until no session is ending, or for longer than that takes one by one.
func afterEnds() {
	ending.Lock()
	n, none := ending.n, ending.none
	ending.Unlock()
	if n > 0 {
		select {
		case <-none:
		case <-time.After(time.Duration(n) * (starting + limit)):
		}
	}
}

// start makes the session of a description, which it takes.
func (d *decoder) start(format ref) (err error) {
	afterEnds()
	d.format = format
	d.session, err = d.sys.open(format, pixelsOf(d.now.Params), d.id)
	d.busy = false
	return err
}

// stop ends the session, one of VP9 on a goroutine of its own (ending).
//
// On Macs with Intel, a frame of VP9 that fails may not be called out for, and then the
// end of its session waits for ever, so nobody waits for one that owes something.
func (d *decoder) stop() {
	d.mu.Lock()
	owes := len(d.owed) > 0
	clear(d.owed)
	d.mu.Unlock()
	session, format := d.session, d.format
	d.session, d.format = 0, 0
	end := func() {
		if session != 0 {
			d.sys.invalidate(session)
			d.sys.release(session)
		}
		if format != 0 {
			d.sys.release(format)
		}
	}
	switch {
	case session == 0 || d.file.Codec != media.VP9:
		end()
	case owes:
		go end()
	default:
		ending.Lock()
		if ending.n++; ending.n == 1 {
			ending.none = make(chan struct{})
		}
		ending.Unlock()
		go func() {
			end()
			ending.Lock()
			if ending.n--; ending.n == 0 {
				close(ending.none)
			}
			ending.Unlock()
		}()
	}
}

func (d *decoder) Decode(at int64, data []byte) (before []sysdec.Picture, err error) {
	if d.units() {
		before, err = d.follow(data)
	} else if d.session == 0 {
		err = errors.New("the packet does not have the parameters")
	}
	if err != nil {
		return before, err
	}
	if d.file.Codec == media.VP9 {
		// macOS wants a frame that is not shown in one superframe with the next that is.
		if !head.Shown(media.VP9, data) {
			d.hidden = append(d.hidden, bytes.Clone(data))
			return nil, nil
		}
		if len(d.hidden) > 0 {
			data = head.Join(append(d.hidden, data)...)
			if d.hidden = nil; data == nil {
				return nil, errors.New("a picture of too many frames")
			}
		}
	}
	d.last++
	d.busy = true
	n := d.last
	d.mu.Lock()
	d.queue = append(d.queue, &packet{n: n, at: at, params: d.now.Params})
	d.owed[n] = true
	d.mu.Unlock()
	if err := d.sys.decode(d.session, d.format, n, data); err != nil {
		d.done(n, 0, err)
	}
	pictures, err := d.take(inFlight, false)
	return append(before, pictures...), err
}

// follow has the session decode with the parameter sets that a packet has, or those of
// the file for one that starts again without any. It returns the pictures of the session
// before, if there is another.
//
// Sets without a sequence parameter set among them, or that are the same, are left for
// macOS to read in the packet, as FFmpeg leaves them.
//
// After damage that it does not tell, the decoder of interlaced H.264 has wrong samples in
// every group of pictures, for ever: each one that needs none before it has its session.
func (d *decoder) follow(data []byte) (pictures []sysdec.Picture, err error) {
	next := d.now
	if d.fresh && len(d.file.Sets) > 0 {
		next = d.file
	}
	d.fresh = false
	if sets := setsIn(next, data); sets != nil {
		next.Params = next.Update(next.Codec, data)
		next.Sets, next.Box = sets, nil
	}
	anew := d.busy && next.Interlaced && nal.Closed(data, next.LengthSize)
	if d.session != 0 && !anew && slices.EqualFunc(next.Sets, d.now.Sets, bytes.Equal) {
		return nil, nil
	}
	if len(next.Sets) == 0 {
		return nil, errors.New("neither the file nor the packet has the parameters")
	}
	format, err := d.sys.describe(next)
	if err != nil {
		return nil, err
	}
	if d.session != 0 && !anew && pixelsOf(next.Params) == pixelsOf(d.now.Params) && d.sys.accepts(d.session, format) {
		d.sys.release(d.format)
		d.now, d.format = next, format
		return nil, nil
	}
	if d.session != 0 {
		d.sys.finish(d.session)
		if pictures, err = d.take(0, true); err != nil {
			d.sys.release(format)
			return pictures, err
		}
	}
	d.stop()
	d.now = next
	return pictures, d.start(format)
}

// setsIn returns the parameter sets of a stream from a packet on, or nil if the packet
// has no sequence parameter set that the stream does not have.
func setsIn(s sysdec.Stream, data []byte) [][]byte {
	// The kinds, in their order, and the place of the sequence parameter set.
	kinds, main := []byte{7, 8}, 0
	if s.Codec == media.HEVC {
		kinds, main = []byte{32, 33, 34}, 1
	}
	place := func(unit []byte) int {
		if s.Codec == media.HEVC {
			return slices.Index(kinds, unit[0]>>1&63)
		}
		return slices.Index(kinds, unit[0]&31)
	}
	had, got := make([][][]byte, len(kinds)), make([][][]byte, len(kinds))
	for _, set := range s.Sets {
		if i := place(set); i >= 0 {
			had[i] = append(had[i], set)
		}
	}
	changed := false
	nal.Each(data, s.LengthSize, func(unit []byte) bool { // macOS finds the damage
		if i := place(unit); i >= 0 {
			got[i] = append(got[i], bytes.Clone(unit))
			changed = changed || i == main && !slices.ContainsFunc(had[i], func(set []byte) bool { return bytes.Equal(set, unit) })
		}
		return true
	})
	if !changed {
		return nil
	}
	var sets [][]byte
	for i := range kinds {
		if len(got[i]) == 0 {
			got[i] = had[i]
		}
		sets = append(sets, got[i]...)
	}
	return sets
}

// came takes what came of a packet of the decoder of a number, on a thread of macOS: a
// picture, which is macOS' again when it returns, or none and an OSStatus, 0 for a frame
// that is not to be seen.
func came(id, n uintptr, image ref, code int32) {
	decoders.Lock()
	d := decoders.all[id]
	decoders.Unlock()
	if d == nil {
		return
	}
	var err error
	if code != 0 {
		image, err = 0, &status{"decoding", code}
	}
	d.done(n, image, err)
}

// done keeps what came of a packet, unless a Reset or the end came before.
func (d *decoder) done(n uintptr, image ref, err error) {
	d.mu.Lock()
	delete(d.owed, n)
	i := slices.IndexFunc(d.queue, func(p *packet) bool { return p.n == n && !p.done })
	if i >= 0 {
		if image != 0 {
			d.sys.hold(image)
		}
		p := d.queue[i]
		p.done, p.image, p.err = true, image, err
		d.heard = true
	}
	d.mu.Unlock()
	if i >= 0 {
		select {
		case d.wake <- struct{}{}:
		default:
		}
	}
}

// take waits until macOS works on so many packets at most, or on none that is left if
// all, and returns the pictures that came, up to the first packet that did not.
func (d *decoder) take(working int, all bool) (pictures []sysdec.Picture, err error) {
	stuck := d.wait(working, all)
	for {
		d.mu.Lock()
		var p *packet
		if len(d.queue) > 0 && d.queue[0].done {
			p = d.queue[0]
			d.queue[0] = nil
			d.queue = d.queue[1:]
		}
		d.mu.Unlock()
		if p == nil {
			return pictures, stuck
		}
		if p.err != nil {
			var s *status
			if errors.As(p.err, &s) && s.code == referenceMissing {
				continue // it cannot be shown, and those after it can
			}
			return pictures, p.err
		}
		if p.image == 0 {
			continue
		}
		picture, err := d.copy(p)
		d.sys.release(p.image)
		if err != nil {
			return pictures, err
		}
		pictures = append(pictures, picture)
	}
}

func (d *decoder) wait(working int, all bool) error {
	var timer *time.Timer
	quiet := false // nothing came for lateRest
	for {
		d.mu.Lock()
		var first *packet // that did not come
		waiting, later := 0, 0
		for _, p := range d.queue {
			switch {
			case !p.done:
				waiting++
				if first == nil {
					first = p
				}
			case first != nil:
				later++
			}
		}
		missing := later > 0 || all && waiting == 1 && d.heard
		if missing && quiet {
			first.done = true
			quiet = false
			d.mu.Unlock()
			continue
		}
		heard := d.heard
		d.mu.Unlock()
		if waiting <= working && later < lateAfter {
			return nil
		}
		rest := limit
		switch {
		case missing:
			rest = lateRest
		case !heard:
			rest = starting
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
				return errors.New("it does not answer")
			}
			quiet = true
		}
	}
}

// block is what a coded size may be a multiple of. A picture of VP9 or AV1 larger than its
// key frame by less has something around it, and any other is of a frame of its own size.
const block = 16

// copy copies the picture of a packet.
func (d *decoder) copy(p *packet) (sysdec.Picture, error) {
	picture := sysdec.Picture{At: p.at}
	err := d.sys.read(p.image, func(have pixels) error {
		if have.format != pixelsOf(p.params) {
			f := have.format
			return fmt.Errorf("a picture whose pixels are %q", []byte{byte(f >> 24), byte(f >> 16), byte(f >> 8), byte(f)})
		}
		m := &picture.Frame
		m.Width, m.Height = min(p.params.Width, have.width), min(p.params.Height, have.height)
		if left, top := have.width-p.params.Width, have.height-p.params.Height; !d.units() && (min(left, top) < 0 || max(left, top) >= block) {
			m.Width, m.Height = have.width, have.height
		}
		raw := planes.Raw{Depth: 8, Y: have.planes[0], YStride: have.stride[0], U: have.planes[1], UStride: have.stride[1]}
		if have.format == video10 || have.format == full10 {
			raw.Depth = 10
		}
		if !raw.Copy(m, &d.pool) {
			return errors.New("a picture whose planes are too small")
		}
		return nil
	})
	return picture, err
}

// Flush waits as take does, and not in VTDecompressionSessionWaitForAsynchronousFrames,
// which has no limit.
func (d *decoder) Flush() ([]sysdec.Picture, error) {
	d.fresh, d.hidden = true, nil
	if d.session == 0 {
		return nil, nil
	}
	d.sys.finish(d.session)
	d.busy = false
	return d.take(0, true)
}

// Reset ends the session of a stream of H.264 or H.265 that stops midway: the decoder of
// H.264 in software that Macs have fails at a key frame which does not follow what it had.
// One of VP9 or AV1 goes on, as its key frames start everything again.
func (d *decoder) Reset() error {
	d.fresh, d.hidden = true, nil
	d.mu.Lock()
	queue := d.queue
	d.queue, d.heard = nil, false
	d.mu.Unlock()
	for _, p := range queue {
		if p.image != 0 {
			d.sys.release(p.image)
		}
	}
	if d.busy && d.units() {
		d.stop()
	}
	return nil
}

func (d *decoder) Close() {
	d.Reset()
	d.stop()
	decoders.Lock()
	delete(decoders.all, d.id)
	decoders.Unlock()
}
