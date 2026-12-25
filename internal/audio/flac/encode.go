package flac

import (
	"bytes"
	"crypto/md5"
	"encoding/binary"
	"fmt"
	"hash"
	"io"
	"math"
	"strconv"
	"strings"

	"github.com/kuronosu/tela/internal/audio/pcm"
)

const (
	// blockSize is the size of the blocks the encoder writes: the usual one
	// of the reference encoder, inside the Subset of the format.
	blockSize = 4096
	// maxLPCOrder is the highest order of the linear predictors (the
	// Subset allows 12 up to 48 kHz).
	maxLPCOrder = 12
	// maxPartitionOrder bounds the search for the Rice partitions.
	maxPartitionOrder = 6
)

type encoder struct {
	w    io.Writer
	seek io.Seeker // nil when w cannot seek
	base int64     // position of the header in the seeker
	f    pcm.Format
	bits int
	err  error

	chans  [][]int32 // the block being filled, a slice per channel
	n      int       // samples in it
	scale  float32
	lo, hi int32

	sizeFn func() int // a test's way of choosing the size of the blocks; nil uses blockSize
	cur    int        // size of the block being filled

	md5      hash.Hash
	mdBuf    []byte
	total    int64
	frames   uint64
	minFrame int
	maxFrame int
	minBlock int
	maxBlock int
	lastSize int

	frame  []byte // the frame being built
	bw     bitWriter
	work   [4]chanEnc // the channels, and for stereo the mid and the side
	tmp    []int32
	win    map[int][]float64
	autoc  [maxLPCOrder + 1]float64
	lpc    [maxLPCOrder][maxLPCOrder]float64
	wbuf   []float64
	closed bool
}

// NewEncoder writes the header of a FLAC stream to w and returns an encoder
// of samples of format f, stored in bits bits, 8 to 24 (16 and 24 are the
// usual ones). The channels are in the order of package pcm, which is the
// RFC's.
//
// The encoder writes blocks of 4096 samples with fixed and linear
// predictors and chooses, for each stereo frame, between left/right and the
// three decorrelations. When w is an io.Seeker, Close writes the number of
// samples, the sizes of the frames and the MD5 of the samples in STREAMINFO;
// otherwise it says 0 for them, which readers of streams take as unknown.
//
// The tags go in a VORBIS_COMMENT block, and their cover in a PICTURE one.
func NewEncoder(w io.Writer, f pcm.Format, bits int, tags pcm.Tags) (pcm.Encoder, error) {
	if err := f.Check(); err != nil {
		return nil, fmt.Errorf("flac: %w", err)
	}
	if f.Rate > 1048575 {
		return nil, fmt.Errorf("flac: %w: a rate of %d Hz", pcm.ErrUnsupported, f.Rate)
	}
	if bits < 8 || bits > 24 {
		return nil, fmt.Errorf("flac: the encoder writes 8 to 24 bits, not %d", bits)
	}
	about, err := metadata(tags)
	if err != nil {
		return nil, err
	}
	e := &encoder{w: w, f: f, bits: bits, md5: md5.New()}
	e.seek, e.base = pcm.Patcher(w)
	e.scale = float32(math.Ldexp(1, bits-1))
	e.hi = 1<<(bits-1) - 1
	e.lo = -1 << (bits - 1)
	e.chans = make([][]int32, f.Channels)
	for c := range e.chans {
		e.chans[c] = make([]int32, blockSize)
	}
	e.win = map[int][]float64{}
	e.minFrame = math.MaxInt
	e.minBlock = math.MaxInt
	hdr := make([]byte, 8+34, 8+34+len(about))
	copy(hdr, "fLaC")
	hdr[7] = 34 // the size of STREAMINFO, block 0
	if len(about) == 0 {
		hdr[4] = lastBlock
	}
	e.streamInfo(hdr[8:])
	if _, err := w.Write(append(hdr, about...)); err != nil {
		return nil, err
	}
	return e, nil
}

const (
	lastBlock = 0x80 // in the type of a block: the samples come next
	maxBlock  = 1<<24 - 1
)

