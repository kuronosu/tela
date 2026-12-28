package webaudio

import (
	"encoding/binary"
	"math"
	"runtime"
	"sync"
	"syscall/js"
	"time"
	"unsafe"

	"github.com/kuronosu/tela/internal/audio/device"
	"github.com/kuronosu/tela/internal/audio/pcm"
)

const (
	// rampTime is that of a change of volume, in seconds.
	rampTime = 0.01
	// rampAhead is how long after it is asked the change begins. The thread
	// of the page asks and the one of the sound obeys, so a page that is busy
	// in between is late: a ramp that began at once would be over by then,
	// and the volume would step, which is heard as a click.
	rampAhead = 0.05 // of the nodes: a processor changes the volume itself
)

const (
	// cutAhead is how far ahead a stream that can be cut is given: nothing is
	// late for it, since what was given is taken back.
	cutAhead = 500 * time.Millisecond
	// lowAhead is where a stream that asks for the lowest latency starts. It
	// goes up, half as much again, each time the page was late.
	lowAhead    = 80 * time.Millisecond
	lowAheadMax = cutAhead
	// minAhead and maxAhead bound what a stream may ask for.
	minAhead = 40 * time.Millisecond
	maxAhead = 2 * time.Second
	// maxBlock is the most that a node plays.
	maxBlock = 50 * time.Millisecond
)

// block is some frames of a stream, and where the context plays them.
type block struct {
	frame, n int64 // of the stream
	at       int64 // of the context
	samples  []float32
	placed   bool     // else it waits for the next Start
	node     js.Value // what plays it, undefined for the processor
}

func (b *block) end() int64 { return b.at + b.n }

// output is a stream that plays. ctl serializes Start, Stop, Flush and Close,
// and mu guards the state, for moments only.
type output struct {
	g      *graph
	cfg    device.Config
	format pcm.Format
	gain   js.Value // of the nodes
	ended  js.Func
	heard  js.Func   // a message of the processor: a buffer that it is done with
	failed js.Func   // the processor's error
	size   int64     // of a call of Process
	planar []float32 // one channel after another, to give the browser, after room for a header

	ctl    sync.Mutex
	stop   chan struct{} // ends the worker; nil while there is none
	done   chan struct{} // closed by the worker at its end
	closed bool

	wake chan struct{}

	mu      sync.Mutex
	proc    js.Value   // the AudioWorkletNode, undefined without one
	empty   []js.Value // buffers for it
	volume  float32
	ramp    ramp // of gain
	running bool
	ahead   int64
	given   int64 // the frames of Process, the dropped ones included
	gen     int   // changes when what a Process under way gives is dropped
	next    int64 // the frame of the context after the last block
	chosen  bool  // next is a place that free gave, for a block to come
	// blocks are those not heard to their end. Those of a stopped stream from
	// split on wait for the next Start, and split is their place in the
	// context.
	blocks []block
	split  int64
	told   int64 // the highest position
	known  bool
	primed bool // a lack of samples is an underrun
	cut    func(frame int64)
	stats  device.Stats
	spare  [][]float32
}

func newOutput(g *graph, cfg device.Config, f pcm.Format) *output {
	ahead := cfg.Latency
	switch {
	case ahead > 0:
		ahead = min(max(ahead, minAhead), maxAhead)
	case cfg.Cuts:
		ahead = cutAhead
	default:
		ahead = lowAhead
	}
	s := &output{g: g, cfg: cfg, format: f, wake: make(chan struct{}, 1), ahead: f.Frames(ahead)}
	s.size = max(min(f.Frames(maxBlock), s.ahead/5), 1)
	s.planar = make([]float32, header+s.size*int64(places(f.Channels)))
	s.gain = g.ctx.Call("createGain")
	s.volume, s.ramp = 1, ramp{from: 1, to: 1}
	s.gain.Call("connect", g.destination())
	s.ended = js.FuncOf(func(js.Value, []js.Value) any { s.signal(); return nil })
	s.heard = js.FuncOf(func(_ js.Value, args []js.Value) any {
		s.mu.Lock()
		s.empty = append(s.empty, args[0].Get("data"))
		s.mu.Unlock()
		s.signal()
		return nil
	})
	s.failed = js.FuncOf(func(js.Value, []js.Value) any { s.lose(); return nil })
	s.equip()
	return s
}

// header is the length of a block's header, in samples: its frame and its
// length, as float64.
const header = 4

