//go:build telagpu && windows

package gpu

import (
	"errors"
	"fmt"
	"image"
	"math"
	"os"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/gfx/gfxtest"
	"github.com/kuronosu/tela/internal/vk"
)

// TestLiveD3D11 plays an application that renders with Direct3D 11 on
// Windows (ADR-345). On the adapter of each Vulkan device it makes
// textures of the four formats D3DImporter takes, shared by NT handles,
// with a keyed mutex and without one (then waited for with an event query,
// as an application's Fence would), clears them to a color
// (ClearRenderTargetView), imports them, draws them into a target and reads
// the target back; then it writes a second frame into the same texture, a
// picture of four quadrants, one of them translucent (UpdateSubresource),
// and checks it the same way. The NT handle is closed right after the
// import, and a texture said to be of another adapter must be refused
// before Vulkan sees it.
//
// Every step is logged, so a failure says how far it went: run it with
// -test.v and keep the log. It needs Windows 10 or 11 (d3d11.dll and
// dxgi.dll), a Vulkan driver, TELA_LIVE=1 and the build tag telagpu:
//
//	go test -c -tags telagpu -o gpu.test.exe ./internal/gfx/gpu
//	set TELA_LIVE=1
//	gpu.test.exe -test.run TestLiveD3D11 -test.v
//
// (In PowerShell: $env:TELA_LIVE=1.) TELA_VK_VALIDATE=1 adds the Vulkan
// validation layer, when it is installed, and fails on what it reports.
func TestLiveD3D11(t *testing.T) {
	if os.Getenv("TELA_LIVE") != "1" {
		t.Skip("set TELA_LIVE=1 to run with Direct3D 11")
	}
	if err := d3d11DLL.Load(); err != nil {
		t.Skipf("no d3d11.dll: %v", err)
	}
	if err := dxgiDLL.Load(); err != nil {
		t.Skipf("no dxgi.dll: %v", err)
	}
	eachDevice(t, func(t *testing.T, dev Device) {
		d := dev.(*vkDevice)
		id := d.DeviceID()
		t.Logf("step 1, the Vulkan device: %q, vendor %#04x, device %#04x, Vulkan %d.%d; LUID %s (valid: %v)",
			id.Name, id.VendorID, id.DeviceID, d.info.APIVersion>>22, d.info.APIVersion>>12&0x3ff, luidString(id.LUID), id.HasLUID)
		t.Logf("step 2, the extensions: %s %v, %s %v; enabled: imports %v, keyed mutex %v",
			vk.KhrExternalMemoryWin32ExtensionName, d.info.HasExtension(vk.KhrExternalMemoryWin32ExtensionName),
			vk.KhrWin32KeyedMutexExtensionName, d.info.HasExtension(vk.KhrWin32KeyedMutexExtensionName),
			d.imports != nil, d.keyedMutex)
		imp, ok := dev.(D3DImporter)
		if !ok {
			t.Fatal("the Vulkan device is not a D3DImporter on Windows")
		}
		formats := imp.D3DFormats()
		for i, f := range dxgiFormats {
			t.Logf("step 3, what the driver imports of %s: Direct3D 11 textures %+v, Direct3D 12 resources %+v", f.name, d.d3d[i][0], d.d3d[i][1])
		}
		t.Logf("step 3, D3DFormats: %v", formats)
		if d.imports == nil {
			t.Skipf("%s has no %s: Tela draws no Direct3D texture with it", id.Name, vk.KhrExternalMemoryWin32ExtensionName)
		}
		if !id.HasLUID {
			t.Skipf("%s has no LUID: no Direct3D device can be matched with it", id.Name)
		}
		dx, err := newD3D11(id.LUID)
		if err != nil {
			t.Skipf("step 4, a Direct3D 11 device on the adapter of %s: %v", id.Name, err)
		}
		defer dx.close()
		t.Logf("step 4, a Direct3D 11 device on %q, feature level %#x", dx.adapter, dx.level)

		// A texture of another adapter is refused before Vulkan sees it.
		other := D3DDescriptor{Handle: 1, Width: 4, Height: 4, Format: DXGIFormatB8G8R8A8Unorm, Adapter: id.LUID}
		other.Adapter[0] ^= 0xff
		if _, err := imp.ImportD3D(other); !errors.Is(err, ErrImportUnsupported) || !strings.Contains(err.Error(), "adapter") {
			t.Errorf("step 5, a texture of another adapter: %v", err)
		} else {
			t.Logf("step 5, a texture of another adapter is refused: %v", err)
		}

		var r Renderer
		for _, f := range dxgiFormats {
			for _, keyed := range []bool{true, false} {
				sync := "keyed_mutex"
				if !keyed {
					sync = "event_query"
				}
				t.Run(f.name+"_"+sync, func(t *testing.T) {
					if keyed && !d.keyedMutex {
						t.Skipf("%s has no %s", id.Name, vk.KhrWin32KeyedMutexExtensionName)
					}
					if !slices.Contains(formats, f.code) {
						t.Skipf("%s imports no Direct3D 11 texture of %s", id.Name, f.name)
					}
					liveD3D11(t, d, &r, dx, f, keyed)
				})
			}
		}
		if n := len(d.imports); n != 0 {
			t.Errorf("%d imports left", n)
		}
	})
}

