package avcapture

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/kuronosu/tela/internal/camera/device"
	"github.com/kuronosu/tela/internal/camera/device/phone"
	"github.com/kuronosu/tela/internal/darwin"
	"github.com/kuronosu/tela/internal/video/corevideo"
	"github.com/kuronosu/tela/internal/video/media"
	"github.com/kuronosu/tela/internal/video/planes"
)

// The functions, and the constants of the frameworks: NSStrings.
var (
	getImageBuffer   func(sample uintptr) uintptr // borrowed
	getMediaSubType  func(format uintptr) uint32
	getDimensions    func(format uintptr) uint64 // a CMVideoDimensions: two int32
	dispatchAsync    func(queue, context, work uintptr)
	newDispatchQueue func(label string, attributes uintptr) uintptr
	mainQueue        uintptr

	mediaVideo, pixelFormatKey, reasonKey, errorKey darwin.ID
	noteInterrupted, noteError, noteCame, noteWent  darwin.ID
	noteBackground, noteActive                      darwin.ID
	deviceTypes                                     []darwin.ID
)

// everyPictures is after how many pictures the screen's turn is looked at: a
// quarter of a second. The notifications of it ask for the accelerometer, or are
// for controllers.
const everyPictures = 8

// mediaServicesReset is AVErrorMediaServicesWereReset: what there was is gone,
// and may be made again.
const mediaServicesReset = -11819

// settle is how long Start waits for the main thread to tell the screen's turn.
// It may be waiting for the camera before to stop.
const settle = 300 * time.Millisecond

var opened struct {
	sync.Mutex
	s *system
}

// Open returns the driver of the phone. It asks for nothing.
func Open() (device.Driver, error) {
	opened.Lock()
	defer opened.Unlock()
	if opened.s == nil {
		s, err := newSystem()
		if err != nil {
			return nil, fmt.Errorf("%w: AVFoundation: %w", device.ErrUnsupported, err)
		}
		opened.s = s
	}
	return opened.s.d, nil
}

// system is the phone.System.
type system struct {
	d        *phone.Driver
	queue    uintptr   // the pictures of any camera come on it
	delegate darwin.ID // TelaCamera
	look     uintptr   // the function that reads the screen's turn

	screen  atomic.Int64 // a UIInterfaceOrientation, 0 before the first look
	looking atomic.Bool

	mu      sync.Mutex
	outputs map[darwin.ID]*session // by AVCaptureVideoDataOutput
}

func newSystem() (s *system, err error) {
	if err := darwin.Load(); err != nil {
		return nil, err
	}
	if err := corevideo.Load(); err != nil {
		return nil, err
	}
	defer func() { // purego panics when a symbol is missing
		if r := recover(); r != nil {
			s, err = nil, fmt.Errorf("%v", r)
		}
	}()
	defer pool()()
	bind()
	s = &system{outputs: map[darwin.ID]*session{}}
	s.d = phone.New(s, false) // whoever opens a camera is on the screen
	if s.queue = newDispatchQueue("dev.telaui.camera", 0); s.queue == 0 {
		return nil, errors.New("there is no queue")
	}
	s.look = purego.NewCallback(func(uintptr) {
		defer pool()()
		s.looking.Store(false)
		s.screen.Store(int64(screenTurn()))
	})
	return s, s.observe()
}

