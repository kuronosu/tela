package aac

import (
	"errors"
	"fmt"
	"math"
	"syscall/js"
	"time"
	"unsafe"

	"github.com/kuronosu/tela/internal/video/media"
)

const (
	// queued is how many packets may wait for the browser's decoder before
	// Decode waits: 200 ms at 44.1 kHz.
	queued = 8
	// limit is how long the browser may do nothing before its decoder is taken
	// for stuck, and wholeLimit how long it may take to decode a file.
	limit      = 10 * time.Second
	wholeLimit = 2 * time.Minute
	// failures is how many decoders in a row may fail before their first sound
	// until the track is taken for damaged. One fails for each damaged packet.
	failures = 16
)

func decoderConfig(t media.Track, c config) js.Value {
	o := js.Global().Get("Object").New()
	o.Set("codec", fmt.Sprintf("mp4a.40.%d", c.object))
	o.Set("sampleRate", c.rate)
	channels := c.channels
	if channels == 0 {
		channels = max(t.Channels, 1)
	}
	o.Set("numberOfChannels", channels)
	asc := js.Global().Get("Uint8Array").New(len(t.CodecPrivate))
	js.CopyBytesToJS(asc, t.CodecPrivate)
	o.Set("description", asc)
	return o
}

// Check returns nil when the browser's AudioDecoder decodes the track, and
// else a media.ErrPlatform that says why not. It waits for the browser.
func Check(t media.Track) error {
	c, err := parseConfig(t.CodecPrivate)
	if err != nil {
		return err
	}
	class := js.Global().Get("AudioDecoder")
	if !class.Truthy() {
		if !js.Global().Get("isSecureContext").Truthy() {
			return media.ErrPlatform{Why: "the browser decodes it only for a secure page: serve this one over https, or from localhost"}
		}
		return media.ErrPlatform{Why: "this browser has no AudioDecoder"}
	}
	var res js.Value
	err = try(func() { res = class.Call("isConfigSupported", decoderConfig(t, c)) })
	if err == nil {
		res, err = await(res, limit)
	}
	if err != nil {
		return media.ErrPlatform{Why: "this browser does not decode AAC: " + err.Error()}
	}
	if !res.Get("supported").Truthy() {
		return media.ErrPlatform{Why: "this browser does not decode AAC"}
	}
	return nil
}

// newDecoder makes the decoder of a track that Check accepts.
func newDecoder(t media.Track) (Decoder, error) {
	c, err := parseConfig(t.CodecPrivate)
	if err != nil {
		return nil, err
	}
	d := &decoder{config: decoderConfig(t, c), wake: make(chan struct{}, 1)}
	d.output = js.FuncOf(func(_ js.Value, a []js.Value) any { d.onOutput(a[0].Int(), a[1]); return nil })
	d.failed = js.FuncOf(func(_ js.Value, a []js.Value) any {
		if a[0].Int() == d.session {
			d.fail(js.Error{Value: a[1]})
		}
		return nil
	})
	d.ring = js.FuncOf(func(js.Value, []js.Value) any { d.poke(); return nil })
	if err := d.open(); err != nil {
		d.Close()
		return nil, damaged(err)
	}
	return d, nil
}

// decoder is a Decoder over an AudioDecoder. The browser decodes on threads of
// its own and calls back with the samples, which are copied at once. Decode
// gives it a packet and waits while many are queued, on a channel, so that the
// callbacks and the UI run meanwhile.
//
// It has no lock: the program has one thread, on which a goroutine runs until
// it waits, and the callbacks wait for nothing.
type decoder struct {
	config js.Value
	dec    js.Value
	// session counts the AudioDecoders and their resets, so that the last
	// words of one are not taken for the next one's.
	session              int
	output, failed, ring js.Func
	wake                 chan struct{}

	out    []Block
	err    error // of dec, which the browser closed
	lost   int   // the decoders that failed since the last sound
	dead   bool  // there is no AudioDecoder: the next packet makes one
	closed bool

	plane   js.Value // a Float32Array of a plane, and its bytes
	bytes   js.Value
	planeN  int
	options []js.Value // of copyTo, by channel
	one     []float32
}

func (d *decoder) open() error {
	d.session++
	d.err = nil
	return try(func() {
		o := js.Global().Get("Object").New()
		o.Set("output", d.output.Call("bind", nil, d.session))
		o.Set("error", d.failed.Call("bind", nil, d.session))
		d.dec = js.Global().Get("AudioDecoder").New(o)
		d.dec.Set("ondequeue", d.ring)
		d.dec.Call("configure", d.config)
		d.dead = false
	})
}

func (d *decoder) shut() {
	if d.dec.Truthy() {
		d.dec.Set("ondequeue", nil)
		if d.dec.Get("state").String() != "closed" {
			_ = try(func() { d.dec.Call("close") })
		}
	}
	d.session++
	d.dec, d.dead = js.Undefined(), true
}

func (d *decoder) poke() {
	select {
	case d.wake <- struct{}{}:
	default:
	}
}

func (d *decoder) fail(err error) {
	if d.err == nil {
		d.err = err
	}
	d.poke()
}

