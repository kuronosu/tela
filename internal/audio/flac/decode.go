// Package flac reads and writes FLAC files (ADR-338), written from RFC 9639.
//
// The decoder reads every subframe type, bit depths 4 to 32, the stereo
// decorrelations, blocks of fixed and variable size, and checks the CRC-8 of
// each header and the CRC-16 of each frame. A frame that does not check is
// replaced by silence of its length and decoding goes on at the next frame
// header that checks; [Verify] reports it, and checks the MD5 of STREAMINFO.
// A seeker is searched with the SEEKTABLE or, without it, by bisection over
// the frame headers.
//
// The channels are in the order of the RFC, which is the order of the bits of
// the WAVE channel mask that package pcm uses, so none is remapped.
//
// The encoder writes 8 to 24 bits, blocks of 4096 samples, fixed and LPC
// predictors, and chooses the stereo mode of each frame; it compresses as
// well as the reference encoder at its level 5.
package flac

import (
	"bytes"
	"crypto/md5"
	"errors"
	"fmt"
	"io"
	"math"
	"strings"

	"github.com/kuronosu/tela/internal/audio/pcm"
)

type streamInfo struct {
	minBlock, maxBlock int
	minFrame, maxFrame int
	rate, channels     int
	bps                int
	total              int64 // 0 when unknown
	md5                [16]byte
}

type seekPoint struct {
	sample int64
	offset int64 // from the first frame
}

// decoder implements pcm.Decoder.
type decoder struct {
	s    *source
	seek io.Seeker
	base int64 // position of the stream's start in the seeker

	si         streamInfo
	f          pcm.Format
	tags       pcm.Tags
	points     []seekPoint
	firstFrame int64 // offset of the first frame from the start of the stream
	endOffset  int64 // size of the stream in bytes, -1 if unknown
	fixedBlock int   // block size of a fixed-block stream, 0 if not known
	length     int64 // -1 unknown

	// The frame being read.
	chans    [][]int64
	blockLen int   // samples of the frame
	off      int   // samples of it already read
	framePos int64 // the first sample of the frame
	pos      int64 // the first sample of the next frame
	skip     int64 // samples to drop at the start of the next frames
	err      error // sticky: io.EOF or what stopped the stream
	scale    float32
	badRun   int // consecutive frames that did not check
	bad      int // frames that did not check, in all

	synced bool // a frame has been read since the start or the last seek
}

// maxGap is the most samples of silence that stand for missing frames.
const maxGap = 16 * 65535

// NewDecoder reads the metadata of a FLAC stream from r, which may start
// with an ID3v2 tag, and returns a decoder of its frames. It seeks when r is
// an io.Seeker.
func NewDecoder(r io.Reader) (pcm.Decoder, error) {
	return newDecoder(r)
}

func newDecoder(r io.Reader) (*decoder, error) {
	d := &decoder{s: newSource(r), endOffset: -1, length: -1}
	if sk, ok := r.(io.Seeker); ok {
		start, err := sk.Seek(0, io.SeekCurrent)
		if err == nil {
			var end int64
			if end, err = sk.Seek(0, io.SeekEnd); err == nil {
				_, err = sk.Seek(start, io.SeekStart)
			}
			if err == nil {
				d.seek, d.base, d.endOffset = sk, start, end-start
			}
		}
	}
	if err := d.readMetadata(); err != nil {
		return nil, err
	}
	d.f = pcm.Format{Rate: d.si.rate, Channels: d.si.channels}
	if err := d.f.Check(); err != nil {
		return nil, fmt.Errorf("flac: %w", err)
	}
	d.scale = float32(math.Ldexp(1, 1-d.si.bps))
	d.chans = make([][]int64, d.si.channels)
	if d.si.minBlock == d.si.maxBlock {
		d.fixedBlock = d.si.minBlock
	}
	if d.si.total > 0 {
		d.length = d.si.total
	} else if d.seek != nil {
		d.length = d.findLength()
	}
	return d, nil
}

func (d *decoder) Format() pcm.Format { return d.f }
func (d *decoder) Length() int64      { return d.length }
func (d *decoder) Tags() pcm.Tags     { return d.tags }

