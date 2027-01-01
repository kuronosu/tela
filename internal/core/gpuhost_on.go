//go:build js || (!telacpu && (amd64 || arm64) && (linux || windows || ios))

package core

import (
	"errors"
	"fmt"
	"image"
	"os"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"time"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/gfx/gpu"
	"github.com/kuronosu/tela/internal/platform"
)

// The Host's GPU hooks in a build with a GPU renderer (gpuhost.go has the
// design).

// EnvGPUTrace is the environment variable that makes a Host with a GPU
// write, to its error log, the device it opened and one line per frame
// drawn by the GPU: what the frame did and the time of each part
// (GPUFrameStats). A development aid.
const EnvGPUTrace = "TELA_GPU_TRACE"

// EnvPresent is the environment variable that forces how the frames the
// GPU draws reach a window, for tests and diagnosis: "copy" reads every
// frame back into the framebuffer for Window.Present, "dmabuf" presents
// the device's images without a copy wherever the window and the device
// can at all, also from another device than the display server's. Unset,
// a window is presented without a copy when it can be (gpuhost.go).
const EnvPresent = "TELA_PRESENT"

// hostGPU is the GPU renderer of a Host's windows.
type hostGPU struct {
	// g is the GPU, nil when the windows are drawn by the CPU rasterizer:
	// none was asked for, none initialized, or the device was lost.
	g *GPU
	// trimAt is the backend time at which the Renderer's memory is trimmed
	// (GPU.Trim): RasterSettle after a frame that left every window drawn
	// by the GPU at rest, moved or cancelled by the next frame; 0 for none.
	trimAt time.Duration
	trace  bool
	// present is the value of EnvPresent: "", "copy" or "dmabuf".
	present string
	// losses counts the devices lost in a row, and the tries that opened
	// none; usedAt is the backend time at which the last device opened or
	// was lost (goneGPU).
	losses int
	usedAt time.Duration
	// start is the device being opened (gpuopen.go), nil when none is.
	start *gpuStart
	// tookOver: the GPU took the windows over from the CPU rasterizer,
	// whose memory is still to be given back (gpuTick).
	tookOver bool
	// quitting: the app quits (Host.Quit), and the swapchains on the
	// windows are gone, before the backend destroys the windows when its
	// loop ends: the frames handled until then are read back, and no
	// swapchain is made again (quitGPU).
	quitting bool
}

// viewGPU is a window's part of the GPU renderer.
type viewGPU struct {
	// surf is the surface of the window's frames, nil until its first
	// frame on the GPU.
	surf *GPUSurface
	// off: the GPU failed for this window, which the CPU rasterizer draws
	// until offs says to try again.
	off  bool
	offs gpuRetry
	// chain presents the window's frames without a copy; nil for a window
	// that does not present dmabufs, and until its first frame on the GPU.
	chain *GPUSwapchain
	// wsurf presents the frames of a Win32 window through a swapchain on
	// the window (gpuwin.go), those of an Android one likewise
	// (gpuwin_android.go), those of a page's on its canvas (gpuwin_js.go)
	// and those of an iPhone's on a layer (gpuwin_ios.go); nil for other
	// windows, and until the first frame on the GPU.
	wsurf *GPUWindowSurface
	// copied: presenting without a copy failed for this window, whose
	// frames are read back until copies says to try again.
	copied bool
	copies gpuRetry
	// owed: a frame the window was not given is still to be presented, in
	// full: every buffer was busy, the window dropped the present, or it
	// was shown again.
	owed bool
	// why is the reason last logged for reading the frames back.
	why string
	// lag: the GPU went away (it failed, or its device was lost) while
	// the framebuffer was behind frames presented without a copy, so it
	// holds no frame until the CPU rasterizer draws one, which was asked
	// for.
	lag bool
}

// gpuRetry says when what failed for a window is tried again: 1 s after the
// first failure, then 4 s, 16 s..., gpuRetries times in a row (23 minutes),
// at a frame the window draws anyway. The errors that pass are those of
// memory: another program fills the GPU's for a while.
type gpuRetry struct {
	fails int           // in a row
	at    time.Duration // of the next try, 0 for never
	since time.Duration // the last try
}

