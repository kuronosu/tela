// Package audiotoolbox decodes AAC with the AudioConverter of macOS (ADR-415) and iOS
// (ADR-398), for package aac. Nothing of it is loaded until a track is opened. On other
// systems the package is all but the calls of the system, for its tests.
package audiotoolbox

import (
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
	"sync"
	"unsafe"

	"github.com/kuronosu/tela/internal/video/aac"
)

// system is the calls of macOS. The tests have one that counts the converters.
type system interface {
	// formats lists what the packets of a cookie may be taken for, the best first.
	formats(kind uint32, cookie []byte) []streamFormat
	// open makes an AudioConverter. A layout of 0 is none.
	open(from, to streamFormat, cookie []byte, layout uint32) (uintptr, error)
	// fill fills out with samples, asking for packets with the number id (input), and
	// returns how many frames there are and an OSStatus.
	fill(ref, id uintptr, out []float32, channels int) (frames int, code int32)
	reset(ref uintptr)
	dispose(ref uintptr)
}

// The structs of CoreAudioBaseTypes.h and AudioFormat.h, the same on arm64 and amd64.
type (
	// streamFormat is an AudioStreamBasicDescription.
	streamFormat struct {
		rate                                                                          float64
		format, flags, packetBytes, packetFrames, frameBytes, channels, bits, padding uint32
	}
	// formatInfo is an AudioFormatInfo.
	formatInfo struct {
		format streamFormat
		cookie unsafe.Pointer
		size   uint32
	}
	// formatItem is an AudioFormatListItem.
	formatItem struct {
		format streamFormat
		layout uint32
	}
	// bufferList is an AudioBufferList of one AudioBuffer. The data is no pointer of Go's,
	// which could not be written to the memory of C.
	bufferList struct {
		buffers  uint32
		_        uint32 // the AudioBuffer begins at 8
		channels uint32
		bytes    uint32
		data     uintptr
	}
	// packetDescription is an AudioStreamPacketDescription.
	packetDescription struct {
		offset int64
		frames uint32
		bytes  uint32
	}
	// channelLayout is an AudioChannelLayout, whose only description is not used.
	channelLayout struct {
		tag, bitmap, descriptions uint32
		description               [5]uint32
	}
)

func fourCC(s string) uint32 { return binary.BigEndian.Uint32([]byte(s)) }

// formatID is the AudioFormatID of an audio object type.
func formatID(object int) uint32 {
	switch object {
	case 5:
		return fourCC("aach")
	case 29:
		return fourCC("aacp")
	case 23:
		return fourCC("aacl")
	case 39:
		return fourCC("aace")
	case 42:
		return fourCC("usac")
	}
	return fourCC("aac ")
}

// layout is the AudioChannelLayoutTag of so many channels in the order of WAV files, 0
// for none: AAC has the center first.
func layout(channels int) uint32 {
	switch channels {
	case 3:
		return 113<<16 | 3 // MPEG_3_0_A: L R C
	case 4:
		return 115<<16 | 4 // MPEG_4_0_A: L R C Cs
	case 5:
		return 117<<16 | 5 // MPEG_5_0_A: L R C Ls Rs
	case 6:
		return 121<<16 | 6 // MPEG_5_1_A: L R C LFE Ls Rs
	case 8:
		return 189<<16 | 8 // WAVE_7_1: L R C LFE Rls Rrs Ls Rs
	}
	return 0
}

// cookie is the magic cookie of AAC: an ES_Descriptor (ISO/IEC 14496-1, 7.2.6.5) with
// the AudioSpecificConfig in it, as the esds box of an MP4 has it. FFmpeg gives the
// converter the same.
func cookie(config []byte) []byte {
	// Every length takes four bytes.
	put := func(b []byte, tag byte, n int) []byte {
		return append(b, tag, byte(n>>21)|0x80, byte(n>>14)|0x80, byte(n>>7)|0x80, byte(n&0x7f))
	}
	var b []byte
	b = put(b, 3, 3+5+13+5+len(config))
	b = append(b, 0, 0, 0) // the ES_ID and the flags
	b = put(b, 4, 13+5+len(config))
	b = append(b, 0x40, 0x15)          // MPEG-4 audio, an audio stream
	b = append(b, make([]byte, 11)...) // the buffer and the bit rates, unknown
	b = put(b, 5, len(config))
	return append(b, config...)
}

// status is an OSStatus that is not 0: a number or four characters.
type status struct {
	call string
	code int32
}

func (e *status) Error() string {
	c := binary.BigEndian.AppendUint32(nil, uint32(e.code))
	for _, b := range c {
		if b < ' ' || b > '~' {
			return fmt.Sprintf("%s: OSStatus %d", e.call, e.code)
		}
	}
	return fmt.Sprintf("%s: OSStatus '%s'", e.call, c)
}

