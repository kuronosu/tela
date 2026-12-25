package tela

import "github.com/kuronosu/tela/internal/core"

// Texture is a handle on content that the application renders itself, with
// the graphics API it chooses (a 3D view, a decoded video, a map, an
// emulator's screen): the application pushes frames to it, and h.Texture
// shows the latest one as an element. [UseTexture] returns one; h.Texture
// has an example.
//
// The application allocates every buffer and draws on its own device; Tela
// never exposes its own. Pixels are 8-bit RGB in sRGB, with premultiplied
// alpha, the first row at the top, or Y'CbCr planes (SubmitYUV).
//
// Its methods are safe from any goroutine:
//
//   - SubmitImage shows an *image.RGBA, the pixels of a frame drawn by the
//     CPU.
//   - SubmitYUV shows a [YUVFrame], the planes of a video decoder's frame,
//     converted to RGB where they are drawn.
//   - Import takes memory of the application's, a [Dmabuf], an
//     [IOSurface] or a [D3DTexture], once per buffer, and Submit shows it as
//     a frame: sampled by the GPU without a copy where Tela draws with one,
//     copied otherwise. Submit's
//     documentation says exactly what happens to a frame that arrives while
//     another is pending: the latest finished frame wins.
//   - Size and OnResize give the size in device pixels that a frame should
//     have.
//   - NextFrame blocks until the window starts its next frame, to render at
//     its pace.
//   - Device says which device to render on, and Stats counts the frames.
//
// An application that uses Vulkan itself waits for Device before its first
// call to Vulkan:
//
//	tela.UseGo(func(ctx context.Context) {
//	    dev := tex.Device()        // waits for Tela's GPU to open
//	    r, err := newRenderer(dev) // the application's: vkCreateInstance...
//	    ...
//	}, tela.Once)
//
// A build with -tags telagpu loads Vulkan's driver beside the start of the
// app, and NVIDIA's for Linux ends the process with a segmentation fault if
// another thread asks for the extensions of Vulkan
// (vkEnumerateInstanceExtensionProperties) meanwhile. It is loaded once: a
// device that Tela opens later, after a loss, needs no wait.
//
// A texture whose component unmounted is closed: its methods return
// [ErrTextureClosed].
type Texture = core.Texture

// TextureBuffer is memory of the application's imported by a [Texture]
// (Texture.Import), to be shown by Texture.Submit any number of times. Close
// gives back what Tela holds of it, once no frame of it is held.
type TextureBuffer = core.TextureBuffer

// YUVFrame is a picture in Y'CbCr planes, the frame of a video decoder, to
// show with Texture.SubmitYUV: its size, the layout of its chroma planes
// ([Chroma]), the bits of a sample (8 to 12; above 8, two bytes per sample,
// little-endian), the planes and their strides, the matrix ([YUVMatrix]) and
// the range.
//
//	err := tex.SubmitYUV(tela.YUVFrame{
//	    Width: 1920, Height: 1080, // Chroma420, 8 bits
//	    Planes: [3][]byte{y, cb, cr},
//	    Stride: [3]int{yStride, cStride, cStride},
//	    Matrix: tela.BT709,
//	}, frame.Release)
//
// Its fields say what the frame's samples mean: Tela converts them the same
// way on every machine, in the GPU's shader and on the CPU alike
// (Texture.SubmitYUV).
type YUVFrame = core.YUVFrame

// Chroma is the layout of the chroma planes of a [YUVFrame].
type Chroma = core.Chroma

// The chroma layouts of a [YUVFrame].
const (
	// Chroma420 has Cb and Cr at half the width and half the height of the
	// picture, rounded up: almost every video. It is the zero Chroma.
	Chroma420 = core.Chroma420
	// Chroma422 has them at half the width and the full height.
	Chroma422 = core.Chroma422
	// Chroma440 has them at the full width and half the height.
	Chroma440 = core.Chroma440
	// Chroma444 has them at the full size.
	Chroma444 = core.Chroma444
	// ChromaMono has no chroma: grays, from the Y plane alone.
	ChromaMono = core.ChromaMono
)

// YUVMatrix is the matrix that turns the samples of a [YUVFrame] into RGB,
// which a video stream tells (the matrix coefficients of ITU-T H.273).
type YUVMatrix = core.YUVMatrix

// The matrices of a [YUVFrame].
const (
	// MatrixAuto, the zero YUVMatrix, is for a stream that does not say:
	// BT709 for a picture at least 1280 pixels wide or more than 576 tall,
	// else BT601, as players guess.
	MatrixAuto = core.MatrixAuto
	// BT601 is the matrix of standard definition (ITU-R BT.601).
	BT601 = core.BT601
	// BT709 is the matrix of high definition (ITU-R BT.709).
	BT709 = core.BT709
	// BT2020 is the non-constant luminance matrix of ITU-R BT.2020.
	BT2020 = core.BT2020
)

// TextureFrame describes a frame given to Texture.Submit: the [Fence] that
// tells when its pixels are finished, nil if they are, and Release, called
// exactly once when Tela does not read the buffer any more.
type TextureFrame = core.TextureFrame