const gpuRetries = 6

// gpuSteady is how long the GPU, or what failed of it, must have worked for
// the next failure to count as the first one.
const gpuSteady = 10 * time.Minute

// fail notes a failure at now, and returns what the error log says of it.
func (r *gpuRetry) fail(now time.Duration) string {
	if now-r.since > gpuSteady {
		r.fails = 0
	}
	r.fails++
	if r.fails > gpuRetries {
		r.at = 0
		return "from now on"
	}
	wait := time.Second << (2 * (r.fails - 1))
	r.at = now + wait
	return fmt.Sprintf("for %v at least", wait)
}

// again reports whether what failed is tried again at now.
func (r *gpuRetry) again(now time.Duration) bool {
	if r.at == 0 || now < r.at {
		return false
	}
	r.at, r.since = 0, now
	return true
}

// onPage: the program runs in a browser.
const onPage = runtime.GOOS == "js"

// chain returns gpu.chain. In a browser it is a nil that the compiler knows,
// so that nothing of GPUSwapchain is in the program.
func (v *winView) chain() *GPUSwapchain {
	if onPage {
		return nil
	}
	return v.gpu.chain
}

// openGPU opens the GPU for the Host's windows, unless TELA_RENDERER (a
// page's telaOptions.renderer) asks for the CPU rasterizer or the backend is
// the headless one: the device the main window's display server composites
// with, when it names one and TELA_GPU_DEVICE names none, else the first
// discrete one, else the first integrated one; in a page, the browser's. A
// software device is used only when TELA_RENDERER=gpu asks for it
// (ADR-288). When no device initializes, one line of the error log says why
// and the CPU rasterizer draws the app.
func (h *Host) openGPU() {
	if h.gpu.g != nil || h.backend.Name() == "headless" {
		return
	}
	renderer := os.Getenv(EnvRenderer)
	switch renderer {
	case "cpu":
		return
	case "", "gpu":
	default:
		fmt.Fprintf(h.log, "tela: %s=%q is neither cpu nor gpu; using the GPU if there is one\n", EnvRenderer, renderer)
	}
	trace := os.Getenv(EnvGPUTrace) != ""
	cfg := gpu.Config{HardwareOnly: renderer != "gpu"}
	if p, ok := h.win.(platform.DmabufPresenter); ok {
		// Presenting from another device than the display server's costs
		// a copy at best.
		if fb, ok := p.DmabufFeedback(); ok && fb.HasDevice {
			cfg.DRM, cfg.HasDRM = gpu.DRMNode{Major: fb.DeviceMajor, Minor: fb.DeviceMinor}, true
		}
	}
	h.startGPU(cfg, func(g *GPU, err error) { h.openedGPU(g, err, trace) })
}

// openedGPU makes g, which openGPU opened, the renderer of the windows, or
// says why there is none.
func (h *Host) openedGPU(g *GPU, err error, trace bool) {
	switch {
	case err != nil && h.gpu.losses > 0:
		h.lostGPU(err) // no device in the place of the lost one, yet
		return
	case errors.Is(err, gpu.ErrSoftwareDevice):
		// A machine whose only Vulkan device is a software one (a virtual
		// machine, a server): not worth a line, unless a device was asked
		// for by name.
		if trace || os.Getenv("TELA_GPU_DEVICE") != "" {
			fmt.Fprintf(h.log, "tela: using the CPU rasterizer, %s=gpu draws with the GPU: %s\n", EnvRenderer, oneLine(err))
		}
		return
	case onPage && errors.Is(err, gpu.ErrUnavailable) && !trace && os.Getenv(EnvRenderer) == "":
		// Many browsers have no WebGPU: nothing the console's reader can
		// change.
		return
	case err != nil:
		fmt.Fprintf(h.log, "tela: no GPU renderer, using the CPU rasterizer: %s\n", oneLine(err))
		return
	}
	h.UseGPU(g)
	if h.gpu.trace = trace; trace {
		fmt.Fprintf(h.log, "tela: gpu: rendering with %s\n", g.Name())
	}
}

