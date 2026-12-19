//go:build linux

package pulse

import (
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"time"
)

// The wire format, from pulsecore/pstream.c, tagstruct.c and
// native-common.h: every message is a header of 20 bytes (five big-endian
// words: length, channel, offset high and low, flags) and its payload. On the
// control channel the payload is a command: typed values, each after a tag
// byte, the first two the command's number and its tag, by which a reply
// names its request. On any other channel it is samples of that stream.

const (
	headerSize     = 20
	controlChannel = 0xFFFFFFFF
	undefined      = 0xFFFFFFFF // an index or an attribute left to the server

	// maxMessage is pstream's FRAME_SIZE_MAX_ALLOW.
	maxMessage = 16 << 20

	protocolVersion = 35
	// minVersion is PulseAudio 1.0 (2011). What was added to the messages
	// since is read by its version.
	minVersion  = 23
	versionMask = 0xFFFF // the upper bits are flags of shared memory
	cookieSize  = 256
)

const (
	cmdError = 0
	cmdReply = 2

	cmdCreatePlayback     = 3
	cmdDeletePlayback     = 4
	cmdCreateRecord       = 5
	cmdDeleteRecord       = 6
	cmdAuth               = 8
	cmdSetClientName      = 9
	cmdGetPlaybackLatency = 14
	cmdGetServerInfo      = 20
	cmdGetSinkInfo        = 21
	cmdGetSinkInfoList    = 22
	cmdGetSourceInfo      = 23
	cmdGetSourceInfoList  = 24
	cmdSubscribe          = 35
	cmdCorkPlayback       = 41
	cmdFlushPlayback      = 42
	cmdGetRecordLatency   = 57
	cmdCorkRecord         = 58
	cmdFlushRecord        = 59
	cmdSetPlaybackAttr    = 72

	// From the server.
	cmdRequest             = 61
	cmdUnderflow           = 63
	cmdPlaybackKilled      = 64
	cmdRecordKilled        = 65
	cmdSubscribeEvent      = 66
	cmdPlaybackSuspended   = 76
	cmdRecordSuspended     = 77
	cmdPlaybackMoved       = 78
	cmdRecordMoved         = 79
	cmdStarted             = 86
	cmdPlaybackAttrChanged = 94
)

// Masks of cmdSubscribe.
const (
	subscribeSink   = 1 << 0
	subscribeSource = 1 << 1
	subscribeServer = 1 << 7 // the default devices
)

const (
	tagString     = 't'
	tagStringNull = 'N'
	tagU32        = 'L'
	tagU8         = 'B'
	tagU64        = 'R'
	tagS64        = 'r'
	tagSampleSpec = 'a'
	tagArbitrary  = 'x'
	tagTrue       = '1'
	tagFalse      = '0'
	tagTime       = 'T'
	tagUsec       = 'U'
	tagChannelMap = 'm'
	tagCVolume    = 'v'
	tagPropList   = 'P'
	tagVolume     = 'V'
	tagFormatInfo = 'f'
)

const volumeNorm = 0x10000

// errProtocol is a message that does not follow the protocol.
var errProtocol = errors.New("pulse: malformed message")

// serverError is an error code of the server's (pa_error_code_t).
type serverError uint32

const (
	errAccess   serverError = 1
	errNoEntity serverError = 5
)

var serverErrors = [...]string{
	"ok", "access denied", "unknown command", "invalid argument", "entity exists", "no such entity",
	"connection refused", "protocol error", "timeout", "no authentication key", "internal error",
	"connection terminated", "entity killed", "invalid server", "module initialization failed", "bad state",
	"no data", "incompatible protocol version", "too large", "not supported", "unknown error code",
	"no such extension", "obsolete functionality", "missing implementation", "client forked",
	"input/output error", "device or resource busy",
}

func (e serverError) Error() string {
	if int(e) < len(serverErrors) {
		return "the sound server says: " + serverErrors[e]
	}
	return fmt.Sprintf("the sound server says: error %d", uint32(e))
}

// prop is an entry of a property list.
type prop struct{ key, value string }

