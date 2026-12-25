package audiotoolbox

import (
	"encoding/binary"
	"errors"
	"fmt"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/kuronosu/tela/internal/video/aac"
)

func init() { aac.SetSystem(open) }

// The functions, checked with AudioConverter.h, AudioFormat.h and
// CoreAudioBaseTypes.h of the SDK of iOS 18.0. An int32 result is an OSStatus, 0
// for success.
var (
	audioConverterNew               func(from, to *streamFormat, converter *uintptr) int32
	audioConverterDispose           func(converter uintptr) int32
	audioConverterReset             func(converter uintptr) int32
	audioConverterSetProperty       func(converter uintptr, id, size uint32, data unsafe.Pointer) int32
	audioConverterFillComplexBuffer func(converter, proc, data uintptr, packets *uint32, out *bufferList, descriptions unsafe.Pointer) int32
	audioFormatGetProperty          func(id, specifierSize uint32, specifier unsafe.Pointer, size *uint32, data unsafe.Pointer) int32

	inputProc uintptr
)

// streamFormat is an AudioStreamBasicDescription.
type streamFormat struct {
	rate                                                                          float64
	format, flags, packetBytes, packetFrames, frameBytes, channels, bits, padding uint32
}

// formatInfo is an AudioFormatInfo, and formatItem an AudioFormatListItem.
type formatInfo struct {
	format streamFormat
	cookie unsafe.Pointer
	size   uint32
}

type formatItem struct {
	format streamFormat
	_      [2]uint32 // an AudioChannelLayoutTag, and the padding
}

// bufferList is an AudioBufferList of one AudioBuffer.
type bufferList struct {
	buffers  uint32
	_        uint32
	channels uint32
	bytes    uint32
	data     unsafe.Pointer
}

// packetDescription is an AudioStreamPacketDescription.
type packetDescription struct {
	offset int64
	frames uint32
	bytes  uint32
}

// channelLayout is an AudioChannelLayout, with a description that says nothing.
type channelLayout struct {
	tag, bitmap, descriptions uint32
	_                         [5]uint32
}

var loaded struct {
	once sync.Once
	err  error
}

func load() error {
	loaded.once.Do(func() { loaded.err = loadToolbox() })
	return loaded.err
}

func loadToolbox() (err error) {
	defer func() { // purego panics when a symbol is missing
		if r := recover(); r != nil {
			err = fmt.Errorf("%v", r)
		}
	}()
	lib, err := purego.Dlopen("/System/Library/Frameworks/AudioToolbox.framework/AudioToolbox", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return err
	}
	purego.RegisterLibFunc(&audioConverterNew, lib, "AudioConverterNew")
	purego.RegisterLibFunc(&audioConverterDispose, lib, "AudioConverterDispose")
	purego.RegisterLibFunc(&audioConverterReset, lib, "AudioConverterReset")
	purego.RegisterLibFunc(&audioConverterSetProperty, lib, "AudioConverterSetProperty")
	purego.RegisterLibFunc(&audioConverterFillComplexBuffer, lib, "AudioConverterFillComplexBuffer")
	purego.RegisterLibFunc(&audioFormatGetProperty, lib, "AudioFormatGetProperty")
	inputProc = purego.NewCallback(input)
	return nil
}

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

// layout is the AudioChannelLayoutTag (CoreAudioBaseTypes.h) of so many channels
// in the order of WAV files, 0 for none: AAC has the center first.
func layout(channels int) uint32 {
	switch channels {
	case 3:
		return 113<<16 | 3 // L R C
	case 4:
		return 115<<16 | 4 // L R C Cs
	case 5:
		return 117<<16 | 5 // L R C Ls Rs
	case 6:
		return 121<<16 | 6 // L R C LFE Ls Rs
	case 8:
		return 189<<16 | 8 // L R C LFE Rls Rrs Ls Rs
	}
	return 0
}

// osStatus is an OSStatus that is not 0: a number or four characters.
type osStatus struct {
	call string
	code int32
}

func (e *osStatus) Error() string {
	var c [4]byte
	binary.BigEndian.PutUint32(c[:], uint32(e.code))
	for _, b := range c {
		if b < ' ' || b > '~' {
			return fmt.Sprintf("%s: OSStatus %d", e.call, e.code)
		}
	}
	return fmt.Sprintf("%s: OSStatus '%s'", e.call, c[:])
}

// converter is an aac.Codec over an AudioConverter.
type converter struct {
	ref            uintptr
	id             uintptr // in converters
	rate, channels int

	// What the input proc gives: the system reads it until it asks for more.
	packet      []byte // nil when it was given
	given       []byte
	description packetDescription
	end         bool // there are no more

	chunk int // the values that a packet gives
	out   []float32
}

var converters struct {
	sync.Mutex
	last uintptr
	all  map[uintptr]*converter
}

// moreLater is what the input proc returns, with no packets, when it has none
// for now: AudioConverterFillComplexBuffer then ends with what it made.
const moreLater = 'l'<<24 | 'a'<<16 | 't'<<8 | 'e'

