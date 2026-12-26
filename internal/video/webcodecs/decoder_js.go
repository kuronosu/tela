package webcodecs

import (
	"errors"
	"fmt"
	"math"
	"sync"
	"syscall/js"
	"time"

	"github.com/kuronosu/tela/internal/video/codec"
	"github.com/kuronosu/tela/internal/video/head"
	"github.com/kuronosu/tela/internal/video/media"
	"github.com/kuronosu/tela/internal/video/nal"
	"github.com/kuronosu/tela/internal/video/planes"
)

func init() { media.SetPlatform(browser{}) }

const (
	// queued is how many packets may wait for the browser's decoder, besides
	// those it works on, and copying how many frames may wait for their copy,
	// before Decode waits. More would only be memory: a decoder has few frames
	// of its own to give out, and stops until they are closed.
	queued  = 2
	copying = 2
	// limit is how long the browser may do nothing before its decoder is taken
	// for stuck.
	limit = 10 * time.Second
	// spare is how many buffers of a size a decoder keeps for its next frames.
	spare = 12
)

// browser is the media.Platform.
type browser struct{}

// config is the VideoDecoderConfig of a track.
func config(t media.Track, codec string, soft bool) js.Value {
	c := js.Global().Get("Object").New()
	c.Set("codec", codec)
	if t.Width > 0 && t.Height > 0 {
		c.Set("codedWidth", t.Width)
		c.Set("codedHeight", t.Height)
	}
	if t.Codec == media.H264 || t.Codec == media.HEVC {
		// The packets are as MP4 and Matroska have them, with the length of
		// each NAL unit, and their parameter sets are here.
		c.Set("description", bytesOf(t.CodecPrivate))
	}
	accel := "no-preference"
	if soft {
		accel = "prefer-software"
	}
	c.Set("hardwareAcceleration", accel)
	return c
}

// Supports implements media.Platform.
func (browser) Supports(t media.Track) error {
	name := codecString(t)
	if name == "" {
		return media.ErrPlatform{Why: "the file does not say its parameters"}
	}
	class := js.Global().Get("VideoDecoder")
	if !class.Truthy() {
		if !js.Global().Get("isSecureContext").Truthy() {
			return media.ErrPlatform{Why: "the browser decodes it only for a secure page: serve this one over https, or from localhost"}
		}
		return media.ErrPlatform{Why: "this browser has no WebCodecs"}
	}
	var res js.Value
	err := try(func() { res = class.Call("isConfigSupported", config(t, name, false)) })
	if err == nil {
		res, err = await(res)
	}
	if err != nil {
		return media.ErrPlatform{Why: "this browser does not decode " + name + ": " + err.Error()}
	}
	if !res.Get("supported").Truthy() {
		return media.ErrPlatform{Why: "this browser does not decode " + name}
	}
	return nil
}

// New implements media.Platform.
func (b browser) New(t media.Track) (media.Decoder, error) {
	if err := b.Supports(t); err != nil {
		return nil, err
	}
	d := &decoder{track: t, codec: codecString(t), wake: make(chan struct{}, 1), pics: map[int]*picture{}}
	d.output = js.FuncOf(func(_ js.Value, a []js.Value) any { d.onOutput(a[0].Int(), a[1]); return nil })
	d.failed = js.FuncOf(func(_ js.Value, a []js.Value) any { d.onError(a[0].Int(), a[1]); return nil })
	d.copied = js.FuncOf(func(_ js.Value, a []js.Value) any { d.onCopy(a[0].Int(), a[1], true); return nil })
	d.missed = js.FuncOf(func(_ js.Value, a []js.Value) any { d.onCopy(a[0].Int(), a[1], false); return nil })
	d.ring = js.FuncOf(func(js.Value, []js.Value) any { d.poke(); return nil })
	if err := d.open(); err != nil {
		d.Close()
		return nil, err
	}
	return d, nil
}

