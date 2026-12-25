package webaudio

import (
	"math"
	"strings"
	"syscall/js"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/audio/device"
	"github.com/kuronosu/tela/internal/audio/device/webaudio/worklet"
	"github.com/kuronosu/tela/internal/audio/pcm"
)

// set gives a global a value during a test.
func set(t *testing.T, name string, v any) {
	old := global.Get(name)
	global.Set(name, v)
	t.Cleanup(func() { global.Set(name, old) })
}

// The processor by itself, one call after another: it needs no browser.
func TestProcessor(t *testing.T) {
	const quantum = 128
	set(t, "currentFrame", 0)
	global.Call("eval", `globalThis.telaProcessors = {}; globalThis.telaRun = (src, rate) =>
		new Function("registerProcessor", "AudioWorkletProcessor", "sampleRate", src)(
			(name, c) => { telaProcessors[name] = c },
			class { constructor() { this.port = { sent: [], postMessage(m) { this.sent.push(m) } } } }, rate)`)
	global.Call("telaRun", string(worklet.Script), 48000)

	begin := func() (tell func(any), play func() []float32, sent func() int) {
		global.Set("currentFrame", 0)
		p := global.Get("telaProcessors").Get("tela-output").New()
		port := p.Get("port")
		tell = func(m any) { port.Call("onmessage", map[string]any{"data": m}) }
		play = func() []float32 {
			out := []any{global.Get("Float32Array").New(quantum), global.Get("Float32Array").New(quantum)}
			if !p.Call("process", []any{}, []any{out}).Bool() {
				return nil
			}
			global.Set("currentFrame", global.Get("currentFrame").Int()+quantum)
			left := make([]float32, quantum)
			for i := range left {
				left[i] = float32(out[0].(js.Value).Index(i).Float())
				if r := float32(out[1].(js.Value).Index(i).Float()); r != -left[i] {
					t.Fatalf("frame %d: %v on the left and %v on the right", i, left[i], r)
				}
			}
			return left
		}
		return tell, play, func() int { return port.Get("sent").Length() }
	}
	block := func(at, n int, v float32) js.Value {
		b := global.Get("ArrayBuffer").New(16 + 4*2*n)
		head := global.Get("Float64Array").New(b, 0, 2)
		head.SetIndex(0, at)
		head.SetIndex(1, n)
		data := global.Get("Float32Array").New(b, 16)
		data.Call("fill", v, 0, n)
		data.Call("fill", -v, n)
		return b
	}
	// check compares runs of frames of a value.
	check := func(t *testing.T, heard []float32, from, to int, v float32) {
		t.Helper()
		for i := from; i < to; i++ {
			if heard[i] != v {
				t.Errorf("frame %d is %v, not %v", i, heard[i], v)
				return
			}
		}
	}

	t.Run("blocks and a cut", func(t *testing.T) {
		tell, play, sent := begin()
		tell(block(10, 50, 1))
		tell(block(60, 40, 2))
		tell(block(100, 100, 3))
		h := play()
		check(t, h, 0, 10, 0)
		check(t, h, 10, 60, 1)
		check(t, h, 60, 100, 2)
		check(t, h, 100, 128, 3)
		if n := sent(); n != 2 {
			t.Errorf("%d buffers came back, of 2 heard", n)
		}
		tell(map[string]any{"cut": 140})
		tell(block(140, 1000, 4))
		h = play()
		check(t, h, 0, 12, 3)
		check(t, h, 12, 128, 4)
		tell(map[string]any{"cut": 256}) // a stop: what is cut does not fade
		check(t, play(), 0, 128, 0)
		tell(map[string]any{"end": true})
		if play() != nil {
			t.Error("it goes on after its end")
		}
	})
	t.Run("a clock that lags", func(t *testing.T) {
		tell, play, _ := begin()
		tell(block(0, 300, 1))
		tell(block(300, 1000, 2))
		play()
		play()
		global.Set("currentFrame", 128)
		h := play()
		check(t, h, 0, 300-256, 1)
		check(t, h, 300-256, 128, 2)
	})
	t.Run("volume", func(t *testing.T) {
		tell, play, _ := begin()
		tell(map[string]any{"gain": 0.5, "now": true})
		tell(block(0, 48000, 1))
		check(t, play(), 0, 128, 0.5)
		tell(map[string]any{"gain": 1})
		last := float32(0.5)
		for range 4 {
			for i, v := range play() {
				if d := v - last; d < 0 || d > 0.0011 {
					t.Fatalf("frame %d goes from %v to %v", i, last, v)
				}
				last = v
			}
		}
		if last != 1 {
			t.Errorf("after 512 frames it is %v", last)
		}
	})
	t.Run("a late page", func(t *testing.T) {
		tell, play, _ := begin()
		tell(block(0, 100, 1))
		var h []float32
		for range 6 {
			h = append(h, play()...)
		}
		tell(block(700, 2000, 1)) // some of it is past
		for range 6 {
			h = append(h, play()...)
		}
		check(t, h, 0, 100, 1)
		check(t, h, 340, 768, 0)
		check(t, h, 768+240, len(h), 1)
		for i := 1; i < len(h); i++ {
			if d := h[i] - h[i-1]; max(d, -d) > 1.1/240 {
				t.Fatalf("frame %d goes from %v to %v", i, h[i-1], h[i])
			}
		}
	})
	t.Run("a late start", func(t *testing.T) {
		tell, play, _ := begin()
		play()
		tell(block(100, 200, 1))
		tell(block(300, 1000, 1))
		h := append(play(), append(play(), play()...)...)
		check(t, h, 240, len(h), 1)
		for i, last := 0, float32(0); i < len(h); i, last = i+1, h[i] {
			if d := h[i] - last; d < 0 || d > 1.1/240 {
				t.Fatalf("frame %d goes from %v to %v", i, last, h[i])
			}
		}
	})
	t.Run("input", func(t *testing.T) {
		p := global.Get("telaProcessors").Get("tela-input").New(map[string]any{"processorOptions": map[string]any{"frames": 100, "channels": 2}})
		in := []any{global.Get("Float32Array").New(quantum).Call("fill", 1), global.Get("Float32Array").New(quantum).Call("fill", 2)}
		p.Call("process", []any{in})
		p.Call("process", []any{in})
		p.Call("process", []any{[]any{}}) // nothing is connected: silence
		sent := p.Get("port").Get("sent")
		if n := sent.Length(); n != 3 {
			t.Fatalf("%d messages of 384 frames", n)
		}
		for i, want := range [][2]float64{{1, 2}, {1, 2}, {1, 2}} {
			d := global.Get("Float32Array").New(sent.Index(i))
			if n := d.Length(); n != 200 || d.Index(0).Float() != want[0] || d.Index(1).Float() != want[1] {
				t.Errorf("message %d: %d samples, %v and %v", i, n, d.Index(0), d.Index(1))
			}
		}
		if v := global.Get("Float32Array").New(sent.Index(2)).Index(199).Float(); v != 0 {
			t.Errorf("without an input it captures %v", v)
		}
		p.Get("port").Call("onmessage", map[string]any{"data": map[string]any{"end": true}})
		if p.Call("process", []any{in}).Bool() {
			t.Error("it goes on after its end")
		}
	})
}

