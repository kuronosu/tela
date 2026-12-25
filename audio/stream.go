package audio

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/kuronosu/tela/internal/audio/device"
	"github.com/kuronosu/tela/internal/audio/flac"
	"github.com/kuronosu/tela/internal/audio/pcm"
	"github.com/kuronosu/tela/internal/audio/system"
	"github.com/kuronosu/tela/internal/audio/wav"
	"github.com/kuronosu/tela/internal/core"
)

// StreamOptions are the options of [OpenOutput], [OpenInput] and [Record]. The
// zero value is the default device, in its own format, with the lowest
// latency.
type StreamOptions struct {
	// Device is the ID of one of [Devices]. "" is the default device, which the
	// stream follows when the user changes it.
	Device string
	// Format is the format of the samples. The system converts them to the
	// device's. A zero Rate or Channels is the device's own: read it from the
	// stream before Start.
	Format Format
	// Latency is the time between the process function and the speaker, or the
	// microphone and the function: the system gives the nearest it can, and 0
	// is the lowest one it is expected to keep up with. A sound that answers to
	// the user wants that; one that does not saves energy with 100 ms.
	Latency time.Duration
	// Name is the stream's name in the system's volume mixer: the app's title
	// without it.
	Name string
	// OnError is called, on a goroutine, if the stream ends by itself: its
	// device went away and there is no other. It may set the state of a
	// component.
	OnError func(error)
}

// stream is what an Output and an Input share.
type stream struct {
	sys  *system.System
	s    device.Stream
	what string
	once sync.Once

	mu      sync.Mutex
	running bool
	done    bool
}

// openStream opens a stream of the app that is running, or of the process.
func openStream(opts StreamOptions, process func([]float32), input bool) (*stream, error) {
	sys, name, id := running()
	return openStreamOf(sys, name, id, opts, process, input)
}

// openStreamOf is openStream for what running returned, which is for its
// goroutine.
func openStreamOf(sys *system.System, name, id string, opts StreamOptions, process func([]float32), input bool) (*stream, error) {
	what, open := "OpenOutput", device.Driver.OpenOutput
	if input {
		what, open = "OpenInput", device.Driver.OpenInput
	}
	if process == nil {
		return nil, fmt.Errorf("audio: %s: the process function is nil", what)
	}
	if f := opts.Format; f.Rate != 0 || f.Channels != 0 {
		// The fields that are not given are the device's.
		if err := (pcm.Format{Rate: orInt(f.Rate, 48000), Channels: orInt(f.Channels, 2)}).Check(); err != nil {
			return nil, fmt.Errorf("audio: %s: %w", what, err)
		}
	}
	st := &stream{sys: sys, what: "an output"}
	if input {
		st.what = "an input"
	}
	if opts.Name != "" {
		st.what += fmt.Sprintf(" named %q", opts.Name)
	}
	drv, err := sys.Acquire(name, id)
	if err == nil {
		st.s, err = open(drv, device.Config{
			Device: opts.Device, Format: opts.Format, Latency: opts.Latency,
			Name: orString(opts.Name, name), App: name, AppID: id,
			Process: process,
			Failed: func(err error) {
				st.mu.Lock()
				st.running, st.done = false, true
				st.mu.Unlock()
				if opts.OnError != nil {
					opts.OnError(fmt.Errorf("audio: %w", refine(err, input)))
				}
			},
		})
		if err != nil {
			sys.Release()
		}
	}
	if err != nil {
		return nil, fmt.Errorf("audio: %s: %w", what, refine(err, input))
	}
	sys.Join(st)
	return st, nil
}

func orInt(a, b int) int {
	if a != 0 {
		return a
	}
	return b
}

