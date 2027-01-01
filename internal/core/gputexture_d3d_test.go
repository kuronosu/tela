//go:build js || (!telacpu && (amd64 || arm64) && (linux || windows || ios))

package core

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/kuronosu/tela/internal/gfx/gpu"
)

// fakeD3D is a gpu.D3DImporter of no device: what Windows' Vulkan device is
// to the Host (gputexture.go). It returns err, and records what it is given.
type fakeD3D struct {
	formats []uint32
	err     error
	lost    bool
	given   []gpu.D3DDescriptor
}

func (f *fakeD3D) DeviceID() gpu.DeviceID {
	return gpu.DeviceID{Name: "fake D3D", VendorID: 0x8086, LUID: d3dLUID, HasLUID: true}
}
func (f *fakeD3D) Lost() bool { return f.lost }
func (f *fakeD3D) ImportFormats() (own, foreign []gpu.DmabufFormat) {
	return nil, nil
}
func (f *fakeD3D) Import(gpu.DmabufDescriptor) (*gpu.Imported, error) {
	return nil, errors.New("not a dmabuf device")
}
func (f *fakeD3D) D3DFormats() []uint32 { return f.formats }
func (f *fakeD3D) ImportD3D(desc gpu.D3DDescriptor) (*gpu.Imported, error) {
	f.given = append(f.given, desc)
	return nil, f.err
}

// The Host hands a Direct3D texture to the device as it is, says what the
// device imports, and tells what it does not take from what fails.
func TestTextureGPUD3D(t *testing.T) {
	dev := &fakeD3D{formats: []uint32{87, 28, 91}}
	x := &gpuTextures{id: dev, imp: dev, d3d: dev}
	d := x.textureDevice()
	if !d.GPU || d.LUID != d3dLUID || d.Name != "fake D3D" {
		t.Errorf("Device() = %+v", d)
	}
	if want := []TextureFormat{{Fourcc: 87}, {Fourcc: 28}, {Fourcc: 91}}; !slices.Equal(d.Formats[:min(3, len(d.Formats))], want) {
		t.Errorf("Formats = %v, want %v first", d.Formats, want)
	}

	tex := D3DTexture{Handle: 0x2a0, Width: 64, Height: 32, Format: 91, Opaque: true, KeyedMutex: true, Key: 1, Adapter: d3dLUID}
	c, err := x.importTexture(tex, 9)
	if err != nil {
		t.Fatal(err)
	}
	want := gpu.D3DDescriptor{Handle: 0x2a0, Width: 64, Height: 32, Format: 91, Opaque: true, KeyedMutex: true, Key: 1, Adapter: d3dLUID, Stream: 9}
	if len(dev.given) != 1 || dev.given[0] != want {
		t.Errorf("the device was given %+v, want %+v", dev.given, want)
	}
	g, ok := c.(*gpuTexture)
	if !ok || !g.d3d || g.kept {
		t.Fatalf("content %#v", c)
	}
	// Only the device reads it.
	if err := g.readable(); !errors.Is(err, ErrTextureUnsupported) || !strings.Contains(err.Error(), "Direct3D texture is gone") {
		t.Errorf("readable: %v", err)
	}

	// What the device does not take is unsupported; another failure is not.
	dev.err = fmt.Errorf("gpu: %w: the texture is on the adapter 1 and the device on 2", gpu.ErrImportUnsupported)
	if _, err := x.importTexture(tex, 9); !errors.Is(err, ErrTextureUnsupported) || !strings.Contains(err.Error(), "tela: Texture.Import: a 64x32 Direct3D 11 texture, DXGI_FORMAT_B8G8R8A8_UNORM_SRGB, with a keyed mutex: gpu:") {
		t.Errorf("unsupported: %v", err)
	}
	dev.err = errors.New("vk: importing a 64x32 Direct3D texture: importing the memory: vulkan: VK_ERROR_INVALID_EXTERNAL_HANDLE")
	if _, err := x.importTexture(tex, 9); err == nil || errors.Is(err, ErrTextureUnsupported) || !strings.Contains(err.Error(), "INVALID_EXTERNAL_HANDLE") {
		t.Errorf("a wrong handle: %v", err)
	}

	// A dmabuf is not given to it where dmabufs do not exist, nor anything
	// once it is lost.
	if c, err := x.importTexture(Dmabuf{Width: 1, Height: 1}, 0); !dmabufs && (c != nil || err != nil) {
		t.Errorf("a dmabuf off Linux: %v, %v", c, err)
	}
	dev.lost = true
	n := len(dev.given)
	if c, err := x.importTexture(tex, 9); c != nil || err != nil || len(dev.given) != n {
		t.Errorf("lost: %v, %v", c, err)
	}
	if d := x.textureDevice(); d.GPU {
		t.Errorf("Device() of a lost device: %+v", d)
	}

	// A device that imports no Direct3D texture has none in its formats.
	none := &fakeD3D{}
	if d := (&gpuTextures{id: none, imp: none, d3d: none}).textureDevice(); d.GPU || slices.Contains(d.Formats, TextureFormat{Fourcc: 87}) {
		t.Errorf("Device() of a device without the extension: %+v", d)
	}
	// Nor does one that is not a D3DImporter take them.
	if c, err := (&gpuTextures{id: none, imp: none}).importTexture(tex, 0); c != nil || err != nil {
		t.Errorf("no D3DImporter: %v, %v", c, err)
	}
}
