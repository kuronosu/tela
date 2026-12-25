//go:build !js

package main

import (
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/kuronosu/tela/audio"
	"github.com/kuronosu/tela/internal/audio/device/webaudio/worklet"
	"github.com/kuronosu/tela/internal/testutil/chromium"
)

// tapScript puts an analyser beside the speakers of each context: tap()
// returns the last samples of the one that runs, and its rate.
const tapScript = `
const taps = []
const connect = AudioNode.prototype.connect
AudioNode.prototype.connect = function (to, ...rest) {
	if (to === this.context.destination) {
		if (!this.context.tapped) {
			const a = this.context.tapped = this.context.createAnalyser()
			a.fftSize = 16384; a.channelCount = 1
			taps.push(a)
		}
		connect.call(this, this.context.tapped)
	}
	return connect.call(this, to, ...rest)
}
window.tap = () => {
	const all = taps.map(a => { const s = new Float32Array(a.fftSize); a.getFloatTimeDomainData(s); return { rate: a.context.sampleRate, samples: [...s].map(x => +x.toFixed(5)) } })
	const loud = x => x.samples.reduce((m, v) => Math.max(m, Math.abs(v)), 0)
	return all.sort((a, b) => loud(b) - loud(a))[0]
}`

// browser is the player in a Chromium.
type browser struct {
	*chromium.Page
	t *testing.T
}

// launch opens the player on the page of another computer over http, where
// browsers have less than on localhost, or on a secure one that has the
// worklet of package audio.
func launch(t *testing.T, secure bool) browser {
	t.Helper()
	if os.Getenv("TELA_LIVE") != "1" {
		t.Skip("set TELA_LIVE=1 to run in a Chromium")
	}
	out := filepath.Join(t.TempDir(), "app.wasm")
	cmd := exec.Command("go", "build", "-o", out, ".")
	cmd.Env = append(os.Environ(), "GOOS=js", "GOARCH=wasm", "CGO_ENABLED=0")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, b)
	}
	root, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		t.Fatal(err)
	}
	read := func(name string) []byte {
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	p := browser{chromium.Launch(t, chromium.Options{Width: 1280, Height: 800, Flags: []string{"--host-resolver-rules=MAP tela.test 127.0.0.1"}}), t}
	p.Call("Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": tapScript}, nil)
	site := chromium.Serve(t, map[string][]byte{
		"app.wasm":     read(out),
		"wasm_exec.js": read(filepath.Join(strings.TrimSpace(string(root)), "lib", "wasm", "wasm_exec.js")),
		"worklet.js":   worklet.Script,
		"inter.ttf":    read(filepath.Join("..", "..", "internal", "assets", "fonts", "inter", "InterVariable.ttf")),
	}, []byte(`<!doctype html><html lang="en"><title>player</title><style>html,body{margin:0;height:100%}</style><body><script src="/wasm_exec.js"></script><script>
window.telaWorklet = "/worklet.js"
window.telaFonts = { files: { Inter: [{ url: "/inter.ttf" }] }, get: path => fetch(path).then(r => r.arrayBuffer()) }
const go = new Go()
WebAssembly.instantiateStreaming(fetch("/app.wasm"), go.importObject).then(r => go.run(r.instance))
</script></body></html>`))
	if !secure {
		site = strings.Replace(site, "127.0.0.1", "tela.test", 1)
	}
	p.Open(site)
	var is bool
	if p.Eval("isSecureContext", &is); is != secure {
		t.Fatalf("the page is a secure one: %v", is)
	}
	p.Wait(`document.querySelector("#tela-root [aria-label=Play]")`, 30*time.Second)
	return p
}

// at is the box of the element with a name.
func (p browser) at(name string) (x, y, w, h float64) {
	p.t.Helper()
	time.Sleep(150 * time.Millisecond) // the elements follow the frames
	var r [4]float64
	p.Eval(`(() => { const r = [...document.querySelectorAll("#tela-root [aria-label]")].find(e => e.getAttribute("aria-label") === `+strconv.Quote(name)+`).getBoundingClientRect()
		return [r.x, r.y, r.width, r.height] })()`, &r)
	return r[0], r[1], r[2], r[3]
}

func (p browser) press(name string) {
	p.t.Helper()
	x, y, w, h := p.at(name)
	p.Click(x+w/2, y+h/2)
}

// slide presses a slider at a part of its length.
func (p browser) slide(name string, part float64) {
	p.t.Helper()
	x, y, w, h := p.at(name)
	p.Click(x+w*part, y+h/2)
}

func (p browser) seekValue() float64 {
	p.t.Helper()
	var v float64
	p.Eval(`+document.querySelector("#tela-root input[aria-label=Seek]").getAttribute("aria-valuenow")`, &v)
	return v
}

// sound is what the page plays.
func (p browser) sound() (samples []float64, rate int) {
	p.t.Helper()
	var r struct {
		Rate    int
		Samples []float64
	}
	p.Eval("tap()", &r)
	return r.Samples, r.Rate
}

