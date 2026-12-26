// Package head reads the headers of the packets of VP8, VP9 and AV1, and the
// configuration of their tracks: what a system's decoder has to be told (sysdec),
// a browser's (webcodecs) and what a container that does not say it needs (ivf). It
// does not decode, and imports only internal/video/media and the parameters of
// internal/video/nal.
//
// The syntax is that of RFC 6386 (9.1), the VP9 bitstream (6.2, annex B), the AV1
// bitstream (5.5, 5.9.2), and "VP Codec ISO Media File Format Binding" and "AV1 Codec
// ISO Media File Format Binding" (the boxes).
package head

import (
	"bytes"
	"encoding/binary"
	"slices"

	"github.com/kuronosu/tela/internal/video/media"
	"github.com/kuronosu/tela/internal/video/nal"
)

// What nal.Params.Chroma is besides 4:2:0, which is 1: chroma_format_idc has no 4:4:0.
const (
	mono = 0
	c420 = 1
	c422 = 2
	c444 = 3
	C440 = 4
)

// Parse returns the parameters of a track: those of its CodecPrivate, which is the box
// of an MP4 or that of Matroska, or, if it has none, those of most files: the first
// profile in 8 bits, at the level of its size. What the first key frame says goes
// before them (Key).
func Parse(t media.Track) nal.Params {
	p := nal.Params{Width: t.Width, Height: t.Height, BitDepth: 8, Chroma: c420}
	c := t.CodecPrivate
	switch t.Codec {
	case media.VP8:
		p.Matrix = media.MatrixBT601
	case media.VP9:
		p.Level = Level(t, 10)
		if isVPCC(c) {
			p.Profile, p.BitDepth = int(c[4]), depth(c[6]>>4)
			if c[5] != 0 {
				p.Level = int(c[5])
			}
			p.Chroma, p.FullRange = vpChroma(c[6]>>1&7), c[6]&1 == 1
			p.Matrix = matrix(int(c[9]))
			break
		}
		for ; len(c) >= 3 && c[1] == 1; c = c[3:] { // Matroska: an ID, a length and a value
			switch v := int(c[2]); c[0] {
			case 1:
				p.Profile = v
			case 2:
				p.Level = v
			case 3:
				p.BitDepth = depth(c[2])
			case 4:
				p.Chroma = vpChroma(c[2])
			}
		}
	case media.AV1:
		// Four for each major level, from 2.0.
		l := Level(t, 20)
		p.Level = (l/10-2)*4 + l%10
		if len(c) < 4 || c[0] != 0x81 {
			break
		}
		p.Profile, p.Level = int(c[1]>>5), int(c[1]&31)
		p.Tier = int(c[2] >> 7)
		if c[2]&0x40 != 0 {
			p.BitDepth = 10 + int(c[2]>>4&2)
		}
		switch c[2] >> 2 & 7 {
		case 0:
			p.Chroma = c444
		case 2:
			p.Chroma = c422
		case 7:
			p.Chroma = mono
		}
		if s, ok := sequence(Sequence(c[4:])); ok {
			p.Matrix, p.FullRange = s.Matrix, s.FullRange
		}
	}
	return p
}

// isVPCC is whether the CodecPrivate of a VP9 track is a vpcC, of version 1, and not
// that of Matroska.
func isVPCC(c []byte) bool { return len(c) >= 11 && c[0] == 1 && c[1]|c[2]|c[3] == 0 }

// depth is that of a vpcC, or 8 for one that cannot be.
func depth(v byte) int {
	if v == 10 || v == 12 {
		return int(v)
	}
	return 8
}

// vpChroma is the chromaSubsampling of a vpcC.
func vpChroma(v byte) int {
	switch v {
	case 2:
		return c422
	case 3:
		return c444
	case 4:
		return C440
	}
	return c420
}

// Level is ten times the level that VP9 and AV1 give a picture of the size of
// the track, from low on: the limits of the two are about the same. It is
// that of 1080p for a track without a size.
func Level(t media.Track, low int) int {
	n := t.Width * t.Height
	if n <= 0 {
		return 40
	}
	l := 62
	for _, v := range []struct{ size, level int }{
		{36864, 10}, {73728, 11}, {122880, 20}, {245760, 21}, {552960, 30},
		{983040, 31}, {2228224, 40}, {8912896, 50}, {35651584, 60},
	} {
		if n <= v.size {
			l = v.level
			break
		}
	}
	if l >= 40 && l%10 == 0 && t.FrameRate > 31 {
		l++
	}
	return max(l, low)
}

