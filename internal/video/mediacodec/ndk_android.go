//go:build android && cgobindings

package mediacodec

import "C"

import (
	"errors"
	"runtime"
	"strings"
	"time"
	"unsafe"

	"github.com/kuronosu/tela/internal/video/aac"
	"github.com/kuronosu/tela/internal/video/media"
)

// Video returns the decoders of the device. It makes none.
func Video() media.Platform { return driver(ndk{}).Platform() }

// Sound makes the decoder of a track, for aac.SetSystem.
func Sound(p aac.Params) (aac.Codec, error) { return openSound(ndk{}, p) }

// media/NdkMediaCodec.h and NdkMediaFormat.h, of API 21 but for getName,
// releaseName and getRect, of 28. An int32 is a media_status_t, 0 for success,
// and a uint8 a bool.

//cgo:func codecCreate C.AMediaCodec_createDecoderByType "libmediandk.so"
//cgo:func codecCreateByName C.AMediaCodec_createCodecByName "libmediandk.so"
//cgo:func codecDelete C.AMediaCodec_delete "libmediandk.so"
//cgo:func codecConfigure C.AMediaCodec_configure "libmediandk.so"
//cgo:func codecStart C.AMediaCodec_start "libmediandk.so"
//cgo:func codecStop C.AMediaCodec_stop "libmediandk.so"
//cgo:func codecFlush C.AMediaCodec_flush "libmediandk.so"
//cgo:func codecInputBuffer C.AMediaCodec_getInputBuffer "libmediandk.so"
//cgo:func codecOutputBuffer C.AMediaCodec_getOutputBuffer "libmediandk.so"
//cgo:func codecDequeueInput C.AMediaCodec_dequeueInputBuffer "libmediandk.so"
//cgo:func codecQueueInput C.AMediaCodec_queueInputBuffer "libmediandk.so"
//cgo:func codecDequeueOutput C.AMediaCodec_dequeueOutputBuffer "libmediandk.so"
//cgo:func codecOutputFormat C.AMediaCodec_getOutputFormat "libmediandk.so"
//cgo:func codecReleaseOutput C.AMediaCodec_releaseOutputBuffer "libmediandk.so"
//cgo:func codecGetName C.AMediaCodec_getName "libmediandk.so"
//cgo:func codecReleaseName C.AMediaCodec_releaseName "libmediandk.so"
//cgo:func formatNew C.AMediaFormat_new "libmediandk.so"
//cgo:func formatDelete C.AMediaFormat_delete "libmediandk.so"
//cgo:func formatGetInt32 C.AMediaFormat_getInt32 "libmediandk.so"
//cgo:func formatGetBuffer C.AMediaFormat_getBuffer "libmediandk.so"
//cgo:func formatGetRect C.AMediaFormat_getRect "libmediandk.so"
//cgo:func formatSetInt32 C.AMediaFormat_setInt32 "libmediandk.so"
//cgo:func formatSetString C.AMediaFormat_setString "libmediandk.so"
//cgo:func formatSetBuffer C.AMediaFormat_setBuffer "libmediandk.so"