// converter is an aac.Codec over an AudioConverter.
type converter struct {
	sys            system
	ref            uintptr
	id             uintptr // in converters
	rate, channels int

	// What input gives: macOS reads it until it asks for more.
	packet      []byte // nil when it was given
	given       []byte
	description packetDescription
	end         bool // there are no more

	chunk int  // the values that a packet gives
	fresh bool // it gave nothing since the start or a Reset
	out   []float32
}

// converters are those that macOS may ask for packets, by the number that it was given:
// it holds no pointer of Go's.
var converters struct {
	sync.Mutex
	last uintptr
	all  map[uintptr]*converter
}

func open(sys system, p aac.Params) (aac.Codec, error) {
	magic, kind := cookie(p.Config), formatID(p.Object)
	formats := append(sys.formats(kind, magic), streamFormat{rate: float64(p.Rate), format: kind, channels: uint32(p.Channels)})
	var err error
	for _, from := range formats {
		var c *converter
		if c, err = newConverter(sys, from, magic); err == nil {
			return c, nil
		}
	}
	return nil, err
}

func newConverter(sys system, from streamFormat, magic []byte) (*converter, error) {
	if from.rate < 1 || from.channels < 1 || from.channels > 8 {
		return nil, errors.New("a format that is not one")
	}
	size := from.channels * 4
	to := streamFormat{
		rate: from.rate, format: fourCC("lpcm"),
		flags:       1 | 8, // kAudioFormatFlagIsFloat | kAudioFormatFlagIsPacked
		packetBytes: size, packetFrames: 1, frameBytes: size,
		channels: from.channels, bits: 32,
	}
	c := &converter{sys: sys, rate: int(from.rate), channels: int(from.channels), fresh: true}
	c.chunk = max(int(from.packetFrames), 1024) * c.channels
	var err error
	if c.ref, err = sys.open(from, to, magic, layout(c.channels)); err != nil {
		return nil, err
	}
	converters.Lock()
	defer converters.Unlock()
	converters.last++
	c.id = converters.last
	if converters.all == nil {
		converters.all = map[uintptr]*converter{}
	}
	converters.all[c.id] = c
	return c, nil
}

// moreLater is what input returns, with no packet, when it has none for now: the
// AudioConverter then ends with what it made and with this code (AudioConverter.h).
const moreLater = 'l'<<24 | 'a'<<16 | 't'<<8 | 'e'

// input gives the converter of a number its packet, with a description that stays. No
// packet is moreLater, or 0 at the end. It runs within fill, so on the goroutine that
// called it.
func input(id uintptr) (packet []byte, description *packetDescription, code int32) {
	converters.Lock()
	c := converters.all[id]
	converters.Unlock()
	switch {
	case c == nil:
		return nil, nil, moreLater
	case c.packet != nil:
		c.given, c.packet = c.packet, nil
		c.description = packetDescription{bytes: uint32(len(c.given))}
		return c.given, &c.description, 0
	case c.end:
		return nil, nil, 0
	}
	return nil, nil, moreLater
}

func (c *converter) Format() (rate, channels int) { return c.rate, c.channels }

// delay is that of a decoder of SBR, in frames.
const delay = 2 * 481

func (c *converter) Decode(packet []byte) ([]float32, error) {
	if len(packet) == 0 {
		return nil, nil
	}
	c.packet = packet
	out, err := c.fill()
	if len(out) == 0 {
		return out, err
	}
	// Of HE-AAC, whose packets are of 2048 frames, macOS leaves out the first ones, the
	// delay of its decoder. No other system does, nor iOS: silence takes their place, or
	// all the sound would be 22 ms too soon.
	if left := delay * c.channels; c.fresh && c.chunk == 2048*c.channels && len(out) == c.chunk-left {
		c.out = slices.Insert(c.out, 0, make([]float32, left)...)
		out = c.out[:c.chunk]
	}
	c.fresh = false
	return out, err
}

// Flush leaves the converter as new: at the end it takes no more packets until a Reset.
func (c *converter) Flush() ([]float32, error) {
	c.end = true
	out, err := c.fill()
	c.Reset()
	return out, err
}

// fill returns what the converter makes until it asks for a packet that is not there.
func (c *converter) fill() ([]float32, error) {
	made := 0
	for {
		if len(c.out)-made < c.chunk {
			c.out = append(c.out, make([]float32, 2*c.chunk)...)
		}
		frames, code := c.sys.fill(c.ref, c.id, c.out[made:made+c.chunk], c.channels)
		made += frames * c.channels
		switch {
		case code == moreLater:
			return c.out[:made], nil
		case code != 0:
			c.packet = nil
			return c.out[:made], &status{"AudioConverterFillComplexBuffer", code}
		case frames == 0:
			return c.out[:made], nil
		}
	}
}

func (c *converter) Reset() {
	c.sys.reset(c.ref)
	c.packet, c.given, c.end, c.fresh = nil, nil, false, true
}

func (c *converter) Close() {
	c.sys.dispose(c.ref)
	converters.Lock()
	delete(converters.all, c.id)
	converters.Unlock()
}
