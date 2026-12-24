// Package webcam is the cameras of a browser (ADR-372): getUserMedia, whose
// picture a <video> element that is not in the page shows, and each frame of it
// copied to Go's memory.
//
// The page has one thread, which the app's frames and the copies share. So there
// is one copy at a time, of the frame that the element shows when it starts
// (requestVideoFrameCallback), and what the camera gave meanwhile is never seen.
// A page in a hidden tab gets no frames, as it draws none; the camera stays on, as
// that of a call does, until the page goes.
//
// MediaStreamTrackProcessor would give the frames without an element, but only
// Chromium has it in a page.
package webcam

import (
	"context"
	"errors"
	"fmt"
	"image"
	"strings"
	"sync"
	"syscall/js"

	"github.com/kuronosu/tela/internal/camera/device"
	"github.com/kuronosu/tela/internal/video/media"
	"github.com/kuronosu/tela/internal/video/planes"
)

var global = js.Global()

// spare is how many buffers a stream keeps for its next frames: those that the
// screen, a reader and the last picture hold.
const spare = 4

// Driver is the device.Driver.
type Driver struct {
	mu       sync.Mutex
	watchers map[*byte]func()
	listens  bool
}

// Get returns the driver of the page.
var Get = sync.OnceValue(func() *Driver { return &Driver{watchers: map[*byte]func(){}} })

// mediaDevices returns navigator.mediaDevices, which only secure pages have.
func mediaDevices() (js.Value, error) {
	m := global.Get("navigator").Get("mediaDevices")
	switch {
	case m.Truthy() && m.Get("getUserMedia").Type() == js.TypeFunction:
		return m, nil
	case !global.Get("isSecureContext").Truthy():
		return m, device.ErrInsecure
	}
	return m, fmt.Errorf("%w: this browser gives pages no camera", device.ErrUnsupported)
}

// Devices implements device.Driver.
func (d *Driver) Devices() ([]device.Info, error) {
	m, err := mediaDevices()
	if err != nil {
		return nil, err
	}
	a := <-promise(func() js.Value { return m.Call("enumerateDevices") })
	if a.err != nil {
		return nil, fmt.Errorf("%w: %w", device.ErrUnsupported, a.err)
	}
	var list []device.Info
	for i := range a.v.Length() {
		x := a.v.Index(i)
		if x.Get("kind").String() != "videoinput" {
			continue
		}
		info := device.Info{ID: x.Get("deviceId").String(), Name: x.Get("label").String()}
		if x.Get("getCapabilities").Type() == js.TypeFunction {
			_ = try(func() {
				if f := x.Call("getCapabilities").Get("facingMode"); f.Truthy() && f.Length() > 0 {
					info.Side = sideOf(f.Index(0), info.Name)
				}
			})
		}
		if info.Side == device.AnySide {
			info.Side = sideOf(js.Undefined(), info.Name)
		}
		list = append(list, info)
	}
	return list, nil
}

// sideOf is the side of a camera, by its facingMode or, without one, the name
// that Chromium gives those of Android ("camera2 1, facing front").
func sideOf(mode js.Value, name string) device.Side {
	m := ""
	if mode.Type() == js.TypeString {
		m = mode.String()
	}
	switch {
	case m == "user", m == "" && strings.HasSuffix(name, "facing front"):
		return device.Front
	case m == "environment", m == "" && strings.HasSuffix(name, "facing back"):
		return device.Back
	}
	return device.AnySide
}

// Watch implements device.Driver.
func (d *Driver) Watch(changed func()) (stop func()) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if m, err := mediaDevices(); err == nil && !d.listens {
		d.listens = true // for as long as the page
		m.Call("addEventListener", "devicechange", js.FuncOf(func(js.Value, []js.Value) any { d.changed(); return nil }))
	}
	k := new(byte)
	d.watchers[k] = changed
	return func() {
		d.mu.Lock()
		defer d.mu.Unlock()
		delete(d.watchers, k)
	}
}

func (d *Driver) changed() {
	d.mu.Lock()
	var all []func()
	for _, w := range d.watchers {
		all = append(all, w)
	}
	d.mu.Unlock()
	for _, w := range all {
		w()
	}
}

