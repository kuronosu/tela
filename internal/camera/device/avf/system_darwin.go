package avf

import (
	"errors"
	"fmt"
	"runtime"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/kuronosu/tela/internal/camera/device"
	"github.com/kuronosu/tela/internal/camera/device/convert"
	"github.com/kuronosu/tela/internal/darwin"
	"github.com/kuronosu/tela/internal/darwin/privacy"
	"github.com/kuronosu/tela/internal/video/media"
)

var process struct {
	once   sync.Once
	driver *Driver
}

// Get returns the driver of the process. It loads nothing.
func Get() *Driver {
	process.once.Do(func() { process.driver = newDriver(&mac{}) })
	return process.driver
}

// The functions, checked with the headers of the SDK of macOS 26.5 (CMSampleBuffer.h,
// CMFormatDescription.h, CVBuffer.h, CFBase.h, dispatch/queue.h). The references are
// uintptrs.
var (
	getImageBuffer func(sample uintptr) uintptr // borrowed
	getSubType     func(format uintptr) uint32
	getDimensions  func(format uintptr) uint64 // a CMVideoDimensions: two int32

	copyAttachment func(buffer, key uintptr, mode *uint32) uintptr
	cfEqual        func(a, b uintptr) uint8

	newQueue     func(label string, attributes uintptr) uintptr // 0 is a serial one
	releaseQueue func(queue uintptr)
)

// The constants, NSStrings.
var (
	mediaVideo, builtInType                  darwin.ID
	deviceTypes                              []darwin.ID // in the order of the list
	pixelsKey, widthKey, heightKey, errorKey darwin.ID
	matrixKey, matrix709, matrix2020         darwin.ID
	noteError, noteInterrupted, noteStopped  darwin.ID
	noteConnected, noteDisconnected          darwin.ID
)

// mac is this Mac. What AVFoundation calls is one object, of the one class of the
// package: a function that Objective-C calls is never freed.
type mac struct {
	once     sync.Once
	err      error
	delegate darwin.ID

	mu      sync.Mutex
	changed func()
	running map[darwin.ID]*session // by the AVCaptureVideoDataOutput
}

// load opens the frameworks, once.
func (m *mac) load() error {
	m.once.Do(func() {
		if m.err = darwin.Load(); m.err == nil {
			m.err = darwin.LoadPixelBuffer()
		}
		if m.err == nil {
			m.err = m.bind()
		}
		if m.err != nil {
			m.err = fmt.Errorf("%w: AVFoundation: %w", device.ErrUnsupported, m.err)
		}
	})
	return m.err
}

