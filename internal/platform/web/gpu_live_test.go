//go:build !js

package web

import (
	"bytes"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/testutil/chromium"
)

// gpuHead keeps the devices of the page, to lose them.
const gpuHead = `<script>
window.devices = []
if (window.GPUAdapter) {
	const ask = GPUAdapter.prototype.requestDevice
	GPUAdapter.prototype.requestDevice = async function(...a) { const d = await ask.apply(this, a); devices.push(d); return d }
}
window.renderer = () => { const c = document.querySelector("#tela-root canvas"); return c.getContext("webgpu") ? "gpu" : "cpu" }
</script>`

// picture returns the page's pixels.
func (a app) picture() *image.RGBA {
	a.t.Helper()
	img, err := png.Decode(bytes.NewReader(a.Screenshot()))
	if err != nil {
		a.t.Fatal(err)
	}
	out := image.NewRGBA(img.Bounds())
	draw.Draw(out, out.Rect, img, out.Rect.Min, draw.Src)
	return out
}

// same waits for the page to look like want, within the levels by which the
// GPU's coverage may differ from the rasterizer's (gfxtest).
func (a app) same(what string, want *image.RGBA) {
	a.t.Helper()
	var far int
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		got := a.picture()
		if got.Rect != want.Rect {
			a.t.Fatalf("%s: a picture of %v, want %v", what, got.Rect, want.Rect)
		}
		if far = 0; !slices.Equal(got.Pix, want.Pix) {
			for i, p := range got.Pix {
				far = max(far, int(p)-int(want.Pix[i]), int(want.Pix[i])-int(p))
			}
		}
		if far <= 3 {
			return
		}
	}
	a.t.Errorf("%s: a pixel differs by %d levels", what, far)
}

// gpuPage opens the app in a browser with a GPU.
func gpuPage(t *testing.T, gpu, head string) app {
	t.Helper()
	files, index := sitePage(t, testApp(t), gpuHead+head, "", `["app"]`)
	p := chromium.Launch(t, chromium.Options{GPU: gpu})
	p.Open(chromium.Serve(t, files, index))
	a := app{Page: p, t: t}
	a.ready()
	return a
}

// TestLiveGPU has the GPU draw the app, takes its device away and gets the
// same picture from the CPU rasterizer, and from the next device.
func TestLiveGPU(t *testing.T) {
	live(t)
	a := gpuPage(t, "any", "")
	a.expect("renderer()", "gpu")
	time.Sleep(300 * time.Millisecond) // the check of what the canvas shows
	a.expect("renderer()", "gpu")
	cpu := gpuPage(t, "any", `<script>telaOptions = { renderer: "cpu" }</script>`)
	cpu.expect("renderer()", "cpu")
	cpu.expect("devices.length", "0")
	want := cpu.picture()
	a.same("the GPU's frame", want)

	// Another size: the canvas is empty until the frame after it.
	a.Resize(640, 480, 2, false)
	cpu.Resize(640, 480, 2, false)
	a.wait(`document.querySelector("#tela-root canvas").width == 1280`)
	cpu.wait(`document.querySelector("#tela-root canvas").width == 1280`)
	a.same("a new size", cpu.picture())
	a.Resize(1000, 700, 1, false)
	a.wait(`document.querySelector("#tela-root canvas").width == 1000`)

	for i := range 2 {
		a.Eval("devices.at(-1).destroy()", nil)
		a.expect("renderer()", "cpu")
		a.same("the frame after the loss", want)
		a.Click(500, 690) // input goes on
		a.wait(`renderer() == "gpu"`)
		a.same("the next device's frame", want)
		if out := strings.Join(a.Console(), "\n"); strings.Count(out, "until another opens") != i+1 {
			t.Errorf("the console says %q", out)
		}
	}
	if es := a.Errors(); len(es) > 0 {
		t.Errorf("the page threw %q", es)
	}
}

// TestLiveGPUBlind: a browser whose canvas does not show what the device
// draws, without an error, gets the CPU rasterizer, for good.
func TestLiveGPUBlind(t *testing.T) {
	live(t)
	a := gpuPage(t, "any", `<script>
OffscreenCanvasRenderingContext2D.prototype.getImageData = (x, y, w, h) => new ImageData(w, h)</script>`)
	a.expect("renderer()", "cpu")
	time.Sleep(1500 * time.Millisecond) // more than it takes to open another (core)
	a.expect("renderer()", "cpu")
	a.expect("devices.length", "1")
}

// TestLiveNoGPU: a browser without WebGPU, or whose device is software, says
// nothing about it.
func TestLiveNoGPU(t *testing.T) {
	live(t)
	for name, head := range map[string]string{
		"none":       "<script>delete Navigator.prototype.gpu</script>",
		"no adapter": "<script>GPU.prototype.requestAdapter = async () => null</script>",
		"software":   "<script>Object.defineProperty(GPUAdapterInfo.prototype, 'isFallbackAdapter', { get: () => true })</script>",
		"refused":    "<script>GPUAdapter.prototype.requestDevice = async () => { throw Error('no') }</script>",
		"slow":       "<script>GPU.prototype.requestAdapter = () => new Promise(() => {})</script>",
	} {
		t.Run(name, func(t *testing.T) {
			a := gpuPage(t, "any", head)
			a.expect("renderer()", "cpu")
			if out, es := a.Console(), a.Errors(); len(out)+len(es) > 0 {
				t.Errorf("the console says %q, the page threw %q", out, es)
			}
		})
	}
}

// TestLiveCanvasLost: the browser takes the contents of its canvases away when
// its GPU process ends, and the app draws them again: on a 2D canvas, and on
// the one that takes the place of WebGPU's when no device lasts.
func TestLiveCanvasLost(t *testing.T) {
	live(t)
	for name, gpu := range map[string]string{"2D": "", "after WebGPU": "any"} {
		t.Run(name, func(t *testing.T) {
			// gpuReopen: the next devices open after 0.2, 0.8 and 3.2 s.
			a := gpuPage(t, gpu, `<script>window.gpuReopen = 200; window.restored = 0; addEventListener("contextrestored", () => restored++, true)</script>`)
			time.Sleep(300 * time.Millisecond)
			want := a.picture()
			if gpu != "" {
				for range 4 { // the first, and the three that core opens after it
					a.wait(`renderer() == "gpu"`)
					a.Eval("devices.at(-1).destroy()", nil)
					a.expect("renderer()", "cpu")
				}
				a.Click(500, 690)
				a.same("without the GPU", want)
			}
			for i := range 2 {
				if err := a.Try("Browser.crashGpuProcess", nil, nil); err != nil {
					t.Fatal(err)
				}
				a.wait(fmt.Sprintf("restored == %d", i+1))
				a.same("after the loss", want)
			}
			a.click("Count 0")
			a.expect("state.count", "1")
			if es := a.Errors(); len(es) > 0 {
				t.Errorf("the page threw %q", es)
			}
		})
	}
}
