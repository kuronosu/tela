// Package aac plays AAC with the decoder of a browser (ADR-369) or of the system
// (ADR-398, ADR-415): the sound of a video's track (New, Open) and that of an audio file
// (OpenFile), MP4 or ADTS. Tela has no decoder of AAC, so where nobody called
// SetSystem Check says that it is not decoded, and nothing else here is reached.
// It is with the containers, and not with the codecs of internal/audio, because
// it reads theirs.
//
// A system decodes packet by packet (SetSystem), and so does a page from https
// or localhost, with WebCodecs' AudioDecoder. On another page, or in a browser
// without it, a file is decoded whole by AudioContext.decodeAudioData, up to
// [MaxWhole].
package aac

import (
	"errors"
	"fmt"
	"io"
	"math"
	"time"

	"github.com/kuronosu/tela/internal/video/media"
)

const (
	// frame is how many samples a packet gives in each channel, before the
	// spectral band replication of HE-AAC, which doubles them and the rate.
	frame = 1024
	// MaxWhole is the most memory that the samples of a file decoded whole
	// take: 11 minutes in stereo at 48 kHz.
	MaxWhole = 256 << 20
)

// Block is the samples that a packet gives.
type Block struct {
	// At is the time of its first frame, that of its packet.
	At             time.Duration
	Rate, Channels int
	Samples        []float32 // interleaved
}

// Decoder decodes the packets of a track. Its methods wait for the system on
// their goroutine, not for the UI thread. It is not safe for concurrent use.
type Decoder interface {
	// Decode takes a packet and returns the blocks that are ready, of this one
	// or of those before it. It waits while too many are on their way.
	Decode(media.Packet) ([]Block, error)
	// Flush waits for the rest.
	Flush() ([]Block, error)
	// Reset forgets the packets, for a seek.
	Reset()
	Close() error
}

// Codec is a decoder of the system for a track of AAC. It is used by one
// goroutine at a time.
//
// It gives the samples of every packet, in order: it may keep some for later,
// but it does not leave out those of its first packets, which come before the
// sound (the delay of the encoder) and which the times of the file place before
// the start.
type Codec interface {
	// Decode takes a packet and returns the samples that are ready,
	// interleaved, in the order of WAV files, and valid until the next call.
	Decode(packet []byte) ([]float32, error)
	// Flush returns the rest, after which it is as new.
	Flush() ([]float32, error)
	Reset()
	// Format is that of the samples, once there are some.
	Format() (rate, channels int)
	Close()
}

// Params are those of a track.
type Params struct {
	Config []byte // an AudioSpecificConfig
	// Object is the audio object type: 2 is AAC-LC, 5 and 29 are HE-AAC.
	Object         int
	Rate, Channels int // of the sound, as far as the file says
	CoreRate       int // of what the packets have, 1024 samples each: Rate, or its half
}

// New makes the decoder of a track. It makes another where the packets have another
// configuration (media.Packet.Config), whose blocks may be of another format.
func New(t media.Track) (Decoder, error) {
	d, err := newDecoder(t)
	if err != nil {
		return nil, err
	}
	return &changing{track: t, d: d}, nil
}

// changing is a decoder for each part of a track.
type changing struct {
	track media.Track
	now   *media.Track // of d, nil for track
	d     Decoder      // nil after err
	err   error        // there is none for now
}

func (c *changing) Decode(p media.Packet) (blocks []Block, err error) {
	if p.Config != c.now {
		if c.d != nil {
			// What fails at the end of a part does not stop the next one.
			blocks, _ = c.d.Flush()
			c.d.Close()
		}
		c.d, c.now, c.err = nil, p.Config, nil
		t := c.track
		if c.now != nil {
			t = *c.now
		}
		if t.Codec != media.AAC {
			c.err = fmt.Errorf("%w: AAC that goes on in %s", media.ErrUnsupported, t.CodecName)
		} else if d, err := newDecoder(t); err != nil {
			c.err = err
		} else {
			c.d = d
		}
	}
	if c.err != nil {
		return blocks, c.err
	}
	more, err := c.d.Decode(p)
	return append(blocks, more...), err
}

func (c *changing) Flush() ([]Block, error) {
	if c.d == nil {
		return nil, nil
	}
	return c.d.Flush()
}

func (c *changing) Reset() {
	if c.d != nil {
		c.d.Reset()
	}
}

func (c *changing) Close() error {
	if c.d == nil {
		return nil
	}
	return c.d.Close()
}

// config is what an AudioSpecificConfig (ISO/IEC 14496-3, 1.6.2.1) says.
type config struct {
	object   int // the audio object type: 2 is AAC-LC, 5 and 29 are HE-AAC
	core     int // that of the core: object, but for HE-AAC
	coreRate int // the rate of the packets' frames
	rate     int // that of the sound, coreRate or its double
	index    int // of coreRate in rates, 15 for another
	layout   int // the channel configuration
	channels int // 0 if it does not say
}

var rates = [...]int{96000, 88200, 64000, 48000, 44100, 32000, 24000, 22050, 16000, 12000, 11025, 8000, 7350}