func (d *decoder) onOutput(session int, data js.Value) {
	defer data.Call("close")
	if session != d.session || d.closed {
		return
	}
	defer d.poke()
	n, ch := data.Get("numberOfFrames").Int(), data.Get("numberOfChannels").Int()
	if n == 0 || ch == 0 {
		return
	}
	if n != d.planeN {
		d.plane = js.Global().Get("Float32Array").New(n)
		d.bytes = js.Global().Get("Uint8Array").New(d.plane.Get("buffer"))
		d.one, d.planeN = make([]float32, n), n
	}
	b := Block{
		At:   time.Duration(data.Get("timestamp").Float()) * time.Microsecond,
		Rate: int(data.Get("sampleRate").Float()), Channels: ch,
		Samples: make([]float32, n*ch),
	}
	err := try(func() {
		for c := range ch {
			if c == len(d.options) {
				o := js.Global().Get("Object").New()
				o.Set("planeIndex", c)
				o.Set("format", "f32-planar") // which every browser converts to
				d.options = append(d.options, o)
			}
			data.Call("copyTo", d.plane, d.options[c])
			js.CopyBytesToGo(raw(d.one), d.bytes)
			for i, v := range d.one {
				b.Samples[i*ch+c] = v
			}
		}
	})
	if err != nil {
		d.fail(err)
		return
	}
	d.out, d.lost = append(d.out, b), 0
}

// raw is the memory of s.
func raw(s []float32) []byte {
	return unsafe.Slice((*byte)(unsafe.Pointer(&s[0])), 4*len(s))
}

func (d *decoder) Decode(p media.Packet) ([]Block, error) {
	if d.closed || len(p.Data) == 0 {
		return nil, nil
	}
	if d.dead {
		if err := d.open(); err != nil {
			return nil, damaged(err)
		}
	}
	err := try(func() {
		c := js.Global().Get("Object").New()
		c.Set("type", "key")
		c.Set("timestamp", math.Round(float64(p.PTS)/1e3))
		c.Set("duration", math.Round(float64(p.Duration)/1e3))
		data := js.Global().Get("Uint8Array").New(len(p.Data))
		js.CopyBytesToJS(data, p.Data)
		c.Set("data", data)
		d.dec.Call("decode", js.Global().Get("EncodedAudioChunk").New(c))
	})
	if err != nil {
		d.fail(err)
	}
	d.wait(func() bool { return d.dec.Get("decodeQueueSize").Int() <= queued })
	return d.take()
}

func (d *decoder) Flush() ([]Block, error) {
	if d.closed || d.dead {
		return d.take()
	}
	var p js.Value
	err := try(func() { p = d.dec.Call("flush") })
	if err == nil {
		_, err = await(p, limit)
	}
	if err != nil {
		d.fail(err)
	}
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
			d.fail(errors.New("it does not answer"))
		}
	}
}

// take returns the blocks that came. A decoder that failed, for a damaged
// packet or because the browser took it back, is replaced by the next packet,
// and what it had is silence.
func (d *decoder) take() ([]Block, error) {
	out := d.out
	d.out = nil
	if err := d.err; err != nil {
		d.shut()
		d.err = nil
		if d.lost++; d.lost > failures {
			return out, damaged(err)
		}
	}
	return out, nil
}

func damaged(err error) error {
	return fmt.Errorf("%w: the browser's AAC decoder: %w", media.ErrFormat, err)
}

func (d *decoder) Reset() {
	d.out, d.lost = nil, 0
	if d.closed || d.dead {
		return
	}
	d.shut()
}

func (d *decoder) Close() error {
	if d.closed {
		return nil
	}
	d.shut()
	d.closed, d.out = true, nil
	// A callback may be on its way.
	time.AfterFunc(time.Second, func() {
		d.output.Release()
		d.failed.Release()
		d.ring.Release()
	})
	return nil
}

// ---- A file decoded whole ----

const hasWhole = true

// whole is the samples of a file, which stay in the browser's AudioBuffer.
type whole struct {
	buf            js.Value
	rate, channels int
	length         int64

	plane, bytes js.Value
	one          []float32
}

// decodeWhole decodes ADTS frames of a rate. The context has that rate, so
// that the browser does not convert it; if it does, that of the buffer is
// what counts, and neither the pitch nor the length change.
func decodeWhole(data []byte, rate int) (*whole, error) {
	class := js.Global().Get("OfflineAudioContext")
	if !class.Truthy() {
		return nil, media.ErrPlatform{Why: "this browser has no Web Audio"}
	}
	var p js.Value
	err := try(func() {
		a := js.Global().Get("Uint8Array").New(len(data))
		js.CopyBytesToJS(a, data)
		p = class.New(1, 1, rate).Call("decodeAudioData", a.Get("buffer"))
	})
	if err != nil {
		return nil, media.ErrPlatform{Why: "this browser does not decode it: " + err.Error()}
	}
	buf, err := await(p, wholeLimit)
	if err != nil {
		return nil, media.ErrPlatform{Why: "this browser does not decode AAC, or the file is damaged: " + err.Error()}
	}
	return &whole{buf: buf, rate: int(buf.Get("sampleRate").Float()),
		channels: buf.Get("numberOfChannels").Int(), length: int64(buf.Get("length").Int())}, nil
}

// read fills dst from a frame on, which it has.
func (w *whole) read(dst []float32, at int64) error {
	n := len(dst) / w.channels
	if len(w.one) < n {
		w.plane = js.Global().Get("Float32Array").New(n)
		w.bytes = js.Global().Get("Uint8Array").New(w.plane.Get("buffer"))
		w.one = make([]float32, n)
	}
	return try(func() {
		for c := range w.channels {
			w.buf.Call("copyFromChannel", w.plane, c, at)
			js.CopyBytesToGo(raw(w.one), w.bytes)
			for i, v := range w.one[:n] {
				dst[i*w.channels+c] = v
			}
		}
	})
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

// await waits for a promise, for a time at most.
func await(p js.Value, limit time.Duration) (js.Value, error) {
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