// matrix is the matrix of matrix_coefficients (H.273) as the decoders of Tela take it.
func matrix(code int) media.Matrix {
	switch code {
	case 7:
		return media.MatrixBT601
	case 10:
		return media.MatrixBT2020
	}
	return nal.MatrixOf(code)
}

// Box returns the box that an MP4 has for a track with these parameters: a vpcC, or an
// av1C with the sequence header seq, an OBU of Sequence. The colors of a vpcC that are
// not in p are those of old, or unspecified.
func Box(c media.Codec, p nal.Params, old, seq []byte) []byte {
	if c == media.AV1 {
		flags := byte(p.Tier) << 7
		if p.BitDepth > 8 {
			flags |= 0x40
		}
		if p.BitDepth > 10 {
			flags |= 0x20
		}
		switch p.Chroma {
		case mono:
			flags |= 0x1c
		case c420:
			flags |= 0x0c
		case c422:
			flags |= 0x08
		}
		return append([]byte{0x81, byte(p.Profile<<5 | p.Level), flags, 0}, seq...)
	}
	b := []byte{1, 0, 0, 0, byte(p.Profile), byte(p.Level), byte(p.BitDepth << 4), 2, 2, 2, 0, 0}
	if isVPCC(old) {
		copy(b[7:10], old[7:10])
	}
	switch p.Chroma {
	case c420:
		b[6] |= 1 << 1
	case c422:
		b[6] |= 2 << 1
	case c444:
		b[6] |= 3 << 1
	case C440:
		b[6] |= 4 << 1
	}
	if p.FullRange {
		b[6] |= 1
	}
	return b
}

// IsKey reports whether a frame of codec c, of which data is the start, can
// be decoded alone. It reads the first bits of the frame's header; false when data is
// too short or not that codec.
func IsKey(c media.Codec, data []byte) bool {
	switch c {
	case media.VP8:
		return len(data) >= 3 && data[0]&1 == 0
	case media.VP9:
		h := startVP9(&bits{b: data})
		return h.key && !h.bad
	case media.AV1:
		return av1Key(data)
	}
	return false
}

// Shown reports whether a packet gives a picture. One that does not has a frame that
// others need. It is true for data that it does not understand.
func Shown(c media.Codec, data []byte) bool {
	switch c {
	case media.VP8:
		return len(data) == 0 || data[0]&0x10 != 0
	case media.VP9:
		for _, f := range superframe(data) {
			if h := startVP9(&bits{b: f}); h.bad || h.shown {
				return true
			}
		}
		return false
	case media.AV1:
		shown, reduced, any := false, false, false
		whole := each(data, func(typ int, _, payload []byte) bool {
			switch {
			case len(payload) == 0:
			case typ == obuSequenceHeader:
				reduced = payload[0]&0x08 != 0
			case typ == obuFrameHeader || typ == obuFrame:
				any = true
				// show_existing_frame(1) frame_type(2) show_frame(1)
				shown = shown || reduced || payload[0]&0x90 != 0
			}
			return !shown
		})
		return shown || !whole || !any
	}
	return true
}

// Key returns the parameters of a stream from a key frame on: those of its header, with
// what it does not say as in p. seq is the sequence header that an AV1 stream goes on
// with, an OBU of Sequence. It reports false for a header that is not one.
func Key(c media.Codec, p nal.Params, data, seq []byte) (nal.Params, bool) {
	switch c {
	case media.VP8:
		// The tag of 3 bytes, the start code, and 14 bits for each side.
		if len(data) < 10 || data[0]&1 != 0 || string(data[3:6]) != "\x9d\x01\x2a" {
			return p, false
		}
		p.Profile = int(data[0] >> 1 & 7)
		p.Width = int(binary.LittleEndian.Uint16(data[6:])) & 0x3fff
		p.Height = int(binary.LittleEndian.Uint16(data[8:])) & 0x3fff
		return p, p.Width > 0 && p.Height > 0
	case media.VP9:
		return vp9(p, data)
	case media.AV1:
		q, ok := sequence(seq)
		return q, ok
	}
	return p, false
}

// ---- VP9 ----

