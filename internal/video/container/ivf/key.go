package ivf

import "github.com/kuronosu/tela/internal/video/media"

// IsKey reports whether a frame of codec c, of which data is the start, can
// be decoded alone. It reads the first bits of the frame's header (RFC 6386
// 9.1 for VP8, the VP9 bitstream's uncompressed header, the AV1 frame
// header of the first frame of a temporal unit); false when data is too
// short or not that codec.
func IsKey(c media.Codec, data []byte) bool {
	switch c {
	case media.VP8:
		return len(data) >= 3 && data[0]&1 == 0
	case media.VP9:
		return vp9Key(data)
	case media.AV1:
		return av1Key(data)
	}
	return false
}

type bitReader struct {
	b   []byte
	pos int // in bits
}

func (r *bitReader) bit() (int, bool) {
	if r.pos >= 8*len(r.b) {
		return 0, false
	}
	v := int(r.b[r.pos/8]>>(7-r.pos%8)) & 1
	r.pos++
	return v, true
}

func (r *bitReader) bits(n int) (int, bool) {
	v := 0
	for range n {
		b, ok := r.bit()
		if !ok {
			return 0, false
		}
		v = v<<1 | b
	}
	return v, true
}

// vp9Key reads frame_marker, profile, show_existing_frame and frame_type.
// In a superframe the first frame comes first, and decides.
func vp9Key(data []byte) bool {
	r := bitReader{b: data}
	if m, ok := r.bits(2); !ok || m != 2 {
		return false
	}
	lo, _ := r.bit()
	hi, ok := r.bit()
	if !ok {
		return false
	}
	if hi<<1|lo == 3 {
		if _, ok := r.bit(); !ok { // reserved_zero
			return false
		}
	}
	if show, ok := r.bit(); !ok || show == 1 {
		return false
	}
	ft, ok := r.bit()
	return ok && ft == 0
}

// The OBU types of AV1 that matter here.
const (
	obuSequenceHeader = 1
	obuFrameHeader    = 3
	obuFrame          = 6
)

// av1Key walks the OBUs of a temporal unit to its first frame header and
// reads whether it is a shown key frame. It needs the sequence header's
// reduced_still_picture_header, so a frame whose temporal unit has none is
// taken for a key frame only if it says KEY_FRAME with the full header.
func av1Key(data []byte) bool {
	reduced := false
	for len(data) > 0 {
		h := data[0]
		if h&0x80 != 0 {
			return false // forbidden bit
		}
		typ := int(h>>3) & 15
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
			if v > uint64(len(data)-n) {
				// The data was cut (the index reads only the start): what
				// is there is enough for a header.
				v = uint64(len(data) - n)
			}
			size = int(v)
		}
		payload := data[n : n+size]
		switch typ {
		case obuSequenceHeader:
			// seq_profile(3) still_picture(1) reduced_still_picture_header(1)
			if len(payload) > 0 {
				reduced = payload[0]&0x08 != 0
			}
		case obuFrameHeader, obuFrame:
			if reduced {
				return true // a still picture is always a key frame
			}
			r := bitReader{b: payload}
			if show, ok := r.bit(); !ok || show == 1 {
				return false // show_existing_frame
			}
			ft, ok := r.bits(2)
			if !ok || ft != 0 {
				return false
			}
			shown, ok := r.bit()
			return ok && shown == 1
		}
		data = data[n+size:]
	}
	return false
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