func (d *decoder) readMetadata() error {
	s := d.s
	// ID3v2 tags in front of the stream
	for {
		if !s.ensure(10) {
			break
		}
		h := s.buf[s.pos : s.pos+10]
		if string(h[:3]) != "ID3" || h[3] == 0xFF || h[4] == 0xFF || h[6]|h[7]|h[8]|h[9] >= 0x80 {
			break
		}
		size := int64(h[6])<<21 | int64(h[7])<<14 | int64(h[8])<<7 | int64(h[9])
		if h[5]&0x10 != 0 { // a footer
			size += 10
		}
		s.pos += 10
		if err := d.discard(size); err != nil {
			return fmt.Errorf("flac: %w: the ID3 tag runs past the end", pcm.ErrFormat)
		}
	}
	m, err := s.take(4)
	if err != nil || string(m) != "fLaC" {
		return fmt.Errorf("flac: %w: it does not start with fLaC", pcm.ErrFormat)
	}
	first := true
	for {
		h, err := s.take(4)
		if err != nil {
			return fmt.Errorf("flac: %w: the metadata ends the stream", pcm.ErrFormat)
		}
		last := h[0]&0x80 != 0
		typ := h[0] & 0x7F
		n := int64(h[1])<<16 | int64(h[2])<<8 | int64(h[3])
		if typ == 127 {
			return fmt.Errorf("flac: %w: a metadata block of type 127", pcm.ErrFormat)
		}
		if first && typ != 0 {
			return fmt.Errorf("flac: %w: the first block is not STREAMINFO", pcm.ErrFormat)
		}
		switch typ {
		case 0:
			if n != 34 {
				return fmt.Errorf("flac: %w: STREAMINFO of %d bytes, not 34", pcm.ErrFormat, n)
			}
			b, err := s.take(n)
			if err != nil {
				return fmt.Errorf("flac: %w: truncated STREAMINFO", pcm.ErrFormat)
			}
			if err := d.parseStreamInfo(b); err != nil {
				return err
			}
		case 3:
			b, err := s.take(n)
			if err != nil {
				return fmt.Errorf("flac: %w: truncated SEEKTABLE", pcm.ErrFormat)
			}
			d.parseSeekTable(b)
		case 4:
			b, err := s.take(n)
			if err != nil {
				return fmt.Errorf("flac: %w: truncated VORBIS_COMMENT", pcm.ErrFormat)
			}
			d.parseComments(b)
		case 6:
			b, err := s.take(n)
			if err != nil {
				return fmt.Errorf("flac: %w: truncated PICTURE", pcm.ErrFormat)
			}
			d.parsePicture(b)
		default:
			if err := d.discard(n); err != nil {
				return fmt.Errorf("flac: %w: truncated metadata block", pcm.ErrFormat)
			}
		}
		first = false
		if last {
			break
		}
	}
	d.firstFrame = s.offset()
	return nil
}

// discard skips n bytes of the source.
func (d *decoder) discard(n int64) error {
	s := d.s
	for n > 0 {
		if s.pos == s.end {
			s.keep = s.pos
			s.compact()
			if d.seek != nil && n > int64(len(s.buf)) {
				target := s.abs + int64(s.pos) + n
				if target > d.endOffset {
					return io.ErrUnexpectedEOF
				}
				if _, err := d.seek.Seek(d.base+target, io.SeekStart); err != nil {
					return err
				}
				s.reset(target)
				return nil
			}
			if !s.more() {
				return io.ErrUnexpectedEOF
			}
		}
		m := min(n, int64(s.end-s.pos))
		s.pos += int(m)
		n -= m
	}
	return nil
}

