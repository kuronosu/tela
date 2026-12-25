package coreaudio

import (
	"errors"
	"fmt"
	"math"
	"sync"
	"unsafe"

	"github.com/kuronosu/tela/internal/audio/device"
	"github.com/kuronosu/tela/internal/darwin"
)

// A phone has no HAL. The system chooses where the sound goes, the route, and
// tells it through AVAudioSession (AVAudioSession.h, AVAudioSessionRoute.h and
// AVAudioSessionTypes.h of AVFAudio.framework, checked in the SDKs of iOS 14.5
// to 18.0), which is safe from any thread. So there is one output and one input,
// whose name is that of the route's port, and a unit for each stream on it
// (RemoteIO), which the system mixes. miniaudio does the same.

// phone is the system of this phone.
type phone struct {
	toolbox
	s   *session
	obj darwin.ID // the AVAudioSession

	mu     sync.Mutex
	prefer [2]uint32           // the frames of a cycle that each direction wants
	known  map[string]hardware // by port, as they were while the session was active
}

var thePhone struct {
	once sync.Once
	p    *phone
	err  error
}

// The constants of the frameworks: NSStrings.
var (
	categoryPlayback, categoryPlayAndRecord darwin.ID
	modeDefault, modeMeasurement            darwin.ID
	mediaAudio                              darwin.ID

	noteInterruption, noteRoute, noteLost, noteReset darwin.ID
	noteBackground, noteForeground, noteActive       darwin.ID

	keyInterruption, keyInterruptionOption, keyInterruptionReason, keyRouteReason, keyRouteBefore darwin.ID
)

const (
	interruptionBegan  = 1 // AVAudioSessionInterruptionType; 0 is its end
	shouldResume       = 1 // AVAudioSessionInterruptionOptionShouldResume
	appWasSuspended    = 1 // AVAudioSessionInterruptionReason, before iOS 16
	routeDisconnected  = 4 // since iOS 17
	oldDeviceGone      = 2 // AVAudioSessionRouteChangeReasonOldDeviceUnavailable
	notifyOthers       = 1 // AVAudioSessionSetActiveOptionNotifyOthersOnDeactivation
	allowBluetooth     = 0x4
	defaultToSpeaker   = 0x8 // or it is the one for the ear
	allowBluetoothA2DP = 0x20
	insufficientRights = '!'<<24 | 'p'<<16 | 'r'<<8 | 'i' // AVAudioSessionErrorCodeInsufficientPriority
	noInterruptOthers  = '!'<<24 | 'i'<<16 | 'n'<<8 | 't' // …CannotInterruptOthers
)

func loadSystem() {
	av := open("/System/Library/Frameworks/AVFoundation.framework/AVFoundation") // has AVFAudio's too
	ui := open("/System/Library/Frameworks/UIKit.framework/UIKit")
	for _, c := range []struct {
		lib  uintptr
		id   *darwin.ID
		name string
	}{
		{av, &categoryPlayback, "AVAudioSessionCategoryPlayback"},
		{av, &categoryPlayAndRecord, "AVAudioSessionCategoryPlayAndRecord"},
		{av, &modeDefault, "AVAudioSessionModeDefault"},
		{av, &mediaAudio, "AVMediaTypeAudio"},
		{av, &modeMeasurement, "AVAudioSessionModeMeasurement"},
		{av, &noteInterruption, "AVAudioSessionInterruptionNotification"},
		{av, &noteRoute, "AVAudioSessionRouteChangeNotification"},
		{av, &noteLost, "AVAudioSessionMediaServicesWereLostNotification"},
		{av, &noteReset, "AVAudioSessionMediaServicesWereResetNotification"},
		{ui, &noteBackground, "UIApplicationDidEnterBackgroundNotification"},
		{ui, &noteForeground, "UIApplicationWillEnterForegroundNotification"},
		{ui, &noteActive, "UIApplicationDidBecomeActiveNotification"},
		{av, &keyInterruption, "AVAudioSessionInterruptionTypeKey"},
		{av, &keyInterruptionOption, "AVAudioSessionInterruptionOptionKey"},
		{av, &keyInterruptionReason, "AVAudioSessionInterruptionReasonKey"},
		{av, &keyRouteReason, "AVAudioSessionRouteChangeReasonKey"},
		{av, &keyRouteBefore, "AVAudioSessionRouteChangePreviousRouteKey"},
	} {
		p := address(c.lib, c.name)
		// p is the address of a C global; the double indirection keeps vet's
		// unsafeptr check quiet.
		*c.id = darwin.ID(*(*uintptr)(*(*unsafe.Pointer)(unsafe.Pointer(&p))))
	}
}