func inWorklet(s device.Stream) bool { return !s.(*output).proc.IsUndefined() }

// A sound that starts before the script arrives goes over to it, and nothing is
// heard of that.
func TestHandover(t *testing.T) {
	script := global.Get(worklet.Global)
	set(t, worklet.Global, js.Undefined())
	d, rec := open(t)
	s := sine(t, d, device.Config{Cuts: true})
	sleep(300 * time.Millisecond)
	if inWorklet(s) {
		t.Fatal("it plays in a worklet that is not there")
	}
	global.Set(worklet.Global, script)
	d.main.loaded = make(chan struct{})
	d.main.load()
	<-d.main.loaded
	sleep(1500 * time.Millisecond)
	if !inWorklet(s) {
		t.Error("it stays on the nodes")
	}
	smooth(t, rec(d, 48000).get(), 1500*time.Millisecond)
	if st := s.Stats(); st.Underruns != 0 {
		t.Errorf("%+v", st)
	}
}

// A page that is late for longer than there is ahead is silent for a while,
// without a click.
func TestLate(t *testing.T) {
	d, rec := open(t)
	s, err := d.OpenOutput(device.Config{Process: func(b []float32) {
		for i := range b {
			b[i] = 0.5
		}
	}})
	if err != nil {
		t.Fatal(err)
	}
	s.Start()
	sleep(300 * time.Millisecond)
	for t := time.Now(); time.Since(t) < 400*time.Millisecond; {
	}
	sleep(400 * time.Millisecond)
	h := rec(d, 48000).get()
	begun, silent := false, 0
	for i := 2; i < len(h); i += 2 {
		if !begun {
			begun = h[i] != 0
			continue
		}
		if h[i] == 0 {
			silent++
		}
		if e := math.Abs(float64(h[i] - h[i-2])); e > 0.5/200 {
			t.Fatalf("the sample %d goes from %v to %v", i/2, h[i-2], h[i])
		}
	}
	if st := s.Stats(); st.Underruns == 0 || silent < 48*100 {
		t.Errorf("the page was not late: %+v, %d frames of silence", st, silent)
	}
	if v := h[len(h)-1]; v != 0.5 {
		t.Errorf("after it, it plays %v", v)
	}
}

