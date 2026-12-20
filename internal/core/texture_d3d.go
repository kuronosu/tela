package core

import (
	"fmt"
	"runtime"
)

// Direct3D shared textures (ADR-345): memory of an application that renders
// with Direct3D 11 or 12 on Windows, imported by the GPU that draws the
// windows (gputexture.go) and sampled where it lies. Nothing else reads it:
// mapping a D3D texture for the CPU takes D3D, which Tela does not load, so
// without the GPU Import refuses it and says to submit pixels instead.
//
// What decides about a descriptor is here, for the tests of every system;
// the device's half is in internal/gfx/gpu (vulkan_import_windows.go).

// D3DTexture is memory shared by the NT handle of a Direct3D texture
// (Texture.Import).
type D3DTexture struct {
	// Handle is the NT handle (a HANDLE) of the shared texture:
	// IDXGIResource1::CreateSharedHandle of a Direct3D 11 texture, or
	// ID3D12Device::CreateSharedHandle of a Direct3D 12 committed resource.
	// It stays the application's: Import keeps nothing of it, and it may be
	// closed once Import returned.
	Handle uintptr
	// D3D12 says that Handle is of a Direct3D 12 resource, which is in
	// D3D12_RESOURCE_STATE_COMMON when its frames are submitted; otherwise
	// it is of a Direct3D 11 texture.
	D3D12 bool
	// Width and Height are the size of the texture in pixels, and Format its
	// DXGI_FORMAT: B8G8R8A8_UNORM (87), R8G8B8A8_UNORM (28) or their _SRGB
	// twins (91, 29).
	Width, Height int
	Format        uint32
	// Opaque says that the alpha of its pixels means nothing: every pixel
	// is opaque.
	Opaque bool
	// KeyedMutex says that the Direct3D 11 texture has a keyed mutex
	// (D3D11_RESOURCE_MISC_SHARED_KEYEDMUTEX): Tela acquires it with Key
	// before each of its reads and releases it with Key after them.
	KeyedMutex bool
	Key        uint64
	// Adapter is the LUID of the adapter whose device made the texture, in
	// the layout of TextureDevice.LUID: it must be the LUID of the device
	// that draws the windows.
	Adapter [8]byte
}

func (D3DTexture) textureMemory() {}

// The DXGI_FORMATs a texture takes.
const (
	dxgiR8G8B8A8Unorm     = 28
	dxgiR8G8B8A8UnormSRGB = 29
	dxgiB8G8R8A8Unorm     = 87
	dxgiB8G8R8A8UnormSRGB = 91
)

// dxgiFormatName returns the name of a DXGI_FORMAT a texture takes, and ok
// false for another one.
func dxgiFormatName(f uint32) (name string, ok bool) {
	switch f {
	case dxgiR8G8B8A8Unorm:
		return "R8G8B8A8_UNORM", true
	case dxgiR8G8B8A8UnormSRGB:
		return "R8G8B8A8_UNORM_SRGB", true
	case dxgiB8G8R8A8Unorm:
		return "B8G8R8A8_UNORM", true
	case dxgiB8G8R8A8UnormSRGB:
		return "B8G8R8A8_UNORM_SRGB", true
	}
	return "", false
}

// describe names the texture in errors: "a 1280x720 Direct3D 11 texture,
// DXGI_FORMAT_B8G8R8A8_UNORM, with a keyed mutex".
func (d D3DTexture) describe() string {
	what := "Direct3D 11 texture"
	if d.D3D12 {
		what = "Direct3D 12 resource"
	}
	format := fmt.Sprintf("DXGI_FORMAT %d", d.Format)
	if name, ok := dxgiFormatName(d.Format); ok {
		format = "DXGI_FORMAT_" + name
	}
	s := fmt.Sprintf("a %dx%d %s, %s", d.Width, d.Height, what, format)
	if d.KeyedMutex {
		s += ", with a keyed mutex"
	}
	return s
}

// check reports what is wrong with d whatever imports it.
func (d D3DTexture) check() error {
	var err error
	switch {
	case d.Handle == 0:
		err = fmt.Errorf("its Handle is 0 (NULL): pass the NT handle of IDXGIResource1::CreateSharedHandle (Direct3D 11) or ID3D12Device::CreateSharedHandle (Direct3D 12)")
	case d.Width <= 0 || d.Height <= 0 || d.Width > texMaxSide || d.Height > texMaxSide:
		err = fmt.Errorf("its width and height must be 1 to %d", texMaxSide)
	case d.D3D12 && d.KeyedMutex:
		err = fmt.Errorf("a Direct3D 12 resource has no keyed mutex: leave KeyedMutex false, and give each frame a Fence that signals when its drawing ends")
	case !d.KeyedMutex && d.Key != 0:
		err = fmt.Errorf("Key %d is the key of a keyed mutex, and KeyedMutex is false: set it, if the texture was made with D3D11_RESOURCE_MISC_SHARED_KEYEDMUTEX", d.Key)
	case d.Adapter == [8]byte{}:
		err = fmt.Errorf("give Adapter, the LUID of the adapter whose device made it (DXGI_ADAPTER_DESC.AdapterLuid, LowPart first): the device must be on the adapter of Texture.Device().LUID")
	default:
		if _, ok := dxgiFormatName(d.Format); !ok {
			err = fmt.Errorf("textures take 8-bit RGB in sRGB, the DXGI formats B8G8R8A8_UNORM, R8G8B8A8_UNORM and their _SRGB twins: %w", ErrTextureUnsupported)
		}
	}
	if err != nil {
		return fmt.Errorf("tela: Texture.Import: %s: %w", d.describe(), err)
	}
	return nil
}

// importD3D is Import of a Direct3D texture: the GPU that draws the windows
// imports it, or nothing does.
func (x *Texture) importD3D(d D3DTexture) (*TextureBuffer, error) {
	if x.isClosed() {
		return nil, ErrTextureClosed
	}
	if err := d.check(); err != nil {
		return nil, err
	}
	b := &TextureBuffer{x: x, w: d.Width, h: d.Height, opaque: d.Opaque}
	if imp := x.importer(); imp != nil {
		c, err := imp.importTexture(d, x.stream)
		if err != nil {
			return nil, err // nothing else would take it
		}
		b.content = c
	}
	if b.content == nil {
		if x.isClosed() {
			return nil, ErrTextureClosed // meanwhile: the GPU goes with the app
		}
		return nil, noD3D(d, runtime.GOOS)
	}
	return x.addBuffer(b)
}

// noD3D is the error of Import of a Direct3D texture that no GPU imports, on
// system goos.
func noD3D(d D3DTexture, goos string) error {
	if goos != "windows" {
		return fmt.Errorf("tela: Texture.Import: %s: Direct3D textures exist on Windows, and this is %s; submit pixels with SubmitImage: %w", d.describe(), goos, ErrTextureUnsupported)
	}
	return fmt.Errorf("tela: Texture.Import: %s: only Tela's GPU reads it, and the windows are drawn by the CPU rasterizer (a build without -tags telagpu, TELA_RENDERER=cpu, no Vulkan device, a GPU that failed or was lost, or no window open yet); submit pixels with SubmitImage: %w", d.describe(), ErrTextureUnsupported)
}
