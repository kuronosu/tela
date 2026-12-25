//go:build android && cgobindings

package camera2

import (
	"context"
	"errors"
	"fmt"
	"runtime/cgo"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"unsafe"

	"github.com/kuronosu/tela/internal/androidcamera"
	"github.com/kuronosu/tela/internal/camera/device"
	"github.com/kuronosu/tela/internal/camera/device/phone"
	"github.com/kuronosu/tela/internal/video/media"
	"github.com/kuronosu/tela/internal/video/planes"
)

// images is how many pictures the reader has: the one that is copied, and two
// for acquireLatestImage to drop one.
const images = 3

var theDriver atomic.Pointer[phone.Driver]

var opened struct {
	sync.Mutex
	d *phone.Driver
}

// Open returns the driver of the phone. It asks for nothing.
func Open() (device.Driver, error) {
	opened.Lock()
	defer opened.Unlock()
	if opened.d != nil {
		return opened.d, nil
	}
	lib, err := cgo.Open[cameraLib]("libcamera2ndk.so")
	if err != nil {
		return nil, fmt.Errorf("%w: %w", device.ErrUnsupported, err)
	}
	s := &system{lib: lib, manager: lib.managerCreate()}
	if s.manager == nil {
		return nil, fmt.Errorf("%w: there is no camera service", device.ErrUnsupported)
	}
	s.space, _ = cgo.Open[spaceLib]("libmediandk.so") // nil before Android 14
	hidden := androidcamera.Listen(s.event)
	d := phone.New(s, hidden)
	theDriver.Store(d)
	opened.d = d
	if hidden != androidcamera.Listen(s.event) { // it changed before there was a driver to tell
		if hidden {
			d.Show()
		} else {
			d.Hide()
		}
	}
	return d, nil
}

// system is the phone.System.
type system struct {
	lib     *cameraLib
	space   *spaceLib
	manager unsafe.Pointer

	mu      sync.Mutex
	waiting []chan androidcamera.Event // for the answer about the permission
}

// event runs on Android's main thread.
func (s *system) event(e androidcamera.Event) {
	switch e {
	case androidcamera.Allowed, androidcamera.Denied, androidcamera.Undeclared:
		s.mu.Lock()
		all := s.waiting
		s.waiting = nil
		s.mu.Unlock()
		for _, c := range all {
			c <- e
		}
	case androidcamera.Hidden:
		if d := theDriver.Load(); d != nil {
			d.Hide()
		}
	case androidcamera.Shown:
		if d := theDriver.Load(); d != nil {
			d.Show()
		}
	}
}

// Allow implements phone.System. The user may take the permission back, and then
// Android ends the process.
func (s *system) Allow(ctx context.Context) error {
	c := make(chan androidcamera.Event, 1)
	s.mu.Lock()
	first := len(s.waiting) == 0
	s.waiting = append(s.waiting, c)
	s.mu.Unlock()
	if first && !androidcamera.Ask() {
		s.event(androidcamera.Undeclared)
		<-c
		return fmt.Errorf("%w: the program has no Activity to ask for it", device.ErrPermission)
	}
	select {
	case e := <-c:
		switch e {
		case androidcamera.Allowed:
			return nil
		case androidcamera.Undeclared:
			return fmt.Errorf("%w: the app was built without CAMERA=\"why the app uses the camera\"", device.ErrPermission)
		}
		return fmt.Errorf("%w: the user said no (Settings, Apps, Permissions)", device.ErrPermission)
	case <-ctx.Done():
		return ctx.Err()
	}
}

// sheet is the characteristics of a camera.
type sheet struct {
	s *system
	p unsafe.Pointer // an ACameraMetadata
}

func (s *system) sheet(id string) (sheet, error) {
	out := new(unsafe.Pointer)
	if code := s.lib.characteristics(s.manager, text(id), unsafe.Pointer(out)); code != 0 {
		return sheet{}, problem("ACameraManager_getCameraCharacteristics", code)
	}
	return sheet{s, *out}, nil
}

