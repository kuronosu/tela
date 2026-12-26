// Package webaudio plays and captures in a browser, over the Web Audio API
// (ADR-366), through syscall/js alone.
//
// # Playing
//
// Go runs on the page's only thread, with the app's frames, so nothing can
// ask it for samples in time. What Process gives is cut into short blocks that
// start one where the other ends, on whole frames of the context's clock, some
// hundred milliseconds ahead: a frame of the app may take that long and nothing
// is heard of it.
//
// A block goes to the stream's processor in an AudioWorklet (package worklet,
// ADR-421), or into an AudioBufferSourceNode where there is none: on a page that
// is not secure, in an older browser, under a Content-Security-Policy that
// refuses the script, without the script, while it loads, and after an error
// of the processor. Both play on the same frames, so a stream goes from one to the
// other between two blocks, and nothing is heard of it. The processor changes the
// volume at once, fades what the page is late for and costs the page less.
//
// The end of a block is what asks for the next one. It is an event of the
// sound's, not a timer: browsers slow the timers of a hidden tab to one a
// second or less, and not these events.
//
// A context runs at the rate of its streams, one for each rate, and the browser
// converts what the context plays: converting each node by itself would click
// where two meet.
//
// # Outputs
//
// A context plays on the output that the user chose in the system or in the
// browser. With setSinkId, which Chromium's browsers have, it plays on another:
// there is a context for each. A browser names those only to a page that the
// user let use a microphone. Elsewhere there is the default one alone.
//
// # Permission to sound
//
// A browser lets a page sound once the user did something in it. Until then a
// context is "suspended", and iOS takes it away during a call
// ("interrupted"). A stream that starts meanwhile waits: its clock stands
// still, and the next press, tap or key resumes it.
package webaudio

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"syscall/js"
	"time"

	"github.com/kuronosu/tela/internal/audio/device"
	"github.com/kuronosu/tela/internal/audio/device/webaudio/worklet"
	"github.com/kuronosu/tela/internal/audio/pcm"
)

var global = js.Global()

// try runs f and returns what it throws.
func try(f func()) (err error) {
	defer func() {
		switch x := recover().(type) {
		case nil:
		case js.Error:
			err = x
		default:
			panic(x)
		}
	}()
	f()
	return nil
}

// errorName is the name of a DOMException, such as "NotAllowedError".
func errorName(v js.Value) string {
	if v.Type() == js.TypeObject && v.Get("name").Type() == js.TypeString {
		return v.Get("name").String()
	}
	return ""
}

// settle calls done with what a promise gives, or with ok false and its
// error.
func settle(p js.Value, done func(v js.Value, ok bool)) {
	var yes, no js.Func
	end := func(ok bool) func(js.Value, []js.Value) any {
		return func(_ js.Value, args []js.Value) any {
			yes.Release()
			no.Release()
			v := js.Undefined()
			if len(args) > 0 {
				v = args[0]
			}
			done(v, ok)
			return nil
		}
	}
	yes, no = js.FuncOf(end(true)), js.FuncOf(end(false))
	p.Call("then", yes, no)
}

// call calls a method that returns a promise nobody waits for. Its refusal is
// told by the state of the context.
func call(v js.Value, method string) {
	_ = try(func() {
		if p := v.Call(method); p.Type() == js.TypeObject {
			settle(p, func(js.Value, bool) {})
		}
	})
}

// closer is a stream.
type closer interface{ Close() error }

// bus is what a context plays: streams of one rate, on one output.
type bus struct {
	rate int
	sink string // the output's ID, "" for the default one
}

// Driver is the page's sound.
type Driver struct {
	class js.Value // AudioContext
	main  *graph   // at the device's own rate, on the default output

	mu       sync.Mutex
	closed   bool
	graphs   map[bus]*graph
	streams  map[closer]struct{}
	watchers map[*byte]func()
	mics     []device.Info // found by the last findDevices
	outs     []device.Info // and the outputs but the default one
	listed   bool          // findDevices had an answer
	named    bool          // which says the outputs that there are

	gesture   js.Func // something the user did
	listening bool    // for it
	visible   js.Func // the page is shown again
	changed   js.Func // the list of devices did
}