// superframe returns the frames of a packet (annex B).
func superframe(data []byte) [][]byte {
	if len(data) == 0 {
		return nil
	}
	last := data[len(data)-1]
	n, size := int(last&7)+1, int(last>>3&3)+1
	index := len(data) - 2 - n*size
	if last&0xe0 != 0xc0 || index < 0 || data[index] != last {
		return [][]byte{data}
	}
	var out [][]byte
	sizes := data[index+1:]
	data = data[:index]
	for range n {
		var s int
		for i := range size {
			s |= int(sizes[i]) << (8 * i)
		}
		sizes = sizes[size:]
		if s < 0 || s > len(data) {
			break
		}
		if s > 0 {
			out = append(out, data[:s])
		}
		data = data[s:]
	}
	return out
}

// Join returns the superframe of the frames of some packets of VP9, in their order, or
// nil if they are more than the 8 that it holds.
func Join(packets ...[]byte) []byte {
	var frames [][]byte
	for _, p := range packets {
		frames = append(frames, superframe(p)...)
	}
	if len(frames) == 0 || len(frames) > 8 {
		return nil
	}
	mark := byte(0xc0 | 3<<3 | len(frames) - 1) // sizes of 4 bytes
	index := []byte{mark}
	for _, f := range frames {
		index = binary.LittleEndian.AppendUint32(index, uint32(len(f)))
	}
	return slices.Concat(slices.Concat(frames...), index, []byte{mark})
}

// vp9Start is the start of an uncompressed header.
type vp9Start struct {
	profile         int
	existing        bool // it shows a frame of before, and that is all
	key, shown, bad bool
}

func startVP9(r *bits) (h vp9Start) {
	if r.u(2) != 2 {
		return vp9Start{bad: true}
	}
	h.profile = r.u(1) | r.u(1)<<1
	if h.profile == 3 {
		r.u(1)
	}
	if h.existing = r.u(1) == 1; h.existing {
		h.shown = true
	} else {
		h.key = r.u(1) == 0
		h.shown = r.u(1) == 1
	}
	h.bad = r.bad
	return h
}

// vp9 reads the uncompressed header of a key frame, up to its size.
func vp9(p nal.Params, data []byte) (nal.Params, bool) {
	r := &bits{b: data}
	h := startVP9(r)
	if h.bad || !h.key {
		return p, false
	}
	r.u(1) // error_resilient_mode
	if r.u(24) != vp9Sync {
		return p, false
	}
	q := vp9Color(r, h.profile)
	q.Level = p.Level
	q.Width, q.Height = r.u(16)+1, r.u(16)+1
	if r.bad {
		return p, false
	}
	return q, true
}

// vp9Sync is the frame_sync_code.
const vp9Sync = 0x498342

// vp9Color reads a color_config.
func vp9Color(r *bits, profile int) nal.Params {
	q := nal.Params{Profile: profile, BitDepth: 8, Chroma: c420}
	if profile >= 2 {
		q.BitDepth = 10 + 2*r.u(1)
	}
	space := r.u(3)
	odd := profile&1 == 1
	if space == 7 { // RGB
		q.FullRange, q.Chroma = true, c444
		if odd {
			r.u(1)
		}
	} else {
		q.FullRange = r.u(1) == 1
		if odd {
			q.Chroma = [4]int{c444, C440, c422, c420}[r.u(2)]
			r.u(1)
		}
	}
	switch space {
	case 1, 3, 4:
		q.Matrix = media.MatrixBT601
	case 2:
		q.Matrix = media.MatrixBT709
	case 5:
		q.Matrix = media.MatrixBT2020
	}
	return q
}

// VP9Sizes follows the size of the pictures of a stream of VP9, which between key frames
// may be that of one that they refer to.
type VP9Sizes struct{ refs [8]size }

type size struct{ w, h int }

// Next reads a packet, and returns the size of the picture that it shows, the last one if
// there are more, or 0 if it shows none or refers to one that did not come.
func (s *VP9Sizes) Next(data []byte) (width, height int) {
	for _, f := range superframe(data) {
		if of, shown := s.frame(f); shown {
			width, height = of.w, of.h
		}
	}
	return width, height
}