// liveD3D11 is TestLiveD3D11 for one format, with a keyed mutex or an event
// query. Without a keyed mutex, the import is said to be opaque.
func liveD3D11(t *testing.T, d *vkDevice, r *Renderer, dx *d3d11, f dxgiFormat, keyed bool) {
	const w, h = 96, 64
	tex, err := dx.newTexture(w, h, f.code, keyed)
	if err != nil {
		// Some drivers share fewer formats (ExtendedResourceSharing).
		t.Skipf("step 6, the shared texture: %v", err)
	}
	defer tex.release()
	t.Logf("step 6, a %dx%d texture of %s, shared with %s", w, h, f.name, map[bool]string{true: "SHARED_NTHANDLE | SHARED_KEYEDMUTEX", false: "SHARED_NTHANDLE | SHARED"}[keyed])

	// The first frame: a clear.
	clear := [4]float32{0.8, 0.4, 0.2, 1}
	if err := dx.frame(tex, func() { dx.clear(tex, clear) }); err != nil {
		t.Fatalf("step 7, drawing the first frame with Direct3D 11: %v", err)
	}
	t.Logf("step 7, the first frame drawn: ClearRenderTargetView(%v), then %s", clear, map[bool]string{true: "ReleaseSync(0)", false: "the event query signaled"}[keyed])
	handle, err := tex.share()
	if err != nil {
		t.Fatalf("step 8, IDXGIResource1::CreateSharedHandle: %v", err)
	}
	desc := D3DDescriptor{Handle: uintptr(handle), Width: w, Height: h, Format: f.code, Opaque: !keyed, KeyedMutex: keyed, Adapter: d.id.LUID}
	m, err := d.ImportD3D(desc)
	if cerr := windows.CloseHandle(handle); cerr != nil {
		t.Errorf("step 8, closing the NT handle: %v", cerr)
	}
	if err != nil {
		t.Fatalf("step 8, ImportD3D: %v", err)
	}
	defer m.Close()
	path := "sampled where it lies"
	if m.Copied() {
		path = "copied, once per frame, into a texture of the device's"
	}
	t.Logf("step 8, imported (%s), and the NT handle closed", path)
	if m.Size() != image.Pt(w, h) || m.Format() != (DmabufFormat{Fourcc: f.code}) || m.Opaque() != !keyed {
		t.Errorf("step 8, the import is %v %v, opaque %v", m.Size(), m.Format(), m.Opaque())
	}
	var px [4]byte
	for i, c := range clear {
		if i < 3 && f.srgb {
			c = srgbEncode(c)
		}
		px[i] = uint8(math.Round(float64(c) * 255))
	}
	first := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < len(first.Pix); i += 4 {
		copy(first.Pix[i:], px[:])
	}
	liveD3DCheck(t, d, r, m, first, "step 9, the first frame")

	// The second frame, into the same texture: Direct3D acquires it again
	// once Tela's reads released it.
	second := quadrants(w, h)
	if !keyed {
		for i := 3; i < len(second.Pix); i += 4 {
			second.Pix[i] = 255 // opaque: the alpha read is 1
		}
	}
	mem := liveD3DBytes(quadrants(w, h), f.bgra)
	if err := dx.frame(tex, func() { dx.update(tex, mem, 4*w) }); err != nil {
		t.Fatalf("step 10, drawing the second frame with Direct3D 11: %v", err)
	}
	t.Logf("step 10, the second frame drawn: UpdateSubresource of four quadrants")
	liveD3DCheck(t, d, r, m, second, "step 11, the second frame")

	m.Close()
	if m.Pixels() != nil {
		t.Error("step 12, a closed import has pixels")
	}
	t.Log("step 12, closed")
}