// UseGPU makes g the renderer of the frames of the Host's windows, the
// ones open and the ones opened later. The Host closes it when it ends, or
// when its device is lost. Run calls it with the GPU it opens; a test
// gives a Host on the headless backend the GPU of the device it tests.
func (h *Host) UseGPU(g *GPU) {
	h.closeGPU()
	h.gpu.g, h.gpu.quitting, h.gpu.usedAt = g, false, h.backend.Now()
	switch v := os.Getenv(EnvPresent); v {
	case "", "copy", "dmabuf":
		h.gpu.present = v
	default:
		h.gpu.present = ""
		fmt.Fprintf(h.log, "tela: %s=%q is neither copy nor dmabuf; presenting without a copy where the window can\n", EnvPresent, v)
	}
	if h.gpu.present == "copy" {
		fmt.Fprintf(h.log, "tela: %s=copy: the frames the GPU draws are read back and presented from the framebuffer\n", EnvPresent)
	}
	for _, v := range h.views {
		v.gpu.off, v.gpu.copied, v.gpu.why = false, false, ""
		v.gpu.offs, v.gpu.copies = gpuRetry{}, gpuRetry{}
	}
	h.syncTextures() // gputexture.go
}

// GPUWindow describes how the GPU's frames of a window reach it.
type GPUWindow struct {
	// Direct reports that the window's last frame was presented without a
	// copy, from a buffer of its swapchain.
	Direct bool
	// Stats are the swapchain's (the zero value for a window that never
	// had one), and Busy the number of its buffers the OS still reads.
	Stats GPUPresentStats
	Busy  int
	// Surface reports that the window is presented through a swapchain on
	// the window itself (a Win32 window, gpuwin.go), and Swapchain is that
	// swapchain's stats.
	Surface   bool
	Swapchain gpu.SwapchainStats
}

// GPUWindow returns how the GPU's frames of window w reach it; the zero
// value for a window the CPU rasterizer draws, and for one that is not the
// Host's.
func (h *Host) GPUWindow(w platform.Window) GPUWindow {
	v := h.viewOf(w)
	if v == nil || h.gpu.g == nil {
		return GPUWindow{}
	}
	var out GPUWindow
	if s := v.gpu.surf; s != nil {
		out.Direct = s.Held() && s.Stats.Direct
	}
	if c := v.chain(); c != nil {
		out.Stats = c.Stats
		for _, b := range c.bufs {
			if b.buf.Busy() {
				out.Busy++
			}
		}
	}
	if c := v.gpu.wsurf; c != nil {
		out.Surface, out.Swapchain = true, c.Stats
	}
	return out
}

// GPU returns the Host's GPU renderer, nil when its windows are drawn by
// the CPU rasterizer.
func (h *Host) GPU() *GPU { return h.gpu.g }

// endLostGPU closes the GPU when its device is lost. It runs before a frame
// of a texture that a window may have drawn is let go: until the device is
// closed, the GPU may read it (gputexture.go).
func (h *Host) endLostGPU() {
	if g := h.gpu.g; g != nil && g.Lost() {
		h.lostGPU(gpu.ErrDeviceLost)
	}
}

// lostGPU closes the GPU, whose device is lost, and says so in the error
// log. The framebuffers of the windows hold their frames, or the CPU
// rasterizer is asked for them (lagGPU): their next frame is its, in full
// (layerState.rasGPU).
func (h *Host) lostGPU(err error) {
	h.closeGPU()
	until := "from now on"
	if h.goneGPU(err) {
		until = "until another opens"
	}
	fmt.Fprintf(h.log, "tela: the GPU device is lost, the app is drawn by the CPU rasterizer %s: %s\n", until, oneLine(err))
}

// A device lost (the driver was reset, the system slept, the browser's GPU
// process restarted) is replaced by a new one after GPUReopen, and then after
// four times as long each time, gpuReopens times in a row: an application
// stays open for days, and what fails that often would go on failing.
const gpuReopens = 3

// GPUReopen is a variable for the program of a test, which does not wait as
// long (internal/platform/web).
var GPUReopen = time.Second