// packet builds a message in a buffer that is used again for the next one.
type packet struct{ b []byte }

func (p *packet) reset() { p.b = append(p.b[:0], make([]byte, headerSize)...) }

// finish writes the header.
func (p *packet) finish(channel uint32) { putHeader(p.b, channel) }

// putHeader writes the header of the message b, which has room for it.
func putHeader(b []byte, channel uint32) {
	clear(b[:headerSize])
	binary.BigEndian.PutUint32(b, uint32(len(b)-headerSize))
	binary.BigEndian.PutUint32(b[4:], channel)
}

// putOffset writes in the header of a message of samples where they go: so many
// bytes after the last ones, or over them if it is negative (the flags are 0,
// PA_SEEK_RELATIVE).
func putOffset(b []byte, offset int64) { binary.BigEndian.PutUint64(b[8:], uint64(offset)) }

func (p *packet) raw32(v uint32) { p.b = binary.BigEndian.AppendUint32(p.b, v) }
func (p *packet) raw64(v uint64) { p.b = binary.BigEndian.AppendUint64(p.b, v) }

func (p *packet) u32(v uint32) {
	p.b = append(p.b, tagU32)
	p.raw32(v)
}

func (p *packet) u8(v byte) { p.b = append(p.b, tagU8, v) }

func (p *packet) bool(v bool) {
	if v {
		p.b = append(p.b, tagTrue)
	} else {
		p.b = append(p.b, tagFalse)
	}
}

func (p *packet) bools(v ...bool) {
	for _, v := range v {
		p.bool(v)
	}
}

// string writes s up to its first NUL, which would end it for the server and
// leave it with a message it does not understand; "" is the null string.
func (p *packet) string(s string) {
	s, _, _ = strings.Cut(s, "\x00")
	if s == "" {
		p.b = append(p.b, tagStringNull)
		return
	}
	p.b = append(p.b, tagString)
	p.b = append(p.b, s...)
	p.b = append(p.b, 0)
}

func (p *packet) arbitrary(v []byte) {
	p.b = append(p.b, tagArbitrary)
	p.raw32(uint32(len(v)))
	p.b = append(p.b, v...)
}

func (p *packet) sampleSpec(format, channels byte, rate uint32) {
	p.b = append(p.b, tagSampleSpec, format, channels)
	p.raw32(rate)
}

func (p *packet) channelMap(m []byte) {
	p.b = append(p.b, tagChannelMap, byte(len(m)))
	p.b = append(p.b, m...)
}

// volume writes full volume for n channels.
func (p *packet) volume(n int) {
	p.b = append(p.b, tagCVolume, byte(n))
	for range n {
		p.raw32(volumeNorm)
	}
}

func (p *packet) time(t time.Time) {
	p.b = append(p.b, tagTime)
	p.raw32(uint32(t.Unix()))
	p.raw32(uint32(t.Nanosecond() / 1000))
}

// maxProp is the most bytes of a property: the name of a stream may be the
// title in a file, and a server drops a connection whose message is too large.
const maxProp = 1024

// props writes a property list; an entry without a value is left out.
func (p *packet) props(list []prop) {
	p.b = append(p.b, tagPropList)
	for _, e := range list {
		if e.value == "" {
			continue
		}
		if len(e.value) > maxProp {
			e.value = strings.ToValidUTF8(e.value[:maxProp], "")
		}
		p.string(e.key)
		p.u32(uint32(len(e.value) + 1))
		p.b = append(p.b, tagArbitrary)
		p.raw32(uint32(len(e.value) + 1))
		p.b = append(p.b, e.value...)
		p.b = append(p.b, 0)
	}
	p.b = append(p.b, tagStringNull)
}

// message reads a command. The first malformed value sets err; what is read
// after it is zero.
type message struct {
	b   []byte
	err error
}

func (m *message) take(n int) []byte {
	if m.err != nil || n < 0 || n > len(m.b) {
		m.fail()
		return nil
	}
	v := m.b[:n]
	m.b = m.b[n:]
	return v
}

func (m *message) fail() {
	if m.err == nil {
		m.err = errProtocol
	}
	m.b = nil
}