func (d *decoder) parseStreamInfo(b []byte) error {
	si := &d.si
	si.minBlock = int(b[0])<<8 | int(b[1])
	si.maxBlock = int(b[2])<<8 | int(b[3])
	si.minFrame = int(b[4])<<16 | int(b[5])<<8 | int(b[6])
	si.maxFrame = int(b[7])<<16 | int(b[8])<<8 | int(b[9])
	v := uint64(b[10])<<56 | uint64(b[11])<<48 | uint64(b[12])<<40 | uint64(b[13])<<32 |
		uint64(b[14])<<24 | uint64(b[15])<<16 | uint64(b[16])<<8 | uint64(b[17])
	si.rate = int(v >> 44)
	si.channels = int(v>>41&7) + 1
	si.bps = int(v>>36&31) + 1
	si.total = int64(v & (1<<36 - 1))
	copy(si.md5[:], b[18:34])
	if si.minBlock < 16 || si.maxBlock < si.minBlock {
		return fmt.Errorf("flac: %w: STREAMINFO block sizes %d to %d", pcm.ErrFormat, si.minBlock, si.maxBlock)
	}
	if si.bps < 4 {
		return fmt.Errorf("flac: %w: STREAMINFO bit depth %d", pcm.ErrFormat, si.bps)
	}
	return nil
}

func (d *decoder) parseSeekTable(b []byte) {
	for len(b) >= 18 {
		p := seekPoint{
			sample: int64(be64(b[0:8])),
			offset: int64(be64(b[8:16])),
		}
		b = b[18:]
		if p.sample < 0 || p.offset < 0 || p.sample == math.MaxInt64 { // a placeholder, or damaged
			continue
		}
		if n := len(d.points); n > 0 && (p.sample <= d.points[n-1].sample || p.offset <= d.points[n-1].offset) {
			continue // the table is in order; a point that is not is ignored
		}
		d.points = append(d.points, p)
	}
}

func be64(b []byte) uint64 {
	return uint64(b[0])<<56 | uint64(b[1])<<48 | uint64(b[2])<<40 | uint64(b[3])<<32 |
		uint64(b[4])<<24 | uint64(b[5])<<16 | uint64(b[6])<<8 | uint64(b[7])
}

func le32(b []byte) uint32 {
	return uint32(b[0]) | uint32(b[1])<<8 | uint32(b[2])<<16 | uint32(b[3])<<24
}

func (d *decoder) parseComments(b []byte) {
	if len(b) < 4 {
		return
	}
	n := int(le32(b))
	if n < 0 || n > len(b)-4 {
		return
	}
	b = b[4+n:]
	if len(b) < 4 {
		return
	}
	count := le32(b)
	b = b[4:]
	for i := uint32(0); i < count && len(b) >= 4; i++ {
		n := int(le32(b))
		b = b[4:]
		if n < 0 || n > len(b) {
			return
		}
		key, val, ok := strings.Cut(string(b[:n]), "=")
		b = b[n:]
		if !ok {
			continue
		}
		val = strings.TrimSpace(val)
		switch strings.ToUpper(key) {
		case "TITLE":
			d.tags.Title = val
		case "ARTIST":
			d.tags.Artist = val
		case "ALBUM":
			d.tags.Album = val
		case "TRACKNUMBER":
			var t int
			if _, err := fmt.Sscanf(val, "%d", &t); err == nil && t > 0 {
				d.tags.Track = t
			}
		}
	}
}

func (d *decoder) parsePicture(b []byte) {
	if len(b) < 8 || d.tags.Cover != nil {
		return
	}
	be := func(p []byte) int { return int(p[0])<<24 | int(p[1])<<16 | int(p[2])<<8 | int(p[3]) }
	if be(b) != 3 { // the front cover
		return
	}
	n := be(b[4:])
	if n < 0 || len(b) < 8+n+4 {
		return
	}
	mime := string(b[8 : 8+n])
	b = b[8+n:]
	n = be(b)
	if n < 0 || len(b) < 4+n+20 {
		return
	}
	b = b[4+n+16:]
	n = be(b)
	b = b[4:]
	if n < 0 || n > len(b) || mime == "-->" {
		return
	}
	d.tags.Cover = b[:n:n]
}

// Frame headers.

type header struct {
	variable  bool
	num       uint64 // the frame number or, if variable, the sample number
	blockSize int
	assign    int // channel assignment, 0 to 10
	channels  int
	bps       int
	length    int // bytes
}

var (
	blockSizes  = [16]int{0, 192, 576, 1152, 2304, 4608, 0, 0, 256, 512, 1024, 2048, 4096, 8192, 16384, 32768}
	sampleRates = [16]int{0, 88200, 176400, 192000, 8000, 16000, 22050, 24000, 32000, 44100, 48000, 96000}
	sampleBits  = [8]int{0, 8, 12, 0, 16, 20, 24, 32}
)