func codecCreate(mime unsafe.Pointer) unsafe.Pointer
func codecCreateByName(name unsafe.Pointer) unsafe.Pointer
func codecDelete(c unsafe.Pointer) int32
func codecConfigure(c, format, window, crypto unsafe.Pointer, flags uint32) int32
func codecStart(c unsafe.Pointer) int32
func codecStop(c unsafe.Pointer) int32
func codecFlush(c unsafe.Pointer) int32
func codecInputBuffer(c unsafe.Pointer, i uint64, size unsafe.Pointer) unsafe.Pointer
func codecOutputBuffer(c unsafe.Pointer, i uint64, size unsafe.Pointer) unsafe.Pointer
func codecDequeueInput(c unsafe.Pointer, timeout int64) int64
func codecQueueInput(c unsafe.Pointer, i uint64, offset int64, size, time uint64, flags uint32) int32
func codecDequeueOutput(c, info unsafe.Pointer, timeout int64) int64
func codecOutputFormat(c unsafe.Pointer) unsafe.Pointer
func codecReleaseOutput(c unsafe.Pointer, i uint64, render uint8) int32
func codecGetName(c, name unsafe.Pointer) int32
func codecReleaseName(c, name unsafe.Pointer)
func formatNew() unsafe.Pointer
func formatDelete(f unsafe.Pointer) int32
func formatGetInt32(f, name, out unsafe.Pointer) uint8
func formatGetBuffer(f, name, data, size unsafe.Pointer) uint8
func formatGetRect(f, name, left, top, right, bottom unsafe.Pointer) uint8
func formatSetInt32(f, name unsafe.Pointer, v int32)
func formatSetString(f, name, v unsafe.Pointer)
func formatSetBuffer(f, name, data unsafe.Pointer, size uint64)

const (
	infoTryAgain       = -1 // AMEDIACODEC_INFO_TRY_AGAIN_LATER
	infoFormatChanged  = -2 // AMEDIACODEC_INFO_OUTPUT_FORMAT_CHANGED
	infoBuffersChanged = -3 // AMEDIACODEC_INFO_OUTPUT_BUFFERS_CHANGED
)

// bufferInfo is an AMediaCodecBufferInfo.
type bufferInfo struct {
	offset, size int32
	at           int64
	flags        uint32
}

// text is a C string, which has to be kept alive until C returns: its functions
// copy what they keep.
func text(s string) unsafe.Pointer {
	b := append([]byte(s), 0)
	return unsafe.Pointer(&b[0])
}

func check(call string, code int32) error {
	if code == 0 {
		return nil
	}
	return &status{call, int(code)}
}

// ndk is the system.
type ndk struct{}

func (ndk) open(name, mime string, fields []field) (device, error) {
	var c unsafe.Pointer
	if name != "" {
		c = codecCreateByName(text(name))
	} else {
		c = codecCreate(text(mime))
	}
	if c == nil {
		return nil, errNone
	}
	f := formatNew()
	defer formatDelete(f)
	for _, v := range fields {
		switch x := v.value.(type) {
		case int32:
			formatSetInt32(f, text(v.key), x)
		case string:
			formatSetString(f, text(v.key), text(x))
		case []byte:
			if len(x) > 0 {
				formatSetBuffer(f, text(v.key), unsafe.Pointer(&x[0]), uint64(len(x)))
				runtime.KeepAlive(x)
			}
		}
	}
	err := check("AMediaCodec_configure", codecConfigure(c, f, nil, nil, 0))
	if err == nil {
		err = check("AMediaCodec_start", codecStart(c))
	}
	if err != nil {
		codecDelete(c)
		return nil, err
	}
	// The addresses of what C fills in must not be on a stack that moves.
	return &mediaCodec{c: c, box: new(box)}, nil
}

type box struct {
	info    bufferInfo
	size    uint64
	pointer unsafe.Pointer
	rect    [4]int32
}

// mediaCodec is an AMediaCodec.
type mediaCodec struct {
	c   unsafe.Pointer
	box *box
}

func (m *mediaCodec) name() string {
	m.box.pointer = nil
	if codecGetName(m.c, unsafe.Pointer(&m.box.pointer)) != 0 || m.box.pointer == nil {
		return ""
	}
	p := m.box.pointer
	defer codecReleaseName(m.c, p)
	var s strings.Builder
	for i := range 256 {
		c := *(*byte)(unsafe.Add(p, i))
		if c == 0 {
			break
		}
		s.WriteByte(c)
	}
	return s.String()
}