func bind() {
	open := func(name string) uintptr {
		lib, err := purego.Dlopen("/System/Library/Frameworks/"+name+".framework/"+name, purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			panic(err)
		}
		return lib
	}
	av, cm, cv, ui := open("AVFoundation"), open("CoreMedia"), open("CoreVideo"), open("UIKit")
	purego.RegisterLibFunc(&getImageBuffer, cm, "CMSampleBufferGetImageBuffer")
	purego.RegisterLibFunc(&getMediaSubType, cm, "CMFormatDescriptionGetMediaSubType")
	purego.RegisterLibFunc(&getDimensions, cm, "CMVideoFormatDescriptionGetDimensions")
	purego.RegisterLibFunc(&dispatchAsync, purego.RTLD_DEFAULT, "dispatch_async_f")
	purego.RegisterLibFunc(&newDispatchQueue, purego.RTLD_DEFAULT, "dispatch_queue_create")
	main, err := purego.Dlsym(purego.RTLD_DEFAULT, "_dispatch_main_q")
	if err != nil {
		panic(err)
	}
	mainQueue = main // the queue itself, not a pointer to it
	for _, c := range []struct {
		lib  uintptr
		id   *darwin.ID
		name string
	}{
		{av, &mediaVideo, "AVMediaTypeVideo"},
		{cv, &pixelFormatKey, "kCVPixelBufferPixelFormatTypeKey"},
		{av, &reasonKey, "AVCaptureSessionInterruptionReasonKey"},
		{av, &errorKey, "AVCaptureSessionErrorKey"},
		{av, &noteInterrupted, "AVCaptureSessionWasInterruptedNotification"},
		{av, &noteError, "AVCaptureSessionRuntimeErrorNotification"},
		{av, &noteCame, "AVCaptureDeviceWasConnectedNotification"},
		{av, &noteWent, "AVCaptureDeviceWasDisconnectedNotification"},
		{ui, &noteBackground, "UIApplicationDidEnterBackgroundNotification"},
		{ui, &noteActive, "UIApplicationDidBecomeActiveNotification"},
	} {
		if *c.id = constant(c.lib, c.name); *c.id == 0 {
			panic("there is no " + c.name)
		}
	}
	for _, name := range []string{"AVCaptureDeviceTypeBuiltInWideAngleCamera", "AVCaptureDeviceTypeBuiltInUltraWideCamera",
		"AVCaptureDeviceTypeBuiltInTelephotoCamera", "AVCaptureDeviceTypeExternal"} { // the last since iOS 17
		if id := constant(av, name); id != 0 {
			deviceTypes = append(deviceTypes, id)
		}
	}
}

