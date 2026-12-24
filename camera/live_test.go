//go:build !js

package camera_test

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/kuronosu/tela/internal/testutil/chromium"
	"github.com/kuronosu/tela/web"
)

// The cameras of a Chromium that are none: a file of a red and a blue half, or a
// pattern that moves. Neither the fake ones nor the tests turn on the machine's.
var fakeCamera = []string{"--use-fake-device-for-media-stream", "--host-resolver-rules=MAP tela.test 127.0.0.1"}

const allow = "--use-fake-ui-for-media-stream"

// spy keeps the tracks that the page was given, to see that they end.
const spy = `window.tracks = []; window.asked = 0
if (navigator.mediaDevices) {
	const get = navigator.mediaDevices.getUserMedia.bind(navigator.mediaDevices)
	navigator.mediaDevices.getUserMedia = async c => { asked++; const s = await get(c); tracks.push(...s.getTracks()); return s }
}
window.lit = () => tracks.filter(t => t.readyState === "live").length`

type site struct {
	t     *testing.T
	files fstest.MapFS
}

func build(t *testing.T) site {
	t.Helper()
	if os.Getenv("TELA_LIVE") != "1" {
		t.Skip("set TELA_LIVE=1 to run in a Chromium")
	}
	out := filepath.Join(t.TempDir(), "app.wasm")
	cmd := exec.Command("go", "build", "-o", out, "./testdata/browser")
	cmd.Env = append(os.Environ(), "GOOS=js", "GOARCH=wasm", "CGO_ENABLED=0")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, b)
	}
	root, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		t.Fatal(err)
	}
	files := fstest.MapFS{}
	for name, path := range map[string]string{"app.wasm": out, "wasm_exec.js": filepath.Join(strings.TrimSpace(string(root)), "lib", "wasm", "wasm_exec.js")} {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		files[name] = &fstest.MapFile{Data: b}
	}
	return site{t, files}
}

// open serves the app as a built one, with the headers of web.Handler, and opens it.
func (s site) open(host, renderer string, o chromium.Options, opts ...web.HandlerOption) *chromium.Page {
	s.t.Helper()
	s.files["index.html"] = &fstest.MapFile{Data: fmt.Appendf(nil, `<!doctype html><html lang="en"><head><title>camera</title><style>html,body{margin:0;height:100%%}</style></head><body><script src="wasm_exec.js"></script><script>
telaOptions = { renderer: %q }
const go = new Go()
WebAssembly.instantiateStreaming(fetch("app.wasm"), go.importObject).then(r => go.run(r.instance))
</script></body></html>`, renderer)}
	srv := httptest.NewServer(web.Handler(append(opts, web.Site(s.files))...))
	s.t.Cleanup(srv.Close)
	o.Width, o.Height = 1280, 720
	o.Flags = append(fakeCamera[:len(fakeCamera):len(fakeCamera)], o.Flags...) // the last of a flag wins
	p := chromium.Launch(s.t, o)
	p.Call("Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": spy}, nil)
	p.Open(strings.Replace(srv.URL, "127.0.0.1", host, 1))
	p.Wait("window.cam && cam.devices", 30*time.Second)
	return p
}

func text(p *chromium.Page, expr string) string {
	var s string
	p.Eval(expr, &s)
	return s
}