func (m *mac) bind() (err error) {
	defer func() { // purego panics when a symbol is missing
		if r := recover(); r != nil {
			err = fmt.Errorf("%v", r)
		}
	}()
	defer pool()()
	open := func(path string) uintptr {
		lib, err := purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			panic(err)
		}
		return lib
	}
	framework := func(name string) uintptr { return open("/System/Library/Frameworks/" + name + ".framework/" + name) }
	av, cm, cv, cf := framework("AVFoundation"), framework("CoreMedia"), framework("CoreVideo"), framework("CoreFoundation")
	system := open("/usr/lib/libSystem.B.dylib")
	for _, f := range []struct {
		lib  uintptr
		fn   any
		name string
	}{
		{cm, &getImageBuffer, "CMSampleBufferGetImageBuffer"},
		{cm, &getSubType, "CMFormatDescriptionGetMediaSubType"},
		{cm, &getDimensions, "CMVideoFormatDescriptionGetDimensions"},
		{cv, &copyAttachment, "CVBufferCopyAttachment"},
		{cf, &cfEqual, "CFEqual"},
		{system, &newQueue, "dispatch_queue_create"},
		{system, &releaseQueue, "dispatch_release"},
	} {
		purego.RegisterLibFunc(f.fn, f.lib, f.name)
	}
	for _, c := range []struct {
		lib  uintptr
		id   *darwin.ID
		name string
	}{
		{av, &mediaVideo, "AVMediaTypeVideo"},
		{av, &builtInType, "AVCaptureDeviceTypeBuiltInWideAngleCamera"},
		{cv, &pixelsKey, "kCVPixelBufferPixelFormatTypeKey"},
		{cv, &widthKey, "kCVPixelBufferWidthKey"},
		{cv, &heightKey, "kCVPixelBufferHeightKey"},
		{cv, &matrixKey, "kCVImageBufferYCbCrMatrixKey"},
		{cv, &matrix709, "kCVImageBufferYCbCrMatrix_ITU_R_709_2"},
		{cv, &matrix2020, "kCVImageBufferYCbCrMatrix_ITU_R_2020"},
		{av, &errorKey, "AVCaptureSessionErrorKey"},
		{av, &noteError, "AVCaptureSessionRuntimeErrorNotification"},
		{av, &noteInterrupted, "AVCaptureSessionWasInterruptedNotification"},
		{av, &noteStopped, "AVCaptureSessionDidStopRunningNotification"},
		{av, &noteConnected, "AVCaptureDeviceWasConnectedNotification"},
		{av, &noteDisconnected, "AVCaptureDeviceWasDisconnectedNotification"},
	} {
		if *c.id = constant(c.lib, c.name); *c.id == 0 {
			panic("there is no " + c.name)
		}
	}
	deviceTypes = []darwin.ID{builtInType}
	// macOS 14 has a type for what is outside, and another for an iPhone, which without
	// NSCameraUseContinuityCameraDeviceType in the Info.plist says that it is built in.
	// Before, both are "unknown". Desk View, the desk as an iPhone sees it, is no camera
	// that anybody expects: it is left out.
	if external := constant(av, "AVCaptureDeviceTypeExternal"); external != 0 {
		deviceTypes = append(deviceTypes, external)
		if phone := constant(av, "AVCaptureDeviceTypeContinuityCamera"); phone != 0 {
			deviceTypes = append(deviceTypes, phone)
		}
	} else if unknown := constant(av, "AVCaptureDeviceTypeExternalUnknown"); unknown != 0 {
		deviceTypes = append(deviceTypes, unknown)
	}
	return m.listen()
}

// constant is the NSString of a global of C, 0 when this macOS does not have it.
func constant(lib uintptr, name string) darwin.ID {
	p, err := purego.Dlsym(lib, name)
	if err != nil || p == 0 {
		return 0
	}
	// The double indirection keeps vet's unsafeptr check quiet.
	return darwin.ID(*(*uintptr)(*(*unsafe.Pointer)(unsafe.Pointer(&p))))
}

// pool opens an autorelease pool and returns what ends it, on the same thread.
func pool() func() {
	runtime.LockOSThread()
	p := darwin.PoolPush()
	return func() {
		darwin.PoolPop(p)
		runtime.UnlockOSThread()
	}
}

func send(id darwin.ID, sel string, args ...any) darwin.ID {
	return darwin.Send(id, darwin.Sel(sel), args...)
}

func is(id darwin.ID, sel string, args ...any) bool {
	return darwin.SendBool(id, darwin.Sel(sel), args...)
}

func class(name string) darwin.ID { return darwin.ID(darwin.GetClass(name)) }

func text(id darwin.ID, sel string) string { return darwin.GoString(send(id, sel)) }

func number(v int) darwin.ID { return send(class("NSNumber"), "numberWithInt:", int32(v)) }

func problem(nserr darwin.ID) error {
	domain, code, what := darwin.ErrorInfo(nserr)
	return &failure{domain, code, what}
}

