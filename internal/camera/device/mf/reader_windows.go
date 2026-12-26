package mf

import (
	"errors"
	"runtime"
	"sync"
	"syscall"
	"unsafe"

	"github.com/kuronosu/tela/internal/camera/device/convert"
	"github.com/kuronosu/tela/internal/mfapi"
	"github.com/kuronosu/tela/internal/video/media"
)

// The indexes of the methods, from mfidl.h and mfreadwrite.h.
const (
	sourceShutdown = 12

	readerSetStreamSelection  = 4
	readerGetNativeMediaType  = 5
	readerGetCurrentMediaType = 6
	readerSetCurrentMediaType = 7
	readerReadSample          = 9
	readerSetNativeMediaType  = 13 // of IMFSourceReaderEx

	firstVideoStream = 0xfffffffc
	allStreams       = 0xfffffffe

	flagError              = 0x1
	flagEndOfStream        = 0x2
	flagCurrentTypeChanged = 0x20
)

var (
	attrAsyncCallback = mfapi.GUID{Data1: 0x1e3dbeac, Data2: 0xbb43, Data3: 0x4c35, Data4: [8]byte{0xb5, 0x07, 0xcd, 0x64, 0x44, 0x64, 0xc9, 0x65}} // MF_SOURCE_READER_ASYNC_CALLBACK

	iidIMFSourceReaderEx       = mfapi.GUID{Data1: 0x7b981cf0, Data2: 0x560e, Data3: 0x4116, Data4: [8]byte{0x98, 0x75, 0xb0, 0x99, 0x89, 0x5f, 0x23, 0xd7}}
	iidIMFSourceReaderCallback = mfapi.GUID{Data1: 0xdeec8d99, Data2: 0xfa1d, Data3: 0x4d82, Data4: [8]byte{0x84, 0xc2, 0x2c, 0x89, 0x69, 0x94, 0x48, 0x67}}
	iidIUnknown                = mfapi.GUID{Data4: [8]byte{0xc0, 0, 0, 0, 0, 0, 0, 0x46}}
)

// formats are those that Tela reads. The names of RGB are of a number, from the highest
// byte of a pixel to the lowest.
var formats = []struct {
	subtype mfapi.GUID
	format  convert.Format
}{
	{mfapi.FourCC("I420"), convert.I420}, {mfapi.FourCC("IYUV"), convert.I420}, {mfapi.FourCC("NV12"), convert.NV12},
	{mfapi.FourCC("YUY2"), convert.YUYV}, {mfapi.FourCC("UYVY"), convert.UYVY},
	{mfapi.FourCC("\x16\x00\x00\x00"), convert.BGRx}, {mfapi.FourCC("\x15\x00\x00\x00"), convert.BGRx}, // MFVideoFormat_RGB32 and ARGB32
	{mfapi.FourCC("\x14\x00\x00\x00"), convert.BGR}, // MFVideoFormat_RGB24
	{mfapi.FourCC("MJPG"), convert.MJPEG}, {mfapi.FourCC("H264"), convert.H264},
}

// formatOf is the format of a media type.
func formatOf(t mfapi.MediaType) (convert.Format, bool) {
	g := t.GUID(&mfapi.Subtype)
	for _, f := range formats {
		if f.subtype == g {
			return f.format, true
		}
	}
	return 0, false
}

// reader is a source over an IMFSourceReader, in its asynchronous mode. The
// synchronous one waits in ReadSample, and nothing in the documentation says what
// ends that wait: here the wait is Go's, and what comes after it is dropped.
type reader struct {
	media  mfapi.Object // IMFMediaSource
	reader mfapi.Object // IMFSourceReaderEx
	sink   *sink
	native []uint32 // the indexes of the media types of modes
}

// newReader reads a media source, which it takes.
func newReader(source mfapi.Object) (_ *reader, err error) {
	r := &reader{media: source, sink: newSink()}
	defer func() {
		if err != nil {
			r.shut()
			r.free()
		}
	}()
	a, err := mfapi.NewAttributes()
	if err != nil {
		return nil, err
	}
	defer a.Release()
	if err := a.SetObject(&attrAsyncCallback, r.sink.object()); err != nil {
		return nil, err
	}
	var p mfapi.Object
	hr, _, _ := procMFCreateSourceReaderFromMediaSource.Call(uintptr(source), uintptr(a.Object), uintptr(unsafe.Pointer(&p)))
	if err := mfapi.HRESULT(hr).Check("MFCreateSourceReaderFromMediaSource"); err != nil {
		return nil, err
	}
	r.reader = p.Query(&iidIMFSourceReaderEx)
	p.Release()
	if r.reader == 0 {
		return nil, mfapi.ENoInterface.Check("IMFSourceReaderEx")
	}
	// The others of a camera, as that of its photos, would run for nothing.
	r.reader.Call(readerSetStreamSelection, allStreams, 0)
	return r, r.reader.Call(readerSetStreamSelection, firstVideoStream, 1).Check("IMFSourceReader::SetStreamSelection")
}

