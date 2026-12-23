package core

import (
	"errors"
	"fmt"
	"image/color"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
)

// d3dLUID is the adapter of the fake device of these tests.
var d3dLUID = [8]byte{0x34, 0x12, 0, 0, 1, 0, 0, 0}

// d3dTex is a right descriptor of a 8x4 Direct3D 11 texture.
func d3dTex(handle uintptr) D3DTexture {
	return D3DTexture{Handle: handle, Width: 8, Height: 4, Format: dxgiB8G8R8A8Unorm, KeyedMutex: true, Adapter: d3dLUID}
}

func TestTextureD3DCheck(t *testing.T) {
	for _, tc := range []struct {
		name, want  string
		d           D3DTexture
		unsupported bool
	}{
		{"right", "", d3dTex(1), false},
		{"D3D12", "", D3DTexture{Handle: 1, D3D12: true, Width: 1, Height: 1, Format: dxgiR8G8B8A8UnormSRGB, Adapter: d3dLUID}, false},
		{"opaque, a key", "", D3DTexture{Handle: 1, Width: 16384, Height: 1, Format: dxgiR8G8B8A8Unorm, Opaque: true, KeyedMutex: true, Key: 3, Adapter: d3dLUID}, false},
		{"NULL", "Handle is 0 (NULL)", D3DTexture{Width: 8, Height: 4, Format: dxgiB8G8R8A8Unorm, Adapter: d3dLUID}, false},
		{"empty", "width and height must be 1 to 16384", D3DTexture{Handle: 1, Format: dxgiB8G8R8A8Unorm, Adapter: d3dLUID}, false},
		{"huge", "width and height", D3DTexture{Handle: 1, Width: 16385, Height: 1, Format: dxgiB8G8R8A8Unorm, Adapter: d3dLUID}, false},
		{"negative", "width and height", D3DTexture{Handle: 1, Width: 4, Height: -1, Format: dxgiB8G8R8A8Unorm, Adapter: d3dLUID}, false},
		{"D3D12 mutex", "Direct3D 12 resource has no keyed mutex", D3DTexture{Handle: 1, D3D12: true, Width: 1, Height: 1, Format: dxgiB8G8R8A8Unorm, KeyedMutex: true, Adapter: d3dLUID}, false},
		{"key alone", "Key 2 is the key of a keyed mutex", D3DTexture{Handle: 1, Width: 1, Height: 1, Format: dxgiB8G8R8A8Unorm, Key: 2, Adapter: d3dLUID}, false},
		{"no adapter", "give Adapter, the LUID", D3DTexture{Handle: 1, Width: 1, Height: 1, Format: dxgiB8G8R8A8Unorm}, false},
		{"NV12", "DXGI_FORMAT 103", D3DTexture{Handle: 1, Width: 2, Height: 2, Format: 103, Adapter: d3dLUID}, true},
		{"R10G10B10A2", "B8G8R8A8_UNORM, R8G8B8A8_UNORM and their _SRGB twins", D3DTexture{Handle: 1, Width: 2, Height: 2, Format: 24, Adapter: d3dLUID}, true},
	} {
		err := tc.d.check()
		switch {
		case tc.want == "" && err != nil:
			t.Errorf("%s: %v", tc.name, err)
		case tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want) || errors.Is(err, ErrTextureUnsupported) != tc.unsupported):
			t.Errorf("%s: %v, want %q (unsupported %v)", tc.name, err, tc.want, tc.unsupported)
		}
	}
}

