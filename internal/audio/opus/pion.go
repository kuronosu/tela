package opus

import (
	"github.com/pion/opus"
)

// maxConcealed is how long what is missing is made up from what came
// before, 100 ms. It fades out in that time; after it there is silence.
const maxConcealed = rate / 10

// decoder is pion's decoder of a stream of one or two channels, which here
// cannot fail.
type decoder struct {
	dec       opus.Decoder
	channels  int
	concealed int // frames, since the last packet decoded
	panics    int
	buf       [2 * 960]int16
}

func newDecoder(channels int) *decoder {
	d := &decoder{channels: channels}
	d.dec, _ = opus.NewDecoderWithOutput(rate, channels) // fails for other arguments
	return d
}

func (d *decoder) reset() {
	_ = d.dec.Init(rate, d.channels)
	d.concealed = 0
}

// decode decodes a packet into dst, which has room for its duration
// exactly, and conceals it if it is damaged or nil.
func (d *decoder) decode(dst []float32, packet []byte) {
	frames := len(dst) / d.channels
	if duration(packet) == frames && d.try(func() bool {
		n, err := d.dec.DecodeToFloat32(packet, dst)
		return err == nil && n == frames
	}) {
		d.concealed = 0
		return
	}
	for frames > 0 {
		n := 0
		if d.concealed < maxConcealed {
			// The decoder takes 20 ms always, and less in some states.
			for _, size := range [...]int{960, 480, 240, 120} {
				if size <= frames && d.try(func() bool { return d.dec.DecodePLC(d.buf[:size*d.channels]) == nil }) {
					n = size
					break
				}
			}
		}
		if n == 0 {
			clear(dst)
			return
		}
		for i, s := range d.buf[:n*d.channels] {
			dst[i] = float32(s) / 32768
		}
		dst = dst[n*d.channels:]
		frames -= n
		d.concealed += n
	}
}

// try calls f, and starts the decoder anew if it panics. The package has
// panics for what it takes as impossible; none was seen, see FuzzPackets.
func (d *decoder) try(f func() bool) (ok bool) {
	defer func() {
		if recover() != nil {
			d.panics++
			d.reset()
			d.concealed = maxConcealed
			ok = false
		}
	}()
	return f()
}