// Open returns the driver of the phone's audio. The app's name tells nothing
// here: a phone has no mixer. The error wraps [device.ErrNoDevice].
func Open(app, appID string) (*Driver, error) {
	err := load()
	if err == nil {
		thePhone.once.Do(func() { thePhone.p, thePhone.err = newPhone() })
		err = thePhone.err
	}
	if err != nil {
		return nil, fmt.Errorf("%w: AVAudioSession: %w", device.ErrNoDevice, err)
	}
	return newDriver(thePhone.p), nil
}

func newPhone() (*phone, error) {
	defer darwin.Pool()()
	p := &phone{known: map[string]hardware{}}
	p.obj = darwin.Retain(darwin.SendClass(darwin.GetClass("AVAudioSession"), darwin.Sel("sharedInstance")))
	if p.obj == 0 {
		return nil, errors.New("there is none")
	}
	p.s = &session{claim: p}
	modes := infoValue("UIBackgroundModes")
	p.s.background = modes != 0 && darwin.SendBool(modes, darwin.Sel("containsObject:"), darwin.AutoString("audio"))
	return p, p.observe()
}

// observe has the system tell of the session, for as long as the process
// lives. The notifications come on the main thread or on others.
func (p *phone) observe() error {
	notes := []struct {
		selector string
		name     darwin.ID
		f        func(info darwin.ID)
	}{
		{"telaInterruption:", noteInterruption, p.interrupted},
		{"telaRoute:", noteRoute, p.rerouted},
		{"telaLost:", noteLost, func(darwin.ID) { p.s.die() }},
		{"telaReset:", noteReset, func(darwin.ID) { p.s.revive() }},
		{"telaBackground:", noteBackground, func(darwin.ID) { p.s.hide() }},
		{"telaForeground:", noteForeground, func(darwin.ID) { p.s.show() }},
		{"telaActive:", noteActive, func(darwin.ID) { p.s.front() }},
	}
	userInfo := darwin.Sel("userInfo")
	var methods []darwin.Method
	for _, n := range notes {
		methods = append(methods, darwin.Method{Sel: darwin.Sel(n.selector), Fn: func(_ darwin.ID, _ darwin.SEL, note darwin.ID) {
			defer darwin.Pool()()
			n.f(darwin.Send(note, userInfo))
		}})
	}
	class, err := darwin.RegisterClass("TelaAudioSession", darwin.GetClass("NSObject"), nil, methods)
	if err != nil {
		return err
	}
	o := darwin.SendClass(class, darwin.Sel("new")) // never released: the center does not keep it
	center := darwin.SendClass(darwin.GetClass("NSNotificationCenter"), darwin.Sel("defaultCenter"))
	add := darwin.Sel("addObserver:selector:name:object:")
	for _, n := range notes {
		darwin.Send(center, add, o, darwin.Sel(n.selector), n.name, darwin.ID(0))
	}
	return nil
}

// number is the NSNumber of a key; a missing one is 0.
func number(info, key darwin.ID) (n uint64, ok bool) {
	if info == 0 {
		return 0, false
	}
	v := darwin.Send(info, darwin.Sel("objectForKey:"), key)
	if v == 0 {
		return 0, false
	}
	return darwin.SendUint(v, darwin.Sel("unsignedIntegerValue")), true
}

func (p *phone) interrupted(info darwin.ID) {
	kind, ok := number(info, keyInterruption)
	if !ok {
		return
	}
	reason, _ := number(info, keyInterruptionReason)
	switch {
	case kind != interruptionBegan:
		option, _ := number(info, keyInterruptionOption)
		p.s.resume(option&shouldResume != 0)
	case reason == routeDisconnected:
		p.s.unplug(true) // it has no end
	case reason == appWasSuspended:
		// Told late, when the app is back: hide has seen to it.
	default:
		p.s.interrupt()
	}
}