// layouts are the channels of each configuration.
var layouts = [16]int{1: 1, 2: 2, 3: 3, 4: 4, 5: 5, 6: 6, 7: 8, 11: 7, 12: 8, 14: 8}

func parseConfig(b []byte) (c config, err error) {
	pos := 0
	read := func(n int) (v int) {
		for range n {
			bit := 0
			if pos/8 < len(b) {
				bit = int(b[pos/8]>>(7-pos%8)) & 1
			}
			v = v<<1 | bit
			pos++
		}
		return v
	}
	object := func() int {
		if o := read(5); o < 31 {
			return o
		}
		return 32 + read(6)
	}
	rate := func() (index, hz int) {
		index = read(4)
		switch {
		case index == 15:
			hz = read(24)
		case index < len(rates):
			hz = rates[index]
		}
		return index, hz
	}
	c.object = object()
	c.index, c.coreRate = rate()
	c.layout = read(4)
	c.core, c.rate = c.object, c.coreRate
	if c.object == 5 || c.object == 29 {
		_, c.rate = rate()
		c.core = object()
	}
	c.channels = layouts[c.layout]
	if pos > 8*len(b) || c.object == 0 || c.coreRate == 0 || c.rate == 0 {
		return c, fmt.Errorf("%w: the parameters of an AAC track", media.ErrFormat)
	}
	return c, nil
}

// adts is the header that makes an ADTS frame of a packet of n bytes; ok is
// false for what ADTS cannot say.
func (c config) adts(n int) (h [7]byte, ok bool) {
	n += len(h)
	if c.core < 1 || c.core > 4 || c.index >= len(rates) || c.layout < 1 || c.layout > 7 || n >= 1<<13 {
		return h, false
	}
	return [7]byte{0xff, 0xf1,
		byte(c.core-1)<<6 | byte(c.index)<<2 | byte(c.layout>>2),
		byte(c.layout)<<6 | byte(n>>11), byte(n >> 3), byte(n)<<5 | 0x1f, 0xfc}, true
}

// Open makes the decoder of the track t of dmx and tells the rate and the
// channels of its sound, which only decoding says: HE-AAC may not be named in
// the file. So it decodes the first packets, which the demuxer that it returns
// gives again.
func Open(dmx media.Demuxer, t media.Track) (_ media.Demuxer, d Decoder, rate, channels int, err error) {
	if d, err = New(t); err != nil {
		return nil, nil, 0, 0, err
	}
	defer func() {
		if err != nil {
			d.Close()
		}
	}()
	p := &peeked{Demuxer: dmx}
	var blocks []Block
	// The first packet of some encoders gives nothing.
	for n := 0; n < 3 && len(p.queue) < 512; {
		k, err := dmx.ReadPacket()
		if err != nil {
			p.err = err
			break
		}
		p.queue = append(p.queue, k)
		if k.Track != t.ID {
			continue
		}
		n++
		if blocks, err = d.Decode(k); err != nil {
			return nil, nil, 0, 0, err
		}
		if len(blocks) == 0 {
			if blocks, err = d.Flush(); err != nil {
				return nil, nil, 0, 0, err
			}
		}
		if len(blocks) > 0 {
			break
		}
	}
	d.Reset()
	if len(blocks) > 0 {
		return p, d, blocks[0].Rate, blocks[0].Channels, nil
	}
	c, err := parseConfig(t.CodecPrivate)
	if err != nil {
		return nil, nil, 0, 0, err
	}
	if c.channels == 0 {
		c.channels = max(t.Channels, 1)
	}
	return p, d, c.rate, c.channels, nil
}

// peeked is a demuxer whose first packets were read.
type peeked struct {
	media.Demuxer
	queue []media.Packet
	err   error // after them
}

func (p *peeked) ReadPacket() (media.Packet, error) {
	if len(p.queue) > 0 {
		k := p.queue[0]
		p.queue[0] = media.Packet{}
		p.queue = p.queue[1:]
		return k, nil
	}
	if p.err != nil {
		return media.Packet{}, p.err
	}
	return p.Demuxer.ReadPacket()
}

func (p *peeked) Seek(t time.Duration) (time.Duration, error) {
	at, err := p.Demuxer.Seek(t)
	if err == nil {
		p.queue, p.err = nil, nil
	}
	return at, err
}

// Preroll is how far before a place decoding starts, for the state of the
// decoder: three packets.
func Preroll(rate int) time.Duration {
	return 3 * 2 * frame * time.Second / time.Duration(max(rate, 1))
}

// jitter is how far a block may be from the end of the one before it and still
// follow it.
const jitter = 10 * time.Millisecond

// frames converts a time to a frame, rounded.
func frames(t time.Duration, rate int) int64 {
	return int64(math.Round(t.Seconds() * float64(rate)))
}

// isSeeker returns r as a media.Source, and whether it can go back.
func isSeeker(r io.Reader) (media.Source, bool) {
	if s, ok := r.(media.Source); ok {
		if _, err := s.Seek(0, io.SeekCurrent); err == nil {
			return s, true
		}
	}
	return forward{r}, false
}

type forward struct{ io.Reader }

func (forward) Seek(int64, int) (int64, error) { return 0, errors.ErrUnsupported }
