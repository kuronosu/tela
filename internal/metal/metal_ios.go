//go:build !telacpu

package metal

import (
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

// The values the bindings alone use.
const (
	languageVersion24 = 2<<16 + 4 // MTLLanguageVersion2_4: iOS 15
	mathModeSafe      = 0         // MTLMathModeSafe

	usageShaderRead   = 1 // MTLTextureUsage
	usageRenderTarget = 4

	storageShared  = 0 // MTLStorageMode, and MTLResourceOptions
	storagePrivate = 2

	type2D      = 2 // MTLTextureType
	type2DArray = 3

	storeActionStore = 1

	blendOne                 = 1 // MTLBlendFactor
	blendOneMinusSourceAlpha = 5

	statusCompleted = 4 // MTLCommandBufferStatus
)

// What load finds.
var (
	msgSend, poolPush, poolPop uintptr
	createDevice               uintptr
)

// load binds the framework, once.
var load = sync.OnceValue(func() error {
	var errs error
	open := func(path string) uintptr {
		h, err := purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_GLOBAL)
		errs = errors.Join(errs, err)
		return h
	}
	objcLib := open("/usr/lib/libobjc.A.dylib")
	lib := open("/System/Library/Frameworks/Metal.framework/Metal")
	open("/System/Library/Frameworks/QuartzCore.framework/QuartzCore") // CAMetalLayer
	if errs != nil {
		return errs
	}
	for _, f := range []struct {
		to   *uintptr
		lib  uintptr
		name string
	}{
		{&msgSend, objcLib, "objc_msgSend"},
		{&poolPush, objcLib, "objc_autoreleasePoolPush"},
		{&poolPop, objcLib, "objc_autoreleasePoolPop"},
		{&createDevice, lib, "MTLCreateSystemDefaultDevice"},
	} {
		p, err := purego.Dlsym(f.lib, f.name)
		*f.to = p
		errs = errors.Join(errs, err)
	}
	return errs
})

func sel(name string) objc.SEL { return objc.RegisterName(name) }