// goneGPU runs after a device was lost, by err, and reports whether another
// one will be opened.
func (h *Host) goneGPU(err error) bool {
	if h.backend.Now()-h.gpu.usedAt > gpuSteady {
		h.gpu.losses = 0
	}
	h.gpu.usedAt = h.backend.Now() // the tries that follow are in a row
	h.gpu.losses++
	if h.gpu.losses > gpuReopens || h.ended || errors.Is(err, gpu.ErrUnavailable) {
		return false
	}
	time.AfterFunc(GPUReopen<<(2*(h.gpu.losses-1)), func() { h.tree.enqueue(update{post: h.openGPU}) })
	return true
}

// takeOverGPU asks the windows, which the CPU rasterizer draws, for a frame
// of the GPU that opened.
func (h *Host) takeOverGPU() {
	h.gpu.tookOver = true
	for _, v := range h.views {
		if v.fb != nil {
			v.stale = true
			v.win.RequestFrame()
		}
	}
}

// closeGPU releases the windows' targets and buffers and closes the GPU,
// also one that is being opened.
func (h *Host) closeGPU() {
	h.dropGPUStart()
	g := h.gpu.g
	if g == nil {
		return
	}
	for _, v := range h.views {
		v.lagGPU()
		v.dropGPU()
		v.endGPU()
		v.gpu.surf, v.gpu.chain, v.gpu.wsurf = nil, nil, nil // they are g's
	}
	h.gpu.g, h.gpu.trimAt = nil, 0
	h.syncTextures() // no more imports: gputexture.go
	g.Close()
}

// lagGPU runs before window v loses the GPU: when its framebuffer is
// behind frames presented without a copy, nothing can bring it to them
// any more, so the CPU rasterizer is asked for the frame, in full.
func (v *winView) lagGPU() {
	if s := v.gpu.surf; s == nil || !s.Behind() || v.host.ended {
		return
	}
	v.gpu.lag, v.stale = true, true
	v.win.RequestFrame()
}

// dropGPU releases the window's target on the GPU and the buffers it is
// presented from: the window is hidden, minimized or closed. Its next
// frame is drawn in full into a new one.
func (v *winView) dropGPU() {
	if v.chain() != nil {
		v.chain().Release()
	}
	if v.gpu.wsurf != nil && !v.os.Minimized {
		// A minimized window keeps its swapchain: what the OS shows of it
		// (the restore animation) is the swapchain's last image.
		v.gpu.wsurf.Release()
	}
	if v.gpu.surf != nil {
		v.gpu.surf.Release()
	}
}

// endGPU destroys the swapchain on the window and its surface, before the
// window closes (platform, "Presenting through a swapchain").
func (v *winView) endGPU() {
	if v.gpu.wsurf != nil {
		v.gpu.wsurf.Close()
	}
}

// quitGPU runs when the app quits, before the backend is told: the loop
// ends after the current event, and a backend destroys its windows when
// its loop ends (win32's shutdown), before Run returns and the Host ends.
// So the swapchains on the windows and their surfaces go now, and the
// frames handled before the loop ends are read back and presented from
// the framebuffer. A loop that ends without Quit (the session ends, the
// connection fails) is covered by the window itself, which tells the
// presenter before it is destroyed (GPUWindowSurface's closer).
func (h *Host) quitGPU() {
	if h.gpu.g == nil || h.gpu.quitting {
		return
	}
	h.gpu.quitting = true
	for _, v := range h.views {
		v.endGPU()
	}
}

// shownGPU notes that the window is shown again: a window whose frames
// are dmabufs is not mapped by the backend alone, which asks for a frame
// instead (platform, "Presenting dmabufs"), and that frame must present
// whether or not anything changed.
func (v *winView) shownGPU() {
	if v.chain() != nil || v.gpu.wsurf != nil {
		v.gpu.owed = true
	}
}

// presentOwed reports whether window v must be presented at its next
// frame although nothing changed: a frame drawn for it did not reach the
// screen.
func (h *Host) presentOwed(v *winView) bool {
	return v.gpu.owed || v.gpu.wsurf != nil && v.gpu.wsurf.Owed()
}

