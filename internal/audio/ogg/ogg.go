// Package ogg reads the Ogg container (RFC 3533) for the decoders of the
// codecs it carries, Vorbis and Opus (ADR-338).
//
// The container's part of decoding is the same for both, and is all here:
// [Decoder] is a [pcm.Decoder] over a [Stream], which is what the codec
// adds. The packages vorbis and opus have the constructors.
//
// # Positions
//
// Every page says the position in the stream (its granule position) of the
// end of the last packet that ends on it. With the durations of the packets
// that gives the position of every frame, and with it where the stream
// starts, where it ends (the last packet is usually cut), what is missing
// after damage and where to seek.
//
// The samples of a decoder that can seek add up to its Length, always: the
// missing parts are concealed, and a stream that ends before or after the
// position of its last page is filled or cut. A hole of more than
// [maxGap] is an error instead: nothing real has one. The positions of
// files remuxed from a container that rounds its timestamps (WebM, to a
// millisecond) are a few frames off; less than [jitter] is not taken for a
// hole. In such a file only, a seek is as many frames off.
//
// # Streams
//
// A file may hold several streams at a time (sound and video) and one after
// another (a chain, as network radios send). The first audio stream is
// played and the others are ignored; the next link of a chain follows
// without a pause if its codec, rate and channels are the same, and ends
// the stream with an error otherwise. Files that were joined are such a chain,
// where links may have the same serial.
package ogg

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"sync"

	"github.com/kuronosu/tela/internal/audio/pcm"
)

// Codec is what a logical stream holds.
type Codec int

const (
	Other  Codec = iota // not audio, or nothing known
	Vorbis              // package vorbis
	Opus                // package opus
	FLAC                // known, not supported
	Speex               // known, not supported
)

func (c Codec) String() string {
	switch c {
	case Vorbis:
		return "Vorbis"
	case Opus:
		return "Opus"
	case FLAC:
		return "FLAC in Ogg"
	case Speex:
		return "Speex"
	}
	return "another codec"
}

// codecOf tells the codec of a stream from its first packet.
func codecOf(packet []byte) Codec {
	for _, m := range [...]struct {
		magic string
		codec Codec
	}{
		{"\x01vorbis", Vorbis},
		{"OpusHead", Opus},
		{"\x7fFLAC", FLAC},
		{"fLaC", FLAC}, // the mapping before 1.1.1
		{"Speex   ", Speex},
	} {
		if bytes.HasPrefix(packet, []byte(m.magic)) {
			return m.codec
		}
	}
	return Other
}

// Identify returns the codec of the first audio stream of r, [Other] if
// there is none, and an error that wraps [pcm.ErrFormat] if r is not Ogg. It
// reads the first pages only, a few hundred bytes, without reading ahead if
// r is not an io.Seeker; the caller goes back to the start, or puts what
// was read before the rest.
func Identify(r io.Reader) (Codec, error) {
	p := newPager(r)
	for {
		pg, err := p.next()
		if err == io.EOF && p.good {
			return Other, nil
		}
		if err != nil {
			return Other, notOgg(err)
		}
		if pg.flags&flagBOS == 0 {
			return Other, nil
		}
		if c := codecOf(pg.body); c != Other {
			return c, nil
		}
	}
}

// notOgg turns the end of a source without pages into an error of format.
func notOgg(err error) error {
	if err == io.EOF {
		return fmt.Errorf("ogg: %w: no pages", pcm.ErrFormat)
	}
	return err
}

// ChannelOrder returns, for every channel in pcm's order, its index in the
// order that Vorbis and the channel mapping family 1 of Opus define for n
// channels (Vorbis I, 4.3.9; RFC 7845, 5.1.1.2). It returns nil for a
// number they do not define.
func ChannelOrder(n int) []uint8 {
	switch n {
	case 1:
		return []uint8{0}
	case 2:
		return []uint8{0, 1}
	case 3: // left, center, right
		return []uint8{0, 2, 1}
	case 4: // quadraphonic
		return []uint8{0, 1, 2, 3}
	case 5: // left, center, right, back left, back right
		return []uint8{0, 2, 1, 3, 4}
	case 6: // ... LFE
		return []uint8{0, 2, 1, 5, 3, 4}
	case 7: // left, center, right, side left, side right, back center, LFE
		return []uint8{0, 2, 1, 6, 5, 3, 4}
	case 8: // left, center, right, side left, side right, back left, back right, LFE
		return []uint8{0, 2, 1, 7, 5, 6, 3, 4}
	}
	return nil
}

