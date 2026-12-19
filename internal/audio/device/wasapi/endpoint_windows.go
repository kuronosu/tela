//go:build windows

package wasapi

import (
	"runtime"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/kuronosu/tela/internal/audio/pcm"
)

// event is a bell made of an auto-reset event.
type event struct{ h windows.Handle }

func (c *core) newBell() (bell, error) {
	e, err := newEvent()
	if err != nil {
		return nil, err
	}
	return e, nil
}

func newEvent() (*event, error) {
	h, err := windows.CreateEvent(nil, 0, 0, nil)
	if err != nil {
		return nil, err
	}
	return &event{h}, nil
}

func (e *event) ring()                { windows.SetEvent(e.h) }
func (e *event) wait(d time.Duration) { windows.WaitForSingleObject(e.h, millis(d)) }
func (e *event) close()               { windows.CloseHandle(e.h) }

func millis(d time.Duration) uint32 { return uint32((d + time.Millisecond - 1) / time.Millisecond) }

// client is an endpoint over an IAudioClient in shared mode.
type client struct {
	c     *core
	facts about
	bell  *event
	ready *event
	// handles are both, for waiting on any of them.
	handles [2]windows.Handle

	client  object // IAudioClient
	service object // IAudioRenderClient or IAudioCaptureClient
	clock   object // IAudioClock

	wave      waveFormat
	channels  int
	frequency uint64 // of the clock

	// What the calls return, here so that they do not allocate.
	out struct {
		n, flags uint32
		data     uintptr
		pos, at  uint64
	}
}

func (c *core) open(r request) (endpoint, error) {
	dev, err := c.find(r.device, r.input && !r.loopback)
	if err != nil {
		return nil, err
	}
	defer dev.release()
	e := &client{c: c, bell: r.bell.(*event)}
	if err := e.open(dev, r); err != nil {
		e.close()
		return nil, err
	}
	return e, nil
}

func (e *client) open(dev object, r request) (err error) {
	if e.facts.id, err = deviceID(dev); err != nil {
		return err
	}
	// IAudioClient3 has the methods of IAudioClient, and is not there before
	// Windows 10 1607.
	var hr hresult
	modern := true
	if e.client, hr = activate(dev, &iidAudioClient3); hr == eNoInterface {
		modern = false
		e.client, hr = activate(dev, &iidAudioClient)
	}
	if err := hr.check("activating the device"); err != nil {
		return err
	}
	_, mix, err := mixOf(e.client)
	if err != nil {
		return err
	}
	f, err := r.format(mix.Format)
	if err != nil {
		return err
	}
	e.facts.format, e.channels = f, f.Channels
	mask, native := mix.native(f)
	e.wave = floatFormat(f, mask) // on the heap, which does not move
	wave := &e.wave

	ok := false
	if modern && native && !r.loopback {
		if ok, err = e.openShort(dev, wave, f.Frames(r.ask)); err != nil {
			return err
		}
	}
	if !ok {
		flags := uintptr(flagEvent)
		if !native {
			flags |= flagConvert | flagSRCQuality
		}
		if r.loopback {
			flags |= flagLoopback
		}
		room := r.ask
		if r.input {
			room = max(2*r.ask, captureRoom)
		} else if r.grows {
			room = max(r.ask, lowLatencyMax)
		}
		args := append([]uintptr{shareModeShared, flags}, wide(reftime(room))...)
		args = append(args, wide(0)...) // the period is the engine's
		// Converted here, and not in the call, nothing but KeepAlive holds it.
		args = append(args, uintptr(unsafe.Pointer(wave)), 0)
		hr := e.client.call(cliInitialize, args...)
		runtime.KeepAlive(wave)
		if err := hr.check("Initialize"); err != nil {
			return err
		}
		var usual, least int64
		if err := e.client.call(cliGetDevicePeriod, uintptr(unsafe.Pointer(&usual)), uintptr(unsafe.Pointer(&least))).check("GetDevicePeriod"); err != nil {
			return err
		}
		e.facts.period = max(f.Frames(time.Duration(usual)*100), 1)
	}
	return e.finish(r, f)
}

// openShort opens the client with a period shorter than the usual one, if the
// latency needs it and the device has it.
func (e *client) openShort(dev object, wave *waveFormat, ask int64) (ok bool, err error) {
	var usual, fundamental, least, most uint32
	hr := e.client.call(cli3GetEnginePeriod, uintptr(unsafe.Pointer(wave)), uintptr(unsafe.Pointer(&usual)),
		uintptr(unsafe.Pointer(&fundamental)), uintptr(unsafe.Pointer(&least)), uintptr(unsafe.Pointer(&most)))
	if hr.failed() {
		return false, nil
	}
	period, ok := lowPeriod(ask, int64(usual), int64(fundamental), int64(least), int64(most))
	if !ok {
		return false, nil
	}
	hr = e.client.call(cli3InitializeSharedAudio, flagEvent, uintptr(period), uintptr(unsafe.Pointer(wave)), 0)
	if !hr.failed() {
		e.facts.period = period
		return true, nil
	}
	// Another app may hold the engine to its period. A client that failed to
	// initialize is of no more use.
	e.client.release()
	e.client, hr = activate(dev, &iidAudioClient)
	return false, hr.check("activating the device")
}