// metadata returns the blocks that say the tags, the last one marked as such;
// nil if they say nothing.
func metadata(t pcm.Tags) ([]byte, error) {
	le, be := binary.LittleEndian, binary.BigEndian
	var fields []byte
	n := 0
	add := func(name, v string) {
		if v != "" {
			v = name + "=" + strings.ToValidUTF8(v, "\uFFFD")
			fields = append(le.AppendUint32(fields, uint32(len(v))), v...)
			n++
		}
	}
	add("TITLE", t.Title)
	add("ARTIST", t.Artist)
	add("ALBUM", t.Album)
	if t.Track > 0 {
		add("TRACKNUMBER", strconv.Itoa(t.Track))
	}
	var b []byte
	last := 0 // where the last block starts
	block := func(kind byte, body []byte) error {
		if len(body) > maxBlock {
			return fmt.Errorf("flac: tags of %d bytes: a cover, or the texts, are at most 16 MB", len(body))
		}
		last = len(b)
		b = append(b, kind, byte(len(body)>>16), byte(len(body)>>8), byte(len(body)))
		b = append(b, body...)
		return nil
	}
	if n > 0 {
		const vendor = "Tela"
		c := append(le.AppendUint32(nil, uint32(len(vendor))), vendor...)
		c = append(le.AppendUint32(c, uint32(n)), fields...)
		if err := block(4, c); err != nil {
			return nil, err
		}
	}
	if len(t.Cover) > 0 {
		mime := "image/" // unknown
		switch {
		case bytes.HasPrefix(t.Cover, []byte("\x89PNG")):
			mime = "image/png"
		case bytes.HasPrefix(t.Cover, []byte("\xff\xd8\xff")):
			mime = "image/jpeg"
		}
		p := be.AppendUint32(nil, 3) // the front cover
		p = append(be.AppendUint32(p, uint32(len(mime))), mime...)
		p = append(p, make([]byte, 5*4)...) // no description; the sizes and colors are not told
		p = append(be.AppendUint32(p, uint32(len(t.Cover))), t.Cover...)
		if err := block(6, p); err != nil {
			return nil, err
		}
	}
	if b != nil {
		b[last] |= lastBlock
	}
	return b, nil
}

// streamInfo fills a STREAMINFO block with what is known now.
func (e *encoder) streamInfo(b []byte) {
	minB, maxB := e.minBlock, e.maxBlock
	switch e.frames {
	case 0:
		minB, maxB = blockSize, blockSize
	case 1: // with one block it is all there is
		minB, maxB = e.lastSize, e.lastSize
	}
	// STREAMINFO says 16 at least, and a frame of fewer samples is the last.
	minB, maxB = max(minB, 16), max(maxB, 16)
	binary.BigEndian.PutUint16(b[0:], uint16(minB))
	binary.BigEndian.PutUint16(b[2:], uint16(maxB))
	minF, maxF := e.minFrame, e.maxFrame
	if minF == math.MaxInt {
		minF = 0
	}
	b[4], b[5], b[6] = byte(minF>>16), byte(minF>>8), byte(minF)
	b[7], b[8], b[9] = byte(maxF>>16), byte(maxF>>8), byte(maxF)
	v := uint64(e.f.Rate)<<44 | uint64(e.f.Channels-1)<<41 | uint64(e.bits-1)<<36 | uint64(e.total)&(1<<36-1)
	binary.BigEndian.PutUint64(b[10:], v)
	if e.seek != nil && e.closed {
		copy(b[18:], e.md5.Sum(nil))
	}
}

func (e *encoder) Write(samples []float32) error {
	if e.err != nil {
		return e.err
	}
	if e.closed {
		return fmt.Errorf("flac: write to a closed encoder")
	}
	ch := e.f.Channels
	if len(samples)%ch != 0 {
		return fmt.Errorf("flac: %d samples are not a whole number of frames of %d channels", len(samples), ch)
	}
	if e.cur == 0 {
		e.setSize(e.nextSize())
	}
	for len(samples) > 0 {
		m := min(len(samples)/ch, e.cur-e.n)
		for c := 0; c < ch; c++ {
			dst := e.chans[c][e.n : e.n+m]
			for i := range dst {
				dst[i] = pcm.Quantize(samples[i*ch+c], e.scale, e.lo, e.hi)
			}
		}
		e.n += m
		samples = samples[m*ch:]
		if e.n == e.cur {
			if err := e.flush(); err != nil {
				e.err = err
				return err
			}
		}
	}
	return nil
}