func (c sheet) free() { c.s.lib.metadataFree(c.p) }

// values are those of a tag, none when the camera does not have it. They are
// the memory of the sheet.
func values[T uint8 | int32 | int64](c sheet, tag uint32) []T {
	e := new(entry)
	if c.s.lib.metadataEntry(c.p, tag, unsafe.Pointer(e)) != 0 || e.data == nil {
		return nil
	}
	return unsafe.Slice((*T)(e.data), e.count)
}

// Devices implements phone.System. The main camera is the first one of the back,
// whatever the order of the IDs.
func (s *system) Devices() ([]device.Info, error) {
	out := new(unsafe.Pointer)
	if code := s.lib.idList(s.manager, unsafe.Pointer(out)); code != 0 {
		return nil, problem("ACameraManager_getCameraIdList", code)
	}
	defer s.lib.deleteIDList(*out)
	list := (*idList)(*out)
	var all []device.Info
	seen := map[device.Side]int{}
	for i := range int(list.n) {
		id := goText(*(*unsafe.Pointer)(unsafe.Add(list.ids, i*8)))
		c, err := s.sheet(id)
		if err != nil {
			continue // it went away
		}
		pictures := false // or it is one for depth, or infrared
		for _, v := range values[uint8](c, tagCapabilities) {
			pictures = pictures || v == backwardCompatible
		}
		side := device.AnySide
		if f := values[uint8](c, tagFacing); len(f) > 0 {
			switch f[0] {
			case facingFront:
				side = device.Front
			case facingBack:
				side = device.Back
			}
		}
		c.free()
		if pictures {
			all = append(all, device.Info{ID: id, Name: name(side, seen[side]), Side: side})
			seen[side]++
		}
	}
	order := func(i device.Info) int {
		return slices.Index([]device.Side{device.Back, device.Front, device.AnySide}, i.Side)
	}
	slices.SortStableFunc(all, func(a, b device.Info) int { return order(a) - order(b) })
	return all, nil
}

// Follow implements phone.System. The system also calls when an app takes a
// camera or gives it back.
func (s *system) Follow() { s.lib.registerAvailability(s.manager, unsafe.Pointer(onList())) }

// formats are the sizes of the camera, and the ranges of its rates.
func (c sheet) formats() (all []phone.Format, rates []phone.Rate) {
	fastest := map[[2]int64]float64{}
	d := values[int64](c, tagFrameDurations)
	for ; len(d) >= 4; d = d[4:] {
		if d[0] == formatYUV && d[3] > 0 {
			fastest[[2]int64{d[1], d[2]}] = 1e9 / float64(d[3])
		}
	}
	v := values[int32](c, tagSizes)
	for ; len(v) >= 4; v = v[4:] {
		const output = 0
		if v[0] != formatYUV || v[3] != output {
			continue
		}
		high := fastest[[2]int64{int64(v[1]), int64(v[2])}]
		if high == 0 {
			high = 30
		}
		all = append(all, phone.Format{Width: int(v[1]), Height: int(v[2]), Rates: []phone.Rate{{Low: 1, High: high}}})
	}
	r := values[int32](c, tagRateRanges)
	for ; len(r) >= 2; r = r[2:] {
		rates = append(rates, phone.Rate{Low: float64(r[0]), High: float64(r[1])})
	}
	return all, rates
}

// camera is one that is on.
type camera struct {
	s       *system
	id      uintptr
	feed    *phone.Feed
	front   device.Side
	sensor  int
	reader  unsafe.Pointer // an AImageReader
	device  unsafe.Pointer // an ACameraDevice
	session unsafe.Pointer // an ACameraCaptureSession
	from    *source        // of the reader's thread
}

// source is what C fills in for a picture.
type source struct {
	image, data unsafe.Pointer
	number      int32
	crop        [4]int32
}

// cameras are those that are on, by the number that the callbacks get: one may
// be on its way when a camera stops.
var cameras struct {
	sync.Mutex
	last uintptr
	all  map[uintptr]*camera
}

func running(id uintptr) *camera {
	cameras.Lock()
	defer cameras.Unlock()
	return cameras.all[id]
}

