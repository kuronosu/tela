package gpu

import (
	"errors"
	"image"
	"strings"
	"testing"
)

// The checks of a Direct3D texture that need no device (import.go): they run
// on every system, and the Vulkan device on Windows makes them first.

var testLUID = [8]byte{0x78, 0x56, 0x34, 0x12, 0x02, 0, 0, 0}

func TestD3DCheck(t *testing.T) {
	right := D3DDescriptor{Handle: 0x1c4, Width: 640, Height: 480, Format: DXGIFormatB8G8R8A8Unorm, KeyedMutex: true, Adapter: testLUID}
	for _, tc := range []struct {
		name        string
		edit        func(d *D3DDescriptor)
		luid        [8]byte
		noLUID      bool
		want        string // "" for none
		unsupported bool
	}{
		{name: "right", edit: func(*D3DDescriptor) {}},
		{name: "D3D12 sRGB", edit: func(d *D3DDescriptor) {
			d.D3D12, d.KeyedMutex, d.Format = true, false, DXGIFormatR8G8B8A8UnormSRGB
		}},
		{name: "the largest", edit: func(d *D3DDescriptor) { d.Width, d.Height = 4096, 4096 }},
		{name: "NULL", edit: func(d *D3DDescriptor) { d.Handle = 0 }, want: "the handle is 0"},
		{name: "empty", edit: func(d *D3DDescriptor) { d.Width = 0 }, want: "the size 0x480"},
		{name: "D3D12 keyed", edit: func(d *D3DDescriptor) { d.D3D12 = true }, want: "Direct3D 12 resource has no keyed mutex"},
		{name: "R10G10B10A2", edit: func(d *D3DDescriptor) { d.Format = 24 }, want: "the DXGI format 24", unsupported: true},
		{name: "too wide", edit: func(d *D3DDescriptor) { d.Width = 4097 }, want: "between 1 and 4096", unsupported: true},
		{name: "no LUID", edit: func(*D3DDescriptor) {}, noLUID: true, want: "the device has no LUID", unsupported: true},
		{name: "another adapter", edit: func(d *D3DDescriptor) { d.Adapter[0]++ }, want: "on the adapter 00000002:12345679 and the device on 00000002:12345678", unsupported: true},
		{name: "high part", edit: func(d *D3DDescriptor) { d.Adapter[4] = 3 }, want: "00000003:12345678", unsupported: true},
	} {
		d := right
		tc.edit(&d)
		f, err := d.check(testLUID, !tc.noLUID, 4096)
		switch {
		case tc.want == "" && err != nil:
			t.Errorf("%s: %v", tc.name, err)
		case tc.want == "" && f.code != d.Format:
			t.Errorf("%s: the format of %d is %+v", tc.name, d.Format, f)
		case tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)):
			t.Errorf("%s: %v, want %q", tc.name, err, tc.want)
		case err != nil && errors.Is(err, ErrImportUnsupported) != tc.unsupported:
			t.Errorf("%s: %v: unsupported %v, want %v", tc.name, err, errors.Is(err, ErrImportUnsupported), tc.unsupported)
		}
	}
}

func TestDXGIFormats(t *testing.T) {
	for _, tc := range []struct {
		code       uint32
		name       string
		bgra, srgb bool
	}{
		{87, "B8G8R8A8_UNORM", true, false},
		{28, "R8G8B8A8_UNORM", false, false},
		{91, "B8G8R8A8_UNORM_SRGB", true, true},
		{29, "R8G8B8A8_UNORM_SRGB", false, true},
	} {
		f, ok := dxgiFormatOf(tc.code)
		if !ok || f.name != tc.name || f.bgra != tc.bgra || f.srgb != tc.srgb || dxgiFormats[f.index] != f {
			t.Errorf("%d: %+v, %v", tc.code, f, ok)
		}
	}
	for _, code := range []uint32{0, 2, 24, 88, 103} {
		if f, ok := dxgiFormatOf(code); ok {
			t.Errorf("%d is imported: %+v", code, f)
		}
	}
	// The UNORM ones are preferred: they are sampled without a copy.
	if dxgiFormats[0].srgb || dxgiFormats[1].srgb {
		t.Errorf("the first formats are %+v", dxgiFormats[:2])
	}
}

func TestD3DDescribe(t *testing.T) {
	for _, tc := range []struct {
		d    D3DDescriptor
		want string
	}{
		{D3DDescriptor{Width: 2, Height: 3, Format: 87}, "a 2x3 Direct3D 11 texture of B8G8R8A8_UNORM"},
		{D3DDescriptor{D3D12: true, Width: 1, Height: 1, Format: 29}, "a 1x1 Direct3D 12 resource of R8G8B8A8_UNORM_SRGB"},
		{D3DDescriptor{Width: 1, Height: 1, Format: 103}, "a 1x1 Direct3D 11 texture of DXGI format 103"},
	} {
		if got := tc.d.describe(); got != tc.want {
			t.Errorf("%q, want %q", got, tc.want)
		}
	}
}

// An Imported of a Direct3D texture says its DXGI format, and whether it is
// opaque as the descriptor says.
func TestImportedD3D(t *testing.T) {
	mem := &fakeMemory{pix: make([]byte, 4*2*2)}
	m := importedOf(nullDevice{}, image.Pt(2, 2), DmabufFormat{Fourcc: DXGIFormatR8G8B8A8UnormSRGB}, true, 7, true, mem)
	if m.Format() != (DmabufFormat{Fourcc: 29}) || !m.Opaque() || !m.copied || m.stream != 7 || m.Size() != image.Pt(2, 2) {
		t.Errorf("%+v", m)
	}
	// A dmabuf's opacity is its format's.
	x := newImported(nullDevice{}, &DmabufDescriptor{Width: 1, Height: 1, Fourcc: FourccXRGB8888}, false, mem)
	a := newImported(nullDevice{}, &DmabufDescriptor{Width: 1, Height: 1, Fourcc: FourccARGB8888}, false, mem)
	if !x.Opaque() || a.Opaque() {
		t.Errorf("XR24 opaque %v, AR24 opaque %v", x.Opaque(), a.Opaque())
	}
}