// Open returns the page's driver. A browser has no mixer to name an app in.
func Open(_, _ string) (*Driver, error) {
	class := global.Get("AudioContext")
	if !class.Truthy() {
		class = global.Get("webkitAudioContext")
	}
	if !class.Truthy() {
		return nil, fmt.Errorf("%w: this browser has no Web Audio", device.ErrNoDevice)
	}
	d := &Driver{class: class, graphs: map[bus]*graph{}, streams: map[closer]struct{}{}, watchers: map[*byte]func(){}}
	g, err := d.newGraph(bus{})
	if err != nil {
		return nil, fmt.Errorf("%w: %w", device.ErrNoDevice, err)
	}
	d.main = g
	d.graphs[bus{rate: g.rate}] = g
	d.gesture = js.FuncOf(func(js.Value, []js.Value) any { d.resume(); return nil })
	d.visible = js.FuncOf(func(js.Value, []js.Value) any { d.resume(); return nil })
	d.changed = js.FuncOf(func(js.Value, []js.Value) any { d.findDevices(); return nil })
	global.Get("document").Call("addEventListener", "visibilitychange", d.visible)
	if m := media(); m.Truthy() {
		m.Call("addEventListener", "devicechange", d.changed)
	}
	d.findDevices()
	return d, nil
}

// media is navigator.mediaDevices, which only secure pages have.
func media() js.Value { return global.Get("navigator").Get("mediaDevices") }

// Name implements device.Driver.
func (d *Driver) Name() string { return "webaudio" }

// gestures are the events in which browsers let a page sound.
var gestures = [...]string{"pointerdown", "pointerup", "touchend", "click", "keydown"}

// resume starts the contexts that should run and do not.
func (d *Driver) resume() {
	d.mu.Lock()
	graphs := slices.Collect(maps.Values(d.graphs))
	d.mu.Unlock()
	for _, g := range graphs {
		g.want()
	}
	d.listen()
}

// listen waits for something the user does while a context that should run
// does not.
func (d *Driver) listen() {
	d.mu.Lock()
	defer d.mu.Unlock()
	need := false
	for _, g := range d.graphs {
		need = need || g.waits()
	}
	need = need && !d.closed
	if need == d.listening {
		return
	}
	d.listening = need
	method := "removeEventListener"
	if need {
		method = "addEventListener"
	}
	for _, e := range gestures {
		global.Call(method, e, d.gesture, true) // before the app, which may stop it
	}
}

// graph returns the context of a bus.
func (d *Driver) graph(b bus) (*graph, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return nil, device.ErrClosed
	}
	if g := d.graphs[b]; g != nil {
		return g, nil
	}
	g, err := d.newGraph(b)
	if err != nil {
		return nil, err
	}
	d.graphs[b] = g
	return g, nil
}

// chooses reports whether a context can play on another output than the
// default one: those of Chromium's browsers can.
func (d *Driver) chooses() bool {
	return d.class.Get("prototype").Get("setSinkId").Type() == js.TypeFunction
}

// sink returns the output that a stream's device names, "" for the default one.
func (d *Driver) sink(id string) (string, error) {
	if id == "" || id == defaultOutput {
		return "", nil
	}
	if !d.chooses() {
		return "", fmt.Errorf("%w: %q; this browser plays a page on the default output only", device.ErrNoDevice, id)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	// Before the browser answers, one saved from an earlier visit is tried.
	if d.listed && !slices.ContainsFunc(d.outs, func(o device.Info) bool { return o.ID == id }) {
		return "", fmt.Errorf("%w: %q", device.ErrNoDevice, id)
	}
	return id, nil
}

// refused ends the streams of a context that the browser put on no output.
func (d *Driver) refused(g *graph, why js.Value) {
	d.mu.Lock()
	closed := d.closed
	delete(d.graphs, bus{g.rate, g.sink})
	streams := slices.Collect(maps.Keys(d.streams))
	d.mu.Unlock()
	if closed {
		return
	}
	err := fmt.Errorf("%w: %q: the browser does not play on it (%s)", device.ErrNoDevice, g.sink, errorName(why))
	for _, s := range streams {
		if o, ok := s.(*output); ok && o.g == g && o.cfg.Failed != nil {
			go o.cfg.Failed(err)
		}
	}
	g.close()
}

// reroute moves each context to its output, or to the default one while that
// one is not there.
func (d *Driver) reroute() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.named {
		return
	}
	for b, g := range d.graphs {
		if b.sink == "" {
			continue
		}
		to := ""
		if slices.ContainsFunc(d.outs, func(o device.Info) bool { return o.ID == b.sink }) {
			to = b.sink
		}
		g.route(to)
	}
}