// Start implements phone.System.
func (s *system) Start(info device.Info, cfg device.Config, feed *phone.Feed) (phone.Running, error) {
	about, err := s.sheet(info.ID)
	if err != nil {
		return nil, err
	}
	defer about.free()
	formats, rates := about.formats()
	best, rate := phone.Best(formats, cfg)
	if best < 0 {
		return nil, fmt.Errorf("%w: the camera gives no pictures in YUV", device.ErrUnsupported)
	}
	c := &camera{s: s, feed: feed, front: info.Side, from: new(source)}
	if v := values[int32](about, tagOrientation); len(v) > 0 {
		c.sensor = int(v[0])
	}
	cameras.Lock()
	if cameras.all == nil {
		cameras.all = map[uintptr]*camera{}
	}
	cameras.last++
	c.id = cameras.last
	cameras.all[c.id] = c
	cameras.Unlock()
	if err := c.start(info.ID, formats[best], rates, rate, about); err != nil {
		c.Stop()
		return nil, err
	}
	return c, nil
}

func (c *camera) start(id string, f phone.Format, rates []phone.Rate, rate float64, about sheet) error {
	lib := c.s.lib
	out := new(unsafe.Pointer) // what C makes: not on a stack that moves
	if code := readerNew(int32(f.Width), int32(f.Height), formatYUV, images, unsafe.Pointer(out)); code != 0 {
		return fmt.Errorf("%w: AImageReader_new: error %d", device.ErrUnsupported, code)
	}
	c.reader = *out
	readerListen(c.reader, unsafe.Pointer(onImage(c.id)))
	if code := readerWindow(c.reader, unsafe.Pointer(out)); code != 0 {
		return fmt.Errorf("%w: AImageReader_getWindow: error %d", device.ErrUnsupported, code)
	}
	window := *out // the reader's
	if code := lib.openCamera(c.s.manager, text(id), unsafe.Pointer(onDevice(c.id)), unsafe.Pointer(out)); code != 0 {
		return problem("ACameraManager_openCamera", code)
	}
	c.device = *out

	*out = nil
	if code := lib.createRequest(c.device, templateRecord, unsafe.Pointer(out)); code != 0 {
		return problem("ACameraDevice_createCaptureRequest", code)
	}
	request := *out
	defer lib.requestFree(request)
	if code := lib.targetCreate(window, unsafe.Pointer(out)); code != 0 {
		return problem("ACameraOutputTarget_create", code)
	}
	target := *out
	defer lib.targetFree(target)
	if code := lib.requestAddTarget(request, target); code != 0 {
		return problem("ACaptureRequest_addTarget", code)
	}
	// Without these the template's stay.
	if i := phone.BestRate(rates, rate); i >= 0 {
		r := &[2]int32{int32(rates[i].Low), int32(rates[i].High)}
		lib.requestSetI32(request, tagRateRange, 2, unsafe.Pointer(r))
	}
	for _, m := range values[uint8](about, tagFocusModes) {
		if m == continuousVideo {
			mode := new(uint8)
			*mode = m
			lib.requestSetU8(request, tagFocus, 1, unsafe.Pointer(mode))
		}
	}

	if code := lib.outputCreate(window, unsafe.Pointer(out)); code != 0 {
		return problem("ACaptureSessionOutput_create", code)
	}
	output := *out
	defer lib.outputFree(output)
	if code := lib.containerCreate(unsafe.Pointer(out)); code != 0 {
		return problem("ACaptureSessionOutputContainer_create", code)
	}
	container := *out
	defer lib.containerFree(container)
	if code := lib.containerAdd(container, output); code != 0 {
		return problem("ACaptureSessionOutputContainer_add", code)
	}
	if code := lib.createSession(c.device, container, unsafe.Pointer(onSession()), unsafe.Pointer(out)); code != 0 {
		return problem("ACameraDevice_createCaptureSession", code)
	}
	c.session = *out
	*out = request // C.sessionRepeat takes a list of them, of C's memory
	if code := lib.sessionRepeat(c.session, nil, 1, unsafe.Pointer(out), nil); code != 0 {
		return problem("ACameraCaptureSession_setRepeatingRequest", code)
	}
	return nil
}

