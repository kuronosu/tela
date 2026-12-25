package camera

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"sync"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/internal/camera/device"
	"github.com/kuronosu/tela/internal/core"
)

// Camera is a camera that a component uses: the handle of [UseCamera]. Its fields
// are Values that it sets and the application reads: with Get in a build, or in an
// h.TextFn or a style function, which follow them without a build; with Latest in
// a handler.
//
// [Camera.View] shows its picture. The methods are safe from any goroutine. None waits
// for the user or for the camera to start, but [Camera.Close] waits until the light is
// out.
type Camera struct {
	// Live is whether the camera is on and gives pictures.
	Live *tela.Value[bool]
	// Waiting is whether it is being opened: the user has not answered yet, or
	// the camera starts.
	Waiting *tela.Value[bool]
	// Device is the camera that was opened, with its name.
	Device *tela.Value[Device]
	// Width and Height are the size of its picture in pixels, 0 until the first
	// one: the camera's nearest to [Size].
	Width, Height *tela.Value[int]
	// Err is why it is not on: see [ErrPermission] and the others. Open tries
	// again.
	Err *tela.Value[error]

	tex    *tela.Texture
	mirror bool // UI thread
	owner  core.Owner

	mu      sync.Mutex
	cfg     device.Config // without its functions
	onFrame func(*Frame)
	onError func(error)
	on      bool // it is open, or should be
	ended   bool
	gen     int // of the opening: what comes from an older one is dropped
	cancel  func()
	stream  device.Stream
	last    *picture
	reading bool
	saved   *saved // of tela dev
}

// Option is an option of [UseCamera].
type Option func(*options)

type options struct {
	cfg     device.Config
	closed  bool
	mirror  bool
	onFrame func(*Frame)
	onError func(error)
}

// DeviceID opens the camera with the ID, one of [Devices], and no other:
// [ErrNoCamera] if it is gone. With an empty one it does nothing.
func DeviceID(id string) Option { return func(o *options) { o.cfg.Device = id } }

// Facing opens a camera that looks at a side, [Front] or [Back], if there is one,
// and else any. [DeviceID] wins over it.
func Facing(s Side) Option { return func(o *options) { o.cfg.Side = s } }

// Size asks for a picture of a size, 1280 by 720 without it. The camera gives the
// nearest it can ([Camera].Width), and a phone held upright the same on its side.
func Size(width, height int) Option {
	return func(o *options) { o.cfg.Width, o.cfg.Height = width, height }
}

// FrameRate asks for so many pictures a second, 30 without it. The camera gives the
// nearest it can, and fewer in the dark.
func FrameRate(perSecond float64) Option { return func(o *options) { o.cfg.Rate = perSecond } }

// Mirror shows the picture in [Camera.View] as a mirror does, which is what people
// expect of a camera that looks at them. The photos and the frames are not
// mirrored: a text in them can be read.
func Mirror(mirror bool) Option { return func(o *options) { o.mirror = mirror } }

// StartClosed leaves the camera closed until [Camera.Open].
func StartClosed() Option { return func(o *options) { o.closed = true } }

// OnFrame gives f the pictures, to read a code in them. f runs on a goroutine, one
// at a time: the pictures that come while it runs are dropped, and the next one is
// a new one. It may set state. In a browser the goroutine is on the page's one
// thread, so what takes f 50 ms stops the app for as long: use a smaller [Size].
func OnFrame(f func(*Frame)) Option { return func(o *options) { o.onFrame = f } }

// OnError calls f on the UI thread with each error that [Camera].Err gets.
func OnError(f func(error)) Option { return func(o *options) { o.onError = f } }