// TextureMemory is memory that Texture.Import imports: a [Dmabuf] on Linux,
// an [IOSurface] on macOS, a [D3DTexture] on Windows. No other type
// implements it.
type TextureMemory = core.TextureMemory

// Dmabuf is memory shared by a Linux dma-buf, to import into a [Texture]:
// its size, its DRM fourcc (AR24, XR24, AB24 or XB24), its DRM format
// modifier and its planes. Texture.Device lists the formats the device that
// draws the windows takes.
//
//	buf, err := tex.Import(tela.Dmabuf{
//	    Width: 1280, Height: 720,
//	    Fourcc: 0x34325241, // AR24, DRM_FORMAT_ARGB8888
//	    Planes: []tela.DmabufPlane{{FD: fd, Stride: 1280 * 4}},
//	})
type Dmabuf = core.Dmabuf

// DmabufPlane is a memory plane of a [Dmabuf]: the descriptor of the dma-buf
// that holds it (which stays the application's: Import keeps a duplicate),
// where it starts in it, and the bytes from a row to the next.
type DmabufPlane = core.DmabufPlane

// IOSurface is memory shared by a macOS IOSurface, to import into a
// [Texture]: its IOSurfaceRef, with any binding of the application's. Its
// size and pixel format, 'BGRA' or 'RGBA' (a Metal texture of BGRA8Unorm or
// RGBA8Unorm, _sRGB or not), are read from it, and its pixels are
// premultiplied sRGB, whatever color space it is tagged with:
//
//	buf, err := tex.Import(tela.IOSurface{Surface: ref})
//
// Import keeps a reference of its own (CFRetain) until the buffer is freed;
// the application's stays the application's. The use count that
// IOSurfaceIsInUse reads is not raised, so a pool that recycles by it must
// keep the surface out (a CVPixelBuffer retained) until the frame's Release.
// Tela draws with the CPU on macOS: each frame is copied, with the surface
// locked for reading, on a goroutine of Tela's.
//
// The [Fence] of a frame waits for the Metal work that draws it, to its
// completion (that it was scheduled is not enough). A channel filled by the
// completed handler of its command buffer does:
//
//	// metalFence gets what addCompletedHandler: was told: the error of the
//	// command buffer, nil when it finished. make(metalFence, 1)
//	type metalFence chan error
//
//	func (f metalFence) Wait(ctx context.Context) error {
//	    select {
//	    case err := <-f:
//	        return err
//	    case <-ctx.Done():
//	        return ctx.Err()
//	    }
//	}
//
// So does an MTLSharedEvent, with the block of an MTLSharedEventListener or a
// loop of waitUntilSignaledValue:timeoutMS: whose short timeout leaves time
// to look at ctx.
//
// On other systems Import returns an error that wraps
// [ErrTextureUnsupported].
type IOSurface = core.IOSurface

// D3DTexture is memory shared by a Direct3D texture on Windows, to import
// into a [Texture]: the NT handle of a Direct3D 11 texture
// (IDXGIResource1::CreateSharedHandle of a texture made with
// D3D11_RESOURCE_MISC_SHARED_NTHANDLE and SHARED_KEYEDMUTEX, or SHARED) or of
// a Direct3D 12 committed resource (ID3D12Device::CreateSharedHandle, in a
// D3D12_HEAP_FLAG_SHARED heap), its size, its DXGI_FORMAT
// (B8G8R8A8_UNORM, R8G8B8A8_UNORM or their _SRGB twins: the bytes are
// premultiplied sRGB whatever the twin), and the LUID of the adapter it was
// made on, which must be the one of Texture.Device:
//
//	buf, err := tex.Import(tela.D3DTexture{
//	    Handle: uintptr(handle), // IDXGIResource1::CreateSharedHandle
//	    Width: 1280, Height: 720,
//	    Format:     87, // DXGI_FORMAT_B8G8R8A8_UNORM
//	    KeyedMutex: true,
//	    Adapter:    tex.Device().LUID, // the D3D11 device was made on it
//	})
//
// The texture is a 2D one of one mip level, one array slice and one sample,
// bound as D3D11_BIND_SHADER_RESOURCE. Width, Height and Format must be its
// own: Tela cannot check them against it. The handle stays the
// application's: Import keeps nothing of it, and it may be closed once Import
// returned; the memory stays imported until the buffer is closed.
//
// Only the GPU that draws the windows reads it (a build with -tags telagpu,
// and a Vulkan device with VK_KHR_external_memory_win32), sampling it where
// it lies; an _SRGB texture is copied once per frame on the GPU. Without that
// GPU, of another adapter, and on other systems, Import returns an error
// that wraps [ErrTextureUnsupported]: submit pixels with
// Texture.SubmitImage instead. Device and Import wait for the GPU to open:
// call them in a goroutine ([UseGo]).
//
// With KeyedMutex, Tela acquires the texture's keyed mutex with Key before
// each of its reads and releases it with Key after them
// (VK_KHR_win32_keyed_mutex). The application releases it with Key
// (IDXGIKeyedMutex::ReleaseSync) once it drew the frame, before Submit, and
// acquires it again only after the frame's Release. Tela's GPU then waits
// for the application's, and so would the window's frame: the frame's
// [Fence] keeps it from waiting. A texture without a keyed mutex, and a
// Direct3D 12 resource, needs that Fence: Tela never reads its pixels before
// it signals. An ID3D11Fence or ID3D12Fence waited with an event does:
//
//	// d3dFence is the event that the fence's SetEventOnCompletion signals
//	// at the value that ends the frame.
//	type d3dFence windows.Handle
//
//	func (f d3dFence) Wait(ctx context.Context) error {
//	    for {
//	        r, err := windows.WaitForSingleObject(windows.Handle(f), 50)
//	        switch {
//	        case err != nil:
//	            return err
//	        case r == windows.WAIT_OBJECT_0:
//	            return nil
//	        case ctx.Err() != nil:
//	            return ctx.Err()
//	        }
//	    }
//	}
type D3DTexture = core.D3DTexture

