package wav

import (
	"encoding/binary"
	"fmt"
	"io"
	"math"

	"github.com/kuronosu/tela/internal/audio/pcm"
)

// default channel masks per number of channels (the usual speaker layouts).
var defaultMask = [...]uint32{0, 0x4, 0x3, 0x7, 0x33, 0x37, 0x3F, 0x70F, 0x63F}

// Layout of a file that can be fixed afterwards: RIFF, a JUNK chunk that
// becomes ds64 if the file grows past 4 GB, fmt, data.
const (
	riffSizePos = 4
	junkPos     = 12
	junkSize    = 28
	fmtPos      = junkPos + 8 + junkSize
)

type encoder struct {
	w       io.Writer
	seek    io.Seeker
	f       pcm.Format
	bits    int
	float   bool
	bps     int // bytes per sample
	hdrLen  int // length of the header, up to the first sample
	dataLen int64
	buf     []byte
	closed  bool
	err     error
}

// NewEncoder writes the header of a WAV file to w and returns an encoder of
// samples of format f, stored in bits bits: 16 and 24 are integer PCM, 32 is
// IEEE float (which does not clip). More than two channels are written as
// WAVE_FORMAT_EXTENSIBLE with the usual speaker layout.
//
// When w is an io.Seeker, Close fixes the sizes of the header, and turns the
// file into an RF64 one if it holds more than 4 GB. Otherwise the sizes are
// written as 0xFFFFFFFF, which readers of streams take as "until the end".
func NewEncoder(w io.Writer, f pcm.Format, bits int) (pcm.Encoder, error) {
	if err := f.Check(); err != nil {
		return nil, fmt.Errorf("wav: %w", err)
	}
	if bits != 16 && bits != 24 && bits != 32 {
		return nil, fmt.Errorf("wav: the encoder writes 16 or 24 bit integers and 32 bit floats, not %d bits", bits)
	}
	e := &encoder{w: w, f: f, bits: bits, float: bits == 32, bps: bits / 8}
	if s, ok := w.(io.Seeker); ok {
		e.seek = s
	}
	e.buf = make([]byte, 4096*e.bps)

	h := make([]byte, 0, 96)
	le := binary.LittleEndian
	h = append(h, "RIFF"...)
	h = le.AppendUint32(h, 0xFFFFFFFF)
	h = append(h, "WAVE"...)
	if e.seek != nil {
		h = append(h, "JUNK"...)
		h = le.AppendUint32(h, junkSize)
		h = append(h, make([]byte, junkSize)...)
	}
	h = append(h, "fmt "...)
	tag := uint16(tagPCM)
	if e.float {
		tag = tagFloat
	}
	blockAlign := f.Channels * e.bps
	if f.Channels <= 2 {
		h = le.AppendUint32(h, 16)
		h = le.AppendUint16(h, tag)
	} else {
		h = le.AppendUint32(h, 40)
		h = le.AppendUint16(h, tagExtensible)
	}
	h = le.AppendUint16(h, uint16(f.Channels))
	h = le.AppendUint32(h, uint32(f.Rate))
	h = le.AppendUint32(h, uint32(f.Rate*blockAlign))
	h = le.AppendUint16(h, uint16(blockAlign))
	h = le.AppendUint16(h, uint16(bits))
	if f.Channels > 2 {
		h = le.AppendUint16(h, 22)
		h = le.AppendUint16(h, uint16(bits))
		h = le.AppendUint32(h, defaultMask[f.Channels])
		h = le.AppendUint16(h, tag)
		h = append(h, subFormatSuffix[:]...)
	}
	h = append(h, "data"...)
	h = le.AppendUint32(h, 0xFFFFFFFF)
	e.hdrLen = len(h)
	if _, err := w.Write(h); err != nil {
		return nil, err
	}
	return e, nil
}

// quantize rounds x, scaled, to an integer and clips it to lo..hi.
func quantize(x, scale float32, lo, hi int32) int32 {
	v := x * scale
	if v != v {
		return 0
	}
	if v >= float32(hi) {
		return hi
	}
	if v <= float32(lo) {
		return lo
	}
	return int32(math.Round(float64(v)))
}

func (e *encoder) Write(samples []float32) error {
	if e.err != nil {
		return e.err
	}
	if e.closed {
		return fmt.Errorf("wav: write to a closed encoder")
	}
	if len(samples)%e.f.Channels != 0 {
		return fmt.Errorf("wav: %d samples are not a whole number of frames of %d channels", len(samples), e.f.Channels)
	}
	per := len(e.buf) / e.bps
	for len(samples) > 0 {
		m := min(per, len(samples))
		b := e.buf[:m*e.bps]
		switch e.bits {
		case 16:
			for i, x := range samples[:m] {
				binary.LittleEndian.PutUint16(b[i*2:], uint16(int16(quantize(x, 32768, -32768, 32767))))
			}
		case 24:
			for i, x := range samples[:m] {
				v := uint32(quantize(x, 8388608, -8388608, 8388607))
				b[i*3], b[i*3+1], b[i*3+2] = byte(v), byte(v>>8), byte(v>>16)
			}
		default:
			for i, x := range samples[:m] {
				binary.LittleEndian.PutUint32(b[i*4:], math.Float32bits(x))
			}
		}
		if _, err := e.w.Write(b); err != nil {
			e.err = err
			return err
		}
		e.dataLen += int64(len(b))
		samples = samples[m:]
	}
	return nil
}

func (e *encoder) Close() error {
	if e.closed {
		return e.err
	}
	e.closed = true
	if e.err != nil {
		return e.err
	}
	if e.dataLen&1 != 0 {
		if _, err := e.w.Write([]byte{0}); err != nil {
			e.err = err
			return err
		}
	}
	if e.seek == nil {
		return nil
	}
	le := binary.LittleEndian
	total := int64(e.hdrLen) - 8 + e.dataLen + e.dataLen&1 // the RIFF size: all after the first 8 bytes
	dataSizePos := int64(e.hdrLen - 4)
	patch := func(pos int64, b []byte) error {
		if _, err := e.seek.Seek(pos, io.SeekStart); err != nil {
			return err
		}
		_, err := e.w.Write(b)
		return err
	}
	var err error
	if e.dataLen < 0xFFFFFFFF && total < 0xFFFFFFFF {
		if err = patch(riffSizePos, le.AppendUint32(nil, uint32(total))); err == nil {
			err = patch(dataSizePos, le.AppendUint32(nil, uint32(e.dataLen)))
		}
	} else {
		// RF64: RIFF becomes RF64, JUNK becomes ds64 and the 32-bit sizes
		// are the marker 0xFFFFFFFF.
		b := append([]byte("RF64"), le.AppendUint32(nil, 0xFFFFFFFF)...)
		if err = patch(0, b); err == nil {
			ds := append([]byte("ds64"), le.AppendUint32(nil, junkSize)...)
			ds = le.AppendUint64(ds, uint64(total))
			ds = le.AppendUint64(ds, uint64(e.dataLen))
			ds = le.AppendUint64(ds, uint64(e.dataLen/int64(e.f.Channels*e.bps)))
			ds = le.AppendUint32(ds, 0)
			err = patch(junkPos, ds)
		}
	}
	if err == nil {
		_, err = e.seek.Seek(0, io.SeekEnd)
	}
	if err != nil {
		e.err = err
	}
	return err
}