// setSize sets the size of the next block.
func (e *encoder) setSize(n int) {
	e.cur = n
	for c := range e.chans {
		if len(e.chans[c]) < n {
			e.chans[c] = make([]int32, n)
		}
	}
}

func (e *encoder) nextSize() int {
	if e.sizeFn != nil {
		return e.sizeFn()
	}
	return blockSize
}

func (e *encoder) Close() error {
	if e.closed {
		return e.err
	}
	if e.err == nil && e.n > 0 {
		e.err = e.flush()
	}
	e.closed = true
	if e.err != nil {
		return e.err
	}
	if e.seek == nil {
		return nil
	}
	var b [34]byte
	e.streamInfo(b[:])
	if _, err := e.seek.Seek(e.base+8, io.SeekStart); err != nil {
		e.err = err
		return err
	}
	if _, err := e.w.Write(b[:]); err != nil {
		e.err = err
		return err
	}
	if _, err := e.seek.Seek(0, io.SeekEnd); err != nil {
		e.err = err
		return err
	}
	return nil
}

// flush encodes the block that is filled and writes its frame.
func (e *encoder) flush() error {
	n := e.n
	// MD5 of the samples, little-endian in whole bytes.
	nb := (e.bits + 7) / 8
	e.mdBuf = e.mdBuf[:0]
	for i := 0; i < n; i++ {
		for c := range e.chans {
			v := e.chans[c][i]
			for k := 0; k < nb; k++ {
				e.mdBuf = append(e.mdBuf, byte(v>>(8*uint(k))))
			}
		}
	}
	e.md5.Write(e.mdBuf)

	e.frame = e.encodeFrame(e.frame[:0], n)
	if _, err := e.w.Write(e.frame); err != nil {
		return err
	}
	size := len(e.frame)
	e.minFrame = min(e.minFrame, size)
	e.maxFrame = max(e.maxFrame, size)
	e.maxBlock = max(e.maxBlock, n)
	// The last block does not count for the minimum, so a block is counted
	// when the next one is written.
	if e.frames > 0 {
		e.minBlock = min(e.minBlock, e.lastSize)
	}
	e.lastSize = n
	e.total += int64(n)
	e.frames++
	e.n = 0
	e.setSize(e.nextSize())
	return nil
}

// Frame header codes.

func rateCode(rate int) (code int, extra []byte) {
	for i, r := range sampleRates {
		if r == rate && i > 0 {
			return i, nil
		}
	}
	switch {
	case rate%1000 == 0 && rate/1000 <= 255:
		return 12, []byte{byte(rate / 1000)}
	case rate <= 65535:
		return 13, []byte{byte(rate >> 8), byte(rate)}
	case rate%10 == 0 && rate/10 <= 65535:
		return 14, []byte{byte(rate / 10 >> 8), byte(rate / 10)}
	}
	return 0, nil
}

func putUTF8(b []byte, v uint64) []byte {
	switch {
	case v < 1<<7:
		return append(b, byte(v))
	case v < 1<<11:
		return append(b, 0xC0|byte(v>>6), 0x80|byte(v)&0x3F)
	case v < 1<<16:
		return append(b, 0xE0|byte(v>>12), 0x80|byte(v>>6)&0x3F, 0x80|byte(v)&0x3F)
	case v < 1<<21:
		return append(b, 0xF0|byte(v>>18), 0x80|byte(v>>12)&0x3F, 0x80|byte(v>>6)&0x3F, 0x80|byte(v)&0x3F)
	case v < 1<<26:
		return append(b, 0xF8|byte(v>>24), 0x80|byte(v>>18)&0x3F, 0x80|byte(v>>12)&0x3F, 0x80|byte(v>>6)&0x3F, 0x80|byte(v)&0x3F)
	case v < 1<<31:
		return append(b, 0xFC|byte(v>>30), 0x80|byte(v>>24)&0x3F, 0x80|byte(v>>18)&0x3F, 0x80|byte(v>>12)&0x3F, 0x80|byte(v>>6)&0x3F, 0x80|byte(v)&0x3F)
	}
	return append(b, 0xFE, 0x80|byte(v>>30)&0x3F, 0x80|byte(v>>24)&0x3F, 0x80|byte(v>>18)&0x3F, 0x80|byte(v>>12)&0x3F, 0x80|byte(v>>6)&0x3F, 0x80|byte(v)&0x3F)
}