// The flags of a page.
const (
	flagContinued = 1 // its first packet began on an earlier page
	flagBOS       = 2 // the first page of its stream
	flagEOS       = 4 // the last one
)

const (
	headerSize = 27 // of a page, before its segment table
	maxPage    = headerSize + 255 + 255*255
	chunk      = 16 << 10 // what is read at a time from a source that can seek
	// firstWithin is how far into the source the first page may be.
	firstWithin = 64 << 10
)

// page is a page of the container. Its slices are valid until the next one
// is read.
type page struct {
	off, size int64 // in the source
	flags     byte
	granule   int64 // none if negative
	serial    uint32
	seq       uint32
	lacing    []byte
	body      []byte
}

// ends reports whether a packet ends on the page, which is when its granule
// position means something.
func (pg *page) ends() bool {
	for _, v := range pg.lacing {
		if v < 255 {
			return true
		}
	}
	return false
}

// begins reports whether a packet both begins and ends on the page.
func (pg *page) begins() bool {
	n := 0
	for _, v := range pg.lacing {
		if v < 255 {
			n++
		}
	}
	if pg.flags&flagContinued != 0 {
		n--
	}
	return n > 0
}

// pager reads the pages of a source one after another, skipping what is not
// one: a page whose checksum is wrong is not there.
type pager struct {
	r    io.Reader
	seek io.Seeker // nil if r cannot
	base int64     // where the pages start in r
	size int64     // how much follows base, if r can seek

	buf    []byte
	start  int64 // offset of buf[0] from base
	lo, hi int   // the bytes of buf not used yet
	err    error // what r returned last

	limit int64 // no page that starts there or later is returned
	cur   page
	again bool // next returns cur once more
	good  bool // a page was found

	// Work spent on checksums that did not match, see next.
	wasted, read int64
}

func newPager(r io.Reader) *pager {
	p := &pager{r: r, limit: 1<<63 - 1}
	p.seek, p.base, p.size, p.err = pcm.Extent(r)
	return p
}

// to goes on at an offset. The source can seek.
func (p *pager) to(off int64) error {
	p.again = false
	if off >= p.start && off <= p.start+int64(p.hi) {
		p.lo = int(off - p.start)
		return nil
	}
	if _, err := p.seek.Seek(p.base+off, io.SeekStart); err != nil {
		return err
	}
	p.start, p.lo, p.hi, p.err = off, 0, 0, nil
	return nil
}

// fill has n bytes in the buffer, or returns the error that kept it from
// it. It does not read more than that from a source that cannot seek.
func (p *pager) fill(n int) error {
	for empty := 0; p.hi-p.lo < n; {
		if p.err != nil {
			return p.err
		}
		if p.lo+n > len(p.buf) {
			to := p.buf
			if n > len(p.buf) {
				to = make([]byte, min(n+chunk, maxPage+chunk))
			}
			p.start += int64(p.lo)
			p.hi = copy(to, p.buf[p.lo:p.hi])
			p.lo = 0
			p.buf = to
		}
		end := p.lo + n
		if p.seek != nil {
			end = len(p.buf)
		}
		m, err := p.r.Read(p.buf[p.hi:end])
		p.hi += m
		p.read += int64(m)
		p.err = err
		if empty++; m > 0 {
			empty = 0
		} else if empty == 100 {
			p.err = io.ErrNoProgress
		}
	}
	return nil
}

var capture = []byte("OggS")

// next returns the next page, or io.EOF at the end of the source or the
// limit.
func (p *pager) next() (*page, error) {
	if p.again {
		p.again = false
		return &p.cur, nil
	}
	for {
		if err := p.fill(headerSize); err != nil {
			return nil, err
		}
		off := p.start + int64(p.lo)
		if off >= p.limit {
			return nil, io.EOF
		}
		if !p.good && off > firstWithin {
			return nil, fmt.Errorf("ogg: %w: no pages", pcm.ErrFormat)
		}
		b := p.buf[p.lo:p.hi]
		if i := bytes.Index(b, capture); i != 0 {
			if i < 0 {
				i = len(b) - len(capture) + 1 // it may start at the very end
			}
			p.lo += i
			continue
		}
		err := p.parse()
		if err == nil {
			p.good = true
			return &p.cur, nil
		}
		if err != errNotPage {
			return nil, err
		}
		p.lo++
		// Data made of nothing but the starts of pages, each with a
		// checksum over the 64 KB after it, takes 2000 times as long as a
		// file of its size. Damage does not come near this.
		if p.wasted > 64<<20+8*p.read {
			return nil, fmt.Errorf("ogg: %w: too damaged", pcm.ErrFormat)
		}
	}
}