// The selectors.
var (
	selRetain      = sel("retain")
	selRelease     = sel("release")
	selNew         = sel("new")
	selResponds    = sel("respondsToSelector:")
	selUTF8        = sel("UTF8String")
	selStringUTF8  = sel("stringWithUTF8String:")
	selDescription = sel("localizedDescription")
	selCode        = sel("code")
	selObjectAt    = sel("objectAtIndexedSubscript:")

	selName           = sel("name")
	selSupportsFamily = sel("supportsFamily:")
	selNewQueue       = sel("newCommandQueue")
	selNewLibrary     = sel("newLibraryWithSource:options:error:")
	selNewFunction    = sel("newFunctionWithName:")
	selNewPipeline    = sel("newRenderPipelineStateWithDescriptor:error:")
	selNewBuffer      = sel("newBufferWithLength:options:")
	selNewTexture     = sel("newTextureWithDescriptor:")
	selContents       = sel("contents")

	selSetLanguageVersion = sel("setLanguageVersion:")
	selSetFastMath        = sel("setFastMathEnabled:")
	selSetMathMode        = sel("setMathMode:")

	selSetVertexFunction   = sel("setVertexFunction:")
	selSetFragmentFunction = sel("setFragmentFunction:")
	selColorAttachments    = sel("colorAttachments")
	selSetPixelFormat      = sel("setPixelFormat:")
	selSetBlending         = sel("setBlendingEnabled:")
	selSetSourceRGB        = sel("setSourceRGBBlendFactor:")
	selSetSourceAlpha      = sel("setSourceAlphaBlendFactor:")
	selSetDestRGB          = sel("setDestinationRGBBlendFactor:")
	selSetDestAlpha        = sel("setDestinationAlphaBlendFactor:")

	selSetTextureType = sel("setTextureType:")
	selSetWidth       = sel("setWidth:")
	selSetHeight      = sel("setHeight:")
	selSetArrayLength = sel("setArrayLength:")
	selSetUsage       = sel("setUsage:")
	selSetStorageMode = sel("setStorageMode:")

	selCommandBuffer  = sel("commandBuffer")
	selCommit         = sel("commit")
	selWaitCompleted  = sel("waitUntilCompleted")
	selWaitScheduled  = sel("waitUntilScheduled")
	selStatus         = sel("status")
	selError          = sel("error")
	selGPUStart       = sel("GPUStartTime")
	selGPUEnd         = sel("GPUEndTime")
	selPresentBuffer  = sel("presentDrawable:")
	selPresent        = sel("present")
	selBlitEncoder    = sel("blitCommandEncoder")
	selRenderEncoder  = sel("renderCommandEncoderWithDescriptor:")
	selEndEncoding    = sel("endEncoding")
	selCopyFromBuffer = sel("copyFromBuffer:sourceOffset:sourceBytesPerRow:sourceBytesPerImage:sourceSize:toTexture:destinationSlice:destinationLevel:destinationOrigin:")
	selCopyTexture    = sel("copyFromTexture:sourceSlice:sourceLevel:sourceOrigin:sourceSize:toTexture:destinationSlice:destinationLevel:destinationOrigin:")
	selCopyToBuffer   = sel("copyFromTexture:sourceSlice:sourceLevel:sourceOrigin:sourceSize:toBuffer:destinationOffset:destinationBytesPerRow:destinationBytesPerImage:")

	selPassDescriptor = sel("renderPassDescriptor")
	selSetTexture     = sel("setTexture:")
	selSetSlice       = sel("setSlice:")
	selSetLoadAction  = sel("setLoadAction:")
	selSetStoreAction = sel("setStoreAction:")
	selSetClearColor  = sel("setClearColor:")

	selSetPipeline        = sel("setRenderPipelineState:")
	selSetScissor         = sel("setScissorRect:")
	selSetVertexBuffer    = sel("setVertexBuffer:offset:atIndex:")
	selSetFragmentBuffer  = sel("setFragmentBuffer:offset:atIndex:")
	selSetVertexBytes     = sel("setVertexBytes:length:atIndex:")
	selSetFragmentBytes   = sel("setFragmentBytes:length:atIndex:")
	selSetFragmentTexture = sel("setFragmentTexture:atIndex:")
	selDrawInstanced      = sel("drawPrimitives:vertexStart:vertexCount:instanceCount:baseInstance:")
	selDraw               = sel("drawPrimitives:vertexStart:vertexCount:")

	selSetDevice          = sel("setDevice:")
	selSetFramebufferOnly = sel("setFramebufferOnly:")
	selSetDrawableSize    = sel("setDrawableSize:")
	selSetDrawableCount   = sel("setMaximumDrawableCount:")
	selSetAllowsTimeout   = sel("setAllowsNextDrawableTimeout:")
	selSetTransaction     = sel("setPresentsWithTransaction:")
	selNextDrawable       = sel("nextDrawable")
	selTexture            = sel("texture")
	selWidth              = sel("width")
	selHeight             = sel("height")
)

// send sends a message whose arguments are integers and addresses. One made
// from a Go pointer keeps what it points to where it is for the call.
//
//go:uintptrescapes
func (o ID) send(cmd objc.SEL, args ...uintptr) uintptr {
	var a [12]uintptr
	a[0], a[1] = uintptr(o), uintptr(cmd)
	r, _, _ := purego.SyscallN(msgSend, a[:2+copy(a[2:], args)]...)
	return r
}

// ask is send for an answer of the type BOOL, of 8 bits.
func (o ID) ask(cmd objc.SEL, args ...uintptr) bool { return o.send(cmd, args...)&0xff != 0 }

func class(name string) ID { return ID(objc.GetClass(name)) }

func flag(on bool) uintptr {
	if on {
		return 1
	}
	return 0
}

func (o ID) text() string {
	if o == 0 {
		return ""
	}
	return objc.Send[string](objc.ID(o), selUTF8)
}

// failure returns what an NSError says.
func failure(e ID) error {
	if e == 0 {
		return errors.New("no reason given")
	}
	return fmt.Errorf("%s (code %d)", strings.TrimSpace(ID(e.send(selDescription)).text()), int(e.send(selCode)))
}

