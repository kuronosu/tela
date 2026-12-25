package ogg

import (
	"fmt"
	"io"

	"github.com/kuronosu/tela/internal/audio/pcm"
)

// Stream is what a codec adds to a [Decoder]: the decoding of the packets
// of its streams, one stream after another. The slices it is given are valid
// during the call. It does not write to the packets: the page they are in
// may be read again after a seek.
type Stream interface {
	// Codec is the codec it decodes.
	Codec() Codec
	// Header takes the header packets of a stream, the first of which has
	// the index 0 and forgets the stream before, and reports whether the
	// one given was the last.
	Header(index int, packet []byte) (done bool, err error)
	// Info describes the stream once its headers are read.
	Info() Info
	// Duration returns how many frames a packet gives, at most
	// Info.MaxFrames, and 0 for one that cannot be decoded. It may depend on
	// the packet before: prev is the state returned for that one, 0 if
	// there is none. A packet that cannot be decoded leaves the state as it
	// was, and any other one gives a state that is not 0.
	Duration(packet []byte, prev int) (frames, state int)
	// Decode decodes a packet into dst, whose length is the packet's
	// duration. It conceals what it cannot decode.
	Decode(dst []float32, packet []byte)
	// Lost says that packets are missing before the next one, and fills dst
	// with what stands for them. It is called again for the rest of a long
	// hole; dst may be empty. The next packet has no state before it.
	Lost(dst []float32)
	// Reset forgets the packets decoded, before a seek.
	Reset()
}

// Info describes a logical stream.
type Info struct {
	Format pcm.Format
	Tags   pcm.Tags
	// Skip is the number of frames at the start that are not played (the
	// pre-skip of Opus).
	Skip int
	// Warmup is how many frames are decoded and dropped before the target of
	// a seek, besides one packet.
	Warmup int
	// MaxFrames is the most frames a packet gives.
	MaxFrames int
}

const (
	// maxGap is the longest hole that is filled, in seconds.
	maxGap = 600
	// jitter is the longest difference between the positions of the pages
	// and the durations of the packets that is not a hole, as a fraction of a
	// second: 10 ms.
	jitter = 100
	// maxPacket is the longest packet, in bytes. Only the comments, which
	// have the cover, are ever longer than a page or two.
	maxPacket = 64 << 20
	// unknown is the position of an end that was not found yet. No page is
	// as far.
	unknown = 1 << 62
)

// link is a logical stream of a chain, in a source that can seek.
type link struct {
	off   int64 // of its first page
	data  int64 // of the page after its headers
	limit int64 // where the next link starts
	zero  int64 // the granule position of its first frame
	first int64 // the position of that frame in the chain
	end   int64 // the granule position after its last frame
}

// Decoder is a pcm.Decoder of a Stream in an Ogg container.
type Decoder struct {
	p      *pager
	s      Stream
	format pcm.Format

	// The chain, if the source can seek.
	links   []link
	length  int64
	tailErr error // what follows the last link, io.EOF if nothing
	link    int   // the one being decoded, -1 if none is ready

	// The logical stream being decoded.
	info   Info
	group  []uint32 // the serials that began with it, its own among them
	serial uint32
	data   int64 // offset of the page after its headers
	err    error // what Read returns from now on

	// The pages of the link.
	seq      uint32 // of the last one
	hasSeq   bool
	starting bool // no packet of audio was seen yet
	synced   bool // pos is known: not after a seek, up to the next page
	finished bool // the last one was seen

	// The packets.
	partial    []byte // the start of one that goes on in the next page
	hasPartial bool
	joined     []byte   // the last one that went on
	packets    [][]byte // the ones that end on the page
	durations  [255]int // theirs
	next       int      // index of the next to decode
	prev       int      // state for Stream.Duration

	// Granule positions.
	pos  int64 // of the next frame decoded
	from int64 // of the next frame to give: the ones before are dropped
	end  int64 // of the end of the stream, unknown until it is found
	gap  int64 // frames missing before the next packet

	buf []float32 // what a packet decodes to
	out []float32 // the part of it not given yet
}