func (m *message) raw8() byte {
	if v := m.take(1); v != nil {
		return v[0]
	}
	return 0
}

func (m *message) raw32() uint32 {
	if v := m.take(4); v != nil {
		return binary.BigEndian.Uint32(v)
	}
	return 0
}

func (m *message) raw64() uint64 {
	if v := m.take(8); v != nil {
		return binary.BigEndian.Uint64(v)
	}
	return 0
}

func (m *message) tag(t byte) {
	if m.raw8() != t {
		m.fail()
	}
}

func (m *message) u32() uint32 { m.tag(tagU32); return m.raw32() }
func (m *message) u8() byte    { m.tag(tagU8); return m.raw8() }
func (m *message) s64() int64  { m.tag(tagS64); return int64(m.raw64()) }
func (m *message) usec() time.Duration {
	m.tag(tagUsec)
	return time.Duration(min(m.raw64(), uint64(time.Hour/time.Microsecond))) * time.Microsecond
}

func (m *message) bool() bool {
	switch m.raw8() {
	case tagTrue:
		return true
	case tagFalse:
	default:
		m.fail()
	}
	return false
}

func (m *message) time() time.Time {
	m.tag(tagTime)
	s := m.raw32()
	return time.Unix(int64(s), int64(m.raw32())*1000)
}

// cstring returns the bytes to the next zero.
func (m *message) cstring() []byte {
	for i, c := range m.b {
		if c == 0 {
			return m.take(i + 1)[:i]
		}
	}
	m.fail()
	return nil
}

func (m *message) string() string {
	switch m.raw8() {
	case tagString:
		return string(m.cstring())
	case tagStringNull:
	default:
		m.fail()
	}
	return ""
}

func (m *message) sampleSpec() (format, channels byte, rate uint32) {
	m.tag(tagSampleSpec)
	return m.raw8(), m.raw8(), m.raw32()
}

func (m *message) channelMap() []byte { m.tag(tagChannelMap); return m.take(int(m.raw8())) }
func (m *message) volume()            { m.tag(tagCVolume); m.take(4 * int(m.raw8())) }
func (m *message) baseVolume()        { m.tag(tagVolume); m.take(4) }

// props skips a property list.
func (m *message) props() {
	m.tag(tagPropList)
	for m.err == nil {
		switch m.raw8() {
		case tagStringNull:
			return
		case tagString:
			m.cstring()
			m.u32()
			m.tag(tagArbitrary)
			m.take(int(m.raw32()))
		default:
			m.fail()
		}
	}
}

func (m *message) formatInfo() {
	m.tag(tagFormatInfo)
	m.u8()
	m.props()
}

// deviceInfo is what Tela reads of a sink or a source.
type deviceInfo struct {
	index     uint32
	id, name  string
	rate      uint32
	channels  byte
	isMonitor bool // a source that records what a sink plays
}

// deviceInfo reads the description of a sink, or of a source, whose fields
// are the same.
func (m *message) deviceInfo(version uint32, source bool) deviceInfo {
	var d deviceInfo
	d.index = m.u32()
	d.id = m.string()
	d.name = m.string()
	if d.name == "" || d.name == "(null)" { // PulseAudio without a description
		d.name = d.id
	}
	_, d.channels, d.rate = m.sampleSpec()
	m.channelMap()
	m.u32() // module
	m.volume()
	m.bool()                                     // muted
	d.isMonitor = m.u32() != undefined && source // a sink has here the index of its monitor
	m.string()                                   // and here its name
	m.usec()                                     // latency
	m.string()                                   // driver
	m.u32()                                      // flags
	m.props()
	m.usec() // requested latency
	m.baseVolume()
	m.u32() // state
	m.u32() // volume steps
	m.u32() // card
	for n := m.u32(); n > 0 && m.err == nil; n-- {
		m.string()
		m.string()
		m.u32()
		if version >= 24 {
			m.u32()
		}
		if version >= 34 {
			m.string()
			m.u32()
		}
	}
	m.string() // active port
	for n := m.u8(); n > 0 && m.err == nil; n-- {
		m.formatInfo()
	}
	return d
}