// direct reports whether window v's next frame stays on the device, to be
// presented without a copy: the window presents dmabufs and reports a
// feedback, the device exports a format the feedback accepts and is the
// display server's, nothing failed before, TELA_PRESENT does not say
// otherwise, and no debug overlay is on (the CPU rasterizer draws them
// over the frame read back). When a window that could is read back, one
// line of the error log says why, once per reason.
func (h *Host) direct(v *winView) bool {
	g := h.gpu.g
	if v.gpu.copied && v.gpu.copies.again(h.backend.Now()) {
		v.gpu.copied = false
	}
	if v.gpu.copied || h.gpu.present == "copy" {
		return false
	}
	if p, ok := v.win.(surfacePresenter); ok {
		// A Win32 window: a swapchain on the window (gpuwin.go), unless the
		// app quits (quitGPU). A page's: its canvas (gpuwin_js.go). A phone's:
		// a layer (gpuwin_ios.go).
		if h.gpu.quitting {
			return false
		}
		if v.gpu.wsurf == nil {
			v.gpu.wsurf = NewGPUWindowSurface(g, p)
		}
		ready, why, expected := v.gpu.wsurf.Ready()
		if !ready {
			if expected && why != v.gpu.why {
				v.gpu.why = why
				fmt.Fprintf(h.log, "tela: the GPU's frames of this window are read back and presented from the framebuffer: %s\n", why)
			}
			return false
		}
		v.gpu.why = ""
		return v.tree.Debug() == 0
	}
	if onPage {
		return false
	}
	p, ok := v.win.(platform.DmabufPresenter)
	if !ok {
		return false
	}
	if v.chain() == nil {
		v.gpu.chain = NewGPUSwapchain(g, p)
	}
	force := h.gpu.present == "dmabuf"
	ready, why, expected := v.chain().Ready(force)
	if !ready {
		if (expected || force) && why != v.gpu.why {
			v.gpu.why = why
			fmt.Fprintf(h.log, "tela: the GPU's frames of this window are read back and presented from the framebuffer: %s\n", why)
		}
		return false
	}
	v.gpu.why = ""
	return v.tree.Debug() == 0
}

// rasterize brings window v to its tree's frame: on the GPU
// (Tree.RasterizeFrameGPU), read back into the framebuffer or, for a
// window presented without a copy, left in the surface's target; or with
// the CPU rasterizer when the Host has no GPU or the GPU failed for the
// window.
func (h *Host) rasterize(v *winView, full bool) Damage {
	g := h.gpu.g
	if g != nil && v.gpu.off && v.gpu.offs.again(h.backend.Now()) {
		v.gpu.off = false
		h.syncTextures()
	}
	if g == nil || v.gpu.off {
		v.gpu.lag = false // a frame of the CPU rasterizer after the GPU's is whole
		if v.gpu.wsurf != nil {
			// Window.Present's pixels show only once the swapchain on the
			// window is gone (gpuFailed closed it already).
			v.gpu.wsurf.Close()
		}
		needPixels(v.fb)
		return v.tree.RasterizeFrame(v.fb, &v.renderer, full)
	}
	if v.gpu.surf == nil {
		v.gpu.surf = g.NewSurface()
		h.syncTextures() // a new window, maybe the only one of the GPU
	}
	direct := h.direct(v)
	v.gpu.surf.SetDirect(direct)
	if !direct && v.chain() != nil {
		// Read back, the frames are presented from the framebuffer, and
		// the X server may draw them into a buffer it flipped to: the
		// buffers are made again when the window is direct again.
		v.chain().Release()
	}
	if !direct && v.gpu.wsurf != nil {
		// Read back: Window.Present's pixels show only once the swapchain
		// on the window is gone.
		v.gpu.wsurf.Release()
	}
	d, err := v.tree.RasterizeFrameGPU(v.fb, v.gpu.surf, &v.renderer, full)
	if h.gpu.trace {
		st := v.gpu.surf.Stats
		fmt.Fprintf(h.log, "tela: gpu: frame %dx%d full=%v direct=%v renders=%d shifts=%d read=%dpx instances=%d draws=%d passes=%d uploads=%d (%d bytes) encode=%v draw=%v shift=%v readback=%v fallback=%v\n",
			v.fb.Rect.Dx(), v.fb.Rect.Dy(), d.Full, st.Direct, st.Renders, st.Shifts, st.Pixels, st.Instances, st.Draws, st.Passes, st.Uploads, st.UploadBytes, st.Encode, st.Draw, st.Shift, st.Read, st.Fallback)
	}
	if err != nil {
		h.gpuFailed(v, err)
	}
	return d
}