// mediaType returns the native media type of an index, to release.
func (r *reader) mediaType(i uint32) (t mfapi.MediaType, err error) {
	return t, r.reader.Call(readerGetNativeMediaType, firstVideoStream, uintptr(i), uintptr(unsafe.Pointer(&t.Object))).Check("IMFSourceReader::GetNativeMediaType")
}

func (r *reader) modes() (list []convert.Mode, err error) {
	r.native = nil
	for i := uint32(0); ; i++ {
		t, err := r.mediaType(i)
		if errors.Is(err, mfapi.ENoMoreTypes) {
			return list, nil
		} else if err != nil {
			return nil, err
		}
		w, h := t.Pair(&mfapi.FrameSize)
		if f, ok := formatOf(t); ok && w != 0 && h != 0 {
			m := convert.Mode{Format: f, Width: int(w), Height: int(h)}
			if num, den := t.Pair(&mfapi.FrameRate); den != 0 {
				m.Rate = float64(num) / float64(den)
			}
			list = append(list, m)
			r.native = append(r.native, i)
		}
		t.Release()
	}
}

func (r *reader) choose(i int) (l layout, err error) {
	t, err := r.mediaType(r.native[i])
	if err != nil {
		return l, err
	}
	defer t.Release()
	var flags uint32
	if err := r.reader.Call(readerSetNativeMediaType, firstVideoStream, uintptr(t.Object), uintptr(unsafe.Pointer(&flags))).Check("IMFSourceReaderEx::SetNativeMediaType"); err != nil {
		return l, err
	}
	if f, _ := formatOf(t); f == convert.MJPEG || f == convert.H264 { // the reader decodes them
		nv12, err := mfapi.NewVideoType(mfapi.FourCC("NV12"))
		if err != nil {
			return l, err
		}
		defer nv12.Release()
		t = nv12
	}
	if err := r.reader.Call(readerSetCurrentMediaType, firstVideoStream, 0, uintptr(t.Object)).Check("IMFSourceReader::SetCurrentMediaType"); err != nil {
		return l, err
	}
	return r.layout()
}

func (r *reader) layout() (l layout, err error) {
	var t mfapi.MediaType
	if err := r.reader.Call(readerGetCurrentMediaType, firstVideoStream, uintptr(unsafe.Pointer(&t.Object))).Check("IMFSourceReader::GetCurrentMediaType"); err != nil {
		return l, err
	}
	defer t.Release()
	f, ok := formatOf(t)
	if !ok {
		return l, mfapi.EInvalidMediaType.Check("the format of the pictures")
	}
	w, h := t.Pair(&mfapi.FrameSize)
	l.Format, l.Width, l.Height = f, int(w), int(h)
	l.stride = int(int32(t.UINT32(&mfapi.Stride)))
	switch { // as MFGetStrideForBitmapInfoHeader: from the bottom up, in words
	case l.stride != 0:
	case f == convert.BGRx:
		l.stride = -4 * l.Width
	case f == convert.BGR:
		l.stride = -((3*l.Width + 3) &^ 3)
	}
	if x, y, w, h, ok := t.Aperture(); ok && x == 0 && y == 0 {
		l.shownWide, l.shownTall = w, h
	}
	l.Matrix, l.FullRange = colors(t.UINT32(&mfapi.YUVMatrix), t.UINT32(&mfapi.NominalRange))
	return l, nil
}

// colors are those of the samples, by MFVideoTransferMatrix and MFNominalRange.
func colors(matrix, nominal uint32) (m media.Matrix, full bool) {
	m = media.MatrixBT601 // that of a webcam that does not say it
	switch matrix {
	case 1, 3: // SMPTE 240M's is nearly BT.709's
		m = media.MatrixBT709
	case 4, 5:
		m = media.MatrixBT2020
	}
	return m, nominal == 1
}

func (r *reader) ask() error {
	return r.reader.Call(readerReadSample, firstVideoStream, 0, 0, 0, 0, 0).Check("IMFSourceReader::ReadSample")
}

func (r *reader) arrived() <-chan answer { return r.sink.answers }

// shut implements source: a camera that is shut down gives its device back.
func (r *reader) shut() {
	if r.media != 0 {
		r.media.Call(sourceShutdown)
	}
}

func (r *reader) free() {
	r.sink.close()
	r.reader.Release()
	r.media.Release()
	r.sink.release()
	r.reader, r.media = 0, 0
}

// sample is a picture.
type sample struct {
	mfapi.Sample
	memory mfapi.Memory
}