// broken is the worklet's script with processors that fail.
func broken(t *testing.T) string {
	js := string(worklet.Script)
	for old, with := range map[string]string{
		"process(_, [out]) {": "process(_, [out]) {\nif (this.goal == 0.75) throw new Error('broken by the test');",
		"process([input]) {":  "process([input]) {\nif ((this.calls = (this.calls ?? 0) + 1) > 100) throw new Error('broken by the test');",
	} {
		if strings.Count(js, old) != 1 {
			t.Fatalf("the script has no %q", old)
		}
		js = strings.Replace(js, old, with, 1)
	}
	return module(js)
}

// After an error of a processor the sound goes on in nodes, with the place and
// the volume that it had.
func TestBroken(t *testing.T) {
	set(t, worklet.Global, broken(t))
	d, rec := open(t)
	s, err := d.OpenOutput(device.Config{Cuts: true, Process: func(b []float32) {
		for i := range b {
			b[i] = 1
		}
	}})
	if err != nil {
		t.Fatal(err)
	}
	s.Start()
	sleep(300 * time.Millisecond)
	if !inWorklet(s) {
		t.Fatal("it does not play in the worklet")
	}
	s.(device.Gainer).SetGain(0.75)
	sleep(300 * time.Millisecond)
	if inWorklet(s) {
		t.Fatal("it stays in the worklet")
	}
	follows(t, s, d.main)
	h := rec(d, 48000).get()
	silent, begun := 0, false
	for i := 0; i < len(h); i += 2 {
		begun = begun || h[i] != 0
		if begun && h[i] == 0 {
			silent++
		}
	}
	t.Logf("%.1f ms of silence", float64(silent)/48)
	if v := h[len(h)-1]; v != 0.75 || silent > 48*100 {
		t.Errorf("it plays %v, after %d frames of silence", v, silent)
	}
	if st := s.Stats(); st.Underruns != 0 {
		t.Errorf("%+v", st)
	}
	next := sine(t, d, device.Config{})
	if inWorklet(next) {
		t.Error("the next stream has a processor too")
	}
	begins(t, next, 48*100)
}

func TestBrokenInput(t *testing.T) {
	set(t, worklet.Global, broken(t))
	d, _ := open(t)
	frames := 0
	s, err := d.OpenInput(device.Config{Process: func(b []float32) { frames += len(b) }, Failed: func(err error) { t.Error(err) }})
	if err != nil {
		t.Fatal(err)
	}
	in := s.(*input)
	s.Start()
	if !in.worklet || in.size != 960 {
		t.Errorf("it captures in a worklet: %v, by %d frames", in.worklet, in.size)
	}
	for start := time.Now(); in.worklet; sleep(10 * time.Millisecond) {
		if time.Since(start) > 5*time.Second {
			t.Fatal("it stays in the worklet")
		}
	}
	n := frames
	sleep(time.Second)
	if n < 48*100 || frames < n+48*600 {
		t.Errorf("%d frames before the error, %d after it", n, frames-n)
	}
	s.Close()
}

// plain checks that the driver plays in nodes.
func plain(t *testing.T) {
	t.Helper()
	d, err := Open("", "")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	s := sine(t, d, device.Config{Format: pcm.Format{Channels: 2}, Cuts: true})
	<-d.main.loaded
	begins(t, s, 48*50)
	follows(t, s, d.main)
	if inWorklet(s) {
		t.Error("it plays in a worklet")
	}
}

// A site without the file, whose host answers with a page.
func TestNoScript(t *testing.T) {
	set(t, worklet.Global, "/nothing.js")
	plain(t)
}

// A script without the processors.
func TestOtherScript(t *testing.T) {
	set(t, worklet.Global, module("0"))
	plain(t)
}

func TestOldBrowser(t *testing.T) {
	object, context := global.Get("Object"), global.Get("BaseAudioContext").Get("prototype")
	old := object.Call("getOwnPropertyDescriptor", context, "audioWorklet")
	object.Call("defineProperty", context, "audioWorklet", map[string]any{"value": js.Undefined(), "configurable": true})
	defer object.Call("defineProperty", context, "audioWorklet", old)
	plain(t)
}

func TestInsecure(t *testing.T) {
	if global.Get("isSecureContext").Bool() {
		t.Fatal("the page is a secure one")
	}
	plain(t)
}

// The page's policy refuses the script.
func TestPolicy(t *testing.T) { plain(t) }
