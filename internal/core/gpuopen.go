//go:build !telacpu && (linux || windows) && (amd64 || arm64)

package core

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"github.com/kuronosu/tela/internal/gfx/gpu"
)

// gpuDriver is the driver that prefetchGPU loads, until a Host takes it.
var gpuDriver *gpu.Driver

// prefetchGPU loads the driver beside the start of the app: opening the
// device, which waits for the window, takes the rest.
func prefetchGPU() {
	if os.Getenv(EnvRenderer) != "cpu" && !validateGPU() {
		gpuDriver = gpu.Load(gpu.Config{})
	}
}

// gpuStart is a device being opened on a goroutine of its own.
type gpuStart struct {
	opened chan struct{} // closed when g or err is set
	g      *GPU
	err    error
	done   func(*GPU, error)
}

// startGPU opens the GPU in the background and calls done with it on the UI
// thread. The frames until then are the CPU rasterizer's: the first one does
// not wait for a device, which takes 60 ms to open on NVIDIA once the driver
// is loaded, and a second and a half when its shaders were never compiled.
//
// Android's does wait: a surface that the CPU drew on cannot be the GPU's
// (platform.AndroidSurfacePresenter).
func (h *Host) startGPU(cfg gpu.Config, done func(*GPU, error)) {
	if dir, err := os.UserCacheDir(); err == nil {
		cfg.CacheDir = filepath.Join(dir, "tela", "gpu")
	}
	s := &gpuStart{opened: make(chan struct{}), done: done}
	h.gpu.start = s
	// An application that asks which device draws its textures waits.
	h.awaitTextureImporter(s.opened)
	driver := gpuDriver
	gpuDriver = nil
	go func() {
		s.g, s.err = h.openDevice(driver, cfg)
		if s.err == nil {
			if x := s.g.textures(); x != nil {
				h.setTextureImporter(x)
			}
		}
		close(s.opened)
		h.tree.enqueue(update{post: func() { h.startedGPU(s) }})
	}()
	if runtime.GOOS == "android" && h.gpu.losses == 0 {
		h.awaitGPU()
	}
}

// openDevice opens the GPU cfg chooses, on a driver that is loaded or
// loading, or nil. With TELA_VK_VALIDATE=1 the device runs under the API's
// validation layer, whose messages go to the error log.
func (h *Host) openDevice(driver *gpu.Driver, cfg gpu.Config) (*GPU, error) {
	if validateGPU() {
		cfg.Validate, cfg.Log = true, func(msg string) { fmt.Fprintln(h.log, "tela: gpu:", msg) }
	}
	if driver == nil {
		driver = gpu.Load(cfg)
	}
	dev, err := driver.Open(cfg)
	if err != nil {
		return nil, err
	}
	return &GPU{dev: dev, own: true}, nil
}

func validateGPU() bool { return os.Getenv("TELA_VK_VALIDATE") == "1" }

// startedGPU makes the GPU that s opened the windows'.
func (h *Host) startedGPU(s *gpuStart) {
	if h.gpu.start != s {
		return
	}
	h.gpu.start = nil
	if s.done(s.g, s.err); h.gpu.g != nil {
		h.takeOverGPU()
	}
}

// dropGPUStart closes the GPU that is being opened, once it is.
func (h *Host) dropGPUStart() {
	s := h.gpu.start
	if s == nil {
		return
	}
	h.gpu.start = nil
	go func() {
		if <-s.opened; s.g != nil {
			s.g.Close()
		}
	}()
}

// OpenGPU opens the GPU for the Host's windows as Run does, after the main
// window exists (openGPU), and waits for it: for a caller that runs the
// backend's loop itself (a live test).
func (h *Host) OpenGPU() {
	h.openGPU()
	h.awaitGPU()
}

// awaitGPU waits for the GPU that is being opened, if there is one.
func (h *Host) awaitGPU() {
	if s := h.gpu.start; s != nil {
		<-s.opened
		h.startedGPU(s)
	}
}

// awaitTextureImporter makes textureImporter wait for ready, the GPU that is
// being opened: the goroutine that opens it sets the importer first, and
// waits for nobody.
func (h *Host) awaitTextureImporter(ready <-chan struct{}) {
	h.texMu.Lock()
	h.texReady = ready
	h.texMu.Unlock()
}
