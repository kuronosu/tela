package wasapi

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/kuronosu/tela/internal/audio/device"
	"github.com/kuronosu/tela/internal/audio/pcm"
)

// What can be decided without calling Windows: the formats, the sizes of the
// buffers and the meaning of its errors.

const (
	// The latency of a stream that asks for the lowest: where it starts, if
	// the device goes as low, and how far it goes up, half as much again each
	// time the samples come late.
	lowLatency    = 10 * time.Millisecond
	lowLatencyMax = 200 * time.Millisecond
	// maxLatency is the most that is asked of the audio engine.
	maxLatency = 2 * time.Second
	// captureRoom is how late the Process of an input can be before samples
	// are lost, but for one at a low-latency period.
	captureRoom = 500 * time.Millisecond
	// minNap is the shortest wait worth doing by the system's timer, whose
	// tick is 15.6 ms, in place of one by the device's event.
	minNap = 20 * time.Millisecond
	// cutPeriods is how many periods of the samples of a stream that is cut the
	// device has, at first: the one it plays, and two for the thread to wake in. It
	// goes up by one each time they were not enough.
	cutPeriods = 3
)

// lowPeriod chooses the period, in frames, of IAudioClient3's shared mode for
// a latency of ask frames: the longest one of which two fit, from those the
// device has. ok is false where the default period is already as short as
// that, which the older interface gives with a buffer of any size.
func lowPeriod(ask, usual, fundamental, least, most int64) (period int64, ok bool) {
	if fundamental <= 0 || least <= 0 {
		return 0, false
	}
	p := min(max(ask/2/fundamental*fundamental, least), most)
	return p, p < usual
}

// fill is how many frames an output keeps in a buffer of the given size: the
// latency asked for, and no less than two periods, so that the app has one to
// answer in.
func fill(ask, period, buffer int64) int64 {
	return max(min(max(ask, 2*period), buffer), 1)
}

// nap is how long a stream whose buffer was just served needs not look at it:
// an output with target frames in it until half of them are left, an input
// until it has captured ask frames. Between short periods it is 0.
func nap(f pcm.Format, input bool, target, period int64) time.Duration {
	d := f.Duration(target - period)
	if !input {
		d = f.Duration(target/2 - period)
	}
	if d < minNap {
		return 0
	}
	return d
}

// queue is the samples that an output holds for its device.
type queue struct {
	buf  []float32
	r, n int // the first one, and how many
}

func (q *queue) clear() { q.r, q.n = 0, 0 }

func (q *queue) frames(f pcm.Format) int64 { return int64(q.n / f.Channels) }

func (q *queue) push(b []float32) {
	if q.n+len(b) > len(q.buf) {
		all := make([]float32, q.n+len(b))
		k := copy(all[:q.n], q.buf[q.r:])
		copy(all[k:q.n], q.buf)
		q.buf, q.r = all, 0
	}
	if len(b) == 0 {
		return
	}
	k := copy(q.buf[(q.r+q.n)%len(q.buf):], b)
	copy(q.buf, b[k:])
	q.n += len(b)
}

// next is the first n samples, or those of them that are together.
func (q *queue) next(n int) []float32 {
	return q.buf[q.r:min(q.r+min(n, q.n), len(q.buf))]
}

// drop takes off the first n samples.
func (q *queue) drop(n int) {
	q.n -= n
	q.r = (q.r + n) % len(q.buf)
}

// ---- Formats ----

// waveFormat is WAVEFORMATEXTENSIBLE, which Windows packs without padding.
type waveFormat [40]byte

const (
	waveTagPCM        = 1
	waveTagFloat      = 3
	waveTagExtensible = 0xFFFE
)

// subtype is KSDATAFORMAT_SUBTYPE_PCM and _IEEE_FLOAT but for their first two
// bytes, which are the old tags.
var subtype = [14]byte{0, 0, 0, 0, 0x10, 0, 0x80, 0, 0, 0xAA, 0, 0x38, 0x9B, 0x71}

