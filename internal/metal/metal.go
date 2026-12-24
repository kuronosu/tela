// Package metal holds hand-written Metal bindings for the GPU backend
// (ADR-382): what a 2D renderer drawing into textures it owns needs, and a
// CAMetalLayer to show them, called without cgo through
// github.com/ebitengine/purego.
//
// The bindings compile only with the build tag telagpu, on iOS (metal_ios.go).
// Everywhere else the package has the values below and nothing of purego. It
// is a leaf package (ADR-189): it imports only purego and the standard
// library. Nothing of it is iOS's own: macOS has the same framework, and
// would need the storage and the sizes of its discrete GPUs looked at.
//
// # Use
//
// An object is an [ID]. What a function whose name starts with New, or
// CommandBuffer, returns is the caller's, who calls [ID.Release]; the others
// belong to the object they came from, or to the autorelease pool of the
// [Autoreleased] they were asked for in. Every call must be inside one: the
// main thread has a pool of its own, which it drains when UIKit gets it back,
// and the threads of goroutines have none. A command buffer keeps the
// textures and the buffers its commands use until it completes, so those may
// be released as soon as they are encoded.
//
// Metal checks its arguments only under Xcode's validation layer: what it is
// given wrong is undefined, or ends the program with an exception that Go
// does not catch.
//
// # Calls
//
// Messages go through objc_msgSend with integer arguments only
// (purego.SyscallN), which costs no reflection. Two rules of the arm64 ABI
// make that enough. A struct larger than 16 bytes that is not of floats goes
// by the address of a copy (MTLOrigin, MTLSize, MTLScissorRect). And
// arguments past the eighth go on the stack, which Apple packs by their
// size: all of those here are of 8 bytes. The two structs of floats
// (MTLClearColor and CGSize) go through purego's objc, which puts them in
// their registers.
package metal

// ID is an Objective-C object, 0 for nil.
type ID uintptr

// PixelFormat is MTLPixelFormat.
type PixelFormat uintptr

const (
	R8Unorm     PixelFormat = 10
	RG8Unorm    PixelFormat = 30
	RGBA8Unorm  PixelFormat = 70
	BGRA8Unorm  PixelFormat = 80
	RGBA16Float PixelFormat = 115
)

// FamilyApple3 is the GPU family of the A9 (MTLGPUFamilyApple3), the first
// with a base instance and textures of 16384 pixels.
const FamilyApple3 = 1003

// MaxTextureSize is the largest width and height of a texture of
// FamilyApple3 and later.
const MaxTextureSize = 16384

// Primitive is MTLPrimitiveType.
type Primitive uintptr

const (
	Triangle      Primitive = 3
	TriangleStrip Primitive = 4
)

// LoadAction is MTLLoadAction: what a render pass starts with.
type LoadAction uintptr

const (
	LoadDontCare LoadAction = 0
	Load         LoadAction = 1
	LoadClear    LoadAction = 2
)

// Origin is MTLOrigin, Size MTLSize and ScissorRect MTLScissorRect, whose
// fields are of 64 bits.
type (
	Origin      struct{ X, Y, Z uint }
	Size        struct{ Width, Height, Depth uint }
	ScissorRect struct{ X, Y, Width, Height uint }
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