func (d *Driver) check() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return device.ErrClosed
	}
	return nil
}

// join adds a stream, unless the driver was closed meanwhile.
func (d *Driver) join(s closer) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return device.ErrClosed
	}
	d.streams[s] = struct{}{}
	return nil
}

func (d *Driver) forget(s closer) {
	d.mu.Lock()
	delete(d.streams, s)
	d.mu.Unlock()
}

// defaultOutput is the ID of the output that the user chose in the system, or in
// the browser.
const defaultOutput = "default"

// OpenOutput implements device.Driver.
func (d *Driver) OpenOutput(cfg device.Config) (device.Stream, error) {
	if err := d.check(); err != nil {
		return nil, err
	}
	f, err := cfg.Resolve(d.main.format())
	if err != nil {
		return nil, err
	}
	sink, err := d.sink(cfg.Device)
	if err != nil {
		return nil, err
	}
	g, err := d.graph(bus{f.Rate, sink})
	if err != nil {
		return nil, err
	}
	s := newOutput(g, cfg, f)
	if err := d.join(s); err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}

// Devices implements device.Driver. It does not wait for the browser, which
// tells the microphones some moments after the driver is opened: the watchers
// hear of it. They have no name until the user lets the page use one, and the
// outputs but the default one are listed once the user did.
func (d *Driver) Devices() ([]device.Info, error) {
	if err := d.check(); err != nil {
		return nil, err
	}
	list := []device.Info{{ID: defaultOutput, Name: "Default output", Default: true, Format: d.main.format()}}
	d.mu.Lock()
	defer d.mu.Unlock()
	return append(append(list, d.mics...), d.outs...), nil
}

// Watch implements device.Driver.
func (d *Driver) Watch(changed func()) (stop func(), err error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return nil, device.ErrClosed
	}
	k := new(byte)
	d.watchers[k] = changed
	return func() {
		d.mu.Lock()
		delete(d.watchers, k)
		d.mu.Unlock()
	}, nil
}

func (d *Driver) tellWatchers() {
	d.mu.Lock()
	keys := slices.Collect(maps.Keys(d.watchers))
	d.mu.Unlock()
	go func() { // not in the browser's event, which must not wait
		for _, k := range keys {
			d.mu.Lock()
			f := d.watchers[k]
			d.mu.Unlock()
			if f != nil {
				f()
			}
		}
	}()
}

// Close implements device.Driver.
func (d *Driver) Close() error {
	d.mu.Lock()
	if d.closed {
		d.mu.Unlock()
		return nil
	}
	d.closed = true
	clear(d.watchers)
	streams := slices.Collect(maps.Keys(d.streams))
	graphs := slices.Collect(maps.Values(d.graphs))
	d.mu.Unlock()
	for _, s := range streams {
		s.Close()
	}
	for _, g := range graphs {
		g.close()
	}
	d.listen()
	global.Get("document").Call("removeEventListener", "visibilitychange", d.visible)
	if m := media(); m.Truthy() {
		m.Call("removeEventListener", "devicechange", d.changed)
	}
	d.gesture.Release()
	d.visible.Release()
	d.changed.Release()
	return nil
}

// ---- A context ----

const (
	// restTime is how long a context with nothing to play goes on: running
	// costs the machine a thread that wakes hundreds of times a second.
	restTime = 2 * time.Second
	// reportEvery is how often the context is asked where it is.
	reportEvery = 20 * time.Millisecond
	// safety is added to the block a context draws at once, for the time
	// between a decision and the browser's sound thread hearing of it.
	safety = 8 * time.Millisecond
	// late is how near to what is drawn a node may still start in time.
	late = 2 * time.Millisecond
)

// member is a started stream of a context.
type member interface {
	// moved tells that the context runs, or not any more.
	moved()
}

// graph is an AudioContext. Its clock counts the frames of the context.
type graph struct {
	d     *Driver
	ctx   js.Value
	rate  int
	sink  string // the output it was made for
	burst int64  // how many frames it draws at once
	state js.Func
	// loaded is closed once it is known whether there is a worklet.
	loaded chan struct{}

	mu      sync.Mutex
	worklet bool // the context has the processors
	on      bool // it runs
	routing bool // the browser has not put it on its output yet
	members map[member]struct{}
	idle    *time.Timer
	clock   device.Clock // what is heard
	asked   time.Time    // of the last report
	lead    int64        // how far what is drawn is ahead of what is heard
	closed  bool
}