func (p browser) silent(when string) {
	p.t.Helper()
	time.Sleep(700 * time.Millisecond) // more than the analyser keeps
	s, _ := p.sound()
	for _, v := range s {
		if v != 0 {
			p.t.Errorf("%s it still sounds", when)
			return
		}
	}
}

// decoded returns a piece mixed down to one channel, as the analyser does.
func decoded(t *testing.T, name string) (samples []float64, rate int) {
	t.Helper()
	d, err := audio.Open(audio.FS(music, "music/"+name))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	ch := d.Format().Channels
	buf := make([]float32, 4096*ch)
	for {
		n, err := d.Read(buf)
		for i := range n {
			sum := 0.0
			for c := range ch {
				sum += float64(buf[i*ch+c])
			}
			samples = append(samples, sum/float64(ch))
		}
		if err == io.EOF {
			return samples, d.Format().Rate
		}
		if err != nil {
			t.Fatal(err)
		}
	}
}

// plays checks that the page plays a piece, sample by sample, near a place in
// seconds and at a volume.
func (p browser) plays(name string, near, volume float64) {
	p.t.Helper()
	heard, rate := p.sound()
	want, r := decoded(p.t, name)
	if rate != r {
		p.t.Fatalf("%s plays at %d Hz, not %d", name, rate, r)
	}
	// Where in the piece it is: the place where the samples differ least, by
	// some of them.
	best, at := math.Inf(1), 0
	from, to := max(int((near-2)*float64(rate)), 0), min(int((near+2)*float64(rate)), len(want)-len(heard))
	for i := from; i < to; i++ {
		e := 0.0
		for k := 0; k < len(heard) && e < best; k += 61 {
			d := heard[k] - volume*want[i+k]
			e += d * d
		}
		if e < best {
			best, at = e, i
		}
	}
	worst := 0.0
	for k := range heard {
		if e := math.Abs(heard[k] - volume*want[at+k]); e > worst {
			worst = e
		}
	}
	if best == math.Inf(1) || worst > 0.001 {
		p.t.Errorf("%s near %.1f s at the volume %v: at best a sample is off by %.4f, at %.2f s", name, near, volume, worst, float64(at)/float64(rate))
	}
}

// TestLiveBrowser plays in a browser, and checks what its sound graph gives
// the speakers.
func TestLiveBrowser(t *testing.T) {
	t.Run("http", func(t *testing.T) { playThrough(launch(t, false)) })
	t.Run("worklet", func(t *testing.T) { playThrough(launch(t, true)) })
}

func playThrough(p browser) {
	t := p.t
	p.press("Play")
	p.Wait(`tap() && tap().samples[0] !== 0`, 10*time.Second)
	time.Sleep(time.Second)
	p.plays("midnight-drive.opus", p.seekValue(), 0.7)

	p.press("Pause")
	p.silent("paused")
	at := p.seekValue()
	p.press("Play")
	time.Sleep(time.Second)
	p.plays("midnight-drive.opus", at+1, 0.7)

	p.slide("Seek", 0.5)
	time.Sleep(1200 * time.Millisecond)
	if v := p.seekValue(); v < 10 {
		t.Errorf("after a seek to the middle it is at %v s", v)
	}
	p.plays("midnight-drive.opus", p.seekValue(), 0.7)

	p.slide("Volume", 0.3)
	time.Sleep(700 * time.Millisecond)
	p.plays("midnight-drive.opus", p.seekValue(), 0.3)

	p.press("Mute")
	p.silent("muted")
	p.press("Mute")
	time.Sleep(700 * time.Millisecond)
	p.plays("midnight-drive.opus", p.seekValue(), 0.3)
	p.press("Mute")

	for _, name := range []string{"paper-planes.mp3", "slow-tide.flac", "golden-hour.ogg"} {
		p.press("Next track")
		time.Sleep(200 * time.Millisecond)
		if name == "paper-planes.mp3" {
			p.press("Mute")
		}
		time.Sleep(1800 * time.Millisecond)
		p.plays(name, p.seekValue(), 0.3)
	}
	if errs := p.Errors(); len(errs) > 0 {
		t.Errorf("the page threw %q", errs)
	}
}

// TestLiveHidden goes from one piece to the next in a tab that nobody sees,
// which gets no frames.
func TestLiveHidden(t *testing.T) {
	p := launch(t, false)
	p.press("Play")
	p.Wait(`tap() && tap().samples[0] !== 0`, 10*time.Second)
	p.slide("Seek", 0.9)
	time.Sleep(300 * time.Millisecond)
	p.Call("Emulation.setFocusEmulationEnabled", map[string]any{"enabled": false}, nil)
	p.Call("Target.createTarget", map[string]any{"url": "about:blank"}, nil)
	p.Wait("document.hidden", 5*time.Second)
	time.Sleep(7 * time.Second)
	p.plays("paper-planes.mp3", 3, 0.7)
}