// listen makes the object that AVFoundation calls.
func (m *mac) listen() error {
	m.running = map[darwin.ID]*session{}
	var protocols []string
	if p := "AVCaptureVideoDataOutputSampleBufferDelegate"; darwin.HasProtocol(p) {
		protocols = append(protocols, p)
	}
	note := darwin.Sel("telaNote:")
	c, err := darwin.RegisterClass("TelaCamera", darwin.GetClass("NSObject"), protocols, []darwin.Method{
		{Sel: darwin.Sel("captureOutput:didOutputSampleBuffer:fromConnection:"), Fn: func(_ darwin.ID, _ darwin.SEL, output, sample, _ darwin.ID) {
			m.mu.Lock()
			s := m.running[output]
			m.mu.Unlock()
			if s != nil {
				s.picture(uintptr(sample))
			}
		}},
		{Sel: note, Fn: func(_ darwin.ID, _ darwin.SEL, n darwin.ID) {
			defer pool()()
			m.heard(send(n, "name"), send(n, "object"), send(n, "userInfo"))
		}},
	})
	if err != nil {
		return err
	}
	if m.delegate = send(darwin.ID(c), "new"); m.delegate == 0 {
		return errors.New("there is no delegate")
	}
	center := send(class("NSNotificationCenter"), "defaultCenter")
	for _, name := range []darwin.ID{noteError, noteInterrupted, noteStopped, noteConnected, noteDisconnected} {
		send(center, "addObserver:selector:name:object:", m.delegate, note, name, darwin.ID(0))
	}
	return nil
}

// find returns the sessions that are on and are so: two may have the same camera.
func (m *mac) find(so func(*session) bool) (list []*session) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, s := range m.running {
		if so(s) {
			list = append(list, s)
		}
	}
	return list
}

// heard hears a notification, on the thread that posts it. The object is a session or a
// device.
func (m *mac) heard(name, object, info darwin.ID) {
	named := func(n darwin.ID) bool { return is(name, "isEqualToString:", n) }
	if named(noteConnected) || named(noteDisconnected) {
		if !is(object, "hasMediaType:", mediaVideo) {
			return // a microphone
		}
		if named(noteDisconnected) {
			id := text(object, "uniqueID")
			for _, s := range m.find(func(s *session) bool { return s.id == id }) {
				s.to.failed(&failure{"AVFoundationErrorDomain", wasDisconnected, "the device was disconnected"})
			}
		}
		m.mu.Lock()
		changed := m.changed
		m.mu.Unlock()
		if changed != nil {
			go changed()
		}
		return
	}
	for _, s := range m.find(func(s *session) bool { return s.session == object }) {
		if named(noteError) {
			s.to.failed(problem(send(info, "objectForKey:", errorKey)))
		} else {
			s.to.halted()
		}
	}
}

// allow implements system.
func (m *mac) allow() error {
	if err := m.load(); err != nil {
		return err
	}
	return privacy.Camera.Ask()
}

// follow implements system.
func (m *mac) follow(changed func()) {
	m.mu.Lock()
	m.changed = changed
	m.mu.Unlock()
	// AVFoundation may look for the devices only once somebody asks for them.
	m.cameras()
}

// cameras implements system.
func (m *mac) cameras() ([]camera, error) {
	if err := m.load(); err != nil {
		return nil, err
	}
	defer pool()()
	found := send(class("AVCaptureDeviceDiscoverySession"), "discoverySessionWithDeviceTypes:mediaType:position:",
		darwin.NSArray(deviceTypes...), mediaVideo, 0)
	var list []camera
	for _, d := range darwin.ArrayItems(send(found, "devices")) {
		c := camera{Info: device.Info{ID: text(d, "uniqueID"), Name: text(d, "localizedName")},
			builtIn: is(send(d, "deviceType"), "isEqualToString:", builtInType),
			phone:   is(d, "isContinuityCamera"), // macOS 13
			closed:  is(d, "isSuspended"),
		}
		switch darwin.SendInt(d, darwin.Sel("position")) {
		case 1:
			c.Side = device.Back
		case 2:
			c.Side = device.Front
		}
		list = append(list, c)
	}
	return list, nil
}

// session is an AVCaptureSession, a camera's.
type session struct {
	m      *mac
	id     string
	camera darwin.ID // the AVCaptureDevice
	has    darwin.ID // its AVCaptureDeviceFormats

	to                     sink
	session, input, output darwin.ID
	queue                  uintptr
}