// header appends the header of a frame of n samples with the channel assignment assign.
func (e *encoder) header(b []byte, n, assign int) []byte {
	start := len(b)
	variable := e.sizeFn != nil
	b = append(b, 0xFF, 0xF8)
	if variable {
		b[start+1] = 0xF9
	}
	bsCode := 0
	for i, s := range blockSizes {
		if s == n && i != 0 {
			bsCode = i
		}
	}
	var bsExtra []byte
	if bsCode == 0 {
		if n <= 256 {
			bsCode, bsExtra = 6, []byte{byte(n - 1)}
		} else {
			bsCode, bsExtra = 7, []byte{byte((n - 1) >> 8), byte(n - 1)}
		}
	}
	rc, rExtra := rateCode(e.f.Rate)
	bpsCode := 0
	for i, s := range sampleBits {
		if s == e.bits && i != 0 {
			bpsCode = i
		}
	}
	b = append(b, byte(bsCode<<4|rc), byte(assign<<4|bpsCode<<1))
	if variable {
		b = putUTF8(b, uint64(e.total))
	} else {
		b = putUTF8(b, e.frames)
	}
	b = append(b, bsExtra...)
	b = append(b, rExtra...)
	return append(b, crc8(b[start:]))
}

// encodeFrame appends the frame of the n samples of e.chans to b.
func (e *encoder) encodeFrame(b []byte, n int) []byte {
	ch := e.f.Channels
	start := len(b)
	assign := ch - 1
	var subs [2]*subframe
	if ch == 2 {
		l, r := e.chans[0][:n], e.chans[1][:n]
		if cap(e.tmp) < 2*n {
			e.tmp = make([]int32, 2*n)
		}
		mid, side := e.tmp[:n], e.tmp[n:2*n]
		for i := range l {
			mid[i] = int32((int64(l[i]) + int64(r[i])) >> 1)
			side[i] = l[i] - r[i]
		}
		sl := e.work[0].encode(e, l, e.bits)
		sr := e.work[1].encode(e, r, e.bits)
		sm := e.work[2].encode(e, mid, e.bits)
		ss := e.work[3].encode(e, side, e.bits+1)
		best := sl.bits + sr.bits
		assign, subs = 1, [2]*subframe{sl, sr} // independent stereo
		if c := sl.bits + ss.bits; c < best {
			best, assign, subs = c, 8, [2]*subframe{sl, ss}
		}
		if c := ss.bits + sr.bits; c < best {
			best, assign, subs = c, 9, [2]*subframe{ss, sr}
		}
		if c := sm.bits + ss.bits; c < best {
			best, assign, subs = c, 10, [2]*subframe{sm, ss}
		}
		b = e.header(b, n, assign)
		e.bw.buf = b
		e.bw.cache, e.bw.n = 0, 0
		subs[0].write(&e.bw, n)
		subs[1].write(&e.bw, n)
	} else {
		b = e.header(b, n, assign)
		e.bw.buf = b
		e.bw.cache, e.bw.n = 0, 0
		for c := 0; c < ch; c++ {
			s := e.work[c%4].encode(e, e.chans[c][:n], e.bits)
			s.write(&e.bw, n)
		}
	}
	e.bw.align()
	b = e.bw.buf
	crc := crc16(b[start:])
	return append(b, byte(crc>>8), byte(crc))
}