// halvesFile is a video of the red and the blue half, as Chromium's fake camera
// plays it.
func halvesFile(t *testing.T) string {
	const w, ht = 1280, 720
	var b bytes.Buffer
	fmt.Fprintf(&b, "YUV4MPEG2 W%d H%d F30:1 Ip A1:1 C420jpeg\n", w, ht)
	for range 2 {
		b.WriteString("FRAME\n")
		for _, p := range []struct {
			w, h        int
			left, right byte
		}{{w, ht, 81, 41}, {w / 2, ht / 2, 90, 240}, {w / 2, ht / 2, 240, 110}} { // BT.601
			row := append(bytes.Repeat([]byte{p.left}, p.w/2), bytes.Repeat([]byte{p.right}, p.w/2)...)
			for range p.h {
				b.Write(row)
			}
		}
	}
	name := filepath.Join(t.TempDir(), "halves.y4m")
	if err := os.WriteFile(name, b.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return name
}

// TestLiveCamera runs the app of testdata/browser in a headless Chromium with a
// fake camera.
//
//	TELA_LIVE=1 CGO_ENABLED=0 go test -count=1 -v -run LiveCamera ./camera
func TestLiveCamera(t *testing.T) {
	s := build(t)
	picture := func(t *testing.T, renderer, gpu string) {
		s.t = t
		p := s.open("localhost", renderer, chromium.Options{GPU: gpu, Flags: []string{allow, "--use-file-for-fake-video-capture=" + halvesFile(t)}})
		var asked int
		if p.Eval("asked", &asked); asked != 0 {
			t.Error("the page asks for the camera before the app opens it")
		}
		p.Wait("cam.devices()", 5*time.Second) // listed without the permission
		p.Eval("cam.show(true)", nil)
		p.Wait("cam.live && cam.live() && lit() === 1", 10*time.Second)
		var byGPU bool
		if p.Eval(`!!document.querySelector("#tela-root canvas").getContext("webgpu")`, &byGPU); byGPU != (gpu != "") {
			t.Errorf("drawn by the GPU: %v", byGPU)
		}
		if got := text(p, "cam.photo()"); got != "1280 720 red blue" {
			t.Errorf("the photo is %s", got)
		}
		p.Wait(`cam.devices().includes("true")`, 5*time.Second) // their IDs, now
		shot := func(want string) {
			t.Helper()
			time.Sleep(300 * time.Millisecond)
			img, err := png.Decode(bytes.NewReader(p.Screenshot()))
			if err != nil {
				t.Fatal(err)
			}
			if got := name(img, 1) + " " + name(img, 3); got != want {
				t.Errorf("the page shows %s, want %s", got, want)
			}
		}
		shot("red blue")
		p.Eval("cam.mirror(true)", nil)
		shot("blue red")
		if got := text(p, "cam.photo()"); got != "1280 720 red blue" {
			t.Errorf("mirrored, the photo is %s", got)
		}
		if got := text(p, `createImageBitmap(new Blob([cam.jpeg()], { type: "image/jpeg" })).then(b => b.width + " " + b.height)`); got != "1280 720" {
			t.Errorf("the JPEG is %s", got)
		}
		p.Eval("cam.read(true)", nil)
		p.Wait(`cam.gray().startsWith("true")`, 5*time.Second)
		t.Log("gray:", text(p, "cam.gray()"))

		p.Eval("cam.close()", nil)
		p.Wait("lit() === 0 && !cam.live()", 5*time.Second)
		p.Eval("cam.open()", nil)
		p.Wait("lit() === 1 && cam.live()", 5*time.Second)
		p.Eval("cam.show(false)", nil)
		p.Wait("lit() === 0", 5*time.Second)
		p.Eval("cam.show(true)", nil)
		p.Wait("lit() === 1 && cam.live()", 5*time.Second)
		p.Eval(`dispatchEvent(new PageTransitionEvent("pagehide", { persisted: true }))`, nil)
		p.Wait("lit() === 0", 5*time.Second)
		p.Eval(`dispatchEvent(new PageTransitionEvent("pageshow", { persisted: true }))`, nil)
		p.Wait("lit() === 1 && cam.live()", 5*time.Second)
		// The browser ends the track: the camera was unplugged.
		p.Eval(`tracks.at(-1).stop(); tracks.at(-1).dispatchEvent(new Event("ended"))`, nil)
		p.Wait(`cam.err().startsWith("none")`, 5*time.Second)
		if e := p.Errors(); len(e) > 0 {
			t.Error(e)
		}
	}
	t.Run("picture", func(t *testing.T) { picture(t, "cpu", "") })
	t.Run("picture by the GPU", func(t *testing.T) { picture(t, "", "any") })
	t.Run("late", func(t *testing.T) { // the user says yes when the component is gone
		s.t = t
		p := s.open("localhost", "cpu", chromium.Options{Flags: []string{allow}})
		p.Eval(`{ const get = navigator.mediaDevices.getUserMedia
			navigator.mediaDevices.getUserMedia = async c => { await new Promise(r => window.yes = r); return get(c) } }
			cam.show(true)`, nil)
		p.Wait("window.yes", 5*time.Second)
		p.Eval("cam.show(false)", nil)
		time.Sleep(200 * time.Millisecond)
		p.Eval("yes()", nil)
		p.Wait("tracks.length === 1 && lit() === 0", 5*time.Second)
	})
	t.Run("canvas", func(t *testing.T) { // a browser without WebCodecs
		s.t = t
		p := s.open("localhost", "cpu", chromium.Options{Flags: []string{allow, "--use-file-for-fake-video-capture=" + halvesFile(t)}})
		p.Eval("delete window.VideoFrame; cam.show(true)", nil)
		p.Wait("cam.live && cam.live() && cam.submitted() > 3", 10*time.Second)
		if got := text(p, "cam.photo()"); got != "1280 720 red blue" {
			t.Errorf("the photo is %s", got)
		}
	})
	for _, c := range []struct {
		name, host, script, want string
		flags                    []string
		opts                     []web.HandlerOption
	}{
		{name: "refused", host: "localhost", want: "permission", flags: []string{"--deny-permission-prompts"}},
		{name: "policy", host: "localhost", want: "permission: camera: no permission to use the camera: the Permissions-Policy", flags: []string{allow},
			opts: []web.HandlerOption{web.Header("Permissions-Policy", "camera=()")}},
		{name: "insecure", host: "tela.test", want: "insecure", flags: []string{allow}},
		{name: "none", host: "localhost", want: "none", flags: []string{allow, "--use-fake-device-for-media-stream=device-count=0"}},
		{name: "in use", host: "localhost", want: "in use", flags: []string{allow},
			script: `navigator.mediaDevices.getUserMedia = async () => { throw new DOMException("Could not start video source", "NotReadableError") }`},
	} {
		t.Run(c.name, func(t *testing.T) {
			s.t = t
			flags := c.flags
			p := s.open(c.host, "cpu", chromium.Options{Flags: flags}, c.opts...)
			p.Eval(c.script+";cam.show(true)", nil)
			p.Wait(`cam.err && cam.err()`, 10*time.Second)
			if got := text(p, "cam.err()"); !strings.HasPrefix(got, c.want) {
				t.Errorf("%s, want %s", got, c.want)
			}
		})
	}
}

// TestLiveCost logs what a camera costs the page's thread, shown at 1280x720, with
// the moving pattern of Chromium's fake camera.
func TestLiveCost(t *testing.T) {
	s := build(t)
	for _, renderer := range []string{"cpu", "webgpu"} {
		t.Run(renderer, func(t *testing.T) {
			s.t = t
			o := chromium.Options{Flags: []string{allow, "--use-fake-device-for-media-stream=fps=30"}}
			if renderer == "webgpu" {
				o.GPU = "any"
			}
			p := s.open("localhost", map[string]string{"cpu": "cpu", "webgpu": ""}[renderer], o)
			p.Eval("cam.show(true)", nil)
			p.Wait("cam.live && cam.live() && cam.submitted() > 10", 10*time.Second)
			for _, c := range []struct {
				size string
				read bool
			}{{"1280, 720", false}, {"1280, 720", true}, {"640, 480", false}} {
				p.Eval(fmt.Sprintf("cam.size(%s); cam.read(%v)", c.size, c.read), nil)
				time.Sleep(1500 * time.Millisecond)
				count := func() (n, task float64) { p.Eval("cam.submitted()", &n); return n, p.Metrics()["TaskDuration"] }
				n0, t0 := count()
				time.Sleep(3 * time.Second)
				n1, t1 := count()
				t.Logf("%s, renderer %s, read %v: %.0f frames a second, %.1f ms of the page's thread each", text(p, "cam.photo()"),
					text(p, `document.querySelector("#tela-root canvas").getContext("webgpu") ? "gpu" : "cpu"`), c.read, (n1-n0)/3, 1000*(t1-t0)/(n1-n0))
				if n1 == n0 {
					t.Error("no frames")
				}
			}
			p.Eval("cam.close()", nil)
			p.Wait("lit() === 0", 5*time.Second)
		})
	}
}

// name is the color of the page at a quarter of its width.
func name(img image.Image, quarter int) string {
	r, g, b, _ := img.At(img.Bounds().Dx()*quarter/4, img.Bounds().Dy()/2).RGBA()
	switch {
	case r > 200<<8 && g < 60<<8 && b < 60<<8:
		return "red"
	case b > 200<<8 && g < 60<<8 && r < 60<<8:
		return "blue"
	}
	return fmt.Sprint(r>>8, g>>8, b>>8)
}