// open implements system.
func (m *mac) open(id string) (source, error) {
	defer pool()()
	d := send(class("AVCaptureDevice"), "deviceWithUniqueID:", darwin.AutoString(id))
	if d == 0 {
		return nil, fmt.Errorf("%w: %q", device.ErrNoCamera, id)
	}
	return &session{m: m, id: id, camera: darwin.Retain(d), has: darwin.Retain(send(d, "formats"))}, nil
}

func ranges(format darwin.ID) []darwin.ID {
	return darwin.ArrayItems(send(format, "videoSupportedFrameRateRanges"))
}

// formats implements source.
func (s *session) formats() (list []format) {
	defer pool()()
	for _, f := range darwin.ArrayItems(s.has) {
		about := uintptr(send(f, "formatDescription"))
		size := getDimensions(about)
		one := format{kind: getSubType(about), width: int(int32(size)), height: int(int32(size >> 32))}
		for _, r := range ranges(f) {
			one.rates = append(one.rates, rates{darwin.SendFloat(r, darwin.Sel("minFrameRate")), darwin.SendFloat(r, darwin.Sel("maxFrameRate"))})
		}
		list = append(list, one)
	}
	return list
}

// start implements source.
func (s *session) start(c choice, to sink) error {
	defer pool()()
	s.to = to
	var nserr darwin.ID
	if s.input = darwin.Retain(send(class("AVCaptureDeviceInput"), "deviceInputWithDevice:error:", s.camera, unsafe.Pointer(&nserr))); s.input == 0 {
		return problem(nserr)
	}
	s.session, s.output = send(class("AVCaptureSession"), "new"), send(class("AVCaptureVideoDataOutput"), "new")
	s.queue = newQueue("dev.telaui.camera", 0)
	if s.session == 0 || s.output == 0 || s.queue == 0 {
		return errSilent
	}
	// The lock is held until the camera runs: a session that starts sets the format of a
	// device that nobody holds (FFmpeg's avfoundation.m does the same).
	if !is(s.camera, "lockForConfiguration:", unsafe.Pointer(&nserr)) {
		return problem(nserr)
	}
	defer send(s.camera, "unlockForConfiguration")
	if err := s.configure(c); err != nil {
		return err
	}
	s.m.mu.Lock()
	s.m.running[s.output] = s
	s.m.mu.Unlock()
	send(s.session, "startRunning")
	if !is(s.session, "isRunning") {
		return errSilent
	}
	return nil
}

func (s *session) configure(c choice) error {
	send(s.session, "beginConfiguration")
	defer send(s.session, "commitConfiguration")
	if !is(s.session, "canAddInput:", s.input) {
		return fmt.Errorf("%w: a session does not take the camera", device.ErrUnsupported)
	}
	send(s.session, "addInput:", s.input)
	if !is(s.session, "canAddOutput:", s.output) {
		return fmt.Errorf("%w: a session gives no pictures of the camera", device.ErrUnsupported)
	}
	send(s.session, "addOutput:", s.output)

	f := darwin.ArrayItems(s.has)[c.format]
	send(s.camera, "setActiveFormat:", f)
	r := ranges(f)[c.rates]
	// The longest duration is left alone, so that a camera may take its time in the dark.
	send(s.camera, "setValue:forKey:", durationIn(r, c.rate), darwin.AutoString("activeVideoMinFrameDuration"))

	var has []uint32
	for _, n := range darwin.ArrayItems(send(s.output, "availableVideoCVPixelFormatTypes")) {
		has = append(has, uint32(darwin.SendUint(n, darwin.Sel("unsignedIntValue"))))
	}
	pixels := c.available(has)
	if pixels == 0 {
		return fmt.Errorf("%w: macOS gives its pictures in none of the pixels that Tela reads", device.ErrUnsupported)
	}
	settings := darwin.NewDictionary()
	darwin.DictionarySet(settings, pixelsKey, send(class("NSNumber"), "numberWithUnsignedInt:", pixels))
	darwin.DictionarySet(settings, widthKey, number(c.width))
	darwin.DictionarySet(settings, heightKey, number(c.height))
	send(s.output, "setVideoSettings:", settings)
	send(s.output, "setAlwaysDiscardsLateVideoFrames:", true)
	send(s.output, "setSampleBufferDelegate:queue:", s.m.delegate, darwin.ID(s.queue))

	// A preview is a mirror, and the pictures of a camera are not.
	if link := send(s.output, "connectionWithMediaType:", mediaVideo); link != 0 && is(link, "isVideoMirroringSupported") {
		send(link, "setAutomaticallyAdjustsVideoMirroring:", false)
		send(link, "setVideoMirrored:", false)
	}
	return nil
}

