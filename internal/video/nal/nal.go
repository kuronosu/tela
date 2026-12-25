// Package nal reads what a system's decoder has to be told of an H.264 or
// H.265 track (sysdec): the parameter sets of its
// configuration box, and of the sequence parameter set the size, the depth, the
// colors and how many frames wait for others to be shown in order. It does not
// decode, and imports only internal/video/media.
//
// The syntax is that of ITU-T H.264 (7.3.2.1.1, annex E), H.265 (7.3.2.2,
// annex E) and ISO/IEC 14496-15 (the boxes).
package nal

import (
	"bytes"
	"encoding/binary"
	"fmt"

	"github.com/kuronosu/tela/internal/video/media"
)

// Params are the parameters of a track.
type Params struct {
	// Sets are its parameter sets, NAL units without their length: SPS and
	// PPS, after the VPS of H.265.
	Sets [][]byte
	// LengthSize is how many bytes the length of each NAL unit takes in the
	// packets.
	LengthSize int
	// Width and Height are those of the picture, cropped, and Left and Top how
	// far it is from the corner of the coded one.
	Width, Height int
	Left, Top     int
	BitDepth      int
	// Chroma is chroma_format_idc: 1 is 4:2:0.
	Chroma int
	// Reorder is the most frames that come before another one in the file and
	// are shown after it.
	Reorder   int
	FullRange bool
	// Interlaced is whether an H.264 stream may have fields.
	Interlaced bool
	Matrix     media.Matrix
	cut        [2]int // the bits of the crop in the payload of its SPS, from its flag on
	// Profile, Level and Tier are those of VP8, VP9 and AV1 (package head), as a vpcC or
	// an av1C has them. H.264 and H.265 have theirs in the Sets.
	Profile, Level, Tier int
}

// Parse reads the CodecPrivate of an H.264 or H.265 track, an avcC or hvcC box. A
// box without parameter sets, which are in the packets then (avc3, hev1), gives
// what the track says; Update gives the rest.
func Parse(t media.Track) (Params, error) {
	p := Params{Width: t.Width, Height: t.Height, BitDepth: 8, Chroma: 1}
	var sps []byte
	b := t.CodecPrivate
	bad := fmt.Errorf("%w: the parameters of the %v track", media.ErrFormat, t.Codec)
	take := func(n int) ([]byte, bool) {
		if len(b) < n {
			return nil, false
		}
		v := b[:n]
		b = b[n:]
		return v, true
	}
	// set takes a parameter set after its length, if it is one: x265 writes a
	// message about itself among them.
	set := func(keep bool) bool {
		n, ok := take(2)
		if !ok {
			return false
		}
		s, ok := take(int(binary.BigEndian.Uint16(n)))
		if ok && keep && len(s) > 0 {
			p.Sets = append(p.Sets, s)
		}
		return ok
	}
	switch t.Codec {
	case media.H264:
		head, ok := take(6)
		if !ok || head[0] != 1 {
			return p, bad
		}
		p.LengthSize = int(head[4]&3) + 1
		for range head[5] & 31 {
			if !set(true) {
				return p, bad
			}
		}
		if len(p.Sets) > 0 {
			sps = p.Sets[0]
		}
		n, ok := take(1)
		if !ok {
			return p, bad
		}
		for range n[0] {
			if !set(true) {
				return p, bad
			}
		}
		if len(sps) > 0 && !p.h264(sps) {
			return p, bad
		}
	case media.HEVC:
		head, ok := take(23)
		if !ok {
			return p, bad
		}
		p.LengthSize = int(head[21]&3) + 1
		for range head[22] {
			h, ok := take(3)
			if !ok {
				return p, bad
			}
			for range binary.BigEndian.Uint16(h[1:]) {
				kind := h[0] & 63
				if !set(kind >= 32 && kind <= 34) {
					return p, bad
				}
				if s := p.Sets; len(s) > 0 && kind == 33 && sps == nil {
					sps = s[len(s)-1]
				}
			}
		}
		if len(sps) > 0 && !p.h265(sps) {
			return p, bad
		}
	default:
		return p, media.ErrUnsupported
	}
	return p, nil
}