// constraints is what getUserMedia is asked for.
func constraints(cfg device.Config) js.Value {
	wish := func(kind string, v any) js.Value {
		o := global.Get("Object").New()
		o.Set(kind, v)
		return o
	}
	v := global.Get("Object").New()
	switch {
	case cfg.Device != "":
		v.Set("deviceId", wish("exact", cfg.Device))
	case cfg.Side == device.Front:
		v.Set("facingMode", wish("ideal", "user"))
	case cfg.Side == device.Back:
		v.Set("facingMode", wish("ideal", "environment"))
	}
	if cfg.Width > 0 && cfg.Height > 0 {
		v.Set("width", wish("ideal", cfg.Width))
		v.Set("height", wish("ideal", cfg.Height))
	}
	if cfg.Rate > 0 {
		v.Set("frameRate", wish("ideal", cfg.Rate))
	}
	o := global.Get("Object").New()
	o.Set("video", v)
	return o
}

// Open implements device.Driver.
func (d *Driver) Open(ctx context.Context, cfg device.Config) (device.Stream, error) {
	m, err := mediaDevices()
	if err != nil {
		return nil, err
	}
	c := promise(func() js.Value { return m.Call("getUserMedia", constraints(cfg)) })
	var a answer
	select {
	case a = <-c:
	case <-ctx.Done():
		// The user may still say yes.
		go func() {
			if a := <-c; a.err == nil {
				stopTracks(a.v)
			}
		}()
		return nil, ctx.Err()
	}
	if a.err != nil {
		return nil, refusal(a.err, cfg.Device)
	}
	if ctx.Err() != nil {
		stopTracks(a.v)
		return nil, ctx.Err()
	}
	s, err := newStream(cfg, a.v)
	if err != nil {
		stopTracks(a.v)
		return nil, fmt.Errorf("%w: %w", device.ErrUnsupported, err)
	}
	go d.changed() // the cameras have names now
	return s, nil
}

// refusal is the error of a getUserMedia that failed.
func refusal(err error, id string) error {
	var e js.Error
	name := ""
	if errors.As(err, &e) {
		name = e.Value.Get("name").String()
	}
	switch name {
	case "NotAllowedError", "SecurityError":
		if p := global.Get("document").Get("featurePolicy"); p.Truthy() && !p.Call("allowsFeature", "camera").Truthy() {
			return fmt.Errorf("%w: the Permissions-Policy of the page, or the frame it is in, does not allow it", device.ErrPermission)
		}
		return fmt.Errorf("%w: %w", device.ErrPermission, err)
	case "OverconstrainedError":
		return fmt.Errorf("%w: %q", device.ErrNoCamera, id)
	case "NotFoundError":
		return fmt.Errorf("%w: %w", device.ErrNoCamera, err)
	case "NotReadableError", "AbortError":
		return fmt.Errorf("%w: %w", device.ErrInUse, err)
	}
	return fmt.Errorf("%w: %w", device.ErrUnsupported, err)
}

func stopTracks(stream js.Value) {
	tracks := stream.Call("getTracks")
	for i := range tracks.Length() {
		tracks.Index(i).Call("stop")
	}
}

// stream is a camera that is on. Its fields are of the page's thread: a goroutine
// runs there until it waits, and none waits in the middle of a change.
type stream struct {
	cfg    device.Config
	info   device.Info
	source js.Value // the MediaStream
	track  js.Value
	video  js.Value

	due, copied, missed, ended, left, back js.Func
	owed                                   js.Value // the handle of the call of due

	// What is copied now.
	copying bool
	frame   js.Value // the VideoFrame
	format  planes.Format
	n       int
	m       media.Frame
	buf     js.Value // a Uint8Array

	canvas   js.Value // its context, once frames come through one
	lastTime float64
	closed   bool

	mu   sync.Mutex // Release comes from any goroutine
	free [][]byte
}