// equip gives the stream a processor, once the context has the worklet. The
// blocks from then on go to it, and those given to nodes stay theirs.
func (s *output) equip() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.proc.IsUndefined() || !s.g.hasWorklet() {
		return
	}
	n := s.g.processor("tela-output", map[string]any{"numberOfInputs": 0, "outputChannelCount": []any{places(s.format.Channels)}}, s.heard, s.failed)
	if n.IsUndefined() {
		return
	}
	s.proc = n
	s.tell(map[string]any{"gain": s.volume, "now": true})
	n.Call("connect", s.g.destination())
}

// tell sends a message to the processor, if there is one. mu is held.
func (s *output) tell(what map[string]any) {
	if !s.proc.IsUndefined() {
		s.proc.Get("port").Call("postMessage", what)
	}
}

// lose goes on with nodes after an error of the processor.
func (s *output) lose() {
	s.g.broken()
	s.mu.Lock()
	defer s.mu.Unlock()
	end(s.proc)
	s.proc, s.empty = js.Undefined(), nil
	if !s.running {
		return
	}
	for _, b := range s.breakAt(max(s.g.free(time.Now()), 0)) {
		s.schedule(b)
	}
	s.signal() // no message of it will
}

// tap replaces the speakers of a context in a test.
var tap func(ctx js.Value) js.Value

func (g *graph) destination() js.Value {
	if tap != nil {
		return tap(g.ctx)
	}
	return g.ctx.Get("destination")
}

// signal wakes the worker, if there is one.
func (s *output) signal() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *output) moved() { s.signal() }

// ---- The worker ----

// work gives the context samples while the stream runs, until it has them
// ahead. The end of a node wakes it.
func (s *output) work(stop, done chan struct{}) {
	defer close(done)
	buf := make([]float32, s.size*int64(s.format.Channels))
	for {
		select {
		case <-stop:
			return
		default:
		}
		s.mu.Lock()
		cut := s.cut
		s.cut = nil
		s.mu.Unlock()
		if cut != nil {
			s.mu.Lock()
			from := s.takeBack()
			s.mu.Unlock()
			cut(from)
		}
		s.equip()
		if gen, ok := s.wants(); ok {
			clear(buf)
			s.cfg.Process(buf)
			s.play(buf, gen)
			runtime.Gosched() // what decodes the next ones is on this thread too
			continue
		}
		select {
		case <-stop:
			return
		case <-s.wake:
		}
	}
}

// wants reports whether the context should have more samples.
func (s *output) wants() (gen int, ok bool) {
	if !s.g.running() {
		return 0, false // its clock stands still
	}
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.prune(now)
	_, drawn := s.g.at(now)
	return s.gen, s.next-drawn < s.ahead
}

// play gives the context the samples of a call of Process, unless they were
// dropped meanwhile.
func (s *output) play(samples []float32, gen int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	frame := s.given
	s.given += s.size
	if gen != s.gen {
		return
	}
	var keep []float32
	if n := len(s.spare); n > 0 {
		keep, s.spare = s.spare[n-1], s.spare[:n-1]
	}
	s.schedule(block{frame: frame, n: s.size, samples: append(keep[:0], samples...)})
}

// schedule plays a block after the last one, or as soon as it can if that is
// over: the page was late. mu is held.
func (s *output) schedule(b block) {
	now := time.Now()
	_, drawn := s.g.at(now)
	over := s.next < drawn+s.g.frames(late)
	// The place of the first one was chosen before its samples were made, which
	// may have taken the time that the sound thread needs. A node that begins
	// after its place is heard whole, its end over the next one.
	if over || s.chosen && s.next < drawn+s.g.burst+s.g.frames(safety)/2 {
		if s.primed && over {
			s.stats.Underruns++
			if s.cfg.Latency <= 0 {
				s.ahead = min(s.ahead*3/2, max(s.ahead, s.format.Frames(lowAheadMax)))
			}
		}
		s.next = s.g.free(now)
	}
	s.primed, s.chosen = true, false
	b.at = s.next
	s.next += b.n
	b.placed = true
	if s.proc.IsUndefined() {
		b.node = s.node(b)
	} else {
		s.post(b)
	}
	s.blocks = append(s.blocks, b)
}

// spread returns the samples of a block for the browser, after the header, and
// all of it as bytes. mu is held.
func (s *output) spread(b block) (planar []float32, all []byte) {
	planar = s.planar[:header+b.n*int64(places(s.format.Channels))]
	spread(planar[header:], b.samples, s.format.Channels)
	return planar[header:], unsafe.Slice((*byte)(unsafe.Pointer(&planar[0])), len(planar)*4)
}