// AnnexB appends the NAL units of a packet to dst, each after a start code
// instead of its length. It reports false for lengths that do not add up.
func AnnexB(dst, data []byte, lengthSize int) ([]byte, bool) {
	ok := Each(data, lengthSize, func(unit []byte) bool {
		dst = append(append(dst, 0, 0, 0, 1), unit...)
		return true
	})
	return dst, ok
}

// MatrixOf is the matrix of H.273's matrix_coefficients.
func MatrixOf(code int) media.Matrix {
	switch code {
	case 1:
		return media.MatrixBT709
	case 5, 6:
		return media.MatrixBT601
	case 9:
		return media.MatrixBT2020
	}
	return media.MatrixUnspecified
}

// bits reads the payload of a NAL unit.
type bits struct {
	b   []byte
	pos int
	bad bool // it read past the end, or a code that cannot be
}

// payload drops the emulation prevention bytes of a NAL unit after its header.
func payload(nal []byte, header int) *bits {
	out := make([]byte, 0, len(nal))
	zeros := 0
	for _, c := range nal[min(header, len(nal)):] {
		if zeros >= 2 && c == 3 {
			zeros = 0
			continue
		}
		if c == 0 {
			zeros++
		} else {
			zeros = 0
		}
		out = append(out, c)
	}
	return &bits{b: out}
}

func (r *bits) u(n int) (v int) {
	for range n {
		if r.pos>>3 >= len(r.b) {
			r.bad = true
			return 0
		}
		v = v<<1 | int(r.b[r.pos>>3]>>(7-r.pos&7))&1
		r.pos++
	}
	return v
}

func (r *bits) flag() bool { return r.u(1) == 1 }

func (r *bits) skip(n int) {
	if r.pos += n; r.pos > 8*len(r.b) {
		r.bad = true
	}
}

// most is what ue gives for more: only numbers that are skipped are, and an int of 32
// bits holds what is made of it.
const most = 1 << 27

// ue reads an Exp-Golomb code; se, a signed one, is as long and only skipped.
func (r *bits) ue() int {
	n := 0
	for !r.flag() {
		if n++; n > 31 || r.bad {
			r.bad = true
			return 0
		}
	}
	if n >= 27 {
		r.skip(n)
		return most
	}
	return 1<<n - 1 + r.u(n)
}

// signed is the value of a code of ue as se(v).
func signed(v int) int {
	if v&1 == 1 {
		return (v + 1) / 2
	}
	return -v / 2
}

// maxSize is more than any picture has, on a side.
const maxSize = 1 << 17