// UseCamera opens a camera while the component is mounted, and returns it, the same
// one on every build. To show a camera in several places give them the *Camera: where the
// system lends a camera once, as Linux does, a second UseCamera of it ends in
// [ErrInUse]. The user is asked for the permission when it opens, so mount
// it when they ask for the camera, or use [StartClosed].
//
// Another [DeviceID], [Facing], [Size] or [FrameRate] in a later build opens it
// again with them. The light goes out when the component unmounts, after
// [Camera.Close], and when the user leaves the page; if the browser brings the page
// back as it was, the camera opens again.
func UseCamera(opts ...Option) *Camera {
	o := options{cfg: device.Config{Width: 1280, Height: 720, Rate: 30}}
	for _, f := range opts {
		f(&o)
	}
	owner := core.CurrentOwner()
	tex := tela.UseTexture()
	live, waiting := tela.UseValue(false), tela.UseValue(!o.closed)
	dev, failure := tela.UseValue(Device{}), tela.UseValue[error](nil)
	width, height := tela.UseValue(0), tela.UseValue(0)
	c := tela.UseOnce(func() *Camera { return &Camera{} })
	if c.tex == nil {
		c.tex, c.owner = tex, owner
		c.Live, c.Waiting, c.Device, c.Err, c.Width, c.Height = live, waiting, dev, failure, width, height
	}
	c.mirror = o.mirror
	tela.UseEffectDo(func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.onFrame, c.onError = o.onFrame, o.onError
	})
	cfg := o.cfg
	tela.UseEffectDo(func() {
		c.mu.Lock()
		first := c.gen == 0
		c.cfg = cfg
		open := c.on || first && !o.closed
		if first && c.saved != nil {
			open = c.saved.On
		}
		c.mu.Unlock()
		if open {
			c.Open()
		} else if first {
			c.Close()
		}
	}, cfg.Device, cfg.Side, cfg.Width, cfg.Height, cfg.Rate)
	tela.UseMount(func() func() {
		return func() {
			c.mu.Lock()
			c.ended, c.on = true, false
			drop := c.detach()
			c.mu.Unlock()
			drop()
		}
	})
	return c
}

// View shows the picture of the camera: an h.Texture, fitted in its box with
// object-contain, whose ratio is that of the picture once it is known, so that one
// size, such as w-full, sizes it. Its props go after these, and replace them: an
// aspect-* or object-* class of the application's wins, and object-cover fills a
// box of any shape.
//
//	cam.View(h.Class("w-full rounded-lg bg-black"), h.AriaLabel("Camera"))
//
// It shows its background while there is no picture. Call it in the build of a
// component: it follows Width and Height. Several may show the same camera.
func (c *Camera) View(props ...tela.Child) tela.Node {
	all := make([]tela.Child, 0, len(props)+3)
	all = append(all, h.Class("object-contain"))
	if w, ht := c.Width.Get(), c.Height.Get(); w > 0 && ht > 0 {
		all = append(all, h.Class(fmt.Sprintf("aspect-[%d/%d]", w, ht)))
	}
	if c.mirror {
		all = append(all, h.Class("-scale-x-100"))
	}
	return h.Texture(c.tex, append(all, props...)...)
}

// Texture is the texture of the pictures, for an element of the application's own:
// h.Texture(c.Texture(), ...). [Mirror] does not reach it.
func (c *Camera) Texture() *tela.Texture { return c.tex }