// decoder is a media.Decoder over a VideoDecoder.
//
// The browser decodes on threads of its own and calls back: with each frame,
// whose planes are copied at once to an ArrayBuffer (copyTo, on the browser's
// side too) so that it can be closed, and when each copy is done. Decode gives
// it a packet, waits while enough of them are on their way, and returns the
// frames whose copy is done, for which it copies the ArrayBuffer to Go's
// memory. So Decode blocks its goroutine, never in a call of the browser's: the
// callbacks run meanwhile, and the UI.
//
// mu is for the buffers, which Frame.Done gives back from any goroutine. The
// rest needs none: the program has one thread, on which a goroutine runs until
// it waits, and the callbacks wait for nothing.
type decoder struct {
	track media.Track
	codec string
	soft  bool // software decoding only, after another failed
	dec   js.Value
	// session counts the VideoDecoders, so that the last words of one that
	// was replaced are not taken for the next one's.
	session int

	output, failed, copied, missed, ring js.Func
	wake                                 chan struct{}

	pics   map[int]*picture // whose copy goes on, by number
	next   int
	out    []*picture // in the order they are shown
	err    error
	dead   bool // there is no VideoDecoder: the next key frame makes one
	key    bool // the next packet has to be a key frame
	alive  bool // a frame came since the last failure
	closed bool

	jsFree []js.Value // Uint8Arrays
	mu     sync.Mutex
	free   [][]byte
}

// picture is a frame of the browser's on its way to Go.
type picture struct {
	frame   js.Value // to close
	buf     js.Value // a Uint8Array
	n       int      // its length
	format  planes.Format
	at      []planes.Plane
	m       media.Frame // without its planes
	done    bool
	dropped bool // a Reset came
}

// open makes the VideoDecoder.
func (d *decoder) open() error {
	d.session++
	d.key, d.err = true, nil
	return try(func() {
		o := js.Global().Get("Object").New()
		o.Set("output", d.output.Call("bind", nil, d.session))
		o.Set("error", d.failed.Call("bind", nil, d.session))
		d.dec = js.Global().Get("VideoDecoder").New(o)
		d.dec.Set("ondequeue", d.ring)
		d.dec.Call("configure", config(d.track, d.codec, d.soft))
		d.dead = false
	})
}

// shut closes the VideoDecoder.
func (d *decoder) shut() {
	if d.dec.Truthy() {
		d.dec.Set("ondequeue", nil) // an event may be on its way
		if d.dec.Get("state").String() != "closed" {
			_ = try(func() { d.dec.Call("close") })
		}
	}
	d.dec, d.dead = js.Undefined(), true
}

func (d *decoder) poke() {
	select {
	case d.wake <- struct{}{}:
	default:
	}
}

// ---- The callbacks ----

func (d *decoder) onOutput(session int, frame js.Value) {
	if session != d.session || d.closed {
		frame.Call("close")
		return
	}
	defer d.poke()
	p := &picture{frame: frame}
	err := try(func() {
		name := frame.Get("format")
		f, ok := planes.Formats[name.String()]
		how := js.Undefined()
		if name.Type() != js.TypeString || !ok {
			f, how = planes.RGBA, js.Global().Get("Object").New()
			how.Set("format", "RGBA")
			how.Set("colorSpace", "srgb")
		}
		rect := frame.Get("visibleRect")
		p.format = f
		p.m.Width, p.m.Height = rect.Get("width").Int(), rect.Get("height").Int()
		p.m.PTS = time.Duration(frame.Get("timestamp").Float()) * time.Microsecond
		if c := frame.Get("colorSpace"); c.Truthy() {
			if m := c.Get("matrix"); m.Type() == js.TypeString {
				p.m.Matrix = planes.MatrixOf(m.String())
			}
			p.m.FullRange = c.Get("fullRange").Truthy()
		}
		p.n = frame.Call("allocationSize", how).Int()
		p.buf = d.array(p.n)
		d.next++
		frame.Call("copyTo", p.buf, how).Call("then", d.copied.Call("bind", nil, d.next), d.missed.Call("bind", nil, d.next))
	})
	if err != nil {
		frame.Call("close")
		d.fail(err)
		return
	}
	d.pics[d.next] = p
	d.out = append(d.out, p)
	d.alive = true
}

