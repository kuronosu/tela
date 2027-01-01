//go:build !telacpu && windows && (amd64 || arm64)

package gpu

import (
	"errors"
	"fmt"
	"image"

	"github.com/kuronosu/tela/internal/vk"
)

// The Direct3D textures the Vulkan device imports on Windows (import.go,
// ADR-345); what they share with Linux's dmabufs is in vulkan_import.go.

// win32ImportSupported: the device enables VK_KHR_external_memory_win32
// when it has it.
const win32ImportSupported = true

// importCache is what a device asked its driver of the imports, once: for
// each format of dxgiFormats, whether it imports Direct3D 11 textures and
// Direct3D 12 resources of it, and up to what size; and the formats of
// D3DFormats.
type importCache struct {
	d3dAsk     bool
	d3d        [len(dxgiFormats)][len(d3dHandles)]d3dSupport
	d3dFormats []uint32
}

// d3dSupport is what a driver says of the textures of a format and a
// handle type.
type d3dSupport struct {
	ok  bool
	max vk.Extent3D
}

// d3dHandles are the handle types of D3DDescriptor: a Direct3D 11 texture,
// and a Direct3D 12 resource.
var d3dHandles = [...]vk.ExternalMemoryHandleTypeFlags{vk.ExternalMemoryHandleTypeD3D11Texture, vk.ExternalMemoryHandleTypeD3D12Resource}

// forget drops what the driver said, when the device closes.
func (c *importCache) forget() { *c = importCache{} }

var _ D3DImporter = (*vkDevice)(nil)

// d3dVkFormat returns the Vulkan format of the image of a Direct3D
// texture, how the image is used, and the format of the texture it is
// drawn from: itself, or the one an _SRGB one is copied into.
func d3dVkFormat(f dxgiFormat) (format vk.Format, usage vk.ImageUsageFlags, texture vk.Format) {
	texture = targetFormat
	if f.bgra {
		texture = bgraFormat
	}
	if !f.srgb {
		return texture, importUsage, texture
	}
	format = vk.FormatR8G8B8A8Srgb
	if f.bgra {
		format = vk.FormatB8G8R8A8Srgb
	}
	return format, vk.ImageUsageTransferSrc, texture
}

// askD3D asks the driver, once, for the Direct3D textures it imports.
func (d *vkDevice) askD3D() {
	if d.d3dAsk {
		return
	}
	d.d3dAsk = true
	if d.imports == nil {
		return
	}
	pd := d.info.Device
	const copyInto = vk.FormatFeatureSampledImage | vk.FormatFeatureTransferDst
	for i, f := range dxgiFormats {
		format, usage, texture := d3dVkFormat(f)
		if f.srgb && d.inst.GetPhysicalDeviceFormatProperties(pd, texture).OptimalTilingFeatures&copyInto != copyInto {
			continue
		}
		for h, handle := range d3dHandles {
			ext, props, err := d.inst.ExternalImageFormat(pd, format, usage, handle)
			if err != nil || ext.ExternalMemoryFeatures&vk.ExternalMemoryFeatureImportable == 0 {
				continue
			}
			d.d3d[i][h] = d3dSupport{ok: true, max: props.MaxExtent}
		}
		if d.d3d[i][0].ok || d.d3d[i][1].ok {
			d.d3dFormats = append(d.d3dFormats, f.code)
		}
	}
}

// ImportFormats returns none: dmabufs are Linux's.
func (d *vkDevice) ImportFormats() (own, foreign []DmabufFormat) { return nil, nil }

// Import returns an error: dmabufs are Linux's.
func (d *vkDevice) Import(DmabufDescriptor) (*Imported, error) {
	return nil, fmt.Errorf("gpu: a dmabuf cannot be imported: %w", unsupported(errors.New("dmabufs exist on Linux")))
}

func (d *vkDevice) D3DFormats() []uint32 {
	d.resMu.Lock()
	defer d.resMu.Unlock()
	if d.usable() != nil {
		return nil
	}
	d.askD3D()
	return d.d3dFormats
}

func (d *vkDevice) ImportD3D(desc D3DDescriptor) (*Imported, error) {
	d.resMu.Lock()
	defer d.resMu.Unlock()
	if err := d.usable(); err != nil {
		return nil, err
	}
	d.askD3D()
	fail := func(err error) (*Imported, error) {
		return nil, fmt.Errorf("gpu: %s cannot be imported: %w", desc.describe(), err)
	}
	f, err := desc.check(d.id.LUID, d.id.HasLUID, d.maxSize)
	if err != nil {
		return fail(err)
	}
	if d.imports == nil {
		return fail(unsupported(fmt.Errorf("%s has no %s", d.info.Name, vk.KhrExternalMemoryWin32ExtensionName)))
	}
	h, what := 0, "Direct3D 11 textures"
	if desc.D3D12 {
		h, what = 1, "Direct3D 12 resources"
	}
	s := d.d3d[f.index][h]
	switch {
	case !s.ok:
		return fail(unsupported(fmt.Errorf("%s imports no %s of %s", d.info.Name, what, f.name)))
	case desc.Width > int(s.max.Width) || desc.Height > int(s.max.Height):
		return fail(unsupported(fmt.Errorf("the size: %s of %s are at most %dx%d", what, f.name, s.max.Width, s.max.Height)))
	case desc.KeyedMutex && !d.keyedMutex:
		return fail(unsupported(fmt.Errorf("the keyed mutex: %s has no %s (share the texture without one, and give each frame a Fence)", d.info.Name, vk.KhrWin32KeyedMutexExtensionName)))
	}
	format, usage, texture := d3dVkFormat(f)
	handle := d3dHandles[h]
	mem, err := d.dev.ImportWin32Image(d.mem, &vk.Win32Image{
		HandleType: handle,
		Handle:     desc.Handle,
		Format:     format,
		Width:      uint32(desc.Width),
		Height:     uint32(desc.Height),
		Usage:      usage,
	})
	if err != nil {
		return nil, d.check(fmt.Errorf("gpu: %s cannot be imported: %w", desc.describe(), err))
	}
	m := &vkImported{
		d:      d,
		mem:    mem,
		kind:   imageKind{w: desc.Width, h: desc.Height, format: texture, opaque: desc.Opaque},
		copied: f.srgb,
		keyed:  desc.KeyedMutex,
		key:    desc.Key,
	}
	if !m.copied {
		if m.view, err = d.newView(mem.Image, vk.ImageViewType2D, format, desc.Opaque); err == nil {
			m.set, m.pool, err = d.newImageSet(m.view)
		}
		if err != nil {
			m.destroy()
			return nil, d.check(fmt.Errorf("gpu: %w", err))
		}
	}
	d.imports[m] = struct{}{}
	return importedOf(d, image.Pt(desc.Width, desc.Height), DmabufFormat{Fourcc: f.code}, desc.Opaque, desc.Stream, m.copied, m), nil
}