func TestTextureD3DDescribe(t *testing.T) {
	for d, want := range map[D3DTexture]string{
		d3dTex(1): "a 8x4 Direct3D 11 texture, DXGI_FORMAT_B8G8R8A8_UNORM, with a keyed mutex",
		{D3D12: true, Width: 1, Height: 2, Format: dxgiR8G8B8A8UnormSRGB}: "a 1x2 Direct3D 12 resource, DXGI_FORMAT_R8G8B8A8_UNORM_SRGB",
		{Width: 3, Height: 3, Format: dxgiB8G8R8A8UnormSRGB}:              "a 3x3 Direct3D 11 texture, DXGI_FORMAT_B8G8R8A8_UNORM_SRGB",
		{Width: 3, Height: 3, Format: dxgiR8G8B8A8Unorm}:                  "a 3x3 Direct3D 11 texture, DXGI_FORMAT_R8G8B8A8_UNORM",
		{Width: 3, Height: 3, Format: 2}:                                  "a 3x3 Direct3D 11 texture, DXGI_FORMAT 2",
	} {
		if got := d.describe(); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}

// Without a GPU that imports it, a Direct3D texture is refused with an error
// that says what to do; elsewhere than on Windows too.
func TestTextureD3DWithoutGPU(t *testing.T) {
	var a texApp
	x := newWinHarness(t, Options{Root: a.root()})
	_, err := a.tex.Import(d3dTex(1))
	if !errors.Is(err, ErrTextureUnsupported) || !strings.Contains(err.Error(), "SubmitImage") {
		t.Errorf("Import: %v", err)
	}
	if runtime.GOOS != "windows" && !strings.Contains(err.Error(), "exist on Windows, and this is "+runtime.GOOS) {
		t.Errorf("Import on %s: %v", runtime.GOOS, err)
	}
	for goos, want := range map[string]string{"windows": "-tags telagpu", "linux": "exist on Windows, and this is linux", "darwin": "this is darwin"} {
		if err := noD3D(d3dTex(1), goos); !errors.Is(err, ErrTextureUnsupported) || !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), "SubmitImage") {
			t.Errorf("%s: %v", goos, err)
		}
	}
	// A wrong descriptor says so before the missing GPU.
	if _, err := a.tex.Import(D3DTexture{Handle: 1, Width: 1, Height: 1, Format: dxgiB8G8R8A8Unorm}); err == nil || !strings.Contains(err.Error(), "Adapter") {
		t.Errorf("no adapter: %v", err)
	}
	if _, err := a.tex.Import((*D3DTexture)(nil)); err == nil || !strings.Contains(err.Error(), "nil *D3DTexture") {
		t.Errorf("nil pointer: %v", err)
	}
	if d := a.tex.Device(); runtime.GOOS == "windows" && (d.GPU || len(d.Formats) != 0) {
		t.Errorf("Device without a GPU on Windows: %+v", d)
	}
	x.drain()
	a.closed.Set(true)
	x.drain()
	if _, err := a.tex.Import(d3dTex(1)); !errors.Is(err, ErrTextureClosed) {
		t.Errorf("after the unmount: %v", err)
	}
}

// d3dDevice is a fake GPU that imports Direct3D textures of one adapter, as
// the Vulkan device does (gputexture.go): what it is given, and the memory
// it made.
type d3dDevice struct {
	mu       sync.Mutex
	given    []D3DTexture
	imported []*fakeTexture
}

func (f *d3dDevice) textureDevice() TextureDevice {
	return TextureDevice{GPU: true, Name: "fake D3D", LUID: d3dLUID, Formats: []TextureFormat{{Fourcc: dxgiB8G8R8A8Unorm}, {Fourcc: dxgiR8G8B8A8Unorm}}}
}