func (s *VP9Sizes) frame(data []byte) (of size, shown bool) {
	r := &bits{b: data}
	h := startVP9(r)
	if h.bad {
		return of, false
	}
	if h.existing {
		return s.refs[r.u(3)], true
	}
	refresh, sized := 0xff, false
	if intra := vp9Intra(r, h); h.key || intra {
		r.u(24) // frame_sync_code
		if h.key || h.profile > 0 {
			vp9Color(r, h.profile)
		}
		if intra {
			refresh = r.u(8)
		}
	} else {
		refresh = r.u(8)
		var refs [3]int
		for i := range refs {
			refs[i] = r.u(3)
			r.u(1)
		}
		for i := 0; i < len(refs) && !sized; i++ {
			sized, of = r.u(1) == 1, s.refs[refs[i]]
		}
	}
	if !sized {
		of = size{r.u(16) + 1, r.u(16) + 1}
	}
	if r.bad {
		return size{}, false
	}
	for i := range s.refs {
		if refresh>>i&1 == 1 {
			s.refs[i] = of
		}
	}
	return of, h.shown
}

// vp9Intra reads what follows the start of a header, up to intra_only, which it returns,
// and reset_frame_context.
func vp9Intra(r *bits, h vp9Start) (intra bool) {
	resilient := r.u(1) == 1
	if h.key {
		return false
	}
	intra = !h.shown && r.u(1) == 1
	if !resilient {
		r.u(2)
	}
	return intra
}

// Starts reports whether a decoder can start at a packet that is no key frame: one of
// VP9 with a frame that refers to no other. Those that refer to what was before it give no
// picture.
func Starts(c media.Codec, data []byte) bool {
	if c != media.VP9 {
		return false
	}
	for _, f := range superframe(data) {
		r := &bits{b: f}
		if h := startVP9(r); !h.bad && !h.existing && vp9Intra(r, h) && r.u(24) == vp9Sync {
			return true
		}
	}
	return false
}

// ---- AV1 ----

// The OBU types of AV1 that matter here.
const (
	obuSequenceHeader    = 1
	obuTemporalDelimiter = 2
	obuFrameHeader       = 3
	obuFrame             = 6
)

// each calls f with the type, the whole and the payload of the OBUs of a temporal unit,
// until it returns false. The last one may be cut. It reports false for data that is
// not a row of them.
func each(data []byte, f func(typ int, obu, payload []byte) bool) bool {
	for len(data) > 0 {
		h := data[0]
		if h&0x80 != 0 {
			return false // forbidden bit
		}
		n := 1
		if h&4 != 0 {
			n++ // extension
		}
		if n > len(data) {
			return false
		}
		size := len(data) - n
		if h&2 != 0 {
			v, m := leb128(data[n:])
			if m == 0 {
				return false
			}
			n += m
			// The data was cut (an index reads only the start): what
			// is there is enough for a header.
			size = int(min(v, uint64(len(data)-n)))
		}
		if !f(int(h>>3)&15, data[:n+size], data[n:n+size]) {
			return true
		}
		data = data[n+size:]
	}
	return true
}

// Sequence returns the sequence header OBU of a temporal unit, with its size, or nil if
// it has none.
func Sequence(data []byte) (seq []byte) {
	each(data, func(typ int, obu, payload []byte) bool {
		if typ != obuSequenceHeader {
			return true
		}
		if seq = obu; obu[0]&2 == 0 { // it took the rest
			seq = binary.AppendUvarint([]byte{obu[0] | 2}, uint64(len(payload)))
			if obu[0]&4 != 0 {
				seq = append(append([]byte{seq[0]}, obu[1]), seq[1:]...)
			}
			seq = append(seq, payload...)
		}
		return false
	})
	return seq
}

// Undelimited returns a temporal unit without the delimiter that it may begin with,
// which the packets of MP4 and Matroska do not have.
func Undelimited(data []byte) []byte {
	if bytes.HasPrefix(data, []byte{obuTemporalDelimiter<<3 | 2, 0}) {
		return data[2:]
	}
	return data
}

// av1Key walks the OBUs of a temporal unit to its first frame header and
// reads whether it is a shown key frame. It needs the sequence header's
// reduced_still_picture_header, so a frame whose temporal unit has none is
// taken for a key frame only if it says KEY_FRAME with the full header.
func av1Key(data []byte) (key bool) {
	reduced := false
	each(data, func(typ int, _, payload []byte) bool {
		switch typ {
		case obuSequenceHeader:
			// seq_profile(3) still_picture(1) reduced_still_picture_header(1)
			if len(payload) > 0 {
				reduced = payload[0]&0x08 != 0
			}
		case obuFrameHeader, obuFrame:
			// A still picture is always a key frame. Else show_existing_frame(1)
			// frame_type(2) show_frame(1).
			key = reduced || len(payload) > 0 && payload[0]&0xf0 == 0x10
			return false
		}
		return true
	})
	return key
}