// liveD3DCheck reads an import back, and draws it into a target, and
// compares both with the picture, within a level of 255.
func liveD3DCheck(t *testing.T, d *vkDevice, r *Renderer, m *Imported, want *image.RGBA, what string) {
	t.Helper()
	size := want.Rect.Size()
	got := &image.RGBA{Pix: m.Pixels(), Stride: 4 * size.X, Rect: want.Rect}
	if got.Pix == nil {
		t.Errorf("%s: Imported.Pixels read nothing", what)
	} else if at, g, w, ok := firstDiff(got, want); !ok {
		t.Errorf("%s: Imported.Pixels at %v is %v, want %v", what, at, g, w)
	} else {
		t.Logf("%s: read back right", what)
	}
	target, err := d.NewTarget(size.X, size.Y)
	if err != nil {
		t.Fatalf("%s: NewTarget: %v", what, err)
	}
	defer target.Close()
	img := gfx.NewExternalImage(size.X, size.Y, false, m.Frame())
	dl := gfxtest.Build(func(b *gfx.Builder) {
		b.DrawImage(img, gfx.Rect{}, gfx.RectXYWH(0, 0, float32(size.X), float32(size.Y)), gfx.SampleNearest)
	})
	res, err := r.Render(target, dl, Options{Clear: &gfx.Transparent})
	if err != nil || len(res.Unsupported) > 0 {
		t.Fatalf("%s: drawing the import: %v, not drawn: %v", what, err, res.Unsupported)
	}
	drawn := readAll(t, target)
	if at, g, w, ok := firstDiff(drawn, want); !ok {
		t.Errorf("%s: the target at %v is %v, want %v", what, at, g, w)
	} else {
		t.Logf("%s: drawn right", what)
	}
}

// firstDiff returns the first pixel of two images of a size that differ by
// more than a level, and false; or true when none does.
func firstDiff(a, b *image.RGBA) (image.Point, [4]uint8, [4]uint8, bool) {
	r := b.Rect
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			i, j := a.PixOffset(x, y), b.PixOffset(x, y)
			for c := range 4 {
				if d := int(a.Pix[i+c]) - int(b.Pix[j+c]); d < -1 || d > 1 {
					return image.Pt(x, y), [4]uint8(a.Pix[i : i+4]), [4]uint8(b.Pix[j : j+4]), false
				}
			}
		}
	}
	return image.Point{}, [4]uint8{}, [4]uint8{}, true
}

// quadrants is a picture of four colors, premultiplied: red, green, blue
// and a translucent brown at the bottom right.
func quadrants(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	colors := [4][4]uint8{{230, 30, 40, 255}, {20, 200, 60, 255}, {30, 60, 220, 255}, {64, 32, 16, 128}}
	for y := range h {
		for x := range w {
			q := 0
			if x >= w/2 {
				q++
			}
			if y >= h/2 {
				q += 2
			}
			copy(img.Pix[img.PixOffset(x, y):], colors[q][:])
		}
	}
	return img
}

// liveD3DBytes returns the bytes of a picture in a texture's memory: B, G,
// R, A for the BGRA formats.
func liveD3DBytes(img *image.RGBA, bgra bool) []byte {
	out := slices.Clone(img.Pix)
	if bgra {
		for i := 0; i < len(out); i += 4 {
			out[i], out[i+2] = out[i+2], out[i]
		}
	}
	return out
}