// parseHeader reads a frame header at the start of b and returns false if
// there is none (or b is too short), or if it does not check.
func parseHeader(b []byte, si *streamInfo) (h header, ok bool) {
	if len(b) < 6 || b[0] != 0xFF || b[1]&0xFE != 0xF8 || b[3]&1 != 0 {
		return h, false
	}
	h.variable = b[1]&1 != 0
	bsCode, rateCode := b[2]>>4, b[2]&15
	h.assign = int(b[3] >> 4)
	if bsCode == 0 || rateCode == 15 || h.assign > 10 || b[3]>>1&7 == 3 {
		return h, false
	}
	switch {
	case h.assign < 8:
		h.channels = h.assign + 1
	default:
		h.channels = 2
	}
	h.bps = sampleBits[b[3]>>1&7]
	if h.bps == 0 {
		h.bps = si.bps
	}
	// The coded number.
	i := 4
	first := b[4]
	var n int
	var v uint64
	switch {
	case first < 0x80:
		n, v = 1, uint64(first)
	case first&0xE0 == 0xC0:
		n, v = 2, uint64(first&0x1F)
	case first&0xF0 == 0xE0:
		n, v = 3, uint64(first&0x0F)
	case first&0xF8 == 0xF0:
		n, v = 4, uint64(first&0x07)
	case first&0xFC == 0xF8:
		n, v = 5, uint64(first&0x03)
	case first&0xFE == 0xFC:
		n, v = 6, uint64(first&0x01)
	case first == 0xFE:
		n, v = 7, 0
	default:
		return h, false
	}
	if !h.variable && n > 6 {
		return h, false
	}
	if len(b) < i+n {
		return h, false
	}
	for j := 1; j < n; j++ {
		c := b[i+j]
		if c&0xC0 != 0x80 {
			return h, false
		}
		v = v<<6 | uint64(c&0x3F)
	}
	h.num = v
	i += n
	switch bsCode {
	case 6:
		if len(b) < i+1 {
			return h, false
		}
		h.blockSize = int(b[i]) + 1
		i++
	case 7:
		if len(b) < i+2 {
			return h, false
		}
		h.blockSize = int(b[i])<<8 | int(b[i+1]) + 1
		i += 2
	default:
		h.blockSize = blockSizes[bsCode]
	}
	if h.blockSize > 65535 {
		return h, false
	}
	rate := sampleRates[rateCode]
	switch rateCode {
	case 0:
		rate = si.rate
	case 12:
		if len(b) < i+1 {
			return h, false
		}
		rate = int(b[i]) * 1000
		i++
	case 13:
		if len(b) < i+2 {
			return h, false
		}
		rate = int(b[i])<<8 | int(b[i+1])
		i += 2
	case 14:
		if len(b) < i+2 {
			return h, false
		}
		rate = (int(b[i])<<8 | int(b[i+1])) * 10
		i += 2
	}
	if len(b) < i+1 || crc8(b[:i]) != b[i] {
		return h, false
	}
	h.length = i + 1
	// A frame of another shape than the stream's cannot be played in it.
	if h.channels != si.channels || h.bps != si.bps || rate != si.rate {
		return h, false
	}
	return h, true
}

// findSync moves the source to the next frame header that checks and
// returns it. It returns false at the end of the stream.
func (d *decoder) findSync() (header, bool) {
	s := d.s
	for {
		s.keep = s.pos
		if s.pos > len(s.buf)/2 {
			s.compact()
		}
		i := bytes.IndexByte(s.buf[s.pos:s.end], 0xFF)
		if i < 0 {
			s.pos = s.end
			if !s.more() {
				return header{}, false
			}
			continue
		}
		s.pos += i
		if !s.ensure(16) && s.end-s.pos < 6 {
			return header{}, false
		}
		if h, ok := parseHeader(s.buf[s.pos:s.end], &d.si); ok {
			return h, true
		}
		s.pos++
	}
}

var errFrameBad = errors.New("flac: bad frame")