// errNoAudio is returned by open for a group of streams without audio.
var errNoAudio = fmt.Errorf("ogg: %w: no audio stream", pcm.ErrFormat)

// NewDecoder returns a decoder of the first audio stream of r and the links
// chained after it, which s decodes. It reads the headers, and if r is an
// io.Seeker, the last page, or the ends of every link of a chain.
func NewDecoder(r io.Reader, s Stream) (*Decoder, error) {
	d := &Decoder{p: newPager(r), s: s, length: -1, packets: make([][]byte, 0, 255)}
	if err := d.open(); err != nil {
		return nil, notOgg(err)
	}
	d.format = d.info.Format
	if d.p.seek != nil {
		if err := d.scan(); err != nil {
			return nil, err
		}
	}
	return d, nil
}

func (d *Decoder) Format() pcm.Format { return d.format }
func (d *Decoder) Length() int64      { return d.length }

// Tags implements pcm.Decoder: those of the link being decoded.
func (d *Decoder) Tags() pcm.Tags { return d.info.Tags }

// open reads the headers of the link that starts at the next page.
func (d *Decoder) open() error {
	d.link = -1
	d.group = d.group[:0]
	d.hasPartial, d.hasSeq = false, false
	codec := Other
	var headers int
	done := false
	for {
		pg, err := d.p.next()
		if err == io.EOF && len(d.group) > 0 {
			break
		}
		if err != nil {
			return err
		}
		if pg.flags&flagBOS == 0 {
			if len(d.group) == 0 {
				// A page of a stream that never began: a group of its own,
				// so that scan goes past it.
				d.group = append(d.group, pg.serial)
			}
			d.p.again = true
			break
		}
		d.group = append(d.group, pg.serial)
		c := codecOf(pg.body)
		if c == Other || codec != Other {
			continue
		}
		codec, d.serial = c, pg.serial
		switch {
		case c == d.s.Codec():
		case c == Vorbis || c == Opus:
			return fmt.Errorf("ogg: %w: the stream is %v, not %v", pcm.ErrFormat, c, d.s.Codec())
		default:
			return fmt.Errorf("ogg: %w: %v", pcm.ErrUnsupported, c)
		}
		if headers, done, err = d.headers(pg, 0); err != nil {
			return err
		}
	}
	if codec == Other {
		return errNoAudio
	}
	for !done {
		pg, err := d.p.next()
		if err == io.EOF {
			return fmt.Errorf("ogg: %w: the headers are cut", pcm.ErrFormat)
		}
		if err != nil {
			return err
		}
		if pg.flags&flagBOS != 0 {
			return fmt.Errorf("ogg: %w: the headers are cut", pcm.ErrFormat)
		}
		if pg.serial != d.serial {
			continue
		}
		if headers, done, err = d.headers(pg, headers); err != nil {
			return err
		}
		d.data = pg.off + pg.size
	}
	info := d.s.Info()
	if err := info.Format.Check(); err != nil {
		return fmt.Errorf("ogg: %w", err)
	}
	if d.format != (pcm.Format{}) && info.Format != d.format {
		return fmt.Errorf("ogg: %w: the chained stream has %d channels at %d Hz, the one before %d at %d Hz",
			pcm.ErrUnsupported, info.Format.Channels, info.Format.Rate, d.format.Channels, d.format.Rate)
	}
	d.info = info
	if n := info.MaxFrames * info.Format.Channels; len(d.buf) < n {
		d.buf = make([]float32, n)
	}
	// The comments may have left a cover's worth of them.
	d.partial, d.joined = nil, nil
	d.restart()
	return nil
}

// headers gives the packets of a page to the stream, the first of which is
// the header number i. Audio begins on a page of its own: what follows the
// last header is not looked at.
func (d *Decoder) headers(pg *page, i int) (int, bool, error) {
	lost, err := d.take(pg)
	if err != nil {
		return i, false, err
	}
	if lost {
		return i, false, fmt.Errorf("ogg: %w: the headers are damaged", pcm.ErrFormat)
	}
	for _, packet := range d.packets {
		done, err := d.s.Header(i, packet)
		if err != nil || done {
			return i, done, err
		}
		i++
	}
	return i, false, nil
}