// srgbEncode is the sRGB transfer function, as Direct3D writes a linear
// color into an _SRGB texture.
func srgbEncode(c float32) float32 {
	if c <= 0.0031308 {
		return 12.92 * c
	}
	return float32(1.055*math.Pow(float64(c), 1/2.4) - 0.055)
}

// ---------------------------------------------------------------------------
// Direct3D 11, through its COM interfaces, without cgo
// ---------------------------------------------------------------------------

var (
	d3d11DLL               = windows.NewLazySystemDLL("d3d11.dll")
	dxgiDLL                = windows.NewLazySystemDLL("dxgi.dll")
	procD3D11CreateDevice  = d3d11DLL.NewProc("D3D11CreateDevice")
	procCreateDXGIFactory1 = dxgiDLL.NewProc("CreateDXGIFactory1")
)

// The interfaces asked for.
var (
	iidIDXGIFactory1   = windows.GUID{Data1: 0x770aae78, Data2: 0xf26f, Data3: 0x4dba, Data4: [8]byte{0xa8, 0x29, 0x25, 0x3c, 0x83, 0xd1, 0xb3, 0x87}}
	iidIDXGIResource1  = windows.GUID{Data1: 0x30961379, Data2: 0x4609, Data3: 0x4a41, Data4: [8]byte{0x99, 0x8e, 0x54, 0xfe, 0x56, 0x7e, 0xe0, 0xc1}}
	iidIDXGIKeyedMutex = windows.GUID{Data1: 0x9d8e1289, Data2: 0xd7b3, Data3: 0x465f, Data4: [8]byte{0x81, 0x26, 0x25, 0x0e, 0x34, 0x9a, 0xf8, 0x5d}}
)

// The vtable indices of the methods called.
const (
	vtQueryInterface = 0
	vtRelease        = 2
	// IDXGIFactory
	vtEnumAdapters = 7
	// IDXGIAdapter
	vtGetDesc = 8
	// ID3D11Device
	vtCreateTexture2D        = 5
	vtCreateRenderTargetView = 9
	vtCreateQuery            = 24
	// ID3D11DeviceContext
	vtEnd                   = 28
	vtGetData               = 29
	vtUpdateSubresource     = 48
	vtClearRenderTargetView = 50
	vtFlush                 = 111
	// IDXGIResource1
	vtCreateSharedHandle = 13
	// IDXGIKeyedMutex
	vtAcquireSync = 8
	vtReleaseSync = 9
)

// comPtr is a COM interface pointer.
type comPtr uintptr

// call calls the method of vtable index i and returns its HRESULT. A
// pointer converted to uintptr in the call stays alive until it returns.
//
//go:uintptrescapes
func (o comPtr) call(i int, args ...uintptr) int32 {
	vtbl := *(*unsafe.Pointer)(comPointer(uintptr(o)))
	fn := *(*uintptr)(unsafe.Add(vtbl, uintptr(i)*unsafe.Sizeof(uintptr(0))))
	r, _, _ := syscall.SyscallN(fn, append([]uintptr{uintptr(o)}, args...)...)
	return int32(uint32(r))
}

// comPointer is the pointer an interface's value is, which COM allocated.
func comPointer(p uintptr) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&p)) }

func (o comPtr) release() {
	if o != 0 {
		o.call(vtRelease)
	}
}

func (o comPtr) query(iid *windows.GUID) (comPtr, int32) {
	var out comPtr
	hr := o.call(vtQueryInterface, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&out)))
	return out, hr
}

// hrError is the error of a failed HRESULT, or nil.
func hrError(what string, hr int32) error {
	if hr >= 0 {
		return nil
	}
	return fmt.Errorf("%s: HRESULT %#08x", what, uint32(hr))
}

// d3d11 is a Direct3D 11 device and its immediate context.
type d3d11 struct {
	dev, ctx comPtr
	adapter  string
	level    uint32
}