// The speakers of a WAVEFORMATEXTENSIBLE.
const (
	frontLeft = 1 << iota
	frontRight
	frontCenter
	lowFrequency
	backLeft
	backRight
	frontLeftOfCenter
	frontRightOfCenter
	backCenter
	sideLeft
	sideRight

	surroundSide = frontLeft | frontRight | frontCenter | lowFrequency | sideLeft | sideRight // what Windows calls 5.1 since Vista
)

// speakers are the channel masks of each number of channels, in the order of
// device.Config.Format, which is also the order of the bits.
var speakers = [pcm.MaxChannels + 1]uint32{
	1: frontCenter,
	2: frontLeft | frontRight,
	3: frontLeft | frontRight | frontCenter,
	4: frontLeft | frontRight | backLeft | backRight,
	5: frontLeft | frontRight | frontCenter | backLeft | backRight,
	6: frontLeft | frontRight | frontCenter | lowFrequency | backLeft | backRight,
	7: frontLeft | frontRight | frontCenter | lowFrequency | backCenter | sideLeft | sideRight,
	8: frontLeft | frontRight | frontCenter | lowFrequency | backLeft | backRight | sideLeft | sideRight,
}

// floatFormat describes float32 samples of the format f.
func floatFormat(f pcm.Format, mask uint32) (w waveFormat) {
	le := binary.LittleEndian
	frame := f.Channels * 4
	le.PutUint16(w[0:], waveTagExtensible)
	le.PutUint16(w[2:], uint16(f.Channels))
	le.PutUint32(w[4:], uint32(f.Rate))
	le.PutUint32(w[8:], uint32(f.Rate*frame))
	le.PutUint16(w[12:], uint16(frame))
	le.PutUint16(w[14:], 32)
	le.PutUint16(w[16:], 22) // the bytes that follow
	le.PutUint16(w[18:], 32) // the valid bits
	le.PutUint32(w[20:], mask)
	le.PutUint16(w[24:], waveTagFloat)
	copy(w[26:], subtype[:])
	return w
}

// mixFormat is what a device says of its own format.
type mixFormat struct {
	pcm.Format
	mask  uint32
	float bool // 32 bits of it
}

// parseFormat reads a WAVEFORMATEX, extensible or not.
func parseFormat(b []byte) (m mixFormat, err error) {
	if len(b) < 16 {
		return m, fmt.Errorf("%w: a WAVEFORMATEX of %d bytes", pcm.ErrFormat, len(b))
	}
	le := binary.LittleEndian
	tag := le.Uint16(b)
	m.Channels = int(le.Uint16(b[2:]))
	m.Rate = int(le.Uint32(b[4:]))
	if tag == waveTagExtensible && len(b) >= len(waveFormat{}) {
		tag = le.Uint16(b[24:])
		m.mask = le.Uint32(b[20:])
	}
	m.float = tag == waveTagFloat && le.Uint16(b[14:]) == 32
	if m.mask == 0 && m.Channels <= 2 && m.Channels > 0 {
		m.mask = speakers[m.Channels]
	}
	return m, nil
}

// native returns the mask to open a stream of the format f with on a device of
// the format m, and whether it is the device's own format, which nothing
// converts. The two layouts of 5.1 are the same speakers.
func (m mixFormat) native(f pcm.Format) (mask uint32, ok bool) {
	mask = speakers[f.Channels]
	if m.mask == surroundSide && f.Channels == 6 {
		mask = m.mask
	}
	return mask, m.float && m.Format == f && m.mask == mask
}

// ---- Errors ----

// hresult is a result of COM's.
type hresult uint32

const (
	eNoInterface   hresult = 0x80004002
	eAccessDenied  hresult = 0x80070005
	eInvalidArg    hresult = 0x80070057
	eNotFound      hresult = 0x80070490
	eClassNotReg   hresult = 0x80040154
	rpcUnavailable hresult = 0x800706BA

	errWrongEndpoint        hresult = 0x88890003
	errDeviceInvalidated    hresult = 0x88890004
	errDeviceInUse          hresult = 0x8889000A
	errEndpointCreateFailed hresult = 0x8889000F
	errServiceNotRunning    hresult = 0x88890010
)