// restart is ready for the first page of audio of the link.
func (d *Decoder) restart() {
	d.s.Reset()
	d.packets, d.next = d.packets[:0], 0
	d.hasPartial, d.hasSeq = false, false
	d.prev, d.gap, d.out = 0, 0, nil
	d.starting, d.synced, d.finished = true, true, false
	d.pos, d.from, d.end = 0, 0, unknown
}

// take splits a page in the packets that end on it, and reports whether
// something is missing before them.
func (d *Decoder) take(pg *page) (lost bool, err error) {
	d.packets, d.next = d.packets[:0], 0
	lost = d.hasSeq && pg.seq != d.seq+1
	d.seq, d.hasSeq = pg.seq, true
	continued := pg.flags&flagContinued != 0
	if d.hasPartial && (lost || !continued) {
		d.hasPartial, lost = false, true
	}
	skip := continued && !d.hasPartial // the start of the first is missing
	start, end := 0, 0
	for _, v := range pg.lacing {
		end += int(v)
		if v == 255 {
			continue
		}
		packet := pg.body[start:end]
		start = end
		switch {
		case skip:
			skip = false
			continue
		case d.hasPartial:
			if len(d.partial)+len(packet) > maxPacket {
				return false, errPacket
			}
			packet = append(d.partial, packet...)
			d.partial, d.joined = d.joined, packet
			d.hasPartial = false
		}
		d.packets = append(d.packets, packet)
	}
	if start < end && !skip {
		if !d.hasPartial {
			d.partial = d.partial[:0]
		}
		if len(d.partial)+end-start > maxPacket {
			return false, errPacket
		}
		d.partial = append(d.partial, pg.body[start:end]...)
		d.hasPartial = true
	}
	return lost, nil
}

var errPacket = fmt.Errorf("ogg: %w: a packet of more than %d MB", pcm.ErrFormat, maxPacket>>20)

// measure fills durations and returns the sum.
func (d *Decoder) measure(prev int) (total int64) {
	for i, packet := range d.packets {
		d.durations[i], prev = d.s.Duration(packet, prev)
		total += int64(d.durations[i])
	}
	d.prev = prev
	return total
}

// load reads the next page of the link that has packets, and works out
// where they go.
func (d *Decoder) load() error {
	var pg *page
	var lost bool
	for {
		var err error
		if pg, err = d.p.next(); err != nil {
			return err
		}
		if d.links == nil && pg.flags&flagBOS != 0 {
			// The next link, with no sign of the end of this one.
			d.p.again = true
			d.finished = true
			return nil
		}
		if pg.serial != d.serial {
			continue
		}
		l, err := d.take(pg)
		if err != nil {
			return err
		}
		lost = lost || l
		if d.links == nil && pg.flags&flagEOS != 0 {
			d.finished = true
			if pg.granule >= 0 && !d.starting {
				d.end = pg.granule
			}
		}
		if len(d.packets) > 0 || d.finished {
			break
		}
	}
	if len(d.packets) == 0 {
		return nil
	}
	g := pg.granule
	total := d.measure(d.prev)
	switch {
	case d.starting:
		d.starting = false
		zero := d.begin(g, total, pg.flags&flagEOS != 0)
		d.from = max(d.from, zero)
		if d.finished && g >= 0 {
			d.end = g
		}
	case !d.synced:
		if g < 0 {
			d.packets = d.packets[:0]
			return nil
		}
		d.sync(g)
	case g < 0:
		if lost {
			d.s.Lost(nil)
			d.measure(0)
		}
	default:
		missing := g - total - d.pos
		if missing == 0 || !lost && missing <= int64(d.format.Rate/jitter) {
			break
		}
		// Without the packet before, the first one may be shorter.
		d.s.Lost(nil)
		return d.fill(g - d.measure(0) - d.pos)
	}
	return nil
}