// newD3D11 makes a device on the DXGI adapter of a LUID.
func newD3D11(luid [8]byte) (*d3d11, error) {
	var factory comPtr
	r, _, _ := procCreateDXGIFactory1.Call(uintptr(unsafe.Pointer(&iidIDXGIFactory1)), uintptr(unsafe.Pointer(&factory)))
	if err := hrError("CreateDXGIFactory1", int32(uint32(r))); err != nil {
		return nil, err
	}
	defer factory.release()
	var seen []string
	for i := 0; ; i++ {
		var a comPtr
		hr := factory.call(vtEnumAdapters, uintptr(i), uintptr(unsafe.Pointer(&a)))
		if uint32(hr) == 0x887a0002 { // DXGI_ERROR_NOT_FOUND: no more
			break
		}
		if err := hrError("IDXGIFactory::EnumAdapters", hr); err != nil {
			return nil, err
		}
		var desc [38]uint64 // DXGI_ADAPTER_DESC, 304 bytes
		hr = a.call(vtGetDesc, uintptr(unsafe.Pointer(&desc[0])))
		if err := hrError("IDXGIAdapter::GetDesc", hr); err != nil {
			a.release()
			return nil, err
		}
		b := unsafe.Slice((*byte)(unsafe.Pointer(&desc[0])), 304)
		name := windows.UTF16ToString(unsafe.Slice((*uint16)(unsafe.Pointer(&desc[0])), 128))
		var al [8]byte
		copy(al[:], b[296:304]) // AdapterLuid: LowPart, HighPart
		seen = append(seen, fmt.Sprintf("%q %s", name, luidString(al)))
		if al != luid {
			a.release()
			continue
		}
		x := &d3d11{adapter: name}
		const (
			driverTypeUnknown = 0    // D3D_DRIVER_TYPE_UNKNOWN, with an adapter
			bgraSupport       = 0x20 // D3D11_CREATE_DEVICE_BGRA_SUPPORT
			sdkVersion        = 7    // D3D11_SDK_VERSION
		)
		r, _, _ := procD3D11CreateDevice.Call(uintptr(a), driverTypeUnknown, 0, bgraSupport, 0, 0, sdkVersion,
			uintptr(unsafe.Pointer(&x.dev)), uintptr(unsafe.Pointer(&x.level)), uintptr(unsafe.Pointer(&x.ctx)))
		a.release()
		if err := hrError("D3D11CreateDevice", int32(uint32(r))); err != nil {
			return nil, err
		}
		return x, nil
	}
	return nil, fmt.Errorf("no DXGI adapter has the LUID %s (the adapters: %s)", luidString(luid), strings.Join(seen, ", "))
}

func (x *d3d11) close() {
	x.ctx.release()
	x.dev.release()
}

// d3dTexture is a shared texture, its render target view, and its keyed
// mutex or the event query that tells when a frame is drawn.
type d3dTexture struct {
	tex, rtv, mutex, query comPtr
}

// newTexture makes a texture shared by an NT handle, with a keyed mutex or
// without.
func (x *d3d11) newTexture(w, h int, format uint32, keyed bool) (*d3dTexture, error) {
	const (
		usageDefault   = 0     // D3D11_USAGE_DEFAULT
		bindRenderable = 0x20  // D3D11_BIND_RENDER_TARGET
		bindSampled    = 0x8   // D3D11_BIND_SHADER_RESOURCE
		miscShared     = 0x2   // D3D11_RESOURCE_MISC_SHARED
		miscKeyedMutex = 0x100 // D3D11_RESOURCE_MISC_SHARED_KEYEDMUTEX
		miscSharedNT   = 0x800 // D3D11_RESOURCE_MISC_SHARED_NTHANDLE
		queryEvent     = 0     // D3D11_QUERY_EVENT
	)
	misc := uint32(miscSharedNT | miscShared)
	if keyed {
		misc = miscSharedNT | miscKeyedMutex
	}
	// D3D11_TEXTURE2D_DESC: Width, Height, MipLevels, ArraySize, Format,
	// SampleDesc.Count, SampleDesc.Quality, Usage, BindFlags,
	// CPUAccessFlags, MiscFlags.
	desc := [11]uint32{uint32(w), uint32(h), 1, 1, format, 1, 0, usageDefault, bindRenderable | bindSampled, 0, misc}
	t := &d3dTexture{}
	if err := hrError("ID3D11Device::CreateTexture2D", x.dev.call(vtCreateTexture2D, uintptr(unsafe.Pointer(&desc[0])), 0, uintptr(unsafe.Pointer(&t.tex)))); err != nil {
		return nil, err
	}
	if err := hrError("ID3D11Device::CreateRenderTargetView", x.dev.call(vtCreateRenderTargetView, uintptr(t.tex), 0, uintptr(unsafe.Pointer(&t.rtv)))); err != nil {
		t.release()
		return nil, err
	}
	if keyed {
		var hr int32
		if t.mutex, hr = t.tex.query(&iidIDXGIKeyedMutex); hr < 0 {
			t.release()
			return nil, hrError("QueryInterface(IDXGIKeyedMutex)", hr)
		}
		return t, nil
	}
	q := [2]uint32{queryEvent, 0} // D3D11_QUERY_DESC
	if err := hrError("ID3D11Device::CreateQuery", x.dev.call(vtCreateQuery, uintptr(unsafe.Pointer(&q[0])), uintptr(unsafe.Pointer(&t.query)))); err != nil {
		t.release()
		return nil, err
	}
	return t, nil
}