func (d *decoder) onCopy(id int, v js.Value, ok bool) {
	p := d.pics[id]
	delete(d.pics, id)
	if p == nil {
		return
	}
	p.frame.Call("close")
	if p.dropped || d.closed {
		d.giveArray(p.buf)
		return
	}
	defer d.poke()
	if !ok {
		d.fail(js.Error{Value: v})
		return
	}
	for i := range v.Length() {
		l := v.Index(i)
		p.at = append(p.at, planes.Plane{Offset: l.Get("offset").Int(), Stride: l.Get("stride").Int()})
	}
	p.done = true
}

func (d *decoder) onError(session int, e js.Value) {
	if session == d.session {
		d.fail(js.Error{Value: e})
		d.poke()
	}
}

func (d *decoder) fail(err error) {
	if d.err == nil {
		d.err = err
	}
}

// ---- media.Decoder ----

func (d *decoder) Decode(p media.Packet) ([]media.Frame, error) {
	if d.closed {
		return nil, codec.ErrClosed
	}
	if (d.dead || d.key) && !p.Key || len(p.Data) == 0 {
		return nil, nil
	}
	if d.key && d.track.Codec == media.VP9 && len(d.track.CodecPrivate) == 0 {
		// The file does not say the profile, but the frame does.
		if q, ok := head.Key(media.VP9, nal.Params{}, p.Data, nil); ok {
			if name := vp9String(d.track, q); name != d.codec {
				d.codec = name
				d.shut()
			}
		}
	}
	if d.dead {
		if err := d.open(); err != nil {
			return d.failure(nil, err)
		}
	}
	err := try(func() {
		c := js.Global().Get("Object").New()
		kind := "delta"
		if p.Key {
			kind = "key"
		}
		c.Set("type", kind)
		// Rounded down: a frame is never after the time that is its own.
		c.Set("timestamp", math.Floor(float64(p.PTS)/1e3))
		data := bytesOf(p.Data)
		c.Set("data", data)
		c.Set("transfer", []any{data.Get("buffer")})
		d.dec.Call("decode", js.Global().Get("EncodedVideoChunk").New(c))
	})
	if err != nil {
		d.fail(err)
	}
	d.key = false
	d.wait(func() bool {
		return d.dec.Get("decodeQueueSize").Int() <= queued && len(d.pics) <= copying
	})
	return d.take()
}

func (d *decoder) Flush() ([]media.Frame, error) {
	if d.closed {
		return nil, codec.ErrClosed
	}
	if d.dead || d.key {
		return nil, nil
	}
	var p js.Value
	if err := try(func() { p = d.dec.Call("flush") }); err != nil {
		d.fail(err)
	} else if _, err := await(p); err != nil {
		d.fail(err)
	}
	d.key = true // as the browser asks after a flush
	d.wait(func() bool { return len(d.pics) == 0 })
	return d.take()
}

// wait waits until ok, or a failure.
func (d *decoder) wait(ok func() bool) {
	if d.err != nil || ok() {
		return
	}
	stuck := time.NewTimer(limit)
	defer stuck.Stop()
	for d.err == nil && !ok() {
		select {
		case <-d.wake:
		case <-stuck.C:
			d.fail(errors.New("the browser's decoder does not answer"))
		}
	}
}

// take returns the frames whose copy is done, up to one that is not, and the
// failure, if there was one.
func (d *decoder) take() (frames []media.Frame, err error) {
	for len(d.out) > 0 && d.out[0].done {
		p := d.out[0]
		d.out[0] = nil
		d.out = d.out[1:]
		m := p.m
		buf := d.memory(p.n + p.format.Extra(m.Width, m.Height))
		js.CopyBytesToGo(buf[:p.n], p.buf)
		d.giveArray(p.buf)
		if !p.format.SetPlanes(&m, buf, p.n, p.at) {
			d.give(buf)
			d.fail(errors.New("a frame with its planes out of place"))
			break
		}
		m.Release = func() { d.give(buf) }
		frames = append(frames, m)
	}
	if d.err != nil {
		return d.failure(frames, d.err)
	}
	return frames, nil
}