// Open opens the camera, again if it is open: after [Camera.Close], or to try again
// after an error. The user is asked for the permission, if they were not. One that is
// open is closed first, as [Camera.Close] does.
func (c *Camera) Open() {
	c.mu.Lock()
	if c.ended {
		c.mu.Unlock()
		return
	}
	drop := c.detach()
	c.on = true
	gen, cfg := c.gen, c.cfg
	c.Live.Set(false)
	c.Waiting.Set(true)
	c.Err.Set(nil)
	c.mu.Unlock()
	drop() // before the next: many phones open one camera at a time

	cfg.Frame = func(f device.Frame) { c.frame(gen, f) }
	cfg.Failed = func(err error) { c.failed(gen, err) }
	cancel := c.owner.Go("opening the camera", func(ctx context.Context) {
		drv, err := driver(c.owner)
		var s device.Stream
		if err == nil {
			s, err = c.openWith(ctx, drv, cfg, gen)
		}
		if err != nil {
			c.failed(gen, err)
			return
		}
		c.mu.Lock()
		if gen != c.gen {
			c.mu.Unlock()
			s.Close()
			return
		}
		defer c.mu.Unlock()
		c.stream = s
		c.Device.Set(s.Info())
	})
	c.mu.Lock()
	if gen == c.gen {
		c.cancel, cancel = cancel, nil
	}
	c.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// Close turns the camera off, and takes its picture from the view. It waits for the
// system to do it, on macOS a second at most. So do the unmount, and another [Size] or
// [DeviceID] in a build.
func (c *Camera) Close() {
	c.mu.Lock()
	if c.ended {
		c.mu.Unlock()
		return
	}
	drop := c.detach()
	c.on = false
	c.Live.Set(false)
	c.Waiting.Set(false)
	c.Err.Set(nil)
	c.mu.Unlock()
	drop()
}

// detach leaves what is open, or being opened, which drop ends without the lock.
// c.mu is held.
func (c *Camera) detach() (drop func()) {
	s, cancel, last := c.stream, c.cancel, c.last
	c.stream, c.cancel, c.last = nil, nil, nil
	c.gen++
	return func() {
		if s != nil {
			s.Close()
		}
		if cancel != nil {
			cancel()
		}
		if last != nil {
			last.done()
			// Nothing of it stays in the view.
			_ = c.tex.SubmitImage(image.NewRGBA(image.Rect(0, 0, 1, 1)), nil)
		}
	}
}

// failed ends the opening gen.
func (c *Camera) failed(gen int, err error) {
	c.mu.Lock()
	if gen != c.gen {
		c.mu.Unlock()
		return
	}
	if errors.Is(err, device.ErrSuspended) {
		c.mu.Unlock()
		c.Open()
		return
	}
	drop := c.detach()
	err = refine(err)
	c.Live.Set(false)
	c.Waiting.Set(false)
	c.Err.Set(err)
	onError := c.onError
	c.mu.Unlock()
	drop()
	if onError != nil {
		c.owner.Post(func() { onError(err) })
	}
}

// frame takes a picture of the opening gen: it goes to the texture, stays for a
// photo until the next one, and OnFrame reads it if it is not reading another.
func (c *Camera) frame(gen int, f device.Frame) {
	w, ht := f.Size()
	c.mu.Lock()
	if gen != c.gen || w <= 0 || ht <= 0 {
		c.mu.Unlock()
		f.Done()
		return
	}
	p := &picture{Frame: f}
	p.refs.Store(2)
	old := c.last
	c.last = p
	read := c.onFrame
	if c.reading {
		read = nil
	}
	if read != nil {
		c.reading = true
		p.refs.Add(1)
	}
	if old == nil {
		c.Live.Set(true)
		c.Waiting.Set(false)
	}
	if c.Width.Latest() != w {
		c.Width.Set(w)
	}
	if c.Height.Latest() != ht {
		c.Height.Set(ht)
	}
	// Under the lock, so that what detach submits comes after it.
	if f.RGBA != nil {
		_ = c.tex.SubmitImage(f.RGBA, p.done)
	} else if err := c.tex.SubmitYUV(p.yuv(), p.done); err != nil && err != tela.ErrTextureClosed {
		c.owner.Warn("camera: showing", func() string { return "camera: showing its picture: " + err.Error() })
	}
	c.mu.Unlock()
	if old != nil {
		old.done()
	}
	if read != nil {
		c.owner.Go("reading a picture of the camera", func(context.Context) {
			defer func() {
				p.done()
				c.mu.Lock()
				c.reading = false
				c.mu.Unlock()
			}()
			read(&Frame{Width: w, Height: ht, p: p})
		})
	}
}

// Photo returns the picture that the camera gives now, not mirrored: a copy, which
// the app may keep. Without one it is Err's error, or [ErrNotOpen].
func (c *Camera) Photo() (*image.RGBA, error) {
	c.mu.Lock()
	p := c.last
	if p == nil {
		c.mu.Unlock()
		if err := c.Err.Latest(); err != nil {
			return nil, err
		}
		return nil, ErrNotOpen
	}
	p.refs.Add(1)
	c.mu.Unlock()
	defer p.done()
	return p.rgba(true), nil
}

// JPEG is [Camera.Photo] as the bytes of a JPEG file, with a quality from 1 to 100:
// 85 is a good one. It has no metadata: neither the place nor the time.
func (c *Camera) JPEG(quality int) ([]byte, error) {
	img, err := c.Photo()
	if err != nil {
		return nil, err
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: quality}); err != nil {
		return nil, fmt.Errorf("camera: JPEG: %w", err)
	}
	return b.Bytes(), nil
}