// begin sets pos to where the first page of audio starts: its granule
// position less the duration of its packets. That is not 0 in a stream cut
// from a longer one. It returns the position of the first frame that is
// played.
func (d *Decoder) begin(granule, total int64, eos bool) (zero int64) {
	d.pos = 0
	if granule >= 0 {
		d.pos = granule - total
	}
	if d.pos < 0 && eos {
		d.pos = 0 // it is the end that is cut
	}
	return max(d.pos, 0) + int64(d.info.Skip)
}

// sync sets pos at the first page after a seek, and leaves out the packets
// that are not needed to reach from.
func (d *Decoder) sync(granule int64) {
	d.synced = true
	want := d.from - int64(d.info.Warmup)
	i := len(d.packets) - 1
	for after := int64(0); ; i-- {
		first, state := d.s.Duration(d.packets[i], 0)
		if i == 0 || state != 0 && granule-after-int64(first) <= want {
			break
		}
		after += int64(d.durations[i])
	}
	d.packets = d.packets[:copy(d.packets, d.packets[i:])]
	d.pos = granule - d.measure(0)
	if d.pos > d.from { // only if pages are damaged
		d.gap = d.pos - d.from
		d.pos = d.from
	}
}

// fill leaves a hole of n frames to conceal.
func (d *Decoder) fill(n int64) error {
	if n > maxGap*int64(d.format.Rate) {
		return fmt.Errorf("ogg: %w: a hole of %v", pcm.ErrFormat, d.format.Duration(n))
	}
	d.gap = max(n, 0)
	return nil
}

// step decodes a packet, or does what comes before the next one.
func (d *Decoder) step() error {
	n := 0
	switch {
	case d.pos >= d.end:
		return d.advance()
	case d.gap > 0:
		n = int(min(d.gap, int64(d.info.MaxFrames), d.end-d.pos))
		d.gap -= int64(n)
		d.s.Lost(d.buf[:n*d.format.Channels])
	case d.next < len(d.packets):
		n = d.durations[d.next]
		d.s.Decode(d.buf[:n*d.format.Channels], d.packets[d.next])
		d.next++
	default:
		var err error
		if !d.finished {
			err = d.load()
		}
		if err == io.EOF || err == nil && d.finished && d.next == len(d.packets) {
			d.finished = true
			if d.end == unknown {
				d.end = d.pos
				return nil
			}
			// What the last page says and the packets do not give.
			return d.fill(d.end - d.pos)
		}
		return err
	}
	lo := min(max(d.from-d.pos, 0), int64(n))
	hi := max(min(d.end-d.pos, int64(n)), lo)
	c := int64(d.format.Channels)
	d.out = d.buf[lo*c : hi*c]
	d.pos += int64(n)
	return nil
}

// advance goes to the next link of the chain.
func (d *Decoder) advance() error {
	if d.links != nil {
		if d.link+1 == len(d.links) {
			return d.tailErr
		}
		return d.enter(d.link + 1)
	}
	for {
		pg, err := d.p.next()
		if err != nil {
			return err
		}
		if pg.flags&flagBOS == 0 {
			continue
		}
		d.p.again = true
		if err := d.open(); err != errNoAudio {
			return err
		}
	}
}

// Read implements pcm.Decoder.
func (d *Decoder) Read(dst []float32) (int, error) {
	if len(dst) < d.format.Channels {
		return 0, nil
	}
	for len(d.out) == 0 {
		if d.err != nil {
			return 0, d.err
		}
		d.err = d.step()
	}
	n := copy(dst[:len(dst)-len(dst)%d.format.Channels], d.out)
	d.out = d.out[n:]
	return n / d.format.Channels, nil
}

// isOurs reports whether a page says a position of the stream.
func (d *Decoder) isOurs(pg *page) bool {
	return pg.serial == d.serial && pg.granule >= 0 && pg.ends()
}

func (d *Decoder) inGroup(pg *page) bool {
	for _, s := range d.group {
		if s == pg.serial {
			return true
		}
	}
	return false
}