// newGraph makes a context, of the device's rate if b's is 0.
func (d *Driver) newGraph(b bus) (*graph, error) {
	rate := b.rate
	g := &graph{d: d, sink: b.sink, members: map[member]struct{}{}, loaded: make(chan struct{})}
	opts := global.Get("Object").New()
	opts.Set("latencyHint", "interactive")
	if rate != 0 {
		opts.Set("sampleRate", rate)
	}
	if err := try(func() { g.ctx = d.class.New(opts) }); err != nil {
		if x := (js.Error{}); errors.As(err, &x) && errorName(x.Value) == "NotSupportedError" {
			return nil, fmt.Errorf("%w: this browser does not play %d Hz: %w", pcm.ErrUnsupported, rate, err)
		}
		return nil, fmt.Errorf("the browser opens no AudioContext: %w", err)
	}
	g.rate = int(g.ctx.Get("sampleRate").Float() + 0.5)
	g.clock = device.NewClock(g.rate)
	g.on = g.ctx.Get("state").String() == "running"
	g.burst = 128
	if l := g.ctx.Get("baseLatency"); l.Type() == js.TypeNumber {
		g.burst = max(g.burst, int64(l.Float()*float64(g.rate)))
	}
	g.lead = g.burst
	g.state = js.FuncOf(func(js.Value, []js.Value) any { g.changed(); return nil })
	g.ctx.Call("addEventListener", "statechange", g.state)
	if g.on {
		g.restLater()
	}
	g.load()
	if g.sink != "" {
		g.routing = true
		g.route(g.sink)
	}
	return g, nil
}

// route puts the context on an output, "" for the default one. Its streams give
// it nothing until it is there the first time.
func (g *graph) route(sink string) {
	done := func(why js.Value, ok bool) {
		g.mu.Lock()
		first := g.routing
		g.routing = false
		g.mu.Unlock()
		if !ok && first {
			g.d.refused(g, why)
			return
		}
		g.changed()
	}
	if err := try(func() { settle(g.ctx.Call("setSinkId", sink), done) }); err != nil {
		go done(js.Undefined(), false) // the lock of the driver may be held
	}
}

// load asks for the processors, where the page has their script and browsers
// have worklets: on secure pages. Nothing waits for it.
func (g *graph) load() {
	script, w := global.Get(worklet.Global), g.ctx.Get("audioWorklet")
	if !script.Truthy() || !w.Truthy() || !global.Get("AudioWorkletNode").Truthy() {
		close(g.loaded)
		return
	}
	if try(func() {
		settle(w.Call("addModule", script), func(_ js.Value, ok bool) {
			g.mu.Lock()
			g.worklet = ok
			g.mu.Unlock()
			close(g.loaded)
		})
	}) != nil {
		close(g.loaded)
	}
}

func (g *graph) hasWorklet() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.worklet && !g.closed
}

// processor makes a node with a processor of the worklet, or returns an
// undefined one if the browser refuses. failed is told of an error in the
// processor, which ends it.
func (g *graph) processor(name string, opts map[string]any, message, failed js.Func) (node js.Value) {
	if try(func() {
		node = global.Get("AudioWorkletNode").New(g.ctx, name, opts)
		node.Set("onprocessorerror", failed)
		node.Get("port").Set("onmessage", message)
	}) != nil {
		g.broken()
		return js.Undefined()
	}
	return node
}

// broken tells that a processor failed: no stream gets another.
func (g *graph) broken() {
	g.mu.Lock()
	g.worklet = false
	g.mu.Unlock()
}

// end ends the processor of a node, after which nothing is heard from it.
func end(node js.Value) {
	port := node.Get("port")
	port.Set("onmessage", nil)
	node.Set("onprocessorerror", nil)
	port.Call("postMessage", map[string]any{"end": true})
	node.Call("disconnect")
}

// format is the format of what the device plays, as far as a page knows.
func (g *graph) format() pcm.Format { return pcm.Format{Rate: g.rate, Channels: 2} }

func (g *graph) frames(d time.Duration) int64 { return g.format().Frames(d) }

// changed follows the state of the context, and starts it again after an
// interruption.
func (g *graph) changed() {
	g.follow()
	g.want()
	g.d.listen()
}