// h264 reads a seq_parameter_set_rbsp.
func (p *Params) h264(sps []byte) bool {
	r := payload(sps, 1)
	profile, constraints, level := r.u(8), r.u(8), r.u(8)
	r.ue()
	switch profile {
	case 100, 110, 122, 244, 44, 83, 86, 118, 128, 138, 139, 134, 135:
		p.Chroma = r.ue()
		if p.Chroma == 3 {
			r.skip(1)
		}
		p.BitDepth = 8 + max(r.ue(), r.ue())
		r.skip(1)
		if r.flag() { // the scaling matrices
			lists := 8
			if p.Chroma == 3 {
				lists = 12
			}
			for i := range lists {
				if !r.flag() {
					continue
				}
				size, last, next := 16, 8, 8
				if i >= 6 {
					size = 64
				}
				for j := 0; j < size && !r.bad; j++ {
					if next != 0 {
						next = (last + signed(r.ue()) + 256) & 255
					}
					if next != 0 {
						last = next
					}
				}
			}
		}
	}
	r.ue()
	order := r.ue()
	switch order {
	case 0:
		r.ue()
	case 1:
		r.skip(1)
		r.ue()
		r.ue()
		for n := r.ue(); n > 0 && !r.bad; n-- {
			r.ue()
		}
	}
	refs := r.ue()
	r.skip(1)
	w, h := r.ue()+1, r.ue()+1
	if w > maxSize/16 || h > maxSize/16 {
		return false
	}
	frames := r.flag()
	p.Interlaced = !frames
	if !frames {
		h *= 2
		r.skip(1)
	}
	mbs := w * h
	r.skip(1)
	p.Width, p.Height = 16*w, 16*h
	p.cut[0] = r.pos
	if r.flag() {
		x, y := 1, 1
		if p.Chroma == 1 || p.Chroma == 2 {
			x = 2
		}
		if p.Chroma == 1 {
			y = 2
		}
		if !frames {
			y *= 2
		}
		p.crop(r, x, y)
	}
	if r.bad || p.Width <= 0 || p.Height <= 0 || p.Chroma > 3 {
		return false
	}
	// Without max_num_reorder_frames: none for a stream whose order is that of
	// the file, or of key frames only, and else what the level holds (E.2.1).
	p.Reorder = max(dpb(level, profile, constraints)/mbs, refs)
	p.Reorder = min(p.Reorder, 16)
	if order == 2 || constraints&0x10 != 0 && (profile >= 86 || profile == 44) {
		p.Reorder = 0
	}
	if !r.flag() {
		return !r.bad
	}
	p.colors(r)
	if r.flag() { // the timing
		r.skip(65)
	}
	hrd := false
	for range 2 {
		if !r.flag() {
			continue
		}
		hrd = true
		n := r.ue() + 1
		r.skip(8)
		for ; n > 0 && !r.bad; n-- {
			r.ue()
			r.ue()
			r.skip(1)
		}
		r.skip(20)
	}
	if hrd {
		r.skip(1)
	}
	r.skip(1)
	if r.flag() {
		r.skip(1)
		for range 4 {
			r.ue()
		}
		if n := r.ue(); !r.bad {
			p.Reorder = min(n, 16)
		}
	}
	return true
}

// crop reads the four sides that are cut, in units of x columns and y rows.
func (p *Params) crop(r *bits, x, y int) {
	left, right, top, bottom := x*r.ue(), x*r.ue(), y*r.ue(), y*r.ue()
	p.Left, p.Top = left, top
	p.Width -= left + right
	p.Height -= top + bottom
	p.cut[1] = r.pos
}

// dpb is MaxDpbMbs (H.264, table A-1).
func dpb(level, profile, constraints int) int {
	if level == 11 && profile < 86 && constraints&0x10 != 0 {
		level = 10 // 1b
	}
	for _, l := range [...][2]int{{10, 396}, {11, 900}, {20, 2376}, {21, 4752}, {30, 8100}, {31, 18000},
		{32, 20480}, {41, 32768}, {42, 34816}, {50, 110400}, {52, 184320}} {
		if level <= l[0] {
			return l[1]
		}
	}
	return 696320
}

// colors reads the start of vui_parameters, which H.264 and H.265 share, up to
// the place of the chroma samples.
func (p *Params) colors(r *bits) {
	if r.flag() && r.u(8) == 255 {
		r.skip(32)
	}
	if r.flag() {
		r.skip(1)
	}
	if r.flag() {
		r.skip(3)
		full, matrix := r.flag(), 2
		if r.flag() {
			r.skip(16)
			matrix = r.u(8)
		}
		if !r.bad {
			p.FullRange, p.Matrix = full, MatrixOf(matrix)
		}
	}
	if r.flag() {
		r.ue()
		r.ue()
	}
}

