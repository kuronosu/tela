package webaudio

import (
	"errors"
	"math"
	"slices"
	"sync"
	"syscall/js"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/audio/device"
	"github.com/kuronosu/tela/internal/audio/device/devicetest"
	"github.com/kuronosu/tela/internal/audio/device/webaudio/worklet"
	"github.com/kuronosu/tela/internal/audio/pcm"
)

// A recorder takes the samples that a context plays, all of them: a worklet
// in the place of the speakers.
type recorder struct {
	node  js.Value
	onMsg js.Func

	mu     sync.Mutex
	from   int64 // the context's frame of the first
	heard  []float32
	synced chan struct{}
}

const recorderJS = `registerProcessor("recorder", class extends AudioWorkletProcessor {
	constructor() { super(); this.port.onmessage = () => this.port.postMessage(null) }
	process([input]) {
		this.port.postMessage(currentFrame)
		const n = 128, out = new Float32Array(2 * n)
		if (input.length) for (let i = 0; i < n; i++) { out[2*i] = input[0][i]; out[2*i+1] = input[input.length > 1 ? 1 : 0][i] }
		this.port.postMessage(out)
		return true
	}
})`

func wait(t testing.TB, p js.Value) js.Value {
	t.Helper()
	type answer struct {
		v  js.Value
		ok bool
	}
	c := make(chan answer, 1)
	settle(p, func(v js.Value, ok bool) { c <- answer{v, ok} })
	a := <-c
	if !a.ok {
		t.Fatalf("a promise was refused: %v", a.v.Call("toString"))
	}
	return a.v
}

// record makes every context opened from now on play into recorders, which
// are given by context.
func record(t testing.TB) func(d *Driver, rate int) *recorder {
	recorders := map[int]*recorder{}
	tap = func(ctx js.Value) js.Value {
		rate := ctx.Get("sampleRate").Int()
		if r := recorders[rate]; r != nil {
			return r.node
		}
		r := &recorder{synced: make(chan struct{}, 1)}
		r.node = global.Get("AudioWorkletNode").New(ctx, "recorder")
		r.onMsg = js.FuncOf(func(_ js.Value, args []js.Value) any {
			data := args[0].Get("data")
			if data.IsNull() {
				r.synced <- struct{}{}
				return nil
			}
			if data.Type() == js.TypeNumber {
				r.mu.Lock()
				// Chromium may run it once before it begins in earnest, and
				// tell it the frame of the last time (see worklet.js).
				r.from = max(r.from, int64(data.Int()-len(r.heard)/2))
				r.mu.Unlock()
				return nil
			}
			var b [256 * 4]byte
			js.CopyBytesToGo(b[:], global.Get("Uint8Array").New(data.Get("buffer")))
			r.mu.Lock()
			for i := range 256 {
				r.heard = append(r.heard, math.Float32frombits(uint32(b[4*i])|uint32(b[4*i+1])<<8|uint32(b[4*i+2])<<16|uint32(b[4*i+3])<<24))
			}
			r.mu.Unlock()
			return nil
		})
		r.node.Get("port").Set("onmessage", r.onMsg)
		r.node.Call("connect", ctx.Get("destination"))
		recorders[rate] = r
		return r.node
	}
	t.Cleanup(func() { tap = nil })
	return func(d *Driver, rate int) *recorder { return recorders[rate] }
}

// get returns what was played until now.
func (r *recorder) get() []float32 {
	if r == nil {
		return nil
	}
	r.node.Get("port").Call("postMessage", 0)
	<-r.synced
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.heard)
}