// follow tells the streams the state of the context.
func (g *graph) follow() {
	g.mu.Lock()
	if g.closed {
		g.mu.Unlock()
		return
	}
	was := g.on
	g.on = g.ctx.Get("state").String() == "running"
	g.asked = time.Time{}
	if was && !g.on {
		g.clock.Hold(time.Now())
	}
	if g.on {
		g.restLater() // the browser started it, maybe for nobody
	}
	members := slices.Collect(maps.Keys(g.members))
	g.mu.Unlock()
	for _, m := range members {
		m.moved()
	}
}

// waits reports whether the context should run and does not.
func (g *graph) waits() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return !g.on && !g.closed && len(g.members) > 0
}

func (g *graph) want() {
	if !g.waits() {
		return
	}
	_ = try(func() {
		// Of a suspend and a resume in a row there may be no event.
		settle(g.ctx.Call("resume"), func(_ js.Value, ok bool) {
			if ok {
				g.follow()
				g.d.listen()
			}
		})
	})
}

func (g *graph) running() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.on && !g.routing
}

// join runs the context for a stream that starts.
func (g *graph) join(m member) {
	g.mu.Lock()
	g.members[m] = struct{}{}
	if g.idle != nil {
		g.idle.Stop()
		g.idle = nil
	}
	g.mu.Unlock()
	g.want()
	g.d.listen()
}

func (g *graph) leave(m member) {
	g.mu.Lock()
	delete(g.members, m)
	g.restLater()
	g.mu.Unlock()
	g.d.listen()
}

// restLater suspends the context after restTime, if it has nothing to play until
// then. mu is held.
func (g *graph) restLater() {
	if len(g.members) == 0 && !g.closed && g.idle == nil {
		g.idle = time.AfterFunc(restTime, g.rest)
	}
}

// rest suspends a context that has nothing to play.
func (g *graph) rest() {
	g.mu.Lock()
	yes := len(g.members) == 0 && !g.closed
	if yes {
		g.idle = nil
		// What starts before the browser says so has to resume it.
		g.on = false
		g.clock.Hold(time.Now())
	}
	g.mu.Unlock()
	if yes {
		call(g.ctx, "suspend")
	}
}

func (g *graph) close() {
	g.mu.Lock()
	g.closed, g.on = true, false
	if g.idle != nil {
		g.idle.Stop()
	}
	g.mu.Unlock()
	g.ctx.Call("removeEventListener", "statechange", g.state)
	g.state.Release()
	call(g.ctx, "close")
}

// at returns the frames of the context that are heard and drawn now. It asks
// the browser now and then, and goes by the machine's clock between: the
// context's time is that of the start of the page's task, which may have
// taken long.
func (g *graph) at(now time.Time) (heard, drawn int64) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.closed && (g.asked.IsZero() || now.Sub(g.asked) >= reportEvery) {
		g.asked = now
		current := g.ctx.Get("currentTime").Float()
		at := current - g.latency()
		// getOutputTimestamp says when the speaker played what, better than
		// the latency does; it is 0 at first, and old after a pause.
		if f := g.ctx.Get("getOutputTimestamp"); g.on && f.Type() == js.TypeFunction {
			x := g.ctx.Call("getOutputTimestamp")
			c, p := x.Get("contextTime"), x.Get("performanceTime")
			if c.Type() == js.TypeNumber && p.Type() == js.TypeNumber && c.Float() > 0 {
				if t := c.Float() + (global.Get("performance").Call("now").Float()-p.Float())/1000; t <= current+0.05 && t > current-1 {
					at = min(t, current)
				}
			}
		}
		f := int64(max(at, 0) * float64(g.rate))
		g.clock.Report(f, now, g.on)
		g.lead = max(int64(current*float64(g.rate)+0.5)-f, 0)
	}
	heard, _ = g.clock.Position(now)
	return heard, max(heard+g.lead, int64(g.ctx.Get("currentTime").Float()*float64(g.rate)+0.5))
}

// latency is the seconds between the context and the speaker, as the browser
// says. The context's lock is held, or not needed.
func (g *graph) latency() float64 {
	for _, name := range [...]string{"outputLatency", "baseLatency"} {
		if l := g.ctx.Get(name); l.Type() == js.TypeNumber && l.Float() > 0 {
			return l.Float()
		}
	}
	return 0
}

// free is the first frame of the context that can still be changed.
func (g *graph) free(now time.Time) int64 {
	_, drawn := g.at(now)
	return drawn + g.burst + g.frames(safety)
}