// Stop implements phone.Running. It is not called from a callback, whose thread
// it waits for.
func (c *camera) Stop() {
	cameras.Lock()
	delete(cameras.all, c.id)
	cameras.Unlock()
	if c.session != nil {
		c.s.lib.sessionClose(c.session)
	}
	if c.device != nil {
		c.s.lib.deviceClose(c.device)
	}
	if c.reader != nil {
		readerDelete(c.reader)
	}
}

// image takes the newest picture, on the thread of the reader, and drops those
// before it.
func (c *camera) image(reader unsafe.Pointer) {
	x := c.from
	x.image = nil
	if readerLatest(reader, unsafe.Pointer(&x.image)) != 0 || x.image == nil {
		return // the call before took it
	}
	image := x.image
	defer imageDelete(image)
	c.feed.Picture(func(m *media.Frame, pool *planes.Pool) error {
		p, err := c.read(image)
		if err != nil {
			return err
		}
		return p.copy(m, pool, phone.Quarters(c.sensor, androidcamera.Screen(), c.front))
	})
}

// read finds the planes of an AImage, in its memory.
func (c *camera) read(image unsafe.Pointer) (*picture, error) {
	x := c.from
	p := &picture{}
	number := func(what string, code int32) (int, error) {
		if code != 0 {
			return 0, errors.New(what + ": error " + strconv.Itoa(int(code)))
		}
		return int(x.number), nil
	}
	if code := imageCrop(image, unsafe.Pointer(&x.crop)); code != 0 {
		return nil, fmt.Errorf("AImage_getCropRect: error %d", code)
	}
	p.left, p.top = int(x.crop[0]), int(x.crop[1])
	p.width, p.height = int(x.crop[2])-p.left, int(x.crop[3])-p.top
	if c.s.space != nil {
		x.number = 0
		if c.s.space.imageSpace(image, unsafe.Pointer(&x.number)) == 0 {
			p.space = x.number
		}
	}
	var data [3][]byte
	var strides, steps [3]int
	for i := range data {
		x.data = nil
		n, err := number("AImage_getPlaneData", imageData(image, int32(i), unsafe.Pointer(&x.data), unsafe.Pointer(&x.number)))
		if err != nil {
			return nil, err
		}
		if x.data == nil || n <= 0 {
			return nil, fmt.Errorf("the plane %d has no data", i)
		}
		data[i] = unsafe.Slice((*byte)(x.data), n)
		if strides[i], err = number("AImage_getPlaneRowStride", imageRowStride(image, int32(i), unsafe.Pointer(&x.number))); err != nil {
			return nil, err
		}
		if steps[i], err = number("AImage_getPlanePixelStride", imagePixelStride(image, int32(i), unsafe.Pointer(&x.number))); err != nil {
			return nil, err
		}
	}
	if steps[0] != 1 || steps[1] != steps[2] || strides[1] != strides[2] {
		return nil, fmt.Errorf("planes with samples %v bytes apart and rows %v", steps, strides)
	}
	p.y, p.yStride, p.stride, p.step = data[0], strides[0], strides[1], steps[1]
	p.uv = [2][]byte(data[1:])
	if p.step == 2 {
		// Each plane ends before the last sample of the other.
		u, v := unsafe.Pointer(&p.uv[0][0]), unsafe.Pointer(&p.uv[1][0])
		p.v = int(uintptr(v) - uintptr(u))
		first, n := u, max(len(p.uv[0]), p.v+len(p.uv[1]))
		if p.v < 0 {
			p.u, p.v = -p.v, 0
			first, n = v, max(len(p.uv[1]), p.u+len(p.uv[0]))
		}
		if p.u+p.v == 1 { // or it is nothing that is known, and not all of it may be there
			p.chroma = unsafe.Slice((*byte)(first), n)
		}
	}
	return p, nil
}