// failure ends the VideoDecoder, which failed with err. The next key frame
// makes another: a browser takes back the decoder of a page that was hidden
// for long, a file may be damaged in one place, and a decoder of the graphics
// card, or its frames, may fail where that of software does not. That one is
// tried when none of Tela's takes over (media.DecoderFor).
func (d *decoder) failure(frames []media.Frame, err error) ([]media.Frame, error) {
	again := false
	var e js.Error
	switch {
	case errors.As(err, &e) && e.Value.Get("name").String() == "QuotaExceededError":
		again = d.alive
	case !d.soft && !media.Registered(d.track.Codec):
		d.soft, again = true, true
	}
	d.alive = false
	d.drop()
	d.shut()
	if again {
		return frames, fmt.Errorf("%w: the browser's %s decoder: %w", media.ErrLost, d.codec, err)
	}
	return frames, fmt.Errorf("%w: the browser's %s decoder: %w", media.ErrFormat, d.codec, err)
}

// drop forgets the frames on their way.
func (d *decoder) drop() {
	for _, p := range d.out {
		if p.done {
			d.giveArray(p.buf)
		} else {
			p.dropped = true
		}
	}
	d.out, d.err = nil, nil
}

func (d *decoder) Reset() {
	if d.closed || d.dead {
		return
	}
	d.drop()
	d.key = true
	if err := try(func() {
		d.dec.Call("reset")
		d.dec.Call("configure", config(d.track, d.codec, d.soft))
	}); err != nil {
		d.shut() // the next packet makes another
	}
}

func (d *decoder) Close() error {
	if d.closed {
		return nil
	}
	d.drop()
	d.shut()
	d.closed = true
	// The frames whose copy goes on are closed after it.
	go func() {
		for i := 0; len(d.pics) > 0 && i < 100; i++ {
			time.Sleep(10 * time.Millisecond)
		}
		for _, f := range []js.Func{d.output, d.failed, d.copied, d.missed, d.ring} {
			f.Release()
		}
	}()
	d.jsFree = nil
	return nil
}

// ---- Memory ----

// array is a Uint8Array of n bytes.
func (d *decoder) array(n int) js.Value {
	for i := len(d.jsFree) - 1; i >= 0; i-- {
		if a := d.jsFree[i]; a.Length() == n {
			d.jsFree = append(d.jsFree[:i], d.jsFree[i+1:]...)
			return a
		}
	}
	d.jsFree = nil // of another size
	return js.Global().Get("Uint8Array").New(n)
}

func (d *decoder) giveArray(a js.Value) {
	if len(d.jsFree) < spare && !d.closed {
		d.jsFree = append(d.jsFree, a)
	}
}

// memory is n bytes for a frame, and give takes them back.
func (d *decoder) memory(n int) []byte {
	d.mu.Lock()
	defer d.mu.Unlock()
	if k := len(d.free) - 1; k >= 0 {
		if b := d.free[k]; len(b) == n {
			d.free = d.free[:k]
			return b
		}
		d.free = nil // of another size
	}
	return make([]byte, n)
}

func (d *decoder) give(b []byte) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.free) < spare {
		d.free = append(d.free, b)
	}
}

// ---- JavaScript ----

func bytesOf(b []byte) js.Value {
	a := js.Global().Get("Uint8Array").New(len(b))
	js.CopyBytesToJS(a, b)
	return a
}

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

// await waits for a promise, limit at most.
func await(p js.Value) (js.Value, error) {
	type result struct {
		v   js.Value
		err error
	}
	c := make(chan result, 1)
	var yes, no js.Func
	yes = js.FuncOf(func(_ js.Value, a []js.Value) any { c <- result{v: a[0]}; return nil })
	no = js.FuncOf(func(_ js.Value, a []js.Value) any { c <- result{err: js.Error{Value: a[0]}}; return nil })
	p.Call("then", yes, no)
	stuck := time.NewTimer(limit)
	defer stuck.Stop()
	select {
	case r := <-c:
		yes.Release()
		no.Release()
		return r.v, r.err
	case <-stuck.C:
		return js.Undefined(), errors.New("the browser does not answer")
	}
}