func newStream(cfg device.Config, source js.Value) (*stream, error) {
	s := &stream{cfg: cfg, source: source, track: source.Call("getVideoTracks").Index(0)}
	s.due = js.FuncOf(func(js.Value, []js.Value) any { s.take(); return nil })
	s.copied = js.FuncOf(func(_ js.Value, a []js.Value) any { s.onCopy(a[0], true); return nil })
	s.missed = js.FuncOf(func(_ js.Value, a []js.Value) any { s.onCopy(a[0], false); return nil })
	s.ended = js.FuncOf(func(js.Value, []js.Value) any { go s.onEnded(); return nil })
	s.left = js.FuncOf(func(js.Value, []js.Value) any { stopTracks(s.source); return nil })
	s.back = js.FuncOf(func(_ js.Value, a []js.Value) any {
		if a[0].Get("persisted").Truthy() { // of the browser's cache of pages
			go s.fail(device.ErrSuspended)
		}
		return nil
	})
	err := try(func() {
		s.info.Name = s.track.Get("label").String()
		set := s.track.Call("getSettings")
		if id := set.Get("deviceId"); id.Type() == js.TypeString {
			s.info.ID = id.String()
		}
		s.info.Side = sideOf(set.Get("facingMode"), s.info.Name)
		s.video = global.Get("document").Call("createElement", "video")
		// Without these Safari shows it in full screen, or does not start it.
		s.video.Set("muted", true)
		s.video.Set("playsInline", true)
		s.video.Set("autoplay", true)
		s.video.Set("srcObject", source)
		// Function.prototype is a function that does nothing.
		s.video.Call("play").Call("catch", global.Get("Function").Get("prototype"))
		s.track.Call("addEventListener", "ended", s.ended)
		global.Call("addEventListener", "pagehide", s.left)
		global.Call("addEventListener", "pageshow", s.back)
		s.arm()
	})
	if err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}

// arm asks for the next frame that the element shows.
func (s *stream) arm() {
	if s.video.Get("requestVideoFrameCallback").Type() == js.TypeFunction {
		s.owed = s.video.Call("requestVideoFrameCallback", s.due)
		return
	}
	s.owed = global.Call("requestAnimationFrame", s.due) // Firefox before 132
}

// take starts the copy of the frame that the element shows.
func (s *stream) take() {
	if s.closed || s.copying {
		return
	}
	t := s.video.Get("currentTime").Float()
	if t == s.lastTime && t != 0 || s.video.Get("videoWidth").Int() == 0 {
		s.arm()
		return
	}
	s.lastTime = t
	if s.canvas.Truthy() || !global.Get("VideoFrame").Truthy() {
		s.draw()
		return
	}
	err := try(func() {
		s.frame = global.Get("VideoFrame").New(s.video)
		format := s.frame.Get("format")
		f, ok := planes.Formats[format.String()]
		if !ok || format.Type() != js.TypeString || s.frame.Get("rotation").Truthy() || s.frame.Get("flip").Truthy() {
			// Firefox gives its own as RGB, and copyTo does not turn those of a
			// phone upright.
			panic(js.Error{Value: global.Get("Error").New("not planes")})
		}
		rect := s.frame.Get("visibleRect")
		s.format, s.m = f, media.Frame{Width: rect.Get("width").Int(), Height: rect.Get("height").Int()}
		if c := s.frame.Get("colorSpace"); c.Truthy() {
			if m := c.Get("matrix"); m.Type() == js.TypeString {
				s.m.Matrix = planes.MatrixOf(m.String())
			}
			s.m.FullRange = c.Get("fullRange").Truthy()
		}
		s.n = s.frame.Call("allocationSize").Int()
		if !s.buf.Truthy() || s.buf.Length() != s.n {
			s.buf = global.Get("Uint8Array").New(s.n)
		}
		s.frame.Call("copyTo", s.buf).Call("then", s.copied, s.missed)
		s.copying = true
	})
	if err != nil {
		s.shut()
		s.draw()
	}
}

// shut closes the VideoFrame, which holds one of the camera's few buffers.
func (s *stream) shut() {
	if s.frame.Truthy() {
		s.frame.Call("close")
		s.frame = js.Undefined()
	}
}

func (s *stream) onCopy(v js.Value, ok bool) {
	s.copying = false
	s.shut()
	if s.closed {
		s.release()
		return
	}
	if !ok {
		s.draw()
		return
	}
	at := make([]planes.Plane, v.Length())
	for i := range at {
		l := v.Index(i)
		at[i] = planes.Plane{Offset: l.Get("offset").Int(), Stride: l.Get("stride").Int()}
	}
	m := s.m
	buf := s.memory(s.n + s.format.Extra(m.Width, m.Height))
	js.CopyBytesToGo(buf[:s.n], s.buf)
	if !s.format.SetPlanes(&m, buf, s.n, at) {
		s.give(buf)
		s.draw()
		return
	}
	m.Release = func() { s.give(buf) }
	s.arm()
	s.cfg.Frame(device.Frame{Frame: m})
}