// nextFrame decodes the next frame into d.chans, with the silence of its
// length if it is damaged. It returns io.EOF at the end of the stream.
func (d *decoder) nextFrame() error {
	s := d.s
	h, ok := d.findSync()
	if !ok {
		if s.err != nil && s.err != io.EOF {
			return fmt.Errorf("flac: %w", s.err)
		}
		return io.EOF
	}
	s.keep = s.pos
	start := s.pos
	// Frames that are missing, or that do not have a header that checks,
	// leave a gap in the sample numbers: it is filled with silence, so
	// that what follows stays where it is.
	if d.synced {
		if sp, ok := d.samplePos(&h); ok && sp > d.pos && sp-d.pos <= maxGap {
			d.bad++
			gap := header{blockSize: int(min(sp-d.pos, 65535))}
			d.silence(&gap)
			d.setFrame(&gap)
			return nil
		}
	}
	var br bitReader
	br.init(s, start+h.length)
	err := d.decodeFrame(&h, &br)
	end := 0
	if err == nil {
		// The CRC-16 of the whole frame.
		br.align()
		end = br.bytePos()
		stored := br.read(16)
		if br.eof {
			err = errFrameBad
		} else {
			if crc16(s.buf[start:end]) != uint16(stored) {
				err = errFrameBad
			}
			end += 2
		}
	}
	if err == nil {
		s.pos = end
		s.keep = end
		d.badRun = 0
		d.setFrame(&h)
		return nil
	}
	// A frame that does not check: silence of its length. The next one is
	// at its end if one checks there, otherwise at the next sync found.
	d.bad++
	d.badRun++
	if d.badRun > 256 {
		return fmt.Errorf("flac: %w: no frame that checks in the last %d", pcm.ErrFormat, d.badRun-1)
	}
	resume := start + 1
	if end > 0 {
		if s.ensure(end + 16 - s.pos) {
			if _, ok := parseHeader(s.buf[end:s.end], &d.si); ok {
				resume = end
			}
		}
	}
	s.pos = resume
	d.silence(&h)
	d.setFrame(&h)
	return nil
}

// setFrame makes the decoded frame the current one.
func (d *decoder) setFrame(h *header) {
	d.synced = true
	d.blockLen = h.blockSize
	d.framePos = d.pos
	d.pos += int64(h.blockSize)
	d.off = 0
	if d.skip > 0 {
		t := min(d.skip, int64(h.blockSize))
		d.off = int(t)
		d.skip -= t
	}
}

func (d *decoder) silence(h *header) {
	for c := 0; c < d.si.channels; c++ {
		d.growChan(c, h.blockSize)
		clear(d.chans[c][:h.blockSize])
	}
}

func (d *decoder) growChan(c, n int) {
	if cap(d.chans[c]) < n {
		d.chans[c] = make([]int64, n, max(n, min(65535, 2*cap(d.chans[c]))))
	}
	d.chans[c] = d.chans[c][:n]
}

// decodeFrame decodes the subframes of a frame whose header is h and which
// the bit reader br follows, and undoes the stereo decorrelation. It does not
// check the CRC-16.
func (d *decoder) decodeFrame(h *header, br *bitReader) error {
	n := h.blockSize
	for c := 0; c < h.channels; c++ {
		d.growChan(c, n)
		bps := h.bps
		switch h.assign {
		case 8, 10: // left/side, mid/side: the second channel is the side
			if c == 1 {
				bps++
			}
		case 9: // side/right
			if c == 0 {
				bps++
			}
		}
		if err := decodeSubframe(br, d.chans[c], bps); err != nil {
			return err
		}
		if br.eof {
			return errFrameBad
		}
	}
	switch h.assign {
	case 8:
		l, sd := d.chans[0], d.chans[1]
		for i := range sd {
			sd[i] = l[i] - sd[i]
		}
	case 9:
		sd, r := d.chans[0], d.chans[1]
		for i := range sd {
			sd[i] += r[i]
		}
	case 10:
		m, sd := d.chans[0], d.chans[1]
		for i := range m {
			mid := m[i]<<1 | sd[i]&1
			m[i] = (mid + sd[i]) >> 1
			sd[i] = (mid - sd[i]) >> 1
		}
	}
	return nil
}