var errNotPage = fmt.Errorf("ogg: %w: not a page", pcm.ErrFormat)

// parse reads the page at lo into cur.
func (p *pager) parse() error {
	h := p.buf[p.lo:]
	if h[4] != 0 { // the version
		return errNotPage
	}
	size := headerSize + int(h[26])
	for range 2 { // the segment table, then the body it describes
		if err := p.fill(size); err == io.EOF {
			return errNotPage
		} else if err != nil {
			return err
		}
		if h = p.buf[p.lo:]; size == headerSize+int(h[26]) {
			for _, v := range h[headerSize:size] {
				size += int(v)
			}
		}
	}
	h = h[:size]
	if checksum(h) != binary.LittleEndian.Uint32(h[22:]) {
		p.wasted += int64(size)
		return errNotPage
	}
	table := headerSize + int(h[26])
	p.cur = page{
		off:     p.start + int64(p.lo),
		size:    int64(size),
		flags:   h[5],
		granule: int64(binary.LittleEndian.Uint64(h[6:])),
		serial:  binary.LittleEndian.Uint32(h[14:]),
		seq:     binary.LittleEndian.Uint32(h[18:]),
		lacing:  h[headerSize:table],
		body:    h[table:],
	}
	if p.cur.granule >= 1<<61 {
		p.cur.granule = -1 // so that nothing overflows
	}
	p.lo += size
	return nil
}

// find returns the first page that match accepts from off on, and nil if
// there is none before limit.
func (p *pager) find(off, limit int64, match func(*page) bool) (*page, error) {
	if err := p.to(off); err != nil {
		return nil, err
	}
	old := p.limit
	p.limit = limit
	defer func() { p.limit = old }()
	for {
		pg, err := p.next()
		if err == io.EOF {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		if match(pg) {
			return pg, nil
		}
	}
}

// last returns the last page that match accepts from lo to hi, and false if
// there is none. The slices of the page are not valid.
func (p *pager) last(lo, hi int64, match func(*page) bool) (page, bool, error) {
	for end := hi; end > lo; {
		from := max(lo, end-chunk)
		var found page
		ok := false
		for off := from; ; off = found.off + found.size {
			pg, err := p.find(off, end, match)
			if err != nil {
				return page{}, false, err
			}
			if pg == nil {
				break
			}
			found, ok = *pg, true
		}
		if ok {
			return found, true, nil
		}
		end = from
	}
	return page{}, false, nil
}

// crcTables are of the polynomial 0x04c11db7, without reflection, for eight
// bytes at a time. crcOnce makes them on first use and not in an init, which
// would run in every app that links the package through kit, also one that
// plays nothing.
var (
	crcTables [8][256]uint32
	crcOnce   sync.Once
)

func makeCRCTables() {
	t := &crcTables
	for i := range 256 {
		c := uint32(i) << 24
		for range 8 {
			c = c<<1 ^ (0x04c11db7 & -(c >> 31))
		}
		t[0][i] = c
	}
	for k := 1; k < 8; k++ {
		for i := range 256 {
			c := t[k-1][i]
			t[k][i] = c<<8 ^ t[0][c>>24]
		}
	}
}

func crc(c uint32, b []byte) uint32 {
	crcOnce.Do(makeCRCTables)
	t := &crcTables
	for ; len(b) >= 8; b = b[8:] {
		c ^= binary.BigEndian.Uint32(b)
		c = t[7][c>>24] ^ t[6][c>>16&255] ^ t[5][c>>8&255] ^ t[4][c&255] ^
			t[3][b[4]] ^ t[2][b[5]] ^ t[1][b[6]] ^ t[0][b[7]]
	}
	for _, v := range b {
		c = c<<8 ^ t[0][byte(c>>24)^v]
	}
	return c
}

// checksum is the one a page has in its bytes 22 to 25, taken as zero.
func checksum(page []byte) uint32 {
	c := crc(0, page[:22])
	c = crc(c, []byte{0, 0, 0, 0})
	return crc(c, page[26:])
}