// open opens a driver whose contexts, of the rates given and the main one, can
// be recorded.
func open(t testing.TB, rates ...int) (*Driver, func(d *Driver, rate int) *recorder) {
	t.Helper()
	d, err := Open("", "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	rec := record(t)
	recordable(t, d.main)
	for _, r := range rates {
		g, err := d.graph(bus{rate: r})
		if err != nil {
			t.Fatal(err)
		}
		recordable(t, g)
	}
	return d, rec
}

// recordable waits until a context has the recorder, and the driver's own
// processors if the page has them.
func recordable(t testing.TB, g *graph) {
	t.Helper()
	wait(t, g.ctx.Get("audioWorklet").Call("addModule", module(recorderJS)))
	<-g.loaded
	if want := global.Get(worklet.Global).Truthy(); g.hasWorklet() != want {
		t.Fatalf("it plays in a worklet: %v; the page has one: %v", !want, want)
	}
}

// module is the address of a script.
func module(js string) string {
	return "data:text/javascript;charset=utf-8," + global.Call("encodeURIComponent", js).String()
}

func sleep(d time.Duration) { time.Sleep(d) }

// pass lets x pass, also on the clock of the context while it runs, which falls
// behind on a busy computer. One that does not move plays nothing.
func pass(d *Driver, x time.Duration) {
	now := func() float64 { return d.main.ctx.Get("currentTime").Float() }
	from := now()
	sleep(x)
	for last, moved := now(), time.Now(); now()-from < x.Seconds() && time.Since(moved) < 100*time.Millisecond; sleep(time.Millisecond) {
		if n := now(); n != last {
			last, moved = n, time.Now()
		}
	}
}

func TestContract(t *testing.T) {
	devicetest.Run(t, func(t *testing.T, name string, f func(*testing.T, *devicetest.Bench)) {
		switch name {
		case "another default device", "no device left":
			return // the browser moves its sound by itself, and a page does not hear of it
		}
		t.Run(name, func(t *testing.T) {
			d, rec := open(t)
			if d.main.rate != 48000 {
				t.Fatalf("the device's rate is %d", d.main.rate)
			}
			m := media()
			get, list := m.Get("getUserMedia"), m.Get("enumerateDevices")
			t.Cleanup(func() { m.Set("getUserMedia", get); m.Set("enumerateDevices", list) })
			js.Global().Call("eval", `navigator.mediaDevices.getUserMedia = () => Promise.reject(new DOMException("none", "NotFoundError"))`)
			plug := func(devices string) func() {
				return func() {
					js.Global().Call("eval", `navigator.mediaDevices.enumerateDevices = async () => `+devices+`
						navigator.mediaDevices.dispatchEvent(new Event("devicechange"))`)
				}
			}
			plug("[]")()
			sleep(20 * time.Millisecond)
			b := &devicetest.Bench{
				Driver:     d,
				Pass:       func(x time.Duration) { pass(d, x+5*time.Millisecond) },
				Heard:      func() []float32 { return rec(d, 48000).get() },
				Plug:       plug(`[{kind: "audioinput", deviceId: "mic", label: "Microphone"}]`),
				Unplug:     plug("[]"),
				Microphone: func() { m.Set("getUserMedia", get) },
				Latency:    700 * time.Millisecond,
			}
			f(t, b)
			d.Close()
			if len(d.streams) != 0 {
				t.Errorf("%d streams are left", len(d.streams))
			}
		})
	})
}

// sine plays one, and returns the function that checks what was heard of it:
// each sample follows the one before, whatever the browser did.
func sine(t *testing.T, d *Driver, cfg device.Config) device.Stream {
	t.Helper()
	i, ch := 0, 0
	cfg.Process = func(b []float32) {
		for k := range b {
			b[k] = float32(math.Sin(float64(i) * 2 * math.Pi * 440 / 48000))
			if k%ch == ch-1 {
				i++
			}
		}
	}
	s, err := d.OpenOutput(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ch = s.Format().Channels
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	return s
}

// smooth checks that heard has a sine without a click, for at least d.
func smooth(t *testing.T, heard []float32, d time.Duration) {
	t.Helper()
	first, last := -1, -1
	for i := 0; i < len(heard); i += 2 {
		if heard[i] != 0 {
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	if first < 0 || last-first < 2*int(d.Seconds()*48000) {
		t.Fatalf("heard %d samples, from %d to %d, of %v", len(heard), first, last, d)
	}
	// On a loaded computer the sound thread may hear of the first block after
	// its place: its beginning is lost, and what is left fades in for 5 ms.
	wave := func(frame int) float64 { return math.Sin(float64(frame) * 2 * math.Pi * 440 / 48000) }
	follows := func(i, frame int) bool { return math.Abs(float64(heard[i])-wave(frame)) <= 1e-4 }
	from, lost := first+2*250, -1
	for f := range 1200 { // 11 waves, after which the samples are the same
		if follows(from, f) && follows(from+2, f+1) && follows(from+4, f+2) {
			lost = f
			break
		}
	}
	if lost < 0 {
		t.Fatalf("5 ms after its beginning it is no sine: %v", heard[from:from+6])
	}
	if lost == 251 { // it began in its place, whose first sample is 0
		from, lost = first, 1
	}
	for i := from; i < last-2; i += 2 {
		if f := (i-from)/2 + lost; !follows(i, f) {
			t.Fatalf("the sample %d of %d is %v, not %v", (i-first)/2, (last-first)/2, heard[i], wave(f))
		}
	}
}

func TestSeams(t *testing.T) {
	d, rec := open(t)
	s := sine(t, d, device.Config{})
	sleep(1500 * time.Millisecond)
	smooth(t, rec(d, 48000).get(), time.Second)
	if st := s.Stats(); st.Underruns != 0 {
		t.Errorf("%+v", st)
	}
}

// What is heard in a frame of the context is what the driver says of it, also
// after a cut: the position, which a video follows, comes from there.
func TestPlace(t *testing.T) {
	d, rec := open(t)
	n := 0
	s, err := d.OpenOutput(device.Config{Cuts: true, Process: func(b []float32) {
		for i := range b {
			if i%2 == 0 {
				n++
			}
			b[i] = float32(n)
		}
	}})
	if err != nil {
		t.Fatal(err)
	}
	s.Start()
	for range 2 {
		sleep(700 * time.Millisecond)
		o := s.(*output)
		o.mu.Lock()
		o.prune(time.Now())
		b := o.blocks[0]
		o.mu.Unlock()
		sleep(100 * time.Millisecond)
		r := rec(d, 48000)
		h := r.get()
		for _, i := range []int64{0, b.n - 1} {
			if v := h[2*(b.at+i-r.from)]; v != float32(b.frame+i+1) {
				t.Errorf("in the context's frame %d it plays %v, not %d", b.at+i, v, b.frame+i+1)
			}
		}
		s.(device.Cutter).Cut(func(int64) {})
	}
}

// A page that is busy for longer than a frame does not cut the sound.
func TestBusy(t *testing.T) {
	d, rec := open(t)
	s := sine(t, d, device.Config{Cuts: true})
	for range 4 {
		sleep(200 * time.Millisecond)
		for t := time.Now(); time.Since(t) < 350*time.Millisecond; {
		}
	}
	smooth(t, rec(d, 48000).get(), 1500*time.Millisecond)
	if st := s.Stats(); st.Underruns != 0 {
		t.Errorf("%+v", st)
	}
	follows(t, s, d.main)
}

// begins waits until what is heard passes a frame, which a loaded computer may
// take a while for.
func begins(t *testing.T, s device.Stream, frame int64) {
	t.Helper()
	for start := time.Now(); time.Since(start) < 5*time.Second; sleep(10 * time.Millisecond) {
		if at, _, ok := s.Position(); ok && at > frame {
			return
		}
	}
	t.Fatalf("it does not pass the frame %d in 5 s", frame)
}

// follows checks that the position goes on for a second at the pace of the
// context, which on a loaded computer is not that of the clock, and returns it.
func follows(t *testing.T, s device.Stream, g *graph) int64 {
	t.Helper()
	context := func() int64 { return int64(g.ctx.Get("currentTime").Float() * float64(g.rate)) }
	from := context()
	start, _, _ := s.Position()
	sleep(time.Second)
	at, _, _ := s.Position()
	if passed := context() - from; at-start < passed-g.frames(60*time.Millisecond) || at-start > passed+g.frames(60*time.Millisecond) {
		t.Errorf("while the context played %d frames it went from %d to %d", passed, start, at)
	}
	return at
}

func TestRates(t *testing.T) {
	d, _ := open(t, 44100)
	n := 0
	s, err := d.OpenOutput(device.Config{Format: pcm.Format{Rate: 44100, Channels: 6}, Process: func(b []float32) { n += len(b) / 6 }})
	if err != nil {
		t.Fatal(err)
	}
	s.Start()
	begins(t, s, 0)
	if at := follows(t, s, d.graphs[bus{rate: 44100}]); int64(n) < at {
		t.Errorf("it is at %d, of %d given", at, n)
	}
}

func TestGain(t *testing.T) {
	d, rec := open(t)
	s, err := d.OpenOutput(device.Config{Cuts: true, Process: func(b []float32) {
		for i := range b {
			b[i] = 1
		}
	}})
	if err != nil {
		t.Fatal(err)
	}
	var asked []ramp
	set := func(v float32) {
		s.(device.Gainer).SetGain(v)
		o := s.(*output)
		o.mu.Lock()
		asked = append(asked, o.ramp)
		o.mu.Unlock()
	}
	set(1) // as a player does
	s.Start()
	sleep(300 * time.Millisecond)
	set(0.25)
	sleep(100 * time.Millisecond) // far less than what is given ahead
	set(1)
	sleep(100 * time.Millisecond)
	for v := float32(1); v >= 0.25; v -= 0.05 { // a slider that is dragged
		set(v)
		sleep(4 * time.Millisecond)
	}
	set(0.25)
	sleep(100 * time.Millisecond)
	r := rec(d, 48000)
	h := r.get()
	if v := h[len(h)-1]; v != 0.25 {
		t.Errorf("it plays at %v", v)
	}
	// want is the volume that was asked for a frame: each change begins a while
	// after it is asked, and until then the one before goes on.
	want := func(i int) float32 {
		at, k := float64(r.from+int64(i))/48000, 0
		for k+1 < len(asked) && asked[k+1].start <= at {
			k++
		}
		return float32(asked[k].at(at))
	}
	near := func(a, b float32) bool { return a-b <= 0.002 && b-a <= 0.002 }
	held, late := 0, 0 // frames that it did not change, and that it was not as asked
	for i := 1; i < len(h)/2; i++ {
		was, is := h[2*i-2], h[2*i]
		// Chromium holds the volume of a node for whole blocks of 128 frames
		// (127 steps of nothing) while the page's thread changes it, longer on a
		// busy computer, and then goes on where the ramp is by then: at most what
		// the slider moves meanwhile, 0.2 in 10 ms.
		if step := was - is; step > 0.01 &&
			(d.main.hasWorklet() || held < 127 || !near(is, want(i)) || step > 0.01+0.2/480*float32(min(late, 480))) {
			t.Fatalf("after %d frames, %d of them late, the volume steps from %v to %v, want %v", held, late, was, is, want(i))
		}
		if held++; was != is {
			held = 0
		}
		if late++; near(is, want(i)) {
			late = 0
		}
	}
}

// A context with nothing to play is suspended, and goes on for the next sound.
func TestRest(t *testing.T) {
	d, _ := open(t)
	state := func() string { return d.main.ctx.Get("state").String() }
	s := sine(t, d, device.Config{Cuts: true})
	sleep(200 * time.Millisecond)
	s.Stop()
	if at := state(); at != "running" {
		t.Errorf("just after the stop it is %s", at)
	}
	sleep(restTime + 300*time.Millisecond)
	if at := state(); at != "suspended" {
		t.Errorf("a while after the stop it is %s", at)
	}
	at, _, _ := s.Position()
	s.Start()
	begins(t, s, at+48*200)
	if at := state(); at != "running" {
		t.Errorf("started again it is %s", at)
	}
}

// A context that no stream uses is suspended too: the main one, when what plays has
// another rate.
func TestRestUnused(t *testing.T) {
	d, _ := open(t, 44100)
	s := sine(t, d, device.Config{Format: pcm.Format{Rate: 44100, Channels: 2}, Cuts: true})
	sleep(restTime + 500*time.Millisecond)
	if at := d.main.ctx.Get("state").String(); at != "suspended" {
		t.Errorf("the main context, which plays nothing, is %s", at)
	}
	if at := d.graphs[bus{rate: 44100}].ctx.Get("state").String(); at != "running" {
		t.Errorf("the context that plays is %s", at)
	}
	s.Close()
	s = sine(t, d, device.Config{Cuts: true})
	begins(t, s, 48*200)
	if at := d.main.ctx.Get("state").String(); at != "running" {
		t.Errorf("with a stream the main context is %s", at)
	}
}

// Where the first samples take long to make, on a busy computer, they begin later:
// a block that the browser starts after its place would sound over the next one.
func TestSlowStart(t *testing.T) {
	d, rec := open(t)
	other, err := d.OpenOutput(device.Config{Process: func([]float32) {}}) // the context runs all the time
	if err != nil {
		t.Fatal(err)
	}
	other.Start()
	sleep(200 * time.Millisecond)
	for slow := 10 * time.Millisecond; slow <= 20*time.Millisecond; slow += time.Millisecond / 4 {
		first := true
		s, err := d.OpenOutput(device.Config{Cuts: true, Process: func(b []float32) {
			for from := time.Now(); first && time.Since(from) < slow; {
			}
			first = false
			for i := range b {
				b[i] = 0.5
			}
		}})
		if err != nil {
			t.Fatal(err)
		}
		before := len(rec(d, 48000).get())
		s.Start()
		sleep(100 * time.Millisecond)
		s.Close()
		both, heard := 0, 0
		for _, v := range rec(d, 48000).get()[before:] {
			if v > 0.5 {
				both++
			}
			if v > 0 {
				heard++
			}
		}
		if both > 0 || heard == 0 {
			t.Errorf("its first samples take %v: of the %d heard, %d are of two blocks at once", slow, heard/2, both/2)
		}
	}
}

func TestHidden(t *testing.T) {
	d, rec := open(t)
	s := sine(t, d, device.Config{Cuts: true})
	low, err := d.OpenOutput(device.Config{Latency: 300 * time.Millisecond, Process: func([]float32) {}}) // silence
	if err != nil {
		t.Fatal(err)
	}
	low.Start()
	sleep(200 * time.Millisecond)
	global.Set("playing", true)
	for !global.Get("document").Get("hidden").Bool() {
		sleep(20 * time.Millisecond)
	}
	done := make(chan struct{})
	time.AfterFunc(8*time.Second, func() { close(done) })
	<-done
	smooth(t, rec(d, 48000).get(), 7*time.Second)
	if a, b := s.Stats(), low.Stats(); a.Underruns+b.Underruns != 0 {
		t.Errorf("%+v and %+v", a, b)
	}
}

func TestGesture(t *testing.T) {
	d, rec := open(t)
	if s := d.main.ctx.Get("state").String(); s != "suspended" {
		t.Fatalf("the context is %s before anything the user does", s)
	}
	given := 0
	s, err := d.OpenOutput(device.Config{Cuts: true, Process: func(b []float32) {
		for i := range b {
			given++
			b[i] = float32(given)
		}
	}})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	sleep(200 * time.Millisecond)
	if at, _, ok := s.Position(); ok || at != 0 || given != 0 {
		t.Errorf("suspended, it is at %d, %v, of %d given", at, ok, given)
	}
	global.Get("console").Call("log", "waiting")
	for start := time.Now(); given == 0; sleep(10 * time.Millisecond) {
		if time.Since(start) > 10*time.Second {
			t.Fatal("it does not play after a click")
		}
	}
	sleep(500 * time.Millisecond)
	if at, _, ok := s.Position(); !ok || at < 48*200 || at > 48*600 {
		t.Errorf("half a second after the click it is at %d, %v", at, ok)
	}
	h := rec(d, 48000).get()
	i := slices.IndexFunc(h, func(v float32) bool { return v != 0 })
	if i < 0 || h[i] != 1 {
		t.Error("the start was not heard")
	}
	if d.listening {
		t.Error("it still listens to the user")
	}
}

func TestRefused(t *testing.T) {
	d, _ := open(t)
	if s, err := d.OpenInput(device.Config{Process: func([]float32) {}}); s != nil || !errors.Is(err, device.ErrPermission) && !errors.Is(err, device.ErrNoDevice) {
		t.Errorf("a capture without permission: %v, %v", s, err)
	} else {
		t.Log(err)
	}
	// A page over http.
	global.Get("Object").Call("defineProperty", global.Get("navigator"), "mediaDevices", map[string]any{"value": js.Undefined(), "configurable": true})
	global.Get("Object").Call("defineProperty", global, "isSecureContext", map[string]any{"value": false, "configurable": true})
	if s, err := d.OpenInput(device.Config{Process: func([]float32) {}}); s != nil || err != device.ErrInsecure || !errors.Is(err, device.ErrNoDevice) {
		t.Errorf("a capture on a page that is not secure: %v, %v", s, err)
	}
	if _, err := d.Devices(); err != nil {
		t.Error(err)
	}
	// A browser without Web Audio.
	global.Set("AudioContext", js.Undefined())
	if d, err := Open("", ""); d != nil || !errors.Is(err, device.ErrNoDevice) {
		t.Errorf("without an AudioContext: %v, %v", d, err)
	}
}

// Chromium's microphone beeps once a second.
func TestCapture(t *testing.T) {
	d, _ := open(t)
	beep := make(chan struct{})
	var once sync.Once
	var most float32
	s, err := d.OpenInput(device.Config{Process: func(b []float32) {
		for _, v := range b {
			if most = max(most, v, -v); most > 0.1 {
				once.Do(func() { close(beep) })
			}
		}
	}})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-beep:
	case <-time.After(5 * time.Second):
		t.Fatalf("no beep in 5 s: the loudest sample is %v", most)
	}
	if most > 2 { // a little over 1 is the browser's resampling
		t.Errorf("a sample is %v", most)
	}
	list, err := d.Devices()
	if err != nil || len(list) < 2 || !list[1].Input || list[1].Name == "" || list[1].Name == "Microphone" {
		t.Errorf("once it is allowed, the devices are %+v, %v", list, err)
	}
}

// Chromium's fake devices have outputs besides the default one.
func TestOutputs(t *testing.T) {
	d, _ := open(t)
	tap = nil // the recorders are by rate, and here are two contexts of one
	answered := func(yes bool) {
		d.mu.Lock()
		defer d.mu.Unlock()
		d.listed = yes
	}
	for listed := false; !listed; sleep(10 * time.Millisecond) {
		d.mu.Lock()
		listed = d.listed
		d.mu.Unlock()
	}
	none := device.Config{Device: "none", Process: func([]float32) {}}
	if _, err := d.OpenOutput(none); !errors.Is(err, device.ErrNoDevice) {
		t.Fatalf("an output that is not there: %v", err)
	}
	// Before the browser's answer it is tried, and the browser refuses it.
	answered(false)
	refused := make(chan error, 1)
	none.Failed = func(err error) { refused <- err }
	s, err := d.OpenOutput(none)
	if err != nil {
		t.Fatal(err)
	}
	s.Start()
	select {
	case err = <-refused:
	case <-time.After(5 * time.Second):
	}
	s.Close()
	answered(true)
	if !errors.Is(err, device.ErrNoDevice) {
		t.Fatalf("an output that the browser refuses: %v", err)
	}

	in, err := d.OpenInput(device.Config{Process: func([]float32) {}}) // the permission
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	var id string
	for end := time.Now().Add(5 * time.Second); id == ""; sleep(20 * time.Millisecond) {
		list, err := d.Devices()
		if err != nil {
			t.Fatal(err)
		}
		for _, x := range list {
			if !x.Input && !x.Default {
				id = x.ID
			}
		}
		if time.Now().After(end) {
			t.Fatalf("no other output: %v", list)
		}
	}
	s = sine(t, d, device.Config{Device: id, Failed: func(err error) { t.Error(err) }})
	defer s.Close()
	g := d.graphs[bus{48000, id}]
	for end := time.Now().Add(5 * time.Second); ; sleep(20 * time.Millisecond) {
		if at, _, ok := s.Position(); ok && at > 4800 {
			break
		}
		if time.Now().After(end) {
			t.Fatal("it does not play")
		}
	}
	if got := g.ctx.Get("sinkId").String(); got != id {
		t.Errorf("it plays on %q, want %q", got, id)
	}
}