// draw takes the frame through a canvas, from now on: it reads the pixels back
// from the graphics card, and gives them upright whatever they are.
func (s *stream) draw() {
	var img *image.RGBA
	err := try(func() {
		w, h := s.video.Get("videoWidth").Int(), s.video.Get("videoHeight").Int()
		if !s.canvas.Truthy() {
			o := global.Get("Object").New()
			o.Set("willReadFrequently", true)
			o.Set("alpha", false)
			s.canvas = global.Get("document").Call("createElement", "canvas").Call("getContext", "2d", o)
		}
		if c := s.canvas.Get("canvas"); c.Get("width").Int() != w || c.Get("height").Int() != h {
			c.Set("width", w)
			c.Set("height", h)
		}
		s.canvas.Call("drawImage", s.video, 0, 0)
		data := s.canvas.Call("getImageData", 0, 0, w, h).Get("data")
		img = &image.RGBA{Pix: s.memory(4 * w * h), Stride: 4 * w, Rect: image.Rect(0, 0, w, h)}
		js.CopyBytesToGo(img.Pix, data)
	})
	if err != nil {
		go s.fail(fmt.Errorf("%w: its pictures cannot be read: %w", device.ErrUnsupported, err))
		return
	}
	s.arm()
	s.cfg.Frame(device.Frame{Frame: media.Frame{Release: func() { s.give(img.Pix) }}, RGBA: img})
}

// onEnded tells why the browser ended the track.
func (s *stream) onEnded() {
	err := fmt.Errorf("%w: it went away", device.ErrNoCamera)
	if p := global.Get("navigator").Get("permissions"); p.Truthy() {
		a := <-promise(func() js.Value {
			o := global.Get("Object").New()
			o.Set("name", "camera") // which Firefox before 131 throws on
			return p.Call("query", o)
		})
		if a.err == nil && a.v.Get("state").String() != "granted" {
			err = fmt.Errorf("%w: the user took it back", device.ErrPermission)
		}
	}
	s.fail(err)
}

func (s *stream) fail(err error) {
	if !s.closed {
		s.cfg.Failed(err)
	}
}

// Info implements device.Stream.
func (s *stream) Info() device.Info { return s.info }

// Close implements device.Stream.
func (s *stream) Close() {
	if s.closed {
		return
	}
	s.closed = true
	stopTracks(s.source)
	s.track.Call("removeEventListener", "ended", s.ended)
	global.Call("removeEventListener", "pagehide", s.left)
	global.Call("removeEventListener", "pageshow", s.back)
	if s.owed.Truthy() {
		if s.video.Get("cancelVideoFrameCallback").Type() == js.TypeFunction {
			s.video.Call("cancelVideoFrameCallback", s.owed)
		} else {
			global.Call("cancelAnimationFrame", s.owed)
		}
	}
	if s.video.Truthy() {
		s.video.Set("srcObject", nil)
	}
	if !s.copying {
		s.release()
	}
}

func (s *stream) release() {
	for _, f := range []js.Func{s.due, s.copied, s.missed, s.ended, s.left, s.back} {
		f.Release()
	}
}

// memory is n bytes for a frame, and give takes them back.
func (s *stream) memory(n int) []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	if k := len(s.free) - 1; k >= 0 {
		b := s.free[k]
		s.free = s.free[:k]
		if len(b) == n {
			return b
		}
		s.free = nil // of another size
	}
	return make([]byte, n)
}

func (s *stream) give(b []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.free) < spare && !s.closed {
		s.free = append(s.free, b)
	}
}

// ---- JavaScript ----

// try returns the exception that f throws.
func try(f func()) (err error) {
	defer func() {
		if r := recover(); r != nil {
			e, ok := r.(js.Error)
			if !ok {
				panic(r)
			}
			err = e
		}
	}()
	f()
	return nil
}

type answer struct {
	v   js.Value
	err error
}

// promise gives what the promise of f does, however long it takes: the user's
// answer may be never.
func promise(f func() js.Value) <-chan answer {
	c := make(chan answer, 1)
	var yes, no js.Func
	free := func() { yes.Release(); no.Release() }
	yes = js.FuncOf(func(_ js.Value, a []js.Value) any { free(); c <- answer{v: a[0]}; return nil })
	no = js.FuncOf(func(_ js.Value, a []js.Value) any { free(); c <- answer{err: js.Error{Value: a[0]}}; return nil })
	if err := try(func() { f().Call("then", yes, no) }); err != nil {
		free()
		c <- answer{err: err}
	}
	return c
}