// input is an AudioConverterComplexInputDataProc. It runs within
// AudioConverterFillComplexBuffer, so on the goroutine that called it.
func input(ref uintptr, packets *uint32, list *bufferList, descriptions *unsafe.Pointer, data uintptr) uintptr {
	converters.Lock()
	c := converters.all[data]
	converters.Unlock()
	if c == nil || c.packet == nil {
		*packets = 0
		list.bytes = 0
		if c != nil && c.end {
			return 0
		}
		return moreLater
	}
	c.given, c.packet = c.packet, nil
	*packets = 1
	list.buffers, list.channels = 1, 0
	list.bytes, list.data = uint32(len(c.given)), unsafe.Pointer(&c.given[0])
	if descriptions != nil {
		c.description = packetDescription{bytes: uint32(len(c.given))}
		*descriptions = unsafe.Pointer(&c.description)
	}
	return 0
}

// open makes the converter of a track.
func open(p aac.Params) (aac.Codec, error) {
	if err := load(); err != nil {
		return nil, err
	}
	magic := cookie(p.Config)
	var last error
	for _, from := range formats(p, magic) {
		c, err := newConverter(from, magic)
		if err == nil {
			return c, nil
		}
		last = err
	}
	return nil, last
}

// formats are what the packets may be taken for, the best first: HE-AAC is
// AAC-LC of half the rate too.
func formats(p aac.Params, magic []byte) (out []streamFormat) {
	info := formatInfo{format: streamFormat{format: formatID(p.Object)}, cookie: unsafe.Pointer(&magic[0]), size: uint32(len(magic))}
	var items [8]formatItem
	size := uint32(unsafe.Sizeof(items))
	if audioFormatGetProperty(fourCC("flst"), uint32(unsafe.Sizeof(info)), unsafe.Pointer(&info), &size, unsafe.Pointer(&items)) == 0 {
		for _, i := range items[:min(int(size)/int(unsafe.Sizeof(items[0])), len(items))] {
			out = append(out, i.format)
		}
	}
	f := streamFormat{format: formatID(p.Object)}
	size = uint32(unsafe.Sizeof(f))
	if audioFormatGetProperty(fourCC("fmti"), uint32(len(magic)), unsafe.Pointer(&magic[0]), &size, unsafe.Pointer(&f)) == 0 {
		out = append(out, f)
	}
	return append(out, streamFormat{rate: float64(p.Rate), format: formatID(p.Object), channels: uint32(p.Channels)})
}

func newConverter(from streamFormat, magic []byte) (*converter, error) {
	if from.rate < 1 || from.channels < 1 || from.channels > 8 {
		return nil, errors.New("a format that is not one")
	}
	frame := from.channels * 4
	to := streamFormat{
		rate: from.rate, format: fourCC("lpcm"),
		flags:       1 | 8, // kAudioFormatFlagIsFloat | kAudioFormatFlagIsPacked
		packetBytes: frame, packetFrames: 1, frameBytes: frame,
		channels: from.channels, bits: 32,
	}
	c := &converter{rate: int(from.rate), channels: int(from.channels)}
	c.chunk = max(int(from.packetFrames), 1024) * c.channels
	if code := audioConverterNew(&from, &to, &c.ref); code != 0 {
		return nil, &osStatus{"AudioConverterNew", code}
	}
	if code := audioConverterSetProperty(c.ref, fourCC("dmgc"), uint32(len(magic)), unsafe.Pointer(&magic[0])); code != 0 {
		audioConverterDispose(c.ref)
		return nil, &osStatus{"the parameters", code}
	}
	if tag := layout(c.channels); tag != 0 {
		// If it does not take it there is a sound still, with its channels in
		// the order that they have.
		l := channelLayout{tag: tag}
		audioConverterSetProperty(c.ref, fourCC("ocl "), uint32(unsafe.Sizeof(l)), unsafe.Pointer(&l))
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

func (c *converter) Format() (rate, channels int) { return c.rate, c.channels }

func (c *converter) Decode(packet []byte) ([]float32, error) {
	c.packet = packet
	return c.fill()
}

func (c *converter) Flush() ([]float32, error) {
	c.end = true
	out, err := c.fill()
	c.Reset()
	return out, err
}

// fill returns what the converter makes until it asks for a packet that is not
// there.
func (c *converter) fill() ([]float32, error) {
	made := 0
	for {
		if len(c.out)-made < c.chunk {
			c.out = append(c.out, make([]float32, 2*c.chunk)...)
		}
		room := c.out[made : made+c.chunk]
		packets := uint32(len(room) / c.channels)
		list := bufferList{buffers: 1, channels: uint32(c.channels), bytes: uint32(4 * len(room)), data: unsafe.Pointer(&room[0])}
		code := audioConverterFillComplexBuffer(c.ref, inputProc, c.id, &packets, &list, nil)
		made += int(packets) * c.channels
		switch {
		case code == moreLater:
			return c.out[:made], nil
		case code != 0:
			c.packet = nil
			return c.out[:made], &osStatus{"AudioConverterFillComplexBuffer", code}
		case packets == 0:
			return c.out[:made], nil
		}
	}
}

func (c *converter) Reset() {
	audioConverterReset(c.ref)
	c.packet, c.given, c.end = nil, nil, false
}

func (c *converter) Close() {
	audioConverterDispose(c.ref)
	converters.Lock()
	delete(converters.all, c.id)
	converters.Unlock()
}