func (t *d3dTexture) release() {
	for _, o := range []*comPtr{&t.query, &t.mutex, &t.rtv, &t.tex} {
		o.release()
		*o = 0
	}
}

// share returns a new NT handle of the texture, to read and write it.
func (t *d3dTexture) share() (windows.Handle, error) {
	res, hr := t.tex.query(&iidIDXGIResource1)
	if err := hrError("QueryInterface(IDXGIResource1)", hr); err != nil {
		return 0, err
	}
	defer res.release()
	const access = 0x80000000 | 0x1 // DXGI_SHARED_RESOURCE_READ | DXGI_SHARED_RESOURCE_WRITE
	var h windows.Handle
	if err := hrError("IDXGIResource1::CreateSharedHandle", res.call(vtCreateSharedHandle, 0, access, 0, uintptr(unsafe.Pointer(&h)))); err != nil {
		return 0, err
	}
	return h, nil
}

// frame draws a frame into the texture: with its keyed mutex acquired with
// the key 0 and released with it; or, without one, waiting for the event
// query that follows it.
func (x *d3d11) frame(t *d3dTexture, draw func()) error {
	if t.mutex != 0 {
		const waitTimeout = 0x102 // WAIT_TIMEOUT
		switch hr := t.mutex.call(vtAcquireSync, 0, 5000); {
		case hr == waitTimeout:
			return errors.New("IDXGIKeyedMutex::AcquireSync(0): not released within 5 s (by Tela's reads)")
		case hr != 0:
			return fmt.Errorf("IDXGIKeyedMutex::AcquireSync(0): HRESULT %#08x", uint32(hr))
		}
	}
	draw()
	if t.mutex != 0 {
		x.ctx.call(vtFlush)
		return hrError("IDXGIKeyedMutex::ReleaseSync(0)", t.mutex.call(vtReleaseSync, 0))
	}
	x.ctx.call(vtEnd, uintptr(t.query))
	x.ctx.call(vtFlush)
	for start := time.Now(); time.Since(start) < 5*time.Second; time.Sleep(time.Millisecond) {
		var done int32 // BOOL
		switch hr := x.ctx.call(vtGetData, uintptr(t.query), uintptr(unsafe.Pointer(&done)), 4, 0); {
		case hr == 0:
			return nil
		case hr != 1: // S_FALSE: not yet
			return fmt.Errorf("ID3D11DeviceContext::GetData: HRESULT %#08x", uint32(hr))
		}
	}
	return errors.New("the event query did not signal within 5 s")
}

// clear clears the texture to a color (linear, written as sRGB into an
// _SRGB texture).
func (x *d3d11) clear(t *d3dTexture, c [4]float32) {
	x.ctx.call(vtClearRenderTargetView, uintptr(t.rtv), uintptr(unsafe.Pointer(&c[0])))
}

// update writes the bytes of a picture into the texture.
func (x *d3d11) update(t *d3dTexture, pix []byte, stride int) {
	x.ctx.call(vtUpdateSubresource, uintptr(t.tex), 0, 0, uintptr(unsafe.Pointer(&pix[0])), uintptr(stride), 0)
}