func decodeSubframe(br *bitReader, out []int64, bps int) error {
	if br.read(1) != 0 {
		return errFrameBad
	}
	typ := br.read(6)
	wasted := 0
	if br.read(1) != 0 {
		wasted = 1 + br.unary()
		if wasted >= bps {
			return errFrameBad
		}
	}
	bps -= wasted
	ub := uint(bps)
	switch {
	case typ == 0:
		v := br.readSigned(ub)
		for i := range out {
			out[i] = v
		}
	case typ == 1:
		for i := range out {
			out[i] = br.readSigned(ub)
		}
	case typ >= 8 && typ <= 12:
		order := int(typ - 8)
		if order > len(out) {
			return errFrameBad
		}
		for i := 0; i < order; i++ {
			out[i] = br.readSigned(ub)
		}
		if err := readResidual(br, out, order); err != nil {
			return err
		}
		restoreFixed(out, order)
	case typ >= 32:
		order := int(typ-32) + 1
		if order > len(out) {
			return errFrameBad
		}
		for i := 0; i < order; i++ {
			out[i] = br.readSigned(ub)
		}
		prec := int(br.read(4)) + 1
		if prec == 16 {
			return errFrameBad
		}
		shift := int(br.readSigned(5))
		if shift < 0 {
			return errFrameBad
		}
		var coef [32]int64
		for i := 0; i < order; i++ {
			coef[i] = br.readSigned(uint(prec))
		}
		if err := readResidual(br, out, order); err != nil {
			return err
		}
		restoreLPC(out, coef[:order], uint(shift))
	default:
		return errFrameBad
	}
	if br.eof {
		return errFrameBad
	}
	if wasted > 0 {
		for i := range out {
			out[i] <<= uint(wasted)
		}
	}
	return nil
}

func restoreFixed(x []int64, order int) {
	switch order {
	case 1:
		for i := 1; i < len(x); i++ {
			x[i] += x[i-1]
		}
	case 2:
		for i := 2; i < len(x); i++ {
			x[i] += 2*x[i-1] - x[i-2]
		}
	case 3:
		for i := 3; i < len(x); i++ {
			x[i] += 3*x[i-1] - 3*x[i-2] + x[i-3]
		}
	case 4:
		for i := 4; i < len(x); i++ {
			x[i] += 4*x[i-1] - 6*x[i-2] + 4*x[i-3] - x[i-4]
		}
	}
}

func restoreLPC(x []int64, coef []int64, shift uint) {
	order := len(coef)
	// The coefficients reversed, to run along the samples in order.
	var rev [32]int64
	for j, c := range coef {
		rev[order-1-j] = c
	}
	r := rev[:order]
	for i := order; i < len(x); i++ {
		w := x[i-order : i]
		w = w[:len(r)]
		var s0, s1 int64
		j := 0
		for ; j+1 < len(r); j += 2 {
			s0 += r[j] * w[j]
			s1 += r[j+1] * w[j+1]
		}
		if j < len(r) {
			s0 += r[j] * w[j]
		}
		x[i] += (s0 + s1) >> shift
	}
}

// readResidual reads the entropy-coded residual of RFC 9639 §9.2.7 into
// out[order:].
func readResidual(br *bitReader, out []int64, order int) error {
	method := br.read(2)
	if method > 1 {
		return errFrameBad
	}
	pOrder := uint(br.read(4))
	n := len(out)
	parts := 1 << pOrder
	if n%parts != 0 || n>>pOrder < order {
		return errFrameBad
	}
	paramBits, escape := uint(4), uint32(15)
	if method == 1 {
		paramBits, escape = 5, 31
	}
	i := order
	for p := 0; p < parts; p++ {
		cnt := n >> pOrder
		if p == 0 {
			cnt -= order
		}
		k := br.read(paramBits)
		if k == escape {
			nb := uint(br.read(5))
			if nb == 0 {
				for j := 0; j < cnt; j++ {
					out[i+j] = 0
				}
			} else {
				for j := 0; j < cnt; j++ {
					out[i+j] = br.readSigned(nb)
				}
			}
		} else {
			ku := uint(k)
			for j := 0; j < cnt; j++ {
				q := uint64(br.unary())
				u := q<<ku | uint64(br.read(ku))
				out[i+j] = int64(u>>1) ^ -int64(u&1)
				if br.eof {
					return errFrameBad
				}
			}
		}
		if br.eof {
			return errFrameBad
		}
		i += cnt
	}
	return nil
}