// h265 reads a seq_parameter_set_rbsp.
func (p *Params) h265(sps []byte) bool {
	r := payload(sps, 2)
	r.skip(4)
	layers := r.u(3)
	r.skip(1)
	r.skip(96) // the profile and the level
	var has [8][2]bool
	for i := range layers {
		has[i] = [2]bool{r.flag(), r.flag()}
	}
	if layers > 0 {
		r.skip(2 * (8 - layers))
	}
	for _, l := range has {
		if l[0] {
			r.skip(88)
		}
		if l[1] {
			r.skip(8)
		}
	}
	r.ue()
	p.Chroma = r.ue()
	if p.Chroma == 3 {
		r.skip(1)
	}
	p.Width, p.Height = r.ue(), r.ue()
	if p.Width > maxSize || p.Height > maxSize {
		return false
	}
	p.cut[0] = r.pos
	if r.flag() {
		x, y := 1, 1
		if p.Chroma == 1 || p.Chroma == 2 {
			x = 2
		}
		if p.Chroma == 1 {
			y = 2
		}
		p.crop(r, x, y)
	}
	p.BitDepth = 8 + max(r.ue(), r.ue())
	poc := r.ue() + 4
	n := 1
	if r.flag() {
		n = layers + 1
	}
	for range n { // the last one is that of all the layers
		r.ue()
		p.Reorder = min(r.ue(), 16)
		r.ue()
	}
	if r.bad || p.Width <= 0 || p.Height <= 0 || p.Chroma > 3 {
		return false
	}
	p.h265Colors(r, poc)
	return true
}

// h265Colors goes on to the colors, which are after all the rest. Without them
// a track plays, as one that does not say them.
func (p *Params) h265Colors(r *bits, poc int) {
	for range 6 {
		r.ue()
	}
	lists := r.flag()
	if lists {
		lists = r.flag() // those of the stream, or the default ones
	}
	if lists {
		for size := range 4 {
			for m := 0; m < 6; m++ {
				if size == 3 && m%3 != 0 {
					continue
				}
				if !r.flag() {
					r.ue()
					continue
				}
				if size > 1 {
					r.ue()
				}
				for range min(64, 1<<(4+2*size)) {
					r.ue()
				}
			}
		}
	}
	r.skip(2)
	if r.flag() {
		r.skip(8)
		r.ue()
		r.ue()
		r.skip(1)
	}
	sets := r.ue()
	if sets > 64 {
		return
	}
	pics := 0 // of the set before
	for i := range sets {
		if i > 0 && r.flag() {
			r.skip(1)
			r.ue()
			n := 0
			for range pics + 1 {
				used := r.flag()
				if !used {
					used = r.flag() // by another picture
				}
				if used {
					n++
				}
			}
			pics = n
			continue
		}
		pics = r.ue() + r.ue()
		if pics > 32 {
			return
		}
		for range pics {
			r.ue()
			r.skip(1)
		}
	}
	if r.flag() {
		for n := r.ue(); n > 0 && !r.bad; n-- {
			r.skip(poc + 1)
		}
	}
	r.skip(2)
	if r.flag() && !r.bad {
		p.colors(r)
	}
}

// Update returns the parameters from a packet on: those of the sequence parameter
// set in it, which a stream whose size changes has, or p if there is none. The
// Sets are the same: a decoder reads the new ones in the packet.
func (p Params) Update(c media.Codec, data []byte) Params {
	Each(data, p.LengthSize, func(unit []byte) bool {
		if q, _, ok := parse(c, unit); ok {
			q.Sets, q.LengthSize = p.Sets, p.LengthSize
			p = q
		}
		return true
	})
	return p
}

// Whole returns the stream of the parameters with sequence parameter sets that cut nothing,
// and its box with them, if they cut something at the left or the top: the decoders of
// Windows and macOS take the size of what is left, but show it from the corner.
func (p Params) Whole(c media.Codec, box []byte) (Params, []byte) {
	if p.Left == 0 && p.Top == 0 {
		return p, box
	}
	size := func(b []byte) []byte { return append([]byte{byte(len(b) >> 8), byte(len(b))}, b...) }
	sets := p.Sets
	p.Sets = nil
	for _, s := range sets {
		if all := whole(c, s); all != nil {
			box = bytes.Replace(box, size(s), size(all), 1)
			q, _, _ := parse(c, all)
			p.Width, p.Height, p.Left, p.Top = q.Width, q.Height, 0, 0
			s = all
		}
		p.Sets = append(p.Sets, s)
	}
	return p, box
}

