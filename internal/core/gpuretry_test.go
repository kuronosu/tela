//go:build !telacpu && (linux || windows) && (amd64 || arm64)

package core

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/gfx/gpu"
	"github.com/kuronosu/tela/internal/gfx/gpu/gputest"
	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/headless"
)

// TestGPURetry fails the GPU of a window for a while: the window goes back
// to it at the first frame after the wait, which grows with each failure in
// a row, with the pixels every frame must have (the rig checks them), and it
// stays with the CPU rasterizer once it failed too often.
func TestGPURetry(t *testing.T) {
	gputest.EachDevice(t, func(t *testing.T, dev gpu.Device) {
		var set Setter[int]
		x := newGPURig(t, dev, Options{Root: counterPage(&set)}, 320, 240, 1)
		x.settle("mount")
		tr := x.h.Tree()
		change := func(what string) {
			t.Helper()
			set.Update(func(v int) int { return v + 1 })
			x.settle(what)
		}
		broken := true
		x.c.fake.fail = func(op string) error {
			if broken && op == "Draw" {
				return errInjected
			}
			return nil
		}
		lines := func() int { return strings.Count(x.log.String(), "\n") }
		change("the failure")
		if tr.lay.rasGPU || lines() != 1 {
			t.Fatalf("after the failure: drawn by the GPU %v, log %q", tr.lay.rasGPU, x.log)
		}
		change("before the wait ends")
		if lines() != 1 {
			t.Errorf("tried again at once: %q", x.log)
		}
		// It fails again, and then works.
		x.b.Advance(time.Second)
		change("the second failure")
		if tr.lay.rasGPU || lines() != 2 {
			t.Fatalf("after the second failure: drawn by the GPU %v, log %q", tr.lay.rasGPU, x.log)
		}
		broken = false
		x.b.Advance(3 * time.Second)
		change("before the second wait ends")
		if tr.lay.rasGPU {
			t.Error("the wait did not grow")
		}
		x.b.Advance(time.Second)
		change("the GPU again")
		if !tr.lay.rasGPU || !x.held(x.main()) || lines() != 2 {
			t.Errorf("after the wait: drawn by the GPU %v, target held %v, log %q", tr.lay.rasGPU, x.held(x.main()), x.log)
		}
		change("and after it")
		if !tr.lay.rasGPU || tr.LastDamage().Full {
			t.Errorf("the next frame: drawn by the GPU %v, damage %+v", tr.lay.rasGPU, tr.LastDamage())
		}

		// It worked for long: a failure counts as the first one.
		x.b.Advance(gpuSteady)
		broken = true
		change("a failure much later")
		if v := x.view(x.main()); v.gpu.offs.fails != 1 {
			t.Errorf("a failure after %v of work is number %d", gpuSteady, v.gpu.offs.fails)
		}
		for range 2 * gpuRetries {
			x.b.Advance(gpuSteady * 2)
			change("failures without end")
		}
		if got, want := lines(), 2+gpuRetries+1; got != want || !strings.HasSuffix(x.log.String(), fmt.Sprintf("from now on: %v\n", errInjected)) {
			t.Errorf("%d lines of failures, want %d, the last one for good: %q", got, want, x.log)
		}
		x.c.finish(x.h)
	})
}

// TestGPUDirectRetry fails presenting without a copy once: the window's
// frames are read back, and presented without a copy again after the wait.
func TestGPUDirectRetry(t *testing.T) {
	gputest.EachDevice(t, func(t *testing.T, dev gpu.Device) {
		var set Setter[int]
		x := newDirectRig(t, dev, Options{Root: counterPage(&set)}, 320, 240, 1, dmabufWayland)
		x.settle("mount")
		change := func(what string) {
			t.Helper()
			set.Update(func(v int) int { return v + 1 })
			x.settle(what)
		}
		change("direct")
		if !x.direct() {
			t.Fatalf("the window is not presented without a copy: %q", x.log)
		}
		x.d.failPresent = errInjected
		change("the failure")
		x.d.failPresent = nil
		change("read back")
		if x.direct() || strings.Count(x.log.String(), "\n") != 1 {
			t.Errorf("after the failure: direct %v, log %q", x.direct(), x.log)
		}
		x.b.Advance(time.Second)
		change("direct again")
		if !x.direct() || strings.Count(x.log.String(), "\n") != 1 {
			t.Errorf("after the wait: direct %v, log %q", x.direct(), x.log)
		}
		change("and after it")
		x.c.finish(x.h)
	})
}