// post gives a block to the processor. mu is held.
func (s *output) post(b block) {
	_, all := s.spread(b)
	binary.LittleEndian.PutUint64(all, math.Float64bits(float64(b.at)))
	binary.LittleEndian.PutUint64(all[8:], math.Float64bits(float64(b.n)))
	var buffer js.Value
	if n := len(s.empty); n > 0 {
		buffer, s.empty = s.empty[n-1], s.empty[:n-1]
	} else {
		buffer = global.Get("ArrayBuffer").New(len(s.planar) * 4)
	}
	js.CopyBytesToJS(global.Get("Uint8Array").New(buffer), all)
	s.proc.Get("port").Call("postMessage", buffer, []any{buffer})
}

// node makes and starts the node of a block. mu is held.
func (s *output) node(b block) js.Value {
	ch := places(s.format.Channels)
	planar, all := s.spread(b)
	bytes := global.Get("Uint8Array").New(len(planar) * 4)
	js.CopyBytesToJS(bytes, all[header*4:])
	buffer := s.g.ctx.Call("createBuffer", ch, b.n, s.g.rate)
	for c := range ch {
		buffer.Call("copyToChannel", global.Get("Float32Array").New(bytes.Get("buffer"), int64(c)*b.n*4, b.n), c)
	}
	n := s.g.ctx.Call("createBufferSource")
	n.Set("buffer", buffer)
	n.Set("onended", s.ended)
	n.Call("connect", s.gain)
	n.Call("start", s.seconds(b.at))
	return n
}

func (s *output) seconds(frame int64) float64 { return float64(frame) / float64(s.g.rate) }

// takeBack takes from the context the frames it has not drawn, and returns the
// first of them, or the next to give. mu is held.
func (s *output) takeBack() int64 {
	kept := s.breakAt(max(s.g.free(time.Now()), 0))
	from := s.given
	if len(kept) > 0 {
		from = kept[0].frame
	}
	s.drop(kept)
	return from
}

// breakAt ends what plays before the frame at of the context, and returns the
// rest, silenced. mu is held.
func (s *output) breakAt(at int64) (rest []block) {
	for i := range s.blocks {
		b := &s.blocks[i]
		if b.end() <= at {
			continue
		}
		if b.at >= at {
			rest = append(rest, s.blocks[i:]...)
			for j := range s.blocks[i:] {
				s.silence(s.blocks[i+j].node)
			}
			clear(s.blocks[i:])
			s.blocks = s.blocks[:i]
			break
		}
		// Its end is heard before what comes next.
		if !b.node.IsUndefined() {
			b.node.Call("stop", s.seconds(at))
		}
		n := at - b.at
		cut := n * int64(s.format.Channels)
		rest = append(rest, block{frame: b.frame + n, n: b.n - n, samples: append([]float32(nil), b.samples[cut:]...)})
		b.n = n
	}
	s.next, s.chosen = at, true
	if n := len(s.blocks); n > 0 {
		s.next = min(at, s.blocks[n-1].end())
	}
	for i := range rest {
		rest[i].node, rest[i].placed = js.Value{}, false
	}
	s.tell(map[string]any{"cut": at})
	return rest
}

// silence takes a node that was not heard out of the context.
func (s *output) silence(n js.Value) {
	if n.IsUndefined() {
		return
	}
	n.Set("onended", nil)
	_ = try(func() { n.Call("stop") })
	n.Call("disconnect")
}

// drop reuses the room of blocks nobody will hear. mu is held.
func (s *output) drop(blocks []block) {
	for _, b := range blocks {
		if int64(cap(b.samples)) >= s.size*int64(s.format.Channels) && len(s.spare) < 32 {
			s.spare = append(s.spare, b.samples)
		}
	}
}

// prune forgets the blocks that were heard, and finds the position. mu is
// held.
func (s *output) prune(now time.Time) {
	if !s.running {
		return
	}
	heard, _ := s.g.at(now)
	n := 0
	for i := range s.blocks {
		b := &s.blocks[i]
		if heard < b.at {
			break
		}
		s.known = true
		s.told = max(s.told, b.frame+min(heard-b.at, b.n))
		if heard >= b.end() {
			n = i + 1
		}
	}
	if n > 0 {
		s.drop(s.blocks[:n])
		s.blocks = append(s.blocks[:0], s.blocks[n:]...)
	}
}

// ---- device.Stream ----

// Format implements device.Stream.
func (s *output) Format() pcm.Format { return s.format }