// Whole returns a packet as Params.Whole does the parameters: itself if there is nothing
// to change.
func Whole(c media.Codec, data []byte, lengthSize int) []byte {
	changed := false
	var out []byte
	ok := Each(data, lengthSize, func(unit []byte) bool {
		if all := whole(c, unit); all != nil {
			unit, changed = all, true
		}
		for i := lengthSize - 1; i >= 0; i-- {
			out = append(out, byte(len(unit)>>(8*i)))
		}
		out = append(out, unit...)
		return true
	})
	if !ok || !changed {
		return data
	}
	return out
}

// parse reads a unit, if it is a sequence parameter set, whose header is of so many bytes.
func parse(c media.Codec, unit []byte) (p Params, header int, ok bool) {
	p = Params{BitDepth: 8, Chroma: 1}
	if c == media.HEVC {
		ok = unit[0]>>1&63 == 33 && p.h265(unit)
		return p, 2, ok
	}
	ok = unit[0]&31 == 7 && p.h264(unit)
	return p, 1, ok
}

// whole returns a sequence parameter set that cuts something at the left or the top without
// its crop, nil for any other unit.
func whole(c media.Codec, unit []byte) []byte {
	p, header, ok := parse(c, unit)
	if !ok || p.Left == 0 && p.Top == 0 {
		return nil
	}
	r := payload(unit, header)
	last := 8*len(r.b) - 1 // the bit that ends it
	for last > p.cut[1] && r.b[last>>3]>>(7-last&7)&1 == 0 {
		last--
	}
	out := make([]byte, 0, len(r.b))
	n := 0
	put := func(bit int) {
		if n&7 == 0 {
			out = append(out, 0)
		}
		out[n>>3] |= byte(bit << (7 - n&7))
		n++
	}
	for r.pos < p.cut[0] {
		put(r.u(1))
	}
	put(0)
	for r.pos = p.cut[1]; r.pos <= last; {
		put(r.u(1))
	}
	all := bytes.Clone(unit[:header])
	zeros := 0
	for _, b := range out {
		if zeros == 2 && b <= 3 {
			all = append(all, 3)
			zeros = 0
		}
		all = append(all, b)
		if zeros++; b != 0 {
			zeros = 0
		}
	}
	return all
}

// Each calls f with the NAL units of a packet that are not empty, until it returns
// false. It reports false for lengths that do not add up.
func Each(data []byte, lengthSize int, f func(unit []byte) bool) bool {
	for len(data) > 0 {
		if len(data) < lengthSize {
			return false
		}
		var size uint32 // which an int of 32 bits does not hold
		for _, c := range data[:lengthSize] {
			size = size<<8 | uint32(c)
		}
		data = data[lengthSize:]
		if uint64(size) > uint64(len(data)) {
			return false
		}
		n := int(size)
		if n > 0 && !f(data[:n]) {
			return true
		}
		data = data[n:]
	}
	return true
}

// Skipped reports whether an H.265 packet is of a picture that a decoder that
// started at the key frame before it cannot decode, for it refers to those
// before that one (RASL). They are shown before the key frame.
func Skipped(data []byte, lengthSize int) (skipped bool) {
	Each(data, lengthSize, func(unit []byte) bool {
		kind := unit[0] >> 1 & 63
		skipped = kind == 8 || kind == 9
		return kind >= 32
	})
	return skipped
}

// Closed reports whether an H.264 packet is of an IDR picture: neither it nor what comes
// after needs what is before.
func Closed(data []byte, lengthSize int) (closed bool) {
	Each(data, lengthSize, func(unit []byte) bool {
		closed = unit[0]&31 == 5
		return !closed
	})
	return closed
}