// Fence tells when the pixels of a frame given to Texture.Submit are
// finished: Wait blocks until they are, or returns an error, which drops the
// frame. Tela waits on a goroutine of its own and never reads the pixels
// before. [SyncFile] is the fence of a Linux sync file; any other wait of
// the application's graphics API (a Vulkan fence or timeline semaphore) is a
// type with that method:
//
//	// vkFence waits for a fence of the application's device.
//	type vkFence struct {
//	    dev   vk.Device
//	    fence vk.Fence
//	}
//
//	func (f vkFence) Wait(ctx context.Context) error {
//	    for ctx.Err() == nil {
//	        if done, err := f.dev.WaitFence(f.fence, 100*time.Millisecond); done || err != nil {
//	            return err
//	        }
//	    }
//	    return ctx.Err()
//	}
type Fence = core.Fence

// SyncFile returns the [Fence] of a Linux sync file, the descriptor that
// VK_KHR_external_fence_fd or EGL_ANDROID_native_fence_sync exports: it
// signals when the GPU work it stands for ends, and fails when that work
// failed. A negative fd is work that already ended, as in Vulkan.
//
// It takes the descriptor over: it is closed, once, when the wait ends, or
// when the frame the fence was submitted with is dropped or refused. Use the
// fence for one frame. On other systems its Wait returns an error that wraps
// [ErrTextureUnsupported].
func SyncFile(fd int) Fence { return core.SyncFile(fd) }

// TextureSize is the size a [Texture] is shown at (Texture.Size,
// Texture.OnResize): the content box of its element in device pixels,
// snapped to them as it is painted, so that a frame of that size is drawn
// pixel for pixel, and the display scale. Transforms do not count. The zero
// TextureSize means that no element shows it.
type TextureSize = core.TextureSize

// TextureStats counts the frames of a [Texture] (Texture.Stats): submitted,
// shown, dropped, and how old the last one was when it was presented.
type TextureStats = core.TextureStats

// TextureDevice describes the device that draws the app's windows
// (Texture.Device): which one it is, for the application to render on the
// same one, whether it imports memory, and the formats it takes.
type TextureDevice = core.TextureDevice

// TextureFormat is a pixel format of imported memory: a DRM fourcc and a DRM
// format modifier on Linux, the pixel format of an [IOSurface] on macOS, the
// DXGI_FORMAT of a [D3DTexture] on Windows.
type TextureFormat = core.TextureFormat

// FrameTime tells when a window's frame is shown (Texture.NextFrame).
type FrameTime = core.FrameTime

var (
	// ErrTextureClosed is returned by the methods of a [Texture] whose
	// component unmounted, or whose app quit.
	ErrTextureClosed = core.ErrTextureClosed
	// ErrTextureUnsupported is wrapped by the errors of Texture.Import for
	// memory, formats and modifiers that cannot be shown (a [D3DTexture]
	// without Tela's GPU, or of another adapter), by those of
	// Texture.Submit for a buffer that only a GPU which is gone could read,
	// and by that of the fence of [SyncFile] where sync files do not exist.
	ErrTextureUnsupported = core.ErrTextureUnsupported
)

// UseTexture returns a [Texture], the same handle on every build, to show
// with h.Texture. It is closed when the component unmounts. A reload of tela
// dev makes a new one, whose frames start again.
//
// Push frames to it from an effect or a goroutine. This one renders at the
// window's frame rate, and sleeps while the texture is not on screen:
//
//	tex := tela.UseTexture()
//	tela.UseGo(func(ctx context.Context) {
//	    for {
//	        ft, err := tex.NextFrame(ctx)
//	        if err != nil {
//	            return
//	        }
//	        size := tex.Size()
//	        tex.SubmitImage(render(size.Width, size.Height, ft.Time), nil)
//	    }
//	}, tela.Once)
//	return Texture(tex, Class("w-full h-64 rounded-xl"), AriaLabel("Globe"))
func UseTexture() *Texture { return core.UseTexture() }