func orString(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// running returns where the running app plays, and what it is called.
func running() (sys *system.System, name, id string) {
	if o, ok := core.RunningOwner(); ok {
		name, id = o.App()
		if s, ok := o.Service(system.Key).(*system.System); ok {
			return s, name, id
		}
	}
	return process(), name, id
}

// State implements system.Member.
func (s *stream) State() (system.State, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running {
		return system.Running, s.what
	}
	return system.Idle, s.what
}

// Refresh implements system.Member.
func (s *stream) Refresh() {}

// End implements system.Member.
func (s *stream) End() { s.close() }

func (s *stream) start(yes bool) error {
	f := s.s.Stop
	if yes {
		f = s.s.Start
	}
	err := f()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.running = yes && err == nil && !s.done
	return err
}

func (s *stream) close() error {
	var err error
	s.once.Do(func() {
		err = s.s.Close()
		s.mu.Lock()
		s.running, s.done = false, true
		s.mu.Unlock()
		s.sys.Leave(s)
		s.sys.Release()
	})
	return err
}

// Output plays the samples of a function ([OpenOutput]). Its methods are safe
// from any goroutine, but not from its process function.
type Output struct{ s *stream }

// OpenOutput opens a stream of samples that process makes as they are to be
// heard: a synthesizer, a game, a mixer. It opens stopped: Start runs it, and
// Close ends it.
//
//	out, err := audio.OpenOutput(audio.StreamOptions{
//	    Format: audio.Format{Rate: 48000, Channels: 1},
//	}, func(samples []float32) {
//	    for i := range samples {
//	        samples[i] = float32(0.2 * math.Sin(phase))
//	        phase += 2 * math.Pi * 440 / 48000
//	    }
//	})
//
// process runs on a goroutine of its own, a hundred times a second or more. It
// fills the whole of samples, interleaved and at first all zero, which is
// silence; they are valid during the call only. It must not wait for anything,
// such as a channel, a file or a lock held for long, nor allocate much: a late
// one is heard as a gap ([Output.Underruns]). To tell it something, use an
// atomic. Samples that jump are heard as a click: raise and lower a sound over a few
// milliseconds.
//
// It opens on the system of the app that is running. A test plays it with
// telatest's App.Audio; without an app mounted, a test has [ErrNoDevice].
func OpenOutput(opts StreamOptions, process func(samples []float32)) (*Output, error) {
	s, err := openStream(opts, process, false)
	if err != nil {
		return nil, err
	}
	return &Output{s}, nil
}

// Format is the format of the samples.
func (o *Output) Format() Format { return o.s.s.Format() }

// Start runs the stream, and Stop pauses it at once: what was made and not
// heard is heard first after the next Start, unless Flush drops it. Stop waits
// for a process function that is running.
func (o *Output) Start() error { return o.s.start(true) }

// Stop pauses the stream. See [Output.Start].
func (o *Output) Stop() error { return o.s.start(false) }

// Flush drops the samples that were made and not heard.
func (o *Output) Flush() error { return o.s.s.Flush() }

// Latency is the time between the process function and the speaker, as the
// system tells it now.
func (o *Output) Latency() time.Duration { return o.s.s.Latency() }

// Time is how much of what process made the speaker has played, by the
// device's clock: the time to draw what is heard. It counts what Flush dropped.
func (o *Output) Time() time.Duration { return o.s.time() }

// Underruns is how many times the device had no samples in time.
func (o *Output) Underruns() int64 { return o.s.s.Stats().Underruns }

// Close ends the stream.
func (o *Output) Close() error { return o.s.close() }

func (s *stream) time() time.Duration {
	f, _, ok := s.s.Position()
	if !ok {
		return 0
	}
	return s.s.Format().Duration(f)
}

// Input gives the samples of a microphone to a function ([OpenInput]). Its
// methods are safe from any goroutine, but not from its process function.
type Input struct{ s *stream }

// OpenInput opens a stream that gives process what the microphone captures:
// for a level meter, a tuner, a call. [Record] writes a file. It opens stopped:
// Start runs it, and Close ends it. process is as [OpenOutput]'s, with samples
// to read.
//
// The system may ask the user for the permission, and OpenInput waits for the
// answer: call it on a goroutine (tela.UseGo). The error wraps [ErrPermission] if
// it is denied.
func OpenInput(opts StreamOptions, process func(samples []float32)) (*Input, error) {
	s, err := openStream(opts, process, true)
	if err != nil {
		return nil, err
	}
	return &Input{s}, nil
}

// Format is the format of the samples.
func (i *Input) Format() Format { return i.s.s.Format() }

// Start runs the stream.
func (i *Input) Start() error { return i.s.start(true) }

// Stop pauses the stream at once. It waits for a process function that is
// running.
func (i *Input) Stop() error { return i.s.start(false) }

// Latency is the time between the microphone and the process function, as the
// system tells it now.
func (i *Input) Latency() time.Duration { return i.s.s.Latency() }

// Time is how much was captured, by the device's clock.
func (i *Input) Time() time.Duration { return i.s.time() }

// Overruns is how many times samples were lost because process was late.
func (i *Input) Overruns() int64 { return i.s.s.Stats().Underruns }

// Close ends the stream.
func (i *Input) Close() error { return i.s.close() }

// Codec is a format of file that [NewEncoder] and [Record] write.
type Codec int

const (
	// WAV is uncompressed: a minute of stereo at 48 kHz is 11 MB.
	WAV Codec = iota + 1
	// FLAC loses nothing and is about half of WAV.
	FLAC
)

func (c Codec) String() string {
	switch c {
	case WAV:
		return "WAV"
	case FLAC:
		return "FLAC"
	}
	return fmt.Sprintf("Codec(%d)", int(c))
}

// EncoderOption is an option of [NewEncoder] and [Record].
type EncoderOption func(*encoderOptions)

type encoderOptions struct {
	bits int
	tags Tags
}

// Bits is the size of the samples of the file: 16, as without it, or 24; in a
// WAV also 32, which is float and neither rounds nor clips.
func Bits(n int) EncoderOption { return func(o *encoderOptions) { o.bits = n } }

// WithTags writes what the file says about itself, which [Decoder].Tags and other
// programs read: nothing for a field that is empty.
//
//	audio.NewEncoder(w, audio.FLAC, format, audio.WithTags(audio.Tags{Title: "Take 1", Cover: png}))
//
// A [WAV] has no place for the Cover, and leaves it out. In a [FLAC] it is at most
// 16 MB.
func WithTags(t Tags) EncoderOption { return func(o *encoderOptions) { o.tags = t } }

// Encoder writes samples to a file, as [WAV] or [FLAC]. It is used by one
// goroutine at a time.
type Encoder struct {
	e      pcm.Encoder
	ch     int
	closed bool
}

// NewEncoder returns an encoder that writes to w. Close it to finish the file,
// and then close w. The size of the file is in its first bytes, so a w that is
// an io.Seeker, such as an *os.File, gets an exact one at the end; in any other
// it says that it is not known, which players accept.
func NewEncoder(w io.Writer, codec Codec, f Format, opts ...EncoderOption) (*Encoder, error) {
	o := encoderOptions{bits: 16}
	for _, opt := range opts {
		opt(&o)
	}
	var e pcm.Encoder
	var err error
	switch codec {
	case WAV:
		e, err = wav.NewEncoder(w, f, o.bits, o.tags)
	case FLAC:
		e, err = flac.NewEncoder(w, f, o.bits, o.tags)
	default:
		err = fmt.Errorf("%w: %v is not a codec; use audio.WAV or audio.FLAC", ErrUnsupported, codec)
	}
	if err != nil {
		return nil, fmt.Errorf("audio: %w", err)
	}
	return &Encoder{e: e, ch: f.Channels}, nil
}

// Write adds samples, whose length is a multiple of the channels. Those beyond
// -1 and 1 are clipped, but for a WAV of 32 bits.
func (e *Encoder) Write(samples []float32) error {
	switch {
	case e.closed:
		return fmt.Errorf("audio: Encoder.Write: %w", ErrClosed)
	case len(samples)%e.ch != 0:
		return fmt.Errorf("audio: Encoder.Write: %d samples are not whole frames of %d channels", len(samples), e.ch)
	}
	return e.e.Write(samples)
}

// Close finishes the file. It does not close the writer.
func (e *Encoder) Close() error {
	if e.closed {
		return nil
	}
	e.closed = true
	return e.e.Close()
}

// recordAhead is how much of a recording waits for a slow writer.
const recordAhead = 5 * time.Second

// Record writes what the microphone captures to w until ctx is done, and then
// finishes the file and returns nil. It is made for a goroutine of a
// component:
//
//	tela.UseGo(func(ctx context.Context) {
//	    if !recording {
//	        return
//	    }
//	    f, err := os.Create(path)
//	    if err == nil {
//	        err = errors.Join(audio.Record(ctx, f, audio.FLAC, audio.StreamOptions{}), f.Close())
//	    }
//	    setErr(err)
//	}, recording, path)
//
// With an error the file has what was captured before it, finished if it could
// be: the device went away, w failed, or w was so slow that samples were lost, which
// are silence in the file. If the stream cannot be opened it writes nothing, nor
// if ctx is done before it is, such as while the user is asked for the permission:
// it does not wait for the answer.
func Record(ctx context.Context, w io.Writer, codec Codec, opts StreamOptions, enc ...EncoderOption) error {
	if ctx.Err() != nil {
		return nil
	}
	r := &recorder{}
	onError := opts.OnError
	sys, name, id := running()
	defer sys.Hold(func() bool { return ctx.Err() != nil })() // an app that ends waits for the file
	bell := sys.Bell()
	defer bell.End()
	opts.OnError = func(err error) {
		r.mu.Lock()
		r.failed = err
		r.mu.Unlock()
		bell.Ring()
		if onError != nil {
			onError(err)
		}
	}
	type opened struct {
		s   *stream
		err error
	}
	answer := make(chan opened, 1)
	go func() {
		s, err := openStreamOf(sys, name, id, opts, func(s []float32) {
			r.put(s)
			bell.Ring()
		}, true)
		answer <- opened{s, err}
	}()
	var a opened
	select {
	case a = <-answer:
	case <-ctx.Done():
		// The user may still say yes.
		go func() {
			if a := <-answer; a.err == nil {
				a.s.close()
			}
		}()
		return nil
	}
	if a.err != nil {
		return a.err
	}
	in := &Input{a.s}
	defer in.Close()
	f := in.Format()
	e, err := NewEncoder(w, codec, f, enc...)
	if err != nil {
		return err
	}
	r.buf = make([]float32, f.Frames(recordAhead)*int64(f.Channels))
	if err := in.Start(); err != nil {
		return errors.Join(fmt.Errorf("audio: Record: %w", refine(err, true)), e.Close())
	}
	block := make([]float32, 4096*f.Channels)
	for {
		r.mu.Lock()
		failed := r.failed
		r.mu.Unlock()
		done := ctx.Err() != nil || failed != nil
		if done {
			in.Stop() // the function does not run after it
		}
		for {
			n := r.take(block)
			if n == 0 {
				break
			}
			back := sys.Outside() // w may take its time
			err := e.Write(block[:n])
			back()
			if err != nil {
				return errors.Join(fmt.Errorf("audio: Record: writing the file: %w", err), e.Close())
			}
		}
		if done {
			if n := r.lost / int64(f.Channels); n > 0 {
				failed = errors.Join(failed, fmt.Errorf("audio: Record: %v of the recording were lost because the file was written too slowly; record to a faster disk", f.Duration(n)))
			}
			if err := e.Close(); err != nil {
				failed = errors.Join(failed, fmt.Errorf("audio: Record: finishing the file: %w", err))
			}
			return failed
		}
		bell.Wait(ctx.Done())
	}
}

// recorder holds what was captured until it is written.
type recorder struct {
	mu     sync.Mutex
	buf    []float32 // a ring
	in     int64     // samples written to it, and read from it
	out    int64
	skip   int64 // lost after those in it, to be written as silence
	lost   int64
	failed error
}

// put adds samples, without waiting. What does not fit is lost.
func (r *recorder) put(s []float32) {
	r.mu.Lock()
	defer r.mu.Unlock()
	size := int64(len(r.buf))
	if r.skip > 0 || r.in-r.out+int64(len(s)) > size {
		r.skip += int64(len(s))
		r.lost += int64(len(s))
		return
	}
	n := copy(r.buf[r.in%size:], s)
	copy(r.buf, s[n:])
	r.in += int64(len(s))
}

// take moves samples to dst, as many as there are.
func (r *recorder) take(dst []float32) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.in == r.out {
		n := min(r.skip, int64(len(dst)))
		clear(dst[:n])
		r.skip -= n
		return int(n)
	}
	at := r.out % int64(len(r.buf))
	n := min(r.in-r.out, int64(len(r.buf))-at, int64(len(dst)))
	copy(dst, r.buf[at:at+n])
	r.out += n
	return int(n)
}