// constant is the NSString of a global of C, 0 when this iOS does not have it.
func constant(lib uintptr, name string) darwin.ID {
	p, err := purego.Dlsym(lib, name)
	if err != nil {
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

// observe registers the one class of this package, whose one object is the
// delegate of all the outputs and hears the notifications, for as long as the
// process lives. These come on the main thread or on others.
func (s *system) observe() error {
	picture := darwin.Method{Sel: darwin.Sel("captureOutput:didOutputSampleBuffer:fromConnection:"),
		Fn: func(_ darwin.ID, _ darwin.SEL, output, sample, _ darwin.ID) {
			if c := s.of(output); c != nil {
				c.picture(uintptr(sample))
			}
		}}
	notes := []struct {
		selector string
		name     darwin.ID
		f        func(object, info darwin.ID)
	}{
		{"telaInterrupted:", noteInterrupted, func(session, info darwin.ID) {
			reason := darwin.SendUint(send(info, "objectForKey:", reasonKey), darwin.Sel("unsignedIntegerValue"))
			if c := s.with(session); c != nil {
				if err := interruption(reason); err != nil {
					c.feed.Lost(err)
				}
			}
		}},
		{"telaError:", noteError, func(session, info darwin.ID) {
			domain, code, what := darwin.ErrorInfo(send(info, "objectForKey:", errorKey))
			c := s.with(session)
			switch {
			case c == nil:
			case code == mediaServicesReset:
				go c.feed.Fail(device.ErrSuspended) // it opens again
			default:
				c.feed.Lost(fmt.Errorf("camera: the camera failed: %s (%s %d)", what, domain, code))
			}
		}},
		{"telaCame:", noteCame, func(darwin.ID, darwin.ID) { go s.d.Changed() }},
		{"telaWent:", noteWent, func(camera, _ darwin.ID) {
			id := text(camera, "uniqueID")
			s.mu.Lock()
			for _, c := range s.outputs {
				if c.info.ID == id {
					c.feed.Lost(device.ErrNoCamera)
				}
			}
			s.mu.Unlock()
			go s.d.Changed()
		}},
		{"telaBackground:", noteBackground, func(darwin.ID, darwin.ID) { s.d.Hide() }},
		// And not when it is to be in front: a camera that starts before the
		// app is active is one of the background.
		{"telaActive:", noteActive, func(darwin.ID, darwin.ID) { s.d.Show() }},
	}
	methods := []darwin.Method{picture}
	for _, n := range notes {
		methods = append(methods, darwin.Method{Sel: darwin.Sel(n.selector), Fn: func(_ darwin.ID, _ darwin.SEL, note darwin.ID) {
			defer pool()()
			n.f(send(note, "object"), send(note, "userInfo"))
		}})
	}
	var protocols []string
	if p := "AVCaptureVideoDataOutputSampleBufferDelegate"; darwin.HasProtocol(p) {
		protocols = append(protocols, p) // an output looks for the method, and may for this
	}
	c, err := darwin.RegisterClass("TelaCamera", darwin.GetClass("NSObject"), protocols, methods)
	if err != nil {
		return err
	}
	s.delegate = send(darwin.ID(c), "new")
	center := send(class("NSNotificationCenter"), "defaultCenter")
	for _, n := range notes {
		send(center, "addObserver:selector:name:object:", s.delegate, darwin.Sel(n.selector), n.name, darwin.ID(0))
	}
	return nil
}

func (s *system) of(output darwin.ID) *session {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.outputs[output]
}

func (s *system) with(id darwin.ID) *session {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.outputs {
		if c.id == id {
			return c
		}
	}
	return nil
}

// Follow implements phone.System: observe does it.
func (s *system) Follow() {}

// Allow implements phone.System. When the user takes the permission back, iOS
// ends the process.
func (s *system) Allow(ctx context.Context) error {
	ask, err := s.permission()
	if err != nil || !ask {
		return err
	}
	answer := make(chan bool, 1)
	end := pool()
	// The handler runs on a queue of the system's.
	block := darwin.NewBlock(func(_ darwin.Block, granted bool) { answer <- granted })
	send(class("AVCaptureDevice"), "requestAccessForMediaType:completionHandler:", mediaVideo, block)
	block.Release() // the method copied it
	end()
	select {
	case ok := <-answer:
		if !ok {
			return errDenied()
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *system) permission() (ask bool, err error) {
	defer pool()()
	usage := send(send(class("NSBundle"), "mainBundle"), "objectForInfoDictionaryKey:", darwin.AutoString(usageKey))
	status := darwin.SendInt(class("AVCaptureDevice"), darwin.Sel("authorizationStatusForMediaType:"), mediaVideo)
	return allowed(status, darwin.GoString(usage))
}

// Devices implements phone.System. The names are the system's, in the language
// of the app. They come in the order of the types.
func (s *system) Devices() ([]device.Info, error) {
	defer pool()()
	found := send(class("AVCaptureDeviceDiscoverySession"), "discoverySessionWithDeviceTypes:mediaType:position:",
		darwin.NSArray(deviceTypes...), mediaVideo, 0)
	var all []device.Info
	for _, d := range darwin.ArrayItems(send(found, "devices")) {
		i := device.Info{ID: text(d, "uniqueID"), Name: text(d, "localizedName")}
		switch darwin.SendInt(d, darwin.Sel("position")) {
		case 1:
			i.Side = device.Back
		case 2:
			i.Side = device.Front
		}
		all = append(all, i)
	}
	return all, nil
}

// screenTurn is the UIInterfaceOrientation, whose values are those of
// AVCaptureVideoOrientation. Main thread.
func screenTurn() int {
	app := send(class("UIApplication"), "sharedApplication")
	for _, scene := range darwin.ArrayItems(send(send(app, "connectedScenes"), "allObjects")) {
		if is(scene, "isKindOfClass:", class("UIWindowScene")) {
			if o := darwin.SendInt(scene, darwin.Sel("interfaceOrientation")); o != 0 {
				return o
			}
		}
	}
	return 1 // upright
}

// lookAtScreen has the main thread read the screen's turn.
func (s *system) lookAtScreen() {
	if !s.looking.Swap(true) {
		dispatchAsync(mainQueue, 0, s.look)
	}
}

// session is an AVCaptureSession that is on.
type session struct {
	s    *system
	info device.Info
	feed *phone.Feed

	id, output, connection, turner darwin.ID // turner is an AVCaptureDeviceRotationCoordinator, 0 before iOS 27
	n                              int       // the pictures; of the queue

	mu      sync.Mutex // while it is configured
	stopped bool
	turned  atomic.Int64 // the screen's turn that the pictures are for
	turning atomic.Bool
}

// Start implements phone.System.
func (s *system) Start(info device.Info, cfg device.Config, feed *phone.Feed) (phone.Running, error) {
	defer pool()()
	camera := send(class("AVCaptureDevice"), "deviceWithUniqueID:", darwin.AutoString(info.ID))
	if camera == 0 {
		return nil, device.ErrNoCamera
	}
	var formats []phone.Format
	var ids []darwin.ID
	var kinds []uint32
	for _, f := range darwin.ArrayItems(send(camera, "formats")) {
		about := uintptr(send(f, "formatDescription"))
		kind := getMediaSubType(about)
		if kind != corevideo.VideoRange8 && kind != corevideo.FullRange8 {
			continue
		}
		size := getDimensions(about)
		p := phone.Format{Width: int(int32(size)), Height: int(int32(size >> 32)), Full: kind == corevideo.FullRange8}
		for _, r := range darwin.ArrayItems(send(f, "videoSupportedFrameRateRanges")) {
			p.Rates = append(p.Rates, phone.Rate{Low: darwin.SendFloat(r, darwin.Sel("minFrameRate")), High: darwin.SendFloat(r, darwin.Sel("maxFrameRate"))})
		}
		formats, ids, kinds = append(formats, p), append(ids, f), append(kinds, kind)
	}
	best, rate := phone.Best(formats, cfg)
	if best < 0 {
		return nil, fmt.Errorf("%w: the camera gives no pictures in YUV", device.ErrUnsupported)
	}

	var nserr darwin.ID
	input := send(class("AVCaptureDeviceInput"), "deviceInputWithDevice:error:", camera, unsafe.Pointer(&nserr))
	if input == 0 {
		return nil, problem("AVCaptureDeviceInput", nserr)
	}
	s.screen.Store(0)
	s.lookAtScreen()
	c := &session{s: s, info: info, feed: feed, id: send(class("AVCaptureSession"), "new"), output: send(class("AVCaptureVideoDataOutput"), "new")}
	if err := c.configure(camera, input, ids[best], kinds[best], rate, formats[best].Rates); err != nil {
		c.Stop()
		return nil, err
	}
	s.mu.Lock()
	s.outputs[c.output] = c
	s.mu.Unlock()
	send(c.id, "startRunning") // it returns once it runs
	if !is(c.id, "isRunning") {
		c.Stop()
		return nil, errors.New("camera: the camera does not start")
	}
	return c, nil
}

func problem(what string, nserr darwin.ID) error {
	domain, code, why := darwin.ErrorInfo(nserr)
	kind := errors.New("camera: the camera failed")
	const applicationIsNotAuthorized, deviceInUse, notConnected = -11852, -11815, -11814
	if domain == "AVFoundationErrorDomain" {
		switch code {
		case applicationIsNotAuthorized:
			kind = device.ErrPermission
		case deviceInUse:
			kind = device.ErrInUse
		case notConnected:
			kind = device.ErrNoCamera
		}
	}
	return fmt.Errorf("%w: %s: %s (%s %d)", kind, what, why, domain, code)
}

func (c *session) configure(camera, input, format darwin.ID, kind uint32, rate float64, rates []phone.Rate) error {
	send(c.id, "beginConfiguration")
	defer send(c.id, "commitConfiguration")
	if !is(c.id, "canAddInput:", input) || !is(c.id, "canAddOutput:", c.output) {
		return fmt.Errorf("%w: a session does not take the camera", device.ErrUnsupported)
	}
	send(c.id, "addInput:", input)
	send(c.id, "addOutput:", c.output)

	// The size, which the session leaves alone from then on.
	var nserr darwin.ID
	if !is(camera, "lockForConfiguration:", unsafe.Pointer(&nserr)) {
		return problem("lockForConfiguration", nserr)
	}
	send(camera, "setActiveFormat:", format)
	if d, ok := duration(rate, rates); ok {
		send(camera, "setActiveVideoMinFrameDuration:", d)
		send(camera, "setActiveVideoMaxFrameDuration:", d)
	}
	send(camera, "unlockForConfiguration")

	// The pixels as the camera has them, so that nothing converts them.
	number := send(class("NSNumber"), "numberWithUnsignedInt:", kind)
	if is(send(c.output, "availableVideoCVPixelFormatTypes"), "containsObject:", number) {
		settings := darwin.NewDictionary()
		darwin.DictionarySet(settings, pixelFormatKey, number)
		send(c.output, "setVideoSettings:", settings)
	}
	send(c.output, "setAlwaysDiscardsLateVideoFrames:", true)
	send(c.output, "setSampleBufferDelegate:queue:", c.s.delegate, darwin.ID(c.s.queue))

	c.connection = darwin.Retain(send(c.output, "connectionWithMediaType:", mediaVideo))
	if c.connection == 0 {
		return fmt.Errorf("%w: the camera gives no video", device.ErrUnsupported)
	}
	if is(c.connection, "isVideoMirroringSupported") {
		send(c.connection, "setAutomaticallyAdjustsVideoMirroring:", false)
		send(c.connection, "setVideoMirrored:", false)
	}
	if coordinator := class("AVCaptureDeviceRotationCoordinator"); coordinator != 0 &&
		is(coordinator, "instancesRespondToSelector:", darwin.Sel("videoRotationAngleRelativeToDeviceOrientation:")) {
		c.turner = send(send(coordinator, "alloc"), "initWithDevice:previewLayer:", camera, darwin.ID(0))
	}
	for end := time.Now().Add(settle); c.s.screen.Load() == 0 && time.Now().Before(end); {
		time.Sleep(5 * time.Millisecond)
	}
	c.turn(max(c.s.screen.Load(), 1))
	return nil
}

// turn has the system give the pictures upright on a screen that is turned so.
// The session is being configured.
func (c *session) turn(screen int64) {
	c.turned.Store(screen)
	if c.turner != 0 {
		angle := darwin.SendFloat(c.turner, darwin.Sel("videoRotationAngleRelativeToDeviceOrientation:"), int(screen))
		if is(c.connection, "isVideoRotationAngleSupported:", angle) {
			send(c.connection, "setVideoRotationAngle:", angle)
		}
		return
	}
	// Deprecated since iOS 17, whose angles are only right for who knows how the
	// sensor is mounted.
	if is(c.connection, "isVideoOrientationSupported") {
		send(c.connection, "setVideoOrientation:", int(screen))
	}
}

// follow turns the pictures as the screen is now. It takes the camera a moment.
func (c *session) follow() {
	defer c.turning.Store(false)
	defer pool()()
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.stopped {
		send(c.id, "beginConfiguration")
		c.turn(c.s.screen.Load())
		send(c.id, "commitConfiguration")
	}
}

// Stop implements phone.Running. It waits for the camera, so it is not for the
// main thread.
func (c *session) Stop() {
	defer pool()()
	c.mu.Lock()
	defer c.mu.Unlock()
	c.stopped = true
	c.s.mu.Lock()
	delete(c.s.outputs, c.output)
	c.s.mu.Unlock()
	send(c.id, "stopRunning")
	send(c.output, "setSampleBufferDelegate:queue:", darwin.ID(0), darwin.ID(0))
	for _, id := range []darwin.ID{c.turner, c.connection, c.output, c.id} {
		darwin.Release(id)
	}
}

// picture copies a picture, a CMSampleBuffer, on the queue. The output drops
// those that come meanwhile.
func (c *session) picture(sample uintptr) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	p := darwin.PoolPush()
	defer darwin.PoolPop(p)
	if c.n++; c.n%everyPictures == 0 {
		if screen := c.s.screen.Load(); screen != 0 && screen != c.turned.Load() && !c.turning.Swap(true) {
			go c.follow()
		}
		c.s.lookAtScreen()
	}
	buffer := corevideo.Buffer(getImageBuffer(sample))
	if buffer == 0 {
		return // a sample without a picture
	}
	c.feed.Picture(func(m *media.Frame, memory *planes.Pool) error {
		m.Width, m.Height = buffer.Size()
		m.Matrix = buffer.Matrix()
		return buffer.Copy(m, memory)
	})
}