// TestGPUDirectFramebuffer rests a window presented without a copy: it gives
// back its framebuffer, also through a resize, and has it again, whole, for
// who reads it and for the CPU rasterizer.
func TestGPUDirectFramebuffer(t *testing.T) {
	gputest.EachDevice(t, func(t *testing.T, dev gpu.Device) {
		var set Setter[int]
		x := newDirectRig(t, dev, Options{Root: counterPage(&set)}, 320, 240, 1, dmabufWayland)
		v := x.view(x.main())
		change := func(what string) {
			t.Helper()
			set.Update(func(v int) int { return v + 1 })
			x.settle(what)
		}
		rest := func(what string) {
			t.Helper()
			change(what)
			x.b.Advance(2 * RasterSettle)
			x.deliver()
			if !x.direct() || v.fb.Pix != nil {
				t.Fatalf("%s: direct %v, a framebuffer of %d bytes at rest", what, x.direct(), len(v.fb.Pix))
			}
		}
		x.settle("mount")
		rest("at rest")
		change("a frame after it")
		x.main().Resize(platform.Size{W: 300, H: 260})
		x.settle("resized")
		if v.fb.Pix != nil {
			t.Error("the resize made a framebuffer that nothing reads")
		}
		if p, ok := firstDiff(x.h.FramePixels(x.pw(x.main())), x.main().Frame()); !ok {
			t.Errorf("FramePixels differs from the frame presented at %v", p)
		}
		rest("read, and at rest again")
		v.tree.SetDebug(DebugLayout) // drawn over the frame read back
		v.win.RequestFrame()
		x.step("overlays")
		v.tree.SetDebug(0)
		rest("without them")
		x.c.fake.fail = func(op string) error {
			if op == "Draw" {
				return errInjected
			}
			return nil
		}
		change("the failure")
		x.c.fake.fail = nil
		x.b.Advance(time.Second)
		rest("the GPU again")
		x.d.failPresent = errInjected
		change("read back")
		x.d.failPresent = nil
		x.c.finish(x.h)
	})
}

// openRig is a Host that opens its own GPU, as Run does.
type openRig struct {
	b   *headless.Backend
	h   *Host
	log *bytes.Buffer
	set Setter[int]
}

func newOpenRig(t *testing.T) *openRig {
	t.Helper()
	gputest.Need(t) // skips without Vulkan
	t.Setenv(EnvRenderer, "gpu")
	t.Setenv("TELA_VK_VALIDATE", "") // the host's own device: not under this test's validation
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	x := &openRig{b: headless.New(headless.Options{Size: platform.Size{W: 200, H: 120}}), log: &bytes.Buffer{}}
	h, err := NewHost(namedBackend{x.b}, Options{Config: Config{Fonts: testFonts}, Root: counterPage(&x.set), ErrorLog: x.log})
	if err != nil {
		t.Fatal(err)
	}
	x.h = h
	t.Cleanup(func() { h.stopTimer(); h.end() })
	return x
}

// opened waits for the device being opened and delivers what it woke.
func (x *openRig) opened(t *testing.T) {
	t.Helper()
	for end := time.Now().Add(time.Minute); x.h.GPU() == nil; time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("no GPU after a minute: %q", x.log)
		}
		x.b.Drain(x.h)
	}
	x.b.Advance(x.b.FrameInterval())
	x.b.Drain(x.h)
}