// Retain makes the caller an owner of o, which it returns.
func (o ID) Retain() ID {
	if o != 0 {
		o.send(selRetain)
	}
	return o
}

// Release gives up the caller's part of o.
func (o ID) Release() {
	if o != 0 {
		o.send(selRelease)
	}
}

// Autoreleased runs f with an autorelease pool of its own, on one thread. A
// system without Metal has no pool to give; NewDevice says so to f.
func Autoreleased(f func()) {
	if load() != nil {
		f()
		return
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pool, _, _ := purego.SyscallN(poolPush)
	defer purego.SyscallN(poolPop, pool)
	f()
}

// NewDevice returns the system's MTLDevice.
func NewDevice() (ID, error) {
	if err := load(); err != nil {
		return 0, err
	}
	dev, _, _ := purego.SyscallN(createDevice)
	if dev == 0 {
		return 0, errors.New("the system has no Metal device")
	}
	return ID(dev), nil
}

// Name returns the name of a device.
func Name(dev ID) string { return ID(dev.send(selName)).text() }

// Supports reports whether a device has what a GPU family has.
func Supports(dev ID, family int) bool { return dev.ask(selSupportsFamily, uintptr(family)) }

// NewQueue returns a command queue of a device.
func NewQueue(dev ID) ID { return ID(dev.send(selNewQueue)) }

// NewLibrary compiles the source of shaders, with the arithmetic IEEE 754
// wants: nothing fused, reordered or assumed finite.
func NewLibrary(dev ID, source string) (ID, error) {
	opts := ID(class("MTLCompileOptions").send(selNew))
	defer opts.Release()
	opts.send(selSetLanguageVersion, languageVersion24)
	opts.send(selSetFastMath, 0)
	if opts.ask(selResponds, uintptr(selSetMathMode)) { // iOS 18
		opts.send(selSetMathMode, mathModeSafe)
	}
	src := objc.ID(class("NSString")).Send(selStringUTF8, source)
	var e ID
	lib := ID(dev.send(selNewLibrary, uintptr(src), uintptr(opts), uintptr(unsafe.Pointer(&e))))
	if lib == 0 {
		return 0, failure(e) // with a library, e holds its warnings
	}
	return lib, nil
}

// NewFunction returns a function of a library, 0 when it has none of the
// name.
func NewFunction(lib ID, name string) ID {
	return ID(lib.send(selNewFunction, uintptr(objc.ID(class("NSString")).Send(selStringUTF8, name))))
}

// NewPipeline returns the render pipeline of two functions, which writes one
// attachment: over what is there, whose colors are premultiplied, or in its
// place.
func NewPipeline(dev, vertex, fragment ID, format PixelFormat, over bool) (ID, error) {
	desc := ID(class("MTLRenderPipelineDescriptor").send(selNew))
	defer desc.Release()
	desc.send(selSetVertexFunction, uintptr(vertex))
	desc.send(selSetFragmentFunction, uintptr(fragment))
	at := ID(ID(desc.send(selColorAttachments)).send(selObjectAt, 0))
	at.send(selSetPixelFormat, uintptr(format))
	if over {
		at.send(selSetBlending, 1)
		at.send(selSetSourceRGB, blendOne)
		at.send(selSetSourceAlpha, blendOne)
		at.send(selSetDestRGB, blendOneMinusSourceAlpha)
		at.send(selSetDestAlpha, blendOneMinusSourceAlpha)
	}
	var e ID
	p := ID(dev.send(selNewPipeline, uintptr(desc), uintptr(unsafe.Pointer(&e))))
	if p == 0 {
		return 0, failure(e)
	}
	return p, nil
}

// NewBuffer returns a buffer of n bytes that the CPU and the GPU share, and
// its memory; 0 when there is none left.
func NewBuffer(dev ID, n int) (ID, []byte) {
	b := ID(dev.send(selNewBuffer, uintptr(n), storageShared))
	if b == 0 {
		return 0, nil
	}
	p := b.send(selContents)
	if p == 0 {
		b.Release()
		return 0, nil
	}
	return b, unsafe.Slice(*(**byte)(unsafe.Pointer(&p)), n) // memory that is not Go's
}

// NewTexture returns a texture that passes draw into and shaders read, only
// the GPU's; 0 when there is no memory. With layers it is an array of as many.
func NewTexture(dev ID, format PixelFormat, width, height, layers int) ID {
	desc := ID(class("MTLTextureDescriptor").send(selNew))
	defer desc.Release()
	desc.send(selSetTextureType, type2D)
	if layers > 0 {
		desc.send(selSetTextureType, type2DArray)
		desc.send(selSetArrayLength, uintptr(layers))
	}
	desc.send(selSetPixelFormat, uintptr(format))
	desc.send(selSetWidth, uintptr(width))
	desc.send(selSetHeight, uintptr(height))
	desc.send(selSetUsage, usageShaderRead|usageRenderTarget)
	desc.send(selSetStorageMode, storagePrivate)
	return ID(dev.send(selNewTexture, uintptr(desc)))
}

// CommandBuffer returns a command buffer of a queue, the caller's.
func CommandBuffer(queue ID) ID { return ID(queue.send(selCommandBuffer)).Retain() }

// Commit gives a command buffer, whose encoders ended, to the GPU.
func Commit(cmd ID) { cmd.send(selCommit) }

// WaitScheduled waits until the GPU has a committed command buffer in line.
func WaitScheduled(cmd ID) { cmd.send(selWaitScheduled) }

// WaitCompleted waits until the GPU is done with a committed command buffer,
// and returns the time it took it.
func WaitCompleted(cmd ID) (time.Duration, error) {
	cmd.send(selWaitCompleted)
	if status := cmd.send(selStatus); status != statusCompleted {
		return 0, fmt.Errorf("the command buffer ended with the status %d: %w", status, failure(ID(cmd.send(selError))))
	}
	s := objc.Send[float64](objc.ID(cmd), selGPUEnd) - objc.Send[float64](objc.ID(cmd), selGPUStart)
	return time.Duration(s * float64(time.Second)), nil
}

// PresentAfter shows a drawable once the GPU is done with a command buffer
// that is not committed yet, and Present in the transaction of Core Animation
// that is open.
func PresentAfter(cmd, drawable ID) { cmd.send(selPresentBuffer, uintptr(drawable)) }
func Present(drawable ID)           { drawable.send(selPresent) }

// BlitEncoder returns an encoder of copies.
func BlitEncoder(cmd ID) ID { return ID(cmd.send(selBlitEncoder)) }

// RenderEncoder returns an encoder of a render pass into a layer of a
// texture, which it keeps. color is what LoadClear leaves.
func RenderEncoder(cmd, texture ID, layer int, load LoadAction, color [4]float64) ID {
	desc := ID(class("MTLRenderPassDescriptor").send(selPassDescriptor))
	at := ID(ID(desc.send(selColorAttachments)).send(selObjectAt, 0))
	at.send(selSetTexture, uintptr(texture))
	if layer != 0 {
		at.send(selSetSlice, uintptr(layer))
	}
	at.send(selSetLoadAction, uintptr(load))
	at.send(selSetStoreAction, storeActionStore)
	if load == LoadClear {
		type clearColor struct{ R, G, B, A float64 }
		objc.ID(at).Send(selSetClearColor, clearColor{color[0], color[1], color[2], color[3]})
	}
	return ID(cmd.send(selRenderEncoder, uintptr(desc)))
}

// EndEncoding ends an encoder of either kind.
func EndEncoding(enc ID) { enc.send(selEndEncoding) }

// CopyFromBuffer copies rows of pixels, stride bytes apart, into a layer of a
// texture.
func CopyFromBuffer(blit, buffer ID, offset, stride int, texture ID, layer int, at Origin, size Size) {
	size.Depth = 1
	blit.send(selCopyFromBuffer, uintptr(buffer), uintptr(offset), uintptr(stride), uintptr(stride)*uintptr(size.Height), uintptr(unsafe.Pointer(&size)),
		uintptr(texture), uintptr(layer), 0, uintptr(unsafe.Pointer(&at)))
}

// CopyTexture copies pixels between a layer of two textures of a format.
func CopyTexture(blit, from ID, src Origin, size Size, to ID, dst Origin, layer int) {
	size.Depth = 1
	blit.send(selCopyTexture, uintptr(from), uintptr(layer), 0, uintptr(unsafe.Pointer(&src)), uintptr(unsafe.Pointer(&size)),
		uintptr(to), uintptr(layer), 0, uintptr(unsafe.Pointer(&dst)))
}

// CopyToBuffer copies pixels of a texture into rows stride bytes apart.
func CopyToBuffer(blit, texture ID, at Origin, size Size, buffer ID, offset, stride int) {
	size.Depth = 1
	blit.send(selCopyToBuffer, uintptr(texture), 0, 0, uintptr(unsafe.Pointer(&at)), uintptr(unsafe.Pointer(&size)),
		uintptr(buffer), uintptr(offset), uintptr(stride), uintptr(stride)*uintptr(size.Height))
}

// What a render encoder is told. A buffer's offset is a multiple of 256, which
// every GPU takes.

func SetPipeline(enc, pipeline ID)      { enc.send(selSetPipeline, uintptr(pipeline)) }
func SetScissor(enc ID, r *ScissorRect) { enc.send(selSetScissor, uintptr(unsafe.Pointer(r))) }

func SetVertexBuffer(enc, buffer ID, offset, index int) {
	enc.send(selSetVertexBuffer, uintptr(buffer), uintptr(offset), uintptr(index))
}

func SetFragmentBuffer(enc, buffer ID, offset, index int) {
	enc.send(selSetFragmentBuffer, uintptr(buffer), uintptr(offset), uintptr(index))
}

func SetFragmentTexture(enc, texture ID, index int) {
	enc.send(selSetFragmentTexture, uintptr(texture), uintptr(index))
}

// SetUniforms gives both functions a copy of four values.
func SetUniforms(enc ID, v *[4]float32, index int) {
	enc.send(selSetVertexBytes, uintptr(unsafe.Pointer(v)), unsafe.Sizeof(*v), uintptr(index))
	enc.send(selSetFragmentBytes, uintptr(unsafe.Pointer(v)), unsafe.Sizeof(*v), uintptr(index))
}

// Draw draws vertices, and DrawInstanced count instances of them from first
// on, whose instance_id counts from first too.
func Draw(enc ID, p Primitive, vertices int) { enc.send(selDraw, uintptr(p), 0, uintptr(vertices)) }

func DrawInstanced(enc ID, p Primitive, vertices, first, count int) {
	enc.send(selDrawInstanced, uintptr(p), 0, uintptr(vertices), uintptr(count), uintptr(first))
}

// ConfigureLayer makes the drawables of a CAMetalLayer the textures of a
// device, for passes only, in the format BGRA8Unorm: three of them, and a
// NextDrawable that finds none free gives up after a second.
func ConfigureLayer(layer, dev ID) {
	layer.send(selSetDevice, uintptr(dev))
	layer.send(selSetPixelFormat, uintptr(BGRA8Unorm))
	layer.send(selSetFramebufferOnly, 1)
	layer.send(selSetDrawableCount, 3)
	layer.send(selSetAllowsTimeout, 1)
}

// SetDrawableSize sets the size of the drawables that come next.
func SetDrawableSize(layer ID, width, height int) {
	type cgSize struct{ W, H float64 }
	objc.ID(layer).Send(selSetDrawableSize, cgSize{float64(width), float64(height)})
}

// SetPresentsWithTransaction makes the drawables of a layer show with the
// transaction Present is called in, not as soon as they can.
func SetPresentsWithTransaction(layer ID, on bool) { layer.send(selSetTransaction, flag(on)) }

// NewDrawable returns the next drawable of a layer, 0 when none is free: it
// may wait for one.
func NewDrawable(layer ID) ID { return ID(layer.send(selNextDrawable)).Retain() }

// DrawableTexture returns the texture of a drawable, and its size.
func DrawableTexture(drawable ID) (texture ID, width, height int) {
	texture = ID(drawable.send(selTexture))
	return texture, int(texture.send(selWidth)), int(texture.send(selHeight))
}