func (s *sample) lock(l *layout) (mem []byte, stride int, err error) {
	if s.memory, err = s.Sample.Lock(l.Format != convert.MJPEG); err != nil {
		return nil, 0, err
	}
	m := &s.memory
	switch {
	case m.Pitch == 0:
		return m.Bytes, l.stride, nil
	case m.Pitch > 0:
		return m.Bytes[m.Top:], m.Pitch, nil
	}
	first := m.Top + m.Pitch*(l.Height-1)
	if first < 0 {
		return nil, 0, errors.New("the picture begins before its memory")
	}
	return m.Bytes[first:], m.Pitch, nil
}

func (s *sample) free() {
	s.memory.Unlock()
	s.Release()
}

// ---- IMFSourceReaderCallback ----

// sink is the object that the reader calls with each picture, on a thread of its own.
// Its first field is what COM sees of it. It is in sinks, and pinned, until the last
// reference is given back, which may be after the stream closed.
type sink struct {
	vtbl    uintptr
	pin     runtime.Pinner
	answers chan answer // one at most: there is one for each ask

	mu     sync.Mutex
	refs   int
	closed bool
}

var sinks = struct {
	sync.Mutex
	all map[uintptr]*sink
}{all: map[uintptr]*sink{}}

func newSink() *sink {
	fillSinkVtbl()
	s := &sink{vtbl: uintptr(unsafe.Pointer(&sinkVtbl)), answers: make(chan answer, 1), refs: 1}
	s.pin.Pin(s)
	sinks.Lock()
	defer sinks.Unlock()
	sinks.all[uintptr(s.object())] = s
	return s
}

func sinkOf(this uintptr) *sink {
	sinks.Lock()
	defer sinks.Unlock()
	return sinks.all[this]
}

func (s *sink) object() mfapi.Object { return mfapi.Object(unsafe.Pointer(s)) }

func (s *sink) count(n int) uintptr {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.refs += n; s.refs == 0 {
		sinks.Lock()
		delete(sinks.all, uintptr(s.object()))
		sinks.Unlock()
		s.pin.Unpin()
	}
	return uintptr(s.refs)
}

func (s *sink) release() { s.count(-1) }

// close drops the answer that nobody took, and those that still come.
func (s *sink) close() {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	select {
	case a := <-s.answers:
		if a.picture != nil {
			a.picture.free()
		}
	default:
	}
}

// onReadSample takes what came of a ReadSample. The picture is the caller's.
func (s *sink) onReadSample(hr mfapi.HRESULT, flags uint32, p mfapi.Object) {
	a := answer{changed: flags&flagCurrentTypeChanged != 0}
	switch {
	case hr.Failed():
		a.err = hr
	case flags&(flagError|flagEndOfStream) != 0:
		a.err = mfapi.EShutdown // a camera has no end
	case p != 0:
		p.AddRef()
		a.picture = &sample{Sample: mfapi.Sample{Attributes: mfapi.Attributes{Object: p}}}
	}
	s.mu.Lock()
	if !s.closed {
		select {
		case s.answers <- a:
			a.picture = nil
		default: // one that was not asked for
		}
	}
	s.mu.Unlock()
	if a.picture != nil {
		a.picture.free()
	}
}

var sinkVtbl [6]uintptr

var fillSinkVtbl = sync.OnceFunc(func() {
	onReadSample := syscall.NewCallback(func(this, hr, stream, flags, time, sample uintptr) uintptr {
		if s := sinkOf(this); s != nil {
			s.onReadSample(mfapi.HRESULT(uint32(hr)), uint32(flags), mfapi.Object(sample))
		}
		return 0
	})
	if unsafe.Sizeof(uintptr(0)) == 4 { // the time takes two words
		onReadSample = syscall.NewCallback(func(this, hr, stream, flags, time, high, sample uintptr) uintptr {
			if s := sinkOf(this); s != nil {
				s.onReadSample(mfapi.HRESULT(uint32(hr)), uint32(flags), mfapi.Object(sample))
			}
			return 0
		})
	}
	sinkVtbl = [6]uintptr{
		syscall.NewCallback(func(this, riid, out uintptr) uintptr {
			if out == 0 || riid == 0 {
				return uintptr(mfapi.EPointer)
			}
			p := (*uintptr)(mfapi.Pointer(out))
			*p = 0
			s := sinkOf(this)
			if iid := *(*mfapi.GUID)(mfapi.Pointer(riid)); s == nil || iid != iidIUnknown && iid != iidIMFSourceReaderCallback {
				return uintptr(mfapi.ENoInterface)
			}
			s.count(1)
			*p = this
			return 0
		}),
		syscall.NewCallback(func(this uintptr) uintptr {
			if s := sinkOf(this); s != nil {
				return s.count(1)
			}
			return 0
		}),
		syscall.NewCallback(func(this uintptr) uintptr {
			if s := sinkOf(this); s != nil {
				return s.count(-1)
			}
			return 0
		}),
		onReadSample,
		syscall.NewCallback(func(this, stream uintptr) uintptr { return 0 }),        // OnFlush
		syscall.NewCallback(func(this, stream, event uintptr) uintptr { return 0 }), // OnEvent
	}
})