// durationIn returns the NSValue of a CMTime: how long a picture lasts at a rate of an
// AVFrameRateRange.
func durationIn(r darwin.ID, rate float64) darwin.ID {
	switch (rates{darwin.SendFloat(r, darwin.Sel("minFrameRate")), darwin.SendFloat(r, darwin.Sel("maxFrameRate"))}).end(rate) {
	case atHigh:
		return send(r, "valueForKey:", darwin.AutoString("minFrameDuration"))
	case atLow:
		return send(r, "valueForKey:", darwin.AutoString("maxFrameDuration"))
	}
	return valueOf(durationOf(rate))
}

// valueOf returns the NSValue of a CMTime, a struct without a name for @encode.
func valueOf(t cmTime) darwin.ID {
	encoding := []byte("{?=qiIq}\x00")
	return send(class("NSValue"), "valueWithBytes:objCType:", unsafe.Pointer(&t), unsafe.Pointer(&encoding[0]))
}

// stop implements source. stopRunning returns when the camera is off.
func (s *session) stop() {
	defer pool()()
	if s.session != 0 {
		send(s.session, "stopRunning")
	}
	s.m.mu.Lock()
	delete(s.m.running, s.output)
	s.m.mu.Unlock()
	if s.output != 0 {
		send(s.output, "setSampleBufferDelegate:queue:", darwin.ID(0), darwin.ID(0))
	}
	for _, id := range []darwin.ID{s.output, s.input, s.session, s.has, s.camera} {
		if id != 0 {
			darwin.Release(id)
		}
	}
	if s.queue != 0 {
		releaseQueue(s.queue) // what is on it keeps it until it ends
	}
}

// picture gives a CMSampleBuffer, on the queue.
func (s *session) picture(sample uintptr) {
	defer pool()()
	buffer := getImageBuffer(sample)
	if buffer == 0 {
		return // a sample without a picture
	}
	b := darwin.PixelBuffer(buffer)
	if err := b.Lock(); err != nil {
		s.to.picture(nil, err)
		return
	}
	defer b.Unlock()
	s.to.picture(read(b))
}

// read describes a picture that is locked.
func read(b darwin.PixelBuffer) (*convert.Picture, error) {
	kind := b.Format()
	pixels, f := pixelsOf(kind)
	if pixels != kind {
		return nil, fmt.Errorf("its pixels are %q", []byte{byte(kind >> 24), byte(kind >> 16), byte(kind >> 8), byte(kind)})
	}
	p := &convert.Picture{Format: f, Matrix: matrixOf(uintptr(b)), FullRange: kind == fullRange}
	p.Width, p.Height = b.Size()
	planes, stride := b.Planes()
	copy(p.Planes[:], planes[:])
	copy(p.Stride[:], stride[:])
	return p, nil
}

// matrixOf is what a buffer says of its colors, and BT.601 when it says nothing.
func matrixOf(buffer uintptr) media.Matrix {
	v := copyAttachment(buffer, uintptr(matrixKey), nil)
	if v == 0 {
		return media.MatrixBT601
	}
	defer darwin.CFRelease(v)
	switch {
	case cfEqual(v, uintptr(matrix709)) != 0:
		return media.MatrixBT709
	case cfEqual(v, uintptr(matrix2020)) != 0:
		return media.MatrixBT2020
	}
	return media.MatrixBT601
}