// TestGPUOpensInTheBackground checks that the first frame does not wait for
// the device: the CPU rasterizer draws it, and the GPU goes on, once it is
// open, with a frame of its own. Who asks which device draws the textures
// waits for the answer. A Host that ends meanwhile closes the device.
func TestGPUOpensInTheBackground(t *testing.T) {
	x := newOpenRig(t)
	x.h.openGPU()
	if x.h.GPU() != nil {
		t.Fatal("openGPU waited for the device")
	}
	asked := make(chan TextureDevice, 1)
	go func() {
		if imp := x.h.textureImporter(); imp != nil {
			asked <- imp.textureDevice()
		}
		close(asked)
	}()
	x.b.Drain(x.h)
	if x.h.Window().(*headless.Window).Frame() == nil {
		t.Fatal("no first frame")
	}
	x.opened(t)
	tr := x.h.Tree()
	if !tr.lay.rasGPU || !tr.LastDamage().Full {
		t.Errorf("once the device is open: drawn by the GPU %v, damage %+v", tr.lay.rasGPU, tr.LastDamage())
	}
	if d := <-asked; d.Name != x.h.GPU().Name() {
		t.Errorf("the device of the textures is %q, want %q", d.Name, x.h.GPU().Name())
	}
	dir, _ := os.UserCacheDir()
	if files, _ := filepath.Glob(filepath.Join(dir, "tela", "gpu", "pipelines-*")); len(files) != 1 && !strings.HasPrefix(x.h.GPU().Name(), "llvmpipe") { // which keeps nothing (gpu.TestPipelineFile)
		t.Errorf("the compiled shaders are in %q, want one file", files)
	}

	x = newOpenRig(t)
	x.h.openGPU()
	s := x.h.gpu.start
	x.h.end()
	<-s.opened
	for end := time.Now().Add(time.Minute); s.g != nil && !s.g.tex.closed.Load(); time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the device of a Host that ended is still open")
		}
	}
}

// TestGPUReopens loses the device of a Host that opened it: the CPU
// rasterizer draws, and another device takes its place, a limited number of
// times in a row.
func TestGPUReopens(t *testing.T) {
	x := newOpenRig(t)
	x.h.OpenGPU()
	x.b.Drain(x.h)
	first := x.h.GPU()
	if first == nil || !x.h.Tree().lay.rasGPU {
		t.Fatalf("no GPU: %q", x.log)
	}
	x.h.lostGPU(fmt.Errorf("%w: %w", gpu.ErrDeviceLost, errInjected))
	x.set.Update(func(v int) int { return v + 1 })
	x.b.Advance(x.b.FrameInterval())
	x.b.Drain(x.h)
	if x.h.GPU() != nil || x.h.Tree().lay.rasGPU || !strings.Contains(x.log.String(), "until another opens") {
		t.Errorf("after the loss: GPU %v, drawn by it %v, log %q", x.h.GPU() != nil, x.h.Tree().lay.rasGPU, x.log)
	}
	x.opened(t)
	if g := x.h.GPU(); g == first || !x.h.Tree().lay.rasGPU {
		t.Errorf("after the wait: another GPU %v, drawn by it %v", g != first, x.h.Tree().lay.rasGPU)
	}
	x.h.gpu.losses = gpuReopens
	if x.h.goneGPU(gpu.ErrDeviceLost) {
		t.Errorf("another device after %d losses in a row", gpuReopens)
	}
	x.b.Advance(gpuSteady + time.Second)
	if !x.h.goneGPU(errors.New("much later")) || x.h.gpu.losses != 1 {
		t.Errorf("a loss after %v of work is number %d", gpuSteady, x.h.gpu.losses)
	}
}

// TestGPUReopensInVain loses a device that worked for long and finds no other,
// or a software one while the driver starts again: the tries are in a row, and
// end.
func TestGPUReopensInVain(t *testing.T) {
	x := newOpenRig(t)
	x.h.OpenGPU()
	x.b.Drain(x.h)
	x.b.Advance(gpuSteady + time.Second)
	x.h.lostGPU(fmt.Errorf("%w: %w", gpu.ErrDeviceLost, errInjected))
	found := [gpuReopens]error{gpu.ErrSoftwareDevice, errInjected, errInjected}
	for i, err := range found { // by openGPU, which a timer calls
		if n := strings.Count(x.log.String(), "until another opens"); n != i+1 {
			t.Fatalf("%d tries promised before number %d: %q", n, i+1, x.log)
		}
		x.b.Advance(time.Second)
		x.h.openedGPU(nil, err, false)
	}
	if n := strings.Count(x.log.String(), "until another opens"); n != gpuReopens || !strings.Contains(x.log.String(), "from now on") {
		t.Errorf("after %d tries: %q", gpuReopens, x.log)
	}
}