func (f *d3dDevice) importTexture(m TextureMemory, _ uint64) (textureContent, error) {
	d, ok := m.(D3DTexture)
	if !ok {
		return nil, nil
	}
	if d.Adapter != d3dLUID {
		return nil, fmt.Errorf("tela: Texture.Import: %s: of another adapter: %w", d.describe(), ErrTextureUnsupported)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.given = append(f.given, d)
	c := &fakeTexture{pix: solid(d.Width, d.Height, texRed).Pix}
	f.imported = append(f.imported, c)
	return c, nil
}

// A Direct3D texture imported by the GPU follows ADR-315's rules: its frames
// wait for their fences off the UI thread, the latest finished one is shown,
// each Release runs once, and the import is freed once, when the buffer is
// closed and no frame of it is held.
func TestTextureD3DImported(t *testing.T) {
	var a texApp
	var rel texReleases
	x := newWinHarness(t, Options{Root: a.root()})
	watchFrames(x)
	dev := &d3dDevice{}
	x.h.setTextureImporter(dev)
	tex := a.tex
	if d := tex.Device(); !d.GPU || d.LUID != d3dLUID || !slices.Contains(d.Formats, TextureFormat{Fourcc: dxgiB8G8R8A8Unorm}) {
		t.Errorf("Device() = %+v", d)
	}
	// Of another adapter: refused, and nothing is held.
	other := d3dTex(5)
	other.Adapter[0]++
	if _, err := tex.Import(other); !errors.Is(err, ErrTextureUnsupported) || !strings.Contains(err.Error(), "another adapter") {
		t.Errorf("another adapter: %v", err)
	}
	var bufs []*TextureBuffer
	for i := range 3 {
		b, err := tex.Import(d3dTex(uintptr(10 + i)))
		if err != nil {
			t.Fatal(err)
		}
		bufs = append(bufs, b)
	}
	if len(dev.given) != 3 || dev.given[1] != d3dTex(11) {
		t.Fatalf("the device was given %+v", dev.given)
	}
	presents := x.h.Presents()
	// A frame with a fence is not shown before it signals.
	dev.imported[0].fill(texGreen)
	f0 := newChanFence()
	if err := tex.Submit(bufs[0], TextureFrame{Fence: f0, Release: rel.fn("0")}); err != nil {
		t.Fatal(err)
	}
	x.drain()
	if x.h.Presents() != presents {
		t.Error("a frame whose fence did not signal was shown")
	}
	if reads, _ := dev.imported[0].state(); reads != 0 {
		t.Errorf("the memory was read %d times before its fence signaled", reads)
	}
	f0.ch <- nil
	waitFrame(t, tex, "frame 0 to be ready", func() bool { return TextureStateOf(tex).Ready })
	x.drain()
	if c := x.pixel(60, 80); c != texGreen {
		t.Errorf("shows %v, want frame 0", c)
	}
	// Two more: the first is dropped by the second, which finished; the one
	// shown is released once the second replaces it.
	dev.imported[1].fill(texBlue)
	dev.imported[2].fill(color.RGBA{255, 255, 0, 255})
	f1 := newChanFence()
	if err := tex.Submit(bufs[1], TextureFrame{Fence: f1, Release: rel.fn("1")}); err != nil {
		t.Fatal(err)
	}
	if err := tex.Submit(bufs[2], TextureFrame{Release: rel.fn("2")}); err != nil {
		t.Fatal(err)
	}
	if got := rel.got(t, tex); got != "1" {
		t.Errorf("released %q, want 1: the frame after it finished first", got)
	}
	x.drain()
	if c := x.pixel(60, 80); c != (color.RGBA{255, 255, 0, 255}) {
		t.Errorf("shows %v, want frame 2", c)
	}
	if got := rel.got(t, tex); got != "0" {
		t.Errorf("released %q, want 0", got)
	}
	// The buffer on screen, closed, is freed with its frame's release.
	if err := bufs[2].Close(); err != nil {
		t.Fatal(err)
	}
	x.drain()
	if _, closed := dev.imported[2].state(); closed != 0 {
		t.Fatal("the memory of the frame on screen was freed")
	}
	if err := tex.Submit(bufs[0], TextureFrame{Release: rel.fn("0 again")}); err != nil {
		t.Fatal(err)
	}
	x.drain()
	if got := rel.got(t, tex); got != "2" {
		t.Errorf("released %q, want 2", got)
	}
	if _, closed := dev.imported[2].state(); closed != 1 {
		t.Errorf("freed %d times, want once", closed)
	}
	// The unmount releases the frame shown and frees every buffer once.
	a.closed.Set(true)
	x.drain()
	if got := rel.got(t, tex); got != "0 again" {
		t.Errorf("released %q by the unmount", got)
	}
	for i, c := range dev.imported {
		waitFor(t, fmt.Sprintf("buffer %d to be freed", i), func() bool { _, closed := c.state(); return closed == 1 })
	}
	if st := tex.Stats(); st.Submitted != 4 || st.Shown != 3 || st.Dropped != 1 {
		t.Errorf("stats %+v", st)
	}
}

// A Direct3D texture whose device is lost shows nothing more: Submit says so,
// and its Release still runs once.
func TestTextureD3DDeviceGone(t *testing.T) {
	var a texApp
	var rel texReleases
	x := newWinHarness(t, Options{Root: a.root()})
	x.h.setTextureImporter(&d3dGone{})
	buf, err := a.tex.Import(d3dTex(1))
	if err != nil {
		t.Fatal(err)
	}
	if err := a.tex.Submit(buf, TextureFrame{Release: rel.fn("0")}); !errors.Is(err, ErrTextureUnsupported) || !strings.Contains(err.Error(), "Texture.Device again") {
		t.Errorf("Submit after the loss: %v", err)
	}
	if got := rel.got(t, a.tex); got != "0" {
		t.Errorf("released %q, want 0", got)
	}
	x.drain()
}

// d3dGone imports memory whose device is gone at once.
type d3dGone struct{}

func (d3dGone) textureDevice() TextureDevice { return TextureDevice{} }

func (d3dGone) importTexture(TextureMemory, uint64) (textureContent, error) {
	return goneTexture{}, nil
}

// goneTexture is the memory of a lost device, which nothing else reads: as
// gputexture.go's for a Direct3D texture.
type goneTexture struct{}

func (goneTexture) Pixels() []byte    { return nil }
func (goneTexture) closeTexture()     {}
func (goneTexture) deviceGone() bool  { return true }
func (goneTexture) read([]byte) error { return errors.New("not readable") }
func (goneTexture) readable() error   { return errD3DGone }

var errD3DGone = fmt.Errorf("the GPU that imported the Direct3D texture is gone, and nothing else reads it: ask Texture.Device again: %w", ErrTextureUnsupported)