// rerouted is told of a route that changed already.
func (p *phone) rerouted(info darwin.ID) {
	reason, _ := number(info, keyRouteReason)
	if reason == oldDeviceGone {
		// It may be a microphone that went away.
		before := darwin.Send(info, darwin.Sel("objectForKey:"), keyRouteBefore)
		if was, _ := port(before, false); was != "" {
			if is, _ := port(p.route(), false); is != was {
				p.s.unplug(false)
				return
			}
		}
	}
	p.s.tell(func() {})
}

// ---- claim ----

// problem is an NSError.
func problem(what string, e darwin.ID) error {
	_, code, text := darwin.ErrorInfo(e)
	err := fmt.Errorf("%s: %s (%d)", what, text, code)
	if code == insufficientRights || code == noInterruptOthers {
		err = fmt.Errorf("%w: %w", errRefused, err)
	}
	return err
}

func (p *phone) category(record bool) error {
	defer darwin.Pool()()
	category, mode, options := categoryPlayback, modeDefault, uint64(0)
	if record {
		// The samples as they are, as in a browser (webaudio): the default mode
		// has an automatic gain, made for a voice. The price is that what plays
		// meanwhile is softer (AVAudioSessionTypes.h).
		category, mode = categoryPlayAndRecord, modeMeasurement
		options = allowBluetooth | allowBluetoothA2DP | defaultToSpeaker
	}
	var e darwin.ID
	if !darwin.SendBool(p.obj, darwin.Sel("setCategory:mode:options:error:"), category, mode, options, unsafe.Pointer(&e)) {
		return problem("setCategory", e)
	}
	return nil
}

func (p *phone) setActive(yes bool, options uint64) error {
	defer darwin.Pool()()
	var e darwin.ID
	if !darwin.SendBool(p.obj, darwin.Sel("setActive:withOptions:error:"), yes, options, unsafe.Pointer(&e)) {
		return problem("setActive", e)
	}
	return nil
}

func (p *phone) activate() error { return p.setActive(true, 0) }

func (p *phone) deactivate() { _ = p.setActive(false, notifyOthers) } // without it the others stay silent, no more

// ---- system ----

func (p *phone) held() bool     { return p.s.held() }
func (p *phone) yields() uint64 { return p.s.yields() }
func (p *phone) wanted()        { p.s.wanted() }
func (p *phone) devices() ([]uint32, error) {
	ids := []uint32{p.id(false)}
	if p.byDefault(true) != 0 {
		ids = append(ids, p.id(true))
	}
	return ids, nil
}

// id is that of the output or the input, in this era: with another one the
// streams open their units again.
func (p *phone) id(input bool) uint32 {
	id := 2*p.s.current() + 1
	if input {
		id++
	}
	return id
}

func (p *phone) byDefault(input bool) uint32 {
	if input && !darwin.SendBool(p.obj, darwin.Sel("isInputAvailable")) {
		return 0
	}
	return p.id(input)
}

func (p *phone) find(uid string) uint32 {
	defer darwin.Pool()()
	for _, input := range []bool{false, true} {
		if is, _ := p.port(input); is == uid {
			return p.byDefault(input)
		}
	}
	return 0
}

func (p *phone) route() darwin.ID { return darwin.Send(p.obj, darwin.Sel("currentRoute")) }

// port returns the first port of a route, an AVAudioSessionRouteDescription. A
// pool is open.
func port(route darwin.ID, input bool) (uid, name string) {
	side := "outputs"
	if input {
		side = "inputs"
	}
	if route == 0 {
		return "", ""
	}
	ports := darwin.Send(route, darwin.Sel(side))
	if ports == 0 || darwin.SendUint(ports, darwin.Sel("count")) == 0 {
		return "", ""
	}
	d := darwin.Send(ports, darwin.Sel("objectAtIndex:"), uint64(0))
	return darwin.GoString(darwin.Send(d, darwin.Sel("UID"))), darwin.GoString(darwin.Send(d, darwin.Sel("portName")))
}

// port is that of the route there is. A route has no input while the category
// is Playback; the built-in ones have these IDs.
func (p *phone) port(input bool) (uid, name string) {
	uid, name = port(p.route(), input)
	switch {
	case uid == "" && input:
		uid, name = "Built-In Microphone", "Microphone"
	case uid == "":
		uid, name = "Speaker", "Speaker"
	}
	return uid, name
}