// finish gets what a client that is initialized has to give.
func (e *client) finish(r request, f pcm.Format) error {
	var size uint32
	if err := e.client.call(cliGetBufferSize, uintptr(unsafe.Pointer(&size))).check("GetBufferSize"); err != nil {
		return err
	}
	e.facts.buffer = int64(size)
	var latency int64
	if !e.client.call(cliGetStreamLatency, uintptr(unsafe.Pointer(&latency))).failed() {
		e.facts.latency = time.Duration(latency) * 100
	}
	var err error
	if e.ready, err = newEvent(); err != nil {
		return err
	}
	e.handles = [2]windows.Handle{e.bell.h, e.ready.h}
	if err := e.client.call(cliSetEventHandle, uintptr(e.ready.h)).check("SetEventHandle"); err != nil {
		return err
	}
	iid := &iidAudioRenderClient
	if r.input {
		iid = &iidAudioCaptureClient
	}
	if err := e.client.call(cliGetService, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&e.service))).check("GetService"); err != nil {
		return err
	}
	if !r.input {
		if err := e.client.call(cliGetService, uintptr(unsafe.Pointer(&iidAudioClock)), uintptr(unsafe.Pointer(&e.clock))).check("GetService(IAudioClock)"); err != nil {
			return err
		}
		if err := e.clock.call(clockGetFrequency, uintptr(unsafe.Pointer(&e.frequency))).check("GetFrequency"); err != nil {
			return err
		}
	}
	// The session is the app's, with all its streams in one slider; without a
	// name the mixer shows that of the executable.
	var session object
	if r.app != "" && !e.client.call(cliGetService, uintptr(unsafe.Pointer(&iidAudioSessionControl)), uintptr(unsafe.Pointer(&session))).failed() {
		if name, err := windows.UTF16PtrFromString(r.app); err == nil {
			session.call(sesSetDisplayName, uintptr(unsafe.Pointer(name)), 0)
		}
		session.release()
	}
	return nil
}

func (e *client) close() {
	e.clock.release()
	e.service.release()
	e.client.release()
	if e.ready != nil {
		e.ready.close()
	}
}

func (e *client) about() about { return e.facts }

func (e *client) queued() (int64, error) {
	hr := e.client.quick(cliGetCurrentPadding, 1, arguments{uintptr(unsafe.Pointer(&e.out.n))})
	return int64(e.out.n), hr.check("GetCurrentPadding")
}

func (e *client) write(samples []float32) error {
	n := uintptr(len(samples) / e.channels)
	if err := e.service.quick(renGetBuffer, 2, arguments{n, uintptr(unsafe.Pointer(&e.out.data))}).check("GetBuffer"); err != nil {
		return err
	}
	copy(unsafe.Slice((*float32)(pointer(e.out.data)), len(samples)), samples)
	return e.service.quick(renReleaseBuffer, 2, arguments{n}).check("ReleaseBuffer")
}

func (e *client) read(buf []float32) ([]float32, capture, error) {
	o := &e.out
	hr := e.service.quick(capGetBuffer, 5, arguments{uintptr(unsafe.Pointer(&o.data)), uintptr(unsafe.Pointer(&o.n)),
		uintptr(unsafe.Pointer(&o.flags)), 0, uintptr(unsafe.Pointer(&o.at))})
	// AUDCLNT_S_BUFFER_EMPTY is a success without samples.
	if hr.failed() || hr != 0 || o.n == 0 {
		return buf[:0], capture{}, hr.check("GetBuffer")
	}
	n := int(o.n) * e.channels
	if cap(buf) < n {
		buf = make([]float32, n)
	}
	buf = buf[:n]
	if o.flags&bufferFlagSilent != 0 {
		clear(buf) // what is there is not silence
	} else {
		copy(buf, unsafe.Slice((*float32)(pointer(o.data)), n))
	}
	c := capture{missed: o.flags&bufferFlagMissed != 0}
	if o.flags&bufferFlagNoTime == 0 {
		c.at = e.c.time(o.at)
	}
	return buf, c, e.service.quick(capReleaseBuffer, 1, arguments{uintptr(o.n)}).check("ReleaseBuffer")
}

func (e *client) heard() (int64, time.Time, error) {
	hr := e.clock.quick(clockGetPosition, 2, arguments{uintptr(unsafe.Pointer(&e.out.pos)), uintptr(unsafe.Pointer(&e.out.at))})
	if err := hr.check("GetPosition"); err != nil {
		return 0, time.Time{}, err
	}
	rate := uint64(e.facts.format.Rate)
	frames := e.out.pos/e.frequency*rate + e.out.pos%e.frequency*rate/e.frequency
	return int64(frames), e.c.time(e.out.at), nil
}

func (e *client) start() error { return e.client.call(cliStart).check("Start") }
func (e *client) stop() error  { return e.client.call(cliStop).check("Stop") }
func (e *client) reset() error { return e.client.call(cliReset).check("Reset") }

func (e *client) wait(nap, limit time.Duration) {
	if nap > 0 {
		if r, _ := windows.WaitForSingleObject(e.bell.h, millis(nap)); r == windows.WAIT_OBJECT_0 {
			return
		}
	}
	windows.WaitForMultipleObjects(e.handles[:], false, millis(limit))
}