// Reading.

func (d *decoder) Read(dst []float32) (int, error) {
	ch := d.si.channels
	want := len(dst) / ch
	n := 0
	for n < want {
		if d.off >= d.blockLen {
			if d.err != nil {
				break
			}
			if n > 0 && d.s.pos == d.s.end {
				break // do not wait for the source to have what we have
			}
			if err := d.nextFrame(); err != nil {
				d.err = err
				break
			}
			continue
		}
		m := min(d.blockLen-d.off, want-n)
		d.interleave(dst[n*ch:(n+m)*ch], d.off, m)
		d.off += m
		n += m
	}
	if n == 0 && want > 0 {
		return 0, d.err // set whenever the loop ends without a sample
	}
	return n, nil
}

func (d *decoder) interleave(dst []float32, off, m int) {
	ch := len(d.chans)
	sc := d.scale
	switch ch {
	case 1:
		for i, v := range d.chans[0][off : off+m] {
			dst[i] = float32(v) * sc
		}
	case 2:
		l, r := d.chans[0][off:off+m], d.chans[1][off:off+m]
		for i := range l {
			dst[2*i] = float32(l[i]) * sc
			dst[2*i+1] = float32(r[i]) * sc
		}
	default:
		for c := 0; c < ch; c++ {
			for i, v := range d.chans[c][off : off+m] {
				dst[i*ch+c] = float32(v) * sc
			}
		}
	}
}

// SeekFrame is described by pcm.Decoder.
func (d *decoder) SeekFrame(frame int64) error {
	if d.seek == nil {
		return pcm.ErrNotSeekable
	}
	if frame < 0 {
		return fmt.Errorf("flac: cannot seek to frame %d, before the start", frame)
	}
	if d.length >= 0 && frame >= d.length {
		d.blockLen, d.off, d.skip = 0, 0, 0
		d.synced = false
		d.err = io.EOF
		d.pos = d.length
		return nil
	}
	// Inside the frame that is loaded.
	if d.blockLen > 0 && frame >= d.framePos && frame < d.framePos+int64(d.blockLen) {
		d.off = int(frame - d.framePos)
		return nil
	}
	abs, sample := d.locate(frame)
	d.s.reset(abs)
	if _, err := d.seek.Seek(d.base+abs, io.SeekStart); err != nil {
		d.err = err
		return err
	}
	d.pos = sample
	d.skip = frame - sample
	d.synced = false
	d.blockLen, d.off = 0, 0
	d.err = nil
	d.badRun = 0
	return nil
}

// samplePos is the number of the first sample of a frame whose header is h.
func (d *decoder) samplePos(h *header) (int64, bool) {
	if h.variable {
		if h.num > math.MaxInt64 {
			return 0, false
		}
		return int64(h.num), true
	}
	if d.fixedBlock == 0 || h.num > uint64(math.MaxInt64/int64(d.fixedBlock)) {
		return 0, false
	}
	return int64(h.num) * int64(d.fixedBlock), true
}

// probe reads, from the offset abs, the first frame header that checks that
// starts before limit. It returns its offset, its first sample and its length.
func (d *decoder) probe(abs, limit int64) (at int64, sample int64, n int, ok bool) {
	if _, err := d.seek.Seek(d.base+abs, io.SeekStart); err != nil {
		return 0, 0, 0, false
	}
	d.s.reset(abs)
	s := d.s
	for {
		s.keep = s.pos
		if s.pos > len(s.buf)/2 {
			s.compact()
		}
		if s.offset() >= limit {
			return 0, 0, 0, false
		}
		i := bytes.IndexByte(s.buf[s.pos:s.end], 0xFF)
		if i < 0 {
			s.pos = s.end
			if !s.more() {
				return 0, 0, 0, false
			}
			continue
		}
		s.pos += i
		if s.offset() >= limit {
			return 0, 0, 0, false
		}
		s.ensure(16)
		if h, ok := parseHeader(s.buf[s.pos:s.end], &d.si); ok {
			if sm, ok := d.samplePos(&h); ok {
				return s.offset(), sm, h.blockSize, true
			}
		}
		s.pos++
	}
}