// present shows window v the frame rasterize drew, whose damage is d:
// from a buffer of the window's swapchain, without a copy, when the frame
// stayed on the device, else from the framebuffer (Window.Present with
// damage, nil for everything). It reports whether the window was given
// the frame; when it was not (every buffer busy, a hidden window), the
// frame is owed and presented at a later one (presentOwed).
func (h *Host) present(v *winView, d Damage, damage []image.Rectangle) (bool, error) {
	s, c, wc := v.gpu.surf, v.chain(), v.gpu.wsurf
	if h.gpu.g == nil || v.gpu.off || s == nil || c == nil && wc == nil || !s.Direct() || !s.Held() || !s.Stats.Direct {
		v.gpu.owed = false
		return true, v.win.Present(v.fb, damage)
	}
	// A nil damage is everything (a ConfigureEvent, a full frame). An
	// empty one is a frame presented because one is owed: the swapchain
	// knows what the window lacks (everything after a dropped present,
	// the damage of the frames it could not present otherwise).
	var res GPUPresent
	var err error
	if wc != nil {
		res, err = wc.Present(s, d, damage == nil)
		if h.gpu.trace {
			st := wc.Stats
			fmt.Fprintf(h.log, "tela: gpu: present result=%d images=%d copied=%dpx rects=%d time=%v gpu=%v created=%d out-of-date=%d\n", res, st.Images, st.Pixels, st.Rects, st.Time, st.GPU, st.Created, st.OutOfDate)
		}
	} else {
		res, err = c.Present(s, d, damage == nil)
		if h.gpu.trace {
			st := c.Stats
			fmt.Fprintf(h.log, "tela: gpu: present result=%d buffers=%d copied=%dpx register=%v copy=%v present=%v\n", res, st.Buffers, st.Pixels, st.Register, st.Copy, st.Present)
		}
	}
	if err != nil {
		return true, h.directFailed(v, err)
	}
	switch res {
	case GPUPresentBusy:
		// Nothing wakes the loop when the OS releases a buffer.
		v.gpu.owed = true
		v.win.RequestFrame()
		return false, nil
	case GPUPresentDropped:
		v.gpu.owed = true
		return false, nil
	}
	v.gpu.owed = false
	return true, nil
}

// directFailed presents window v's frame from the framebuffer after
// presenting it without a copy failed (a buffer the display server does
// not import, an error of the device or of the window): the frame is
// read back, or drawn by the CPU rasterizer when the device is gone, and
// the window's frames are read back until it is tried again (gpuRetry). One
// line of the error log says why.
func (h *Host) directFailed(v *winView, err error) error {
	g := h.gpu.g
	v.gpu.copied, v.gpu.owed = true, false
	if v.chain() != nil {
		v.chain().Release()
	}
	if v.gpu.wsurf != nil {
		v.gpu.wsurf.Close() // before Window.Present: its pixels show without it
	}
	v.gpu.surf.SetDirect(false)
	if !g.Lost() {
		fmt.Fprintf(h.log, "tela: this window's frames cannot be presented without a copy, they are read back %s: %s\n", v.gpu.copies.fail(h.backend.Now()), oneLine(err))
		if err = v.gpu.surf.Sync(v.fb, v.fb.Rect); err == nil && v.gpu.surf.Behind() {
			err = errors.New("gpu: the surface holds no frame to read back")
		}
	}
	if err != nil {
		h.gpuFailed(v, err)
		needPixels(v.fb)
		v.tree.RasterizeFrame(v.fb, &v.renderer, true)
		v.gpu.lag, v.stale = false, false // the framebuffer holds the frame
	}
	return v.win.Present(v.fb, nil)
}