var hresultNames = map[hresult]string{
	eNoInterface:            "E_NOINTERFACE",
	eAccessDenied:           "E_ACCESSDENIED",
	eInvalidArg:             "E_INVALIDARG",
	eNotFound:               "E_NOTFOUND",
	eClassNotReg:            "REGDB_E_CLASSNOTREG",
	rpcUnavailable:          "RPC_S_SERVER_UNAVAILABLE",
	0x88890001:              "AUDCLNT_E_NOT_INITIALIZED",
	errWrongEndpoint:        "AUDCLNT_E_WRONG_ENDPOINT_TYPE",
	errDeviceInvalidated:    "AUDCLNT_E_DEVICE_INVALIDATED",
	0x88890005:              "AUDCLNT_E_NOT_STOPPED",
	0x88890006:              "AUDCLNT_E_BUFFER_TOO_LARGE",
	0x88890007:              "AUDCLNT_E_OUT_OF_ORDER",
	0x88890008:              "AUDCLNT_E_UNSUPPORTED_FORMAT",
	errDeviceInUse:          "AUDCLNT_E_DEVICE_IN_USE",
	0x8889000B:              "AUDCLNT_E_BUFFER_OPERATION_PENDING",
	errEndpointCreateFailed: "AUDCLNT_E_ENDPOINT_CREATE_FAILED",
	errServiceNotRunning:    "AUDCLNT_E_SERVICE_NOT_RUNNING",
	0x88890016:              "AUDCLNT_E_BUFFER_SIZE_ERROR",
	0x88890017:              "AUDCLNT_E_CPUUSAGE_EXCEEDED",
	0x88890018:              "AUDCLNT_E_BUFFER_ERROR",
	0x88890020:              "AUDCLNT_E_INVALID_DEVICE_PERIOD",
	0x88890021:              "AUDCLNT_E_INVALID_STREAM_FLAG",
	0x88890026:              "AUDCLNT_E_RESOURCES_INVALIDATED",
	0x88890028:              "AUDCLNT_E_ENGINE_PERIODICITY_LOCKED",
	0x88890029:              "AUDCLNT_E_ENGINE_FORMAT_LOCKED",
}

func (h hresult) failed() bool { return int32(h) < 0 }

func (h hresult) Error() string {
	if name, ok := hresultNames[h]; ok {
		return fmt.Sprintf("%s (0x%08X)", name, uint32(h))
	}
	return fmt.Sprintf("0x%08X", uint32(h))
}

// check returns the error of a call, nil if it did not fail.
func (h hresult) check(what string) error {
	if !h.failed() {
		return nil
	}
	return fmt.Errorf("WASAPI: %s: %w", what, h)
}

// explain says what an error of Windows' means for a stream.
func explain(err error, input bool) error {
	var h hresult
	if err == nil || errors.Is(err, device.ErrNoDevice) || !errors.As(err, &h) {
		return err
	}
	switch h {
	case eNotFound, errServiceNotRunning, eClassNotReg, rpcUnavailable:
		return fmt.Errorf("%w: %w", device.ErrNoDevice, err)
	case eAccessDenied:
		if input {
			return fmt.Errorf("%w: %w", device.ErrPermission, err)
		}
	}
	return err
}

// ---- Time ----

// timeline turns the performance counter, in units of 100 ns, into Go's time.
// time.Now steps by the tick of the system's timer, 15.6 ms as a rule, always
// behind; the counter does not, but the two drift apart. So it goes by the
// counter, kept within one tick ahead of time.Now.
type timeline struct {
	base  time.Time
	start int64
}

// maxTick is the longest tick of the system's timer, and a little more.
const maxTick = 16 * time.Millisecond

// sync corrects the line: the counter was at ticks when time.Now was now.
func (l *timeline) sync(ticks int64, now time.Time) {
	if l.base.IsZero() {
		l.base, l.start = now, ticks
		return
	}
	switch ahead := l.time(ticks).Sub(now); {
	case ahead < 0:
		l.base = l.base.Add(-ahead)
	case ahead > maxTick:
		l.base = l.base.Add(maxTick - ahead)
	}
}

func (l *timeline) time(ticks int64) time.Time {
	return l.base.Add(time.Duration(min(ticks-l.start, math.MaxInt64/100)) * 100)
}