// locate finds where to start decoding for the sample target: the offset
// of a frame, from the start of the stream, and its first sample, which is
// not after target and, if the stream allows it, is of the frame that holds it.
func (d *decoder) locate(target int64) (abs, sample int64) {
	lowAbs, lowSample := d.firstFrame, int64(0)
	highAbs := d.endOffset
	// The seek table gives the first bounds.
	for _, p := range d.points {
		a := d.firstFrame + p.offset
		if a >= d.endOffset {
			break
		}
		if p.sample <= target {
			lowAbs, lowSample = a, p.sample
		} else {
			highAbs = a
			break
		}
	}
	if lowAbs != d.firstFrame {
		// Trust the table only if there is a frame where it says.
		if at, sm, _, ok := d.probe(lowAbs, lowAbs+1); !ok || at != lowAbs || sm != lowSample {
			lowAbs, lowSample = d.firstFrame, 0
		}
	}
	// Bisection over the headers: no header with a sample number not after
	// the target starts in (lowAbs, highAbs) when the loop ends.
	for highAbs-lowAbs > 1 {
		mid := lowAbs + (highAbs-lowAbs)/2
		at, sm, n, ok := d.probe(mid, highAbs)
		switch {
		case !ok:
			highAbs = mid
		case sm <= target:
			if sm < lowSample || at <= lowAbs { // the numbers are not in order
				highAbs = mid
				continue
			}
			lowAbs, lowSample = at, sm
			if target < sm+int64(n) {
				return lowAbs, lowSample
			}
		default:
			highAbs = at
		}
	}
	return lowAbs, lowSample
}

// findLength finds the number of samples of a stream whose STREAMINFO does
// not say, from the header of its last frame.
func (d *decoder) findLength() int64 {
	abs, _ := d.locate(math.MaxInt64)
	_, sm, n, ok := d.probe(abs, d.endOffset)
	d.s.reset(d.firstFrame)
	d.seek.Seek(d.base+d.firstFrame, io.SeekStart)
	if !ok {
		return 0
	}
	return sm + int64(n)
}

// ErrNoMD5 is returned by [Verify] for a stream whose STREAMINFO has no MD5
// of the samples (all zeros).
var ErrNoMD5 = errors.New("flac: the stream has no MD5 signature to check")

// Verify decodes the whole of r and checks every frame and, if STREAMINFO has
// one, the MD5 of the samples. The error wraps [pcm.ErrFormat] when the data
// is damaged; it is [ErrNoMD5] when everything checks but there is nothing to
// compare with.
func Verify(r io.Reader) error {
	d, err := newDecoder(r)
	if err != nil {
		return err
	}
	h := md5.New()
	nb := (d.si.bps + 7) / 8
	var out []byte
	var total int64
	for {
		if err := d.nextFrame(); err != nil {
			if err == io.EOF {
				break
			}
			return err
		}
		n := d.blockLen
		total += int64(n)
		out = out[:0]
		for i := 0; i < n; i++ {
			for c := 0; c < d.si.channels; c++ {
				v := d.chans[c][i]
				for k := 0; k < nb; k++ {
					out = append(out, byte(v>>(8*uint(k))))
				}
			}
		}
		h.Write(out)
	}
	if d.bad > 0 {
		return fmt.Errorf("flac: %w: %d frames do not check", pcm.ErrFormat, d.bad)
	}
	if d.si.total > 0 && total != d.si.total {
		return fmt.Errorf("flac: %w: %d samples, STREAMINFO says %d", pcm.ErrFormat, total, d.si.total)
	}
	if d.si.md5 == [16]byte{} {
		return ErrNoMD5
	}
	if !bytes.Equal(h.Sum(nil), d.si.md5[:]) {
		return fmt.Errorf("flac: %w: the MD5 of the samples is not the one in STREAMINFO", pcm.ErrFormat)
	}
	return nil
}