// Start implements device.Stream.
func (s *output) Start() error {
	s.ctl.Lock()
	defer s.ctl.Unlock()
	if s.closed {
		return device.ErrClosed
	}
	if s.stop != nil {
		return nil
	}
	s.g.join(s)
	s.mu.Lock()
	s.running, s.primed = true, false
	// What was kept is heard after what was, which moves with it: so the
	// position goes on from where it stood.
	free := s.g.free(time.Now())
	kept := s.blocks
	s.blocks, s.next, s.chosen = nil, free, true
	for _, b := range kept {
		if b.placed {
			b.at += free - s.split
			s.blocks = append(s.blocks, b)
		}
	}
	for _, b := range kept {
		if !b.placed {
			s.schedule(b)
		}
	}
	s.mu.Unlock()
	s.stop, s.done = make(chan struct{}), make(chan struct{})
	go s.work(s.stop, s.done)
	return nil
}

// Stop implements device.Stream.
func (s *output) Stop() error {
	s.ctl.Lock()
	defer s.ctl.Unlock()
	if s.closed {
		return device.ErrClosed
	}
	s.halt()
	return nil
}

// halt stops the stream, keeping what was not heard, and waits for the
// worker. ctl is held.
func (s *output) halt() {
	if s.stop == nil {
		return
	}
	close(s.stop)
	s.signal()
	<-s.done
	s.stop, s.done = nil, nil
	s.mu.Lock()
	now := time.Now()
	s.prune(now)
	s.running, s.primed, s.cut = false, false, nil
	s.split = s.g.free(now)
	s.blocks = append(s.blocks, s.breakAt(s.split)...)
	s.split = s.next
	s.mu.Unlock()
	s.g.leave(s)
}

// Flush implements device.Stream.
func (s *output) Flush() error {
	s.ctl.Lock()
	defer s.ctl.Unlock()
	if s.closed {
		return device.ErrClosed
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.gen++
	if s.running {
		s.takeBack()
		s.primed = false
		s.signal()
		return nil
	}
	for i := range s.blocks {
		if !s.blocks[i].placed {
			s.drop(s.blocks[i:])
			clear(s.blocks[i:])
			s.blocks = s.blocks[:i]
			break
		}
	}
	return nil
}

// Cut implements device.Cutter. The worker does it, between two calls of
// Process.
func (s *output) Cut(change func(frame int64)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running {
		s.cut = change
		s.signal()
	}
}

// SetGain implements device.Gainer.
func (s *output) SetGain(v float32) {
	p := s.gain.Get("gain")
	now := s.g.ctx.Get("currentTime").Float()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.volume = v
	s.tell(map[string]any{"gain": v, "now": !s.running})
	// Also with a processor: some of what is ahead may be in nodes.
	if !s.running {
		p.Call("cancelScheduledValues", 0)
		p.Call("setValueAtTime", v, now)
		s.ramp = ramp{from: float64(v), to: float64(v)}
		return
	}
	// Not cancelAndHoldAtTime: with no ramp under way it holds nothing, and the
	// ramp would start at the last change, long ago, and be over at once.
	start := now + rampAhead
	old := s.ramp.at(start)
	p.Call("cancelScheduledValues", start)
	if s.ramp.start < start && start < s.ramp.end {
		p.Call("linearRampToValueAtTime", old, start) // the part of the last one until then
	} else {
		p.Call("setValueAtTime", old, start)
	}
	p.Call("linearRampToValueAtTime", v, start+rampTime)
	s.ramp = ramp{from: old, to: float64(v), start: start, end: start + rampTime}
}

// Position implements device.Stream.
func (s *output) Position() (int64, time.Time, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	s.prune(now)
	return s.told, now, s.known
}

// Latency implements device.Stream.
func (s *output) Latency() time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	heard, drawn := s.g.at(time.Now())
	return s.format.Duration(s.ahead + drawn - heard)
}

// Stats implements device.Stream.
func (s *output) Stats() device.Stats {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stats
}

// Close implements device.Stream.
func (s *output) Close() error {
	s.ctl.Lock()
	defer s.ctl.Unlock()
	if s.closed {
		return nil
	}
	s.closed = true
	s.halt()
	s.mu.Lock()
	for i := range s.blocks {
		s.silence(s.blocks[i].node)
	}
	if !s.proc.IsUndefined() {
		end(s.proc)
	}
	s.blocks, s.spare, s.proc, s.empty = nil, nil, js.Undefined(), nil
	s.mu.Unlock()
	s.heard.Release()
	s.failed.Release()
	s.gain.Call("disconnect")
	// The events of the nodes that were heard may be on their way.
	time.AfterFunc(time.Second, s.ended.Release)
	s.g.d.forget(s)
	return nil
}