func (m *mediaCodec) input(wait time.Duration) (int, []byte, error) {
	i := codecDequeueInput(m.c, wait.Microseconds())
	switch {
	case i == infoTryAgain:
		return -1, nil, nil
	case i < 0:
		return -1, nil, &status{"AMediaCodec_dequeueInputBuffer", int(i)}
	}
	p := codecInputBuffer(m.c, uint64(i), unsafe.Pointer(&m.box.size))
	if p == nil {
		return -1, nil, errors.New("AMediaCodec_getInputBuffer: there is no buffer")
	}
	return int(i), unsafe.Slice((*byte)(p), int(m.box.size)), nil
}

func (m *mediaCodec) queue(i, n int, at int64, flags uint32) error {
	return check("AMediaCodec_queueInputBuffer", codecQueueInput(m.c, uint64(i), 0, uint64(n), uint64(at), flags))
}

func (m *mediaCodec) output(wait time.Duration) (output, error) {
	i := codecDequeueOutput(m.c, unsafe.Pointer(&m.box.info), wait.Microseconds())
	switch {
	case i == infoTryAgain:
		return output{i: -1}, nil
	case i == infoFormatChanged:
		return output{i: -1, format: true}, nil
	case i == infoBuffersChanged:
		return m.output(0)
	case i < 0:
		return output{i: -1}, &status{"AMediaCodec_dequeueOutputBuffer", int(i)}
	}
	info := m.box.info
	o := output{i: int(i), at: info.at, flags: info.flags}
	if info.size > 0 {
		// The address is that of the data already: the offset is not to be
		// added (AMediaCodec_getOutputBuffer).
		p := codecOutputBuffer(m.c, uint64(i), unsafe.Pointer(&m.box.size))
		if n := min(int(m.box.size)-int(info.offset), int(info.size)); p != nil && n > 0 {
			o.b = unsafe.Slice((*byte)(p), n)
		}
	}
	return o, nil
}

func (m *mediaCodec) release(i int) error {
	return check("AMediaCodec_releaseOutputBuffer", codecReleaseOutput(m.c, uint64(i), 0))
}

func (m *mediaCodec) layout() layout {
	f := codecOutputFormat(m.c)
	if f == nil {
		return layout{}
	}
	defer formatDelete(f)
	l := layout{width: m.int(f, "width"), height: m.int(f, "height"), color: m.int(f, "color-format"),
		stride: m.int(f, "stride"), slice: m.int(f, "slice-height"),
		standard: m.int(f, "color-standard"), colorRange: m.int(f, "color-range")}
	r := &m.box.rect
	*r = [4]int32{}
	if formatGetRect(f, text("crop"), unsafe.Pointer(&r[0]), unsafe.Pointer(&r[1]), unsafe.Pointer(&r[2]), unsafe.Pointer(&r[3])) != 0 {
		l.crop = r[2] >= r[0] && r[3] >= r[1] && r[2] > 0 && r[3] > 0
		l.left, l.top, l.right, l.bottom = int(r[0]), int(r[1]), int(r[2]), int(r[3])
	}
	m.box.pointer = nil
	if formatGetBuffer(f, text("image-data"), unsafe.Pointer(&m.box.pointer), unsafe.Pointer(&m.box.size)) != 0 && m.box.pointer != nil {
		l.image = append([]byte(nil), unsafe.Slice((*byte)(m.box.pointer), int(m.box.size))...)
	}
	return l
}

func (m *mediaCodec) sound() (rate, channels, encoding int) {
	f := codecOutputFormat(m.c)
	if f == nil {
		return 0, 0, 0
	}
	defer formatDelete(f)
	return m.int(f, "sample-rate"), m.int(f, "channel-count"), m.int(f, "pcm-encoding")
}

// int is an int32 of a format, 0 when it has none.
func (m *mediaCodec) int(f unsafe.Pointer, key string) int {
	v := &m.box.rect[0]
	*v = 0
	if formatGetInt32(f, text(key), unsafe.Pointer(v)) == 0 {
		return 0
	}
	return int(*v)
}

func (m *mediaCodec) flush() error { return check("AMediaCodec_flush", codecFlush(m.c)) }

func (m *mediaCodec) close() {
	codecStop(m.c)
	codecDelete(m.c)
}