// syncPixels brings the pixels r of window v's framebuffer to the frame the
// window shows, when its frames are presented without a copy and not read
// back: for what reads the framebuffer once in a while (a drag image,
// FramePixels). It reports whether the framebuffer holds them: not when the
// target was released (a minimized window) or the read failed.
func (v *winView) syncPixels(r image.Rectangle) bool {
	if v.gpu.lag {
		return false
	}
	s := v.gpu.surf
	if s == nil || v.gpu.off || v.fb == nil || !s.Behind() {
		return true
	}
	if s.target == nil {
		return false
	}
	if err := s.Sync(v.fb, r); err != nil {
		v.host.gpuFailed(v, err) // the next frame is the CPU rasterizer's
		return false
	}
	return true
}

// gpuFailed switches window v to the CPU rasterizer after an error of the
// GPU (the frame was already drawn by it, in full), until it is tried again
// (gpuRetry), or every window when the device is lost, and says so in the
// error log.
func (h *Host) gpuFailed(v *winView, err error) {
	g := h.gpu.g
	v.lagGPU()
	v.dropGPU()
	// The swapchain on a window goes too, minimized or not (dropGPU keeps
	// a minimized window's): it would hide every Window.Present of the
	// CPU rasterizer's frames from then on.
	v.endGPU()
	v.gpu.off = true
	if !g.Lost() {
		h.syncTextures() // the last window of the GPU, maybe
		if !slices.ContainsFunc(h.views, func(v *winView) bool { return !v.gpu.off }) {
			g.r.Trim() // no window draws from it, and it may be memory that lacks
		}
		fmt.Fprintf(h.log, "tela: the GPU renderer failed, this window is drawn by the CPU rasterizer %s: %s\n", v.gpu.offs.fail(h.backend.Now()), oneLine(err))
		return
	}
	h.lostGPU(err)
}

// oneLine returns the message of err on one line (the errors of the
// device selection list the devices, one per line).
func oneLine(err error) string { return strings.Join(strings.Fields(err.Error()), " ") }

// gpuTrimAt returns when the GPU renderer's memory is trimmed, 0 for
// never.
func (h *Host) gpuTrimAt() time.Duration { return h.gpu.trimAt }

// gpuScheduleTrim sets when the GPU renderer's memory is trimmed, after a
// frame of any window: RasterSettle after now when the Renderer may keep
// memory and every window it draws that gets frames is at rest (no
// animation, no update, no requested frame), else never. It reports whether the Host's timer must
// be armed again (a deadline appeared or went away; a later one needs no
// new timer, since one that fires early arms again).
func (h *Host) gpuScheduleTrim(now time.Duration) bool {
	was := h.gpu.trimAt
	at := time.Duration(0)
	if g := h.gpu.g; g != nil && g.TrimDue() {
		at = now + RasterSettle
		for _, v := range h.views {
			if t := v.tree; v.gpu.surf != nil && !v.gpu.off && !v.paused() && (t.asked || t.Animating() || t.Dirty()) {
				at = 0
				break
			}
		}
	}
	h.gpu.trimAt = at
	return (was == 0) != (at == 0)
}

// gpuTick trims the GPU renderer's memory when its deadline has come. It
// draws nothing and asks for no frame.
func (h *Host) gpuTick(now time.Duration) {
	if at := h.gpu.trimAt; at != 0 && at <= now {
		h.gpu.trimAt = 0
		if g := h.gpu.g; g != nil {
			// What the windows show stays on the device.
			var lists []*gfx.DisplayList
			for _, v := range h.views {
				if v.gpu.surf != nil && !v.gpu.off {
					lists = append(lists, v.tree.LastFrame())
				}
			}
			g.Trim(lists...)
			for _, v := range h.views {
				if v.chain() != nil {
					v.chain().Trim() // the buffers a slower OS needed
				}
				if s := v.gpu.surf; s != nil && s.Behind() && v.fb != nil && !v.gpu.lag {
					// Nothing reads the framebuffer of a window presented
					// without a copy (needPixels).
					v.fb = &image.RGBA{Stride: v.fb.Stride, Rect: v.fb.Rect}
				}
			}
			if h.gpu.tookOver && !onPage {
				// What the CPU rasterizer drew the frames before the GPU's
				// with is free, and more than the app will use again (80 MB
				// at 2560x1440 with blurs): the runtime would keep it.
				h.gpu.tookOver = false
				go debug.FreeOSMemory()
			}
		}
	}
}