func (p *phone) describe(id uint32, input bool) (hardware, error) {
	defer darwin.Pool()()
	h := hardware{id: p.id(input), alive: true, stereo: [2]int{0, 1}, bufferMax: maxSlice}
	h.uid, h.name = p.port(input)
	switch id {
	case h.id:
	case p.id(!input):
		// Of a headset, both may have one name.
		if other, _ := p.port(!input); other != h.uid {
			return hardware{id: id}, nil
		}
	default:
		return hardware{}, errors.New("the units of the phone were stopped meanwhile")
	}
	p.s.busy.Lock()
	on := p.s.on()
	p.s.busy.Unlock()
	key := h.uid
	if input {
		key = "in " + key
	}
	if !on {
		// What it says now is not what it will be.
		p.mu.Lock()
		k, ok := p.known[key]
		p.mu.Unlock()
		if ok {
			k.id, k.name = h.id, h.name
			return k, nil
		}
	}
	if h.rate = int(math.Round(p.float("sampleRate"))); h.rate <= 0 {
		h.rate = 48000
	}
	if h.buffer = h.frames(p.float("IOBufferDuration")); h.buffer == 0 {
		h.buffer = 1024
	}
	if input {
		h.channels = max(darwin.SendInt(p.obj, darwin.Sel("inputNumberOfChannels")), 1)
		h.latency = h.frames(p.float("inputLatency"))
	} else {
		// The system makes of two what the speakers are.
		h.channels = 2
		h.latency = h.frames(p.float("outputLatency"))
	}
	if on {
		p.mu.Lock()
		p.known[key] = h
		p.mu.Unlock()
	}
	return h, nil
}

func (h *hardware) frames(seconds float64) uint32 {
	return uint32(max(math.Round(seconds*float64(h.rate)), 0))
}

func (p *phone) float(selector string) float64 { return darwin.SendFloat(p.obj, darwin.Sel(selector)) }

// setBuffer sets the cycle of the phone, which is one for both directions.
func (p *phone) setBuffer(id, frames uint32) uint32 {
	defer darwin.Pool()()
	i := 0
	if id == p.id(true) {
		i = 1
	}
	p.mu.Lock()
	p.prefer[i] = frames
	least := frames
	if o := p.prefer[1-i]; o != 0 {
		least = min(least, o)
	}
	p.mu.Unlock()
	h := hardware{rate: int(math.Round(p.float("sampleRate")))}
	if h.rate <= 0 {
		return frames
	}
	var e darwin.ID // refused, the cycle is what it was
	darwin.SendBool(p.obj, darwin.Sel("setPreferredIOBufferDuration:error:"), float64(least)/float64(h.rate), unsafe.Pointer(&e))
	p.s.busy.Lock()
	on := p.s.on()
	p.s.busy.Unlock()
	if got := h.frames(p.float("IOBufferDuration")); on && got > 0 {
		return got
	}
	return least
}

// listen tells of everything for object 0, and of nothing for the others.
func (p *phone) listen(object uint32, changed func()) (stop func()) {
	if object != 0 {
		return func() {}
	}
	return p.s.listen(changed)
}

// remote is a RemoteIO, which runs while the session is active.
type remote struct {
	*hal
	p     *phone
	input bool
	ready bool
}

func (p *phone) open(cfg unitConfig) (unit, error) {
	if cfg.input {
		p.s.input(true) // or the unit has none
	}
	u, err := newHAL(cfg)
	if err != nil {
		p.shut(cfg.input)
		return nil, err
	}
	return &remote{hal: u, p: p, input: cfg.input}, nil
}

func (p *phone) shut(input bool) {
	if !input {
		return
	}
	p.mu.Lock()
	p.prefer[1] = 0
	p.mu.Unlock()
	p.s.input(false)
}

// start initializes the unit once the session is active: before, it would take
// a rate that the phone may not have then.
func (u *remote) start() error {
	if err := u.p.s.begin(); err != nil {
		return err
	}
	var err error
	if !u.ready {
		err = u.initialize()
	}
	if err == nil {
		u.ready = true
		err = u.hal.start()
	}
	if err != nil {
		u.p.s.end()
	}
	return err
}

func (u *remote) stop() {
	u.hal.stop()
	u.p.s.end()
}

func (u *remote) close() {
	u.hal.close()
	u.p.shut(u.input)
}