func leb128(b []byte) (uint64, int) {
	var v uint64
	for i := 0; i < 8 && i < len(b); i++ {
		v |= uint64(b[i]&0x7f) << (7 * i)
		if b[i]&0x80 == 0 {
			return v, i + 1
		}
	}
	return 0, 0
}

// sequence reads a sequence_header_obu.
func sequence(obu []byte) (p nal.Params, ok bool) {
	r := &bits{}
	each(obu, func(typ int, _, payload []byte) bool {
		if typ == obuSequenceHeader {
			r.b = payload
		}
		return false
	})
	p.Profile = r.u(3)
	r.u(1)
	reduced := r.u(1) == 1
	if reduced {
		p.Level = r.u(5)
	} else {
		delay := 0 // how many bits a delay takes, if there are
		if r.u(1) == 1 {
			r.skip(64)
			if r.u(1) == 1 {
				r.uvlc()
			}
			if r.u(1) == 1 {
				delay = r.u(5) + 1
				r.skip(32 + 5 + 5)
			}
		}
		display := r.u(1) == 1
		for i := range r.u(5) + 1 {
			r.skip(12)
			level, tier := r.u(5), 0
			if level > 7 {
				tier = r.u(1)
			}
			if i == 0 {
				p.Level, p.Tier = level, tier
			}
			if delay > 0 && r.u(1) == 1 {
				r.skip(2*delay + 1)
			}
			if display && r.u(1) == 1 {
				r.skip(4)
			}
		}
	}
	w, h := r.u(4)+1, r.u(4)+1
	p.Width, p.Height = r.u(w)+1, r.u(h)+1
	if !reduced && r.u(1) == 1 { // frame ids
		r.skip(4 + 3)
	}
	r.skip(3)
	if !reduced {
		r.skip(4)
		order := r.u(1) == 1
		if order {
			r.skip(2)
		}
		// The tools for screen content, 2 for "each frame says".
		screen := 2
		if r.u(1) == 0 {
			screen = r.u(1)
		}
		if screen > 0 && r.u(1) == 0 {
			r.skip(1)
		}
		if order {
			r.skip(3)
		}
	}
	r.skip(3)
	p.BitDepth = 8
	if r.u(1) == 1 {
		p.BitDepth = 10
		if p.Profile == 2 {
			p.BitDepth += 2 * r.u(1)
		}
	}
	gray := p.Profile != 1 && r.u(1) == 1
	primaries, transfer, coefficients := 2, 2, 2
	if r.u(1) == 1 {
		primaries, transfer, coefficients = r.u(8), r.u(8), r.u(8)
	}
	p.Matrix = matrix(coefficients)
	p.Chroma = c420
	switch {
	case gray:
		p.FullRange, p.Chroma = r.u(1) == 1, mono
	case primaries == 1 && transfer == 13 && coefficients == 0: // sRGB
		p.FullRange, p.Chroma = true, c444
	default:
		p.FullRange = r.u(1) == 1
		switch {
		case p.Profile == 1:
			p.Chroma = c444
		case p.Profile == 2 && p.BitDepth < 12:
			p.Chroma = c422
		case p.Profile == 2 && r.u(1) == 0:
			p.Chroma = c444
		case p.Profile == 2 && r.u(1) == 0:
			p.Chroma = c422
		}
	}
	return p, !r.bad && p.Profile <= 2
}

// bits reads a header. Past its end it gives zeros, and is bad.
type bits struct {
	b   []byte
	pos int
	bad bool
}

func (r *bits) u(n int) (v int) {
	for range n {
		bit := 0
		if r.pos>>3 < len(r.b) {
			bit = int(r.b[r.pos>>3]>>(7-r.pos&7)) & 1
		} else {
			r.bad = true
		}
		v = v<<1 | bit
		r.pos++
	}
	return v
}

func (r *bits) skip(n int) {
	if r.pos += n; r.pos > 8*len(r.b) {
		r.bad = true
	}
}

// uvlc skips a number of a variable length.
func (r *bits) uvlc() {
	n := 0
	for r.u(1) == 0 && !r.bad {
		n++
	}
	if n < 32 {
		r.skip(n)
	}
}
