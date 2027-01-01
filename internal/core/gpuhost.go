package core

// The GPU renderer of a Host's windows (ADR-281, ADR-282, ADR-459).
//
// A program for Linux or Windows (amd64, arm64), for a phone or for a
// browser draws the frames of its windows on the GPU (internal/gfx/gpu)
// instead of with the CPU rasterizer (internal/gfx/raster). Nothing of it is
// linked elsewhere (macOS, other processors), nor with the build tag telacpu,
// which keeps a Linux program static: purego links it to the C library.
// This file holds what both builds share, gpuhost_off.go the Host's hooks
// of a build without a GPU (they do nothing, and rasterize is
// Tree.RasterizeFrame), and gpuhost_on.go, gpuframe.go and gpuchain.go the
// GPU path.
//
// # Choosing
//
// Run opens the GPU once the main window exists: the device
// TELA_GPU_DEVICE names, else the one the main window's display server
// composites with, when the window says (its dmabuf feedback names a DRM
// node, and a Vulkan device has it), else the first discrete one, else
// the first integrated one (gpu.Open). The environment variable
// TELA_RENDERER chooses: "cpu" keeps the CPU rasterizer, "gpu" asks for
// the GPU whatever the device, and nothing at all for the GPU on every
// hardware device, integrated ones included (ADR-288: since ADR-287 the
// UHD 630 draws the dashboard faster than the rasterizer). A software
// device (lavapipe, llvmpipe) draws a page of glass far slower than the
// rasterizer, so it is used when asked for, and otherwise the app is
// drawn by the CPU rasterizer, without a word (a line of the error log
// when TELA_GPU_DEVICE named the device). When
// no device initializes, the app is drawn by the CPU rasterizer and one
// line of the error log says why. A Host that Run did not start (NewHost:
// tests, telatest, the headless backend) never opens one by itself, so
// headless rendering, goldens, telatest and the tela commands always
// rasterize on the CPU.
//
// Nothing waits for the device (gpuopen.go). The driver is loaded beside the
// start of the app, and the device opened beside its first frame, which the
// CPU rasterizer draws; the GPU takes the windows over with a full frame.
// Opening took 95 to 140 ms of every start, and 1.6 s of the first one of a
// new application, whose shaders the driver compiles; the ones compiled are
// kept in the user's cache folder (gpu.Config.CacheDir).
//
// A browser gives its device later (gpuwin_js.go). The page asks for it
// beside the download of the program and the program when it starts, so it
// is there for the first frame; where it is not after gpuWait, the CPU
// rasterizer draws until it comes. A browser without WebGPU, or whose
// adapter is software, gets no line of the log unless
// telaOptions.renderer, which is TELA_RENDERER there, asked for the GPU.
// A phone's device opens the same way (gpuasync.go), beside the program's
// start, because its shaders are compiled then.
//
// # A frame
//
// The device and its Renderer belong to the Host and are shared by its
// windows, child windows included (a device mirrors the textures of one
// Renderer). Each window has a target of its framebuffer's size, made at
// its first GPU frame and again when the size changes, and released with
// the framebuffer when the app hides the window, and when the window is
// minimized or closes.
//
// A frame is Tree.RasterizeFrameGPU (gpuframe.go) in the place of
// Tree.RasterizeFrame: the same damage between the frame the target holds
// and the new one (frameDamage), the scrolled pixels moved on the device
// (gpu.Target.Shift), and each damaged rectangle rendered as a region.
// The target is the frame; how it reaches the window is one of four
// ways, chosen per window and per frame (Host.direct).
//
// Read back: the damaged rectangles are read into the window's
// framebuffer in one submission (and the scrolled pixels moved in it), so
// the framebuffer holds the frame, bit for bit what the target holds, and
// everything after it is as on the CPU path: Window.Present with the same
// damage list, the input mask of a transparent window, the drag images
// cut from the frame, the debug overlays (rasterized by the CPU over a
// copy of the frame read back, as they are over the CPU's frame).
//
// Without a copy (gpuchain.go, ADR-283): the window presents dmabufs
// (platform.DmabufPresenter) and reports a feedback, and the device
// exports images in a format and a modifier the feedback lists
// (gpu.Exporter) and is the device the feedback names. The window has a
// swapchain of exported images, each registered once; a frame takes one
// the OS does not read, copies into it on the device what the frame has
// that the buffer lacks (each buffer keeps its own account: they lag by
// different numbers of frames), waits for the GPU and gives it to the
// window with the frame's damage (PresentDmabuf). Nothing crosses main
// memory. Two buffers at first, a third or a fourth when the OS holds
// that many (an X server that flips needs three), given up again when
// presents stop using them; a frame that finds four busy is not
// presented: its damage is kept and the next frame tries again. A resize,
// a change of the format the feedback prefers, hiding and minimizing
// destroy the buffers (the OS keeps the memory of the frame on screen).
// TELA_PRESENT=copy forces the first way (for the third too),
// TELA_PRESENT=dmabuf the second
// also from another device than the display server's; a window that
// could be presented without a copy and is not says why in one line of
// the error log.
//
// Through a swapchain on the window (gpuwin.go, ADR-289): a Win32 window
// (platform.Win32SurfacePresenter) hands out its HWND, of which the device
// (gpu.WindowPresenter) makes a surface and a FIFO swapchain
// (gpu.Swapchain). A frame acquires an image without waiting, copies into
// it what it lacks of the target (each image keeps its own account, as
// the dmabuf buffers do), presents it with the rectangles the window
// lacks, and tells the window, whose first present shows it. No image
// free, a window at another size than the frame (a resize under way) or
// a swapchain out of date: the frame's damage is kept and the next frame,
// asked for, presents it; minimized, nothing is presented and the
// swapchain stays (the restore animation shows its last image). Hiding
// destroys the swapchain, closing the window destroys it and the surface
// first, and so does quitting (Host.Quit, before the backend destroys the
// windows as its loop ends; the frames until then are read back); a
// window destroyed otherwise calls the surface's closer first
// (SetSurfaceCloser). A GPU error closes the swapchain, minimized or not,
// before the CPU rasterizer's frames are presented. A window that loses what
// it showed (WM_PAINT, a reconnect) asks for a whole present
// (Win32Surface().Full), which the next frame makes although nothing
// changed. Transparent windows, ones with a client-area backdrop and title
// bar overlays report no surface and are read back, without a line of the
// log; the swapchain goes before every Window.Present of the window (a debug
// overlay, a fallback), whose pixels would not show under it. Frames stay
// paced by the backend (DwmFlush), so FIFO never queues more than one
// present and the UI thread never waits in the presentation engine.
//
// On Android (gpuwin_android.go, ADR-394) the same swapchain is on the
// surface of the Activity, which the system takes away and gives again
// (the app goes to the background): the window
// (platform.AndroidSurfacePresenter) lends its ANativeWindow and has it
// given back, on the UI thread, while Android's main thread waits. Without
// a surface a frame is owed, and read back only while the CPU has the
// window.
//
// On the canvas of a page (gpuwin_js.go, ADR-354): the window
// (platform.CanvasPresenter) gives a canvas, and each present copies the
// whole target to it, since a canvas keeps nothing between two frames.
//
// On a layer of a phone's window (gpuwin_ios.go, ADR-395): the window
// (platform.LayerPresenter) makes a CAMetalLayer, and each present draws the
// whole target into one of its three drawables (gpu.Layer). None free within
// a few milliseconds, the present is owed and tried again at the next frame.
// A Present of the window takes the layer away.
//
// A frame a backend asks for. A window whose frames are dmabufs is not
// shown again by its backend alone, which asks for a frame instead
// (platform, "Presenting dmabufs"); nothing tells the Host why a
// FrameEvent came, and a frame presents nothing when nothing changed. So
// the Host notes itself when a frame is owed (viewGPU.owed): the app
// showed the window again, or a present left its buffer free, which only
// a dropped present does (a hidden window); the next FrameEvent then
// presents the whole frame, changed or not. The same flag carries a
// frame that found every buffer busy, with a frame request, since no
// event tells that a buffer was released.
//
// The readers of the framebuffer. Presented without a copy, a frame never
// reaches the framebuffer, which is left behind (GPUSurface.Behind). A
// drag image reads its own pixels back when it is made, and
// Host.FramePixels the whole target (winView.syncPixels). The debug
// overlays turn the window to the first way while they are on: the first
// frame read back after direct ones is drawn and read in full. A
// transparent window reports no feedback (its input mask needs the pixels)
// and is always read back.
//
// The frame runs on the UI thread and waits for the GPU: for each render,
// each shift, and the read or the copy; the devices of a page and of a phone
// wait only for a read. What the CPU rasterizer keeps
// between frames (the cache of filtered backdrops, the snapshots that
// damaged rectangles start from: ADR-200, ADR-275) is not used: the GPU
// path resets it when it takes a tree over, and the frame a rasterizer
// draws after the other one is a full frame (layerState.rasGPU).
//
// # Fallback
//
// An error of the GPU (the device lost, a failed allocation, something
// larger than the device's textures: gpu.Result.Unsupported) never costs a
// frame: RasterizeFrameGPU draws that frame in full with the CPU
// rasterizer and returns the error. The Host then draws that window with
// the CPU rasterizer, or every window when the device is lost, which it
// closes, and writes one line to the error log. What becomes of the
// imported memory of textures is in gputexture.go.
//
// Errors pass: another program filled the GPU's memory, the driver was
// reset, the system slept. So a window goes back to the GPU 1 s later, at a
// frame it draws anyway, and after each failure in a row four times as long
// later, six times at most (gpuRetry). A frame that fails again is the CPU
// rasterizer's, so nothing flickers. A lost device is replaced by another
// one 1, 4 and 16 s later (goneGPU). What worked for ten minutes starts
// counting again.
//
// In a page an error comes after the frame it spoiled, and the next frame,
// asked for at once, is the CPU rasterizer's. No other device is opened when
// the canvas was found to show nothing (gpu.ErrUnavailable). A phone's device
// (Metal) says what went wrong when a submission ends, and is opened again the
// same way.
//
// Presenting without a copy falls back to reading back, for that window,
// until it is tried again in the same way, with one line of the log: a
// buffer the display server does not import (CreateDmabuf: a driver whose
// modifiers it lists but whose memory it cannot use), an image the device
// cannot export, a copy or a present that fails. The frame is read back
// whole and presented with Window.Present at once, so it is not lost
// either; when the device is gone the CPU rasterizer draws it.
//
// # Memory at rest
//
// The Renderer's memory (the atlases, the image textures, the offscreen
// targets, the buffers of uploads and readbacks) is trimmed RasterSettle
// after the last frame of a window drawn by the GPU, when all of them
// rest, by the Host's timer like the rasterizer's scratch memory
// (ADR-241), and the swapchains give up the buffers beyond two. The
// windows' targets keep their pixels: the trim asks for no frame. The
// framebuffer of a window presented without a copy goes too (needPixels),
// and, once, what the CPU rasterizer drew the frames before the GPU's with.

// EnvRenderer is the environment variable that chooses the renderer of
// the windows' frames in a build with a GPU renderer: "cpu" or "gpu"
// (ADR-281). Unset, the GPU is used when a device initializes.
const EnvRenderer = "TELA_RENDERER"
