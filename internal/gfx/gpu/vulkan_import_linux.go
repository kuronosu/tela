//go:build !telacpu && linux && (amd64 || arm64)

package gpu

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unsafe"

	"golang.org/x/sys/unix"

	"github.com/kuronosu/tela/internal/vk"
)

// The dmabufs the Vulkan device imports (import.go, ADR-316); what they
// share with Direct3D textures is in vulkan_import.go.

// win32ImportSupported: Direct3D textures are Windows'.
const win32ImportSupported = false

// importCache is what a device asked its driver of the imports, once: the
// modifiers it samples images with, by Vulkan format, whether it copies
// from linear buffers, and the pairs of ImportFormats.
type importCache struct {
	importMods    map[vk.Format][]vk.DmabufModifier
	importBuffers bool
	importOwn     []DmabufFormat
	importForeign []DmabufFormat
	importAsk     bool
}

// forget drops what the driver said, when the device closes.
func (c *importCache) forget() { *c = importCache{} }

// importFourccs are the formats imported.
var importFourccs = [...]uint32{FourccARGB8888, FourccXRGB8888, FourccABGR8888, FourccXBGR8888}

// fourccString spells the format's fourcc.
func (f DmabufFormat) fourccString() string {
	c := f.Fourcc
	return string([]byte{byte(c), byte(c >> 8), byte(c >> 16), byte(c >> 24)})
}

// askImports asks the driver, once, for the layouts it imports.
func (d *vkDevice) askImports() {
	if d.importAsk {
		return
	}
	d.importAsk = true
	if d.imports == nil {
		return
	}
	pd := d.info.Device
	d.importMods = map[vk.Format][]vk.DmabufModifier{}
	d.importBuffers = d.inst.DmabufBufferImportable(pd, vk.BufferUsageTransferSrc)
	const copyInto = vk.FormatFeatureSampledImage | vk.FormatFeatureTransferDst
	for _, fourcc := range importFourccs {
		format := exportVkFormat(fourcc)
		mods, ok := d.importMods[format]
		if !ok {
			for _, m := range d.inst.DmabufImportModifiers(pd, format, importUsage) {
				if m.Planes >= 1 && m.Planes <= 4 && m.Modifier != ModifierInvalid {
					mods = append(mods, m)
				}
			}
			// A tiled layout is what a device draws from fastest.
			slices.SortStableFunc(mods, func(a, b vk.DmabufModifier) int {
				return linearLast(a.Modifier) - linearLast(b.Modifier)
			})
			d.importMods[format] = mods
		}
		linear := false
		for _, m := range mods {
			d.importOwn = append(d.importOwn, DmabufFormat{Fourcc: fourcc, Modifier: m.Modifier})
			linear = linear || m.Modifier == ModifierLinear
		}
		if d.importBuffers && !linear && d.inst.GetPhysicalDeviceFormatProperties(pd, format).OptimalTilingFeatures&copyInto == copyInto {
			d.importOwn = append(d.importOwn, DmabufFormat{Fourcc: fourcc, Modifier: ModifierLinear})
			linear = true
		}
		if linear {
			d.importForeign = append(d.importForeign, DmabufFormat{Fourcc: fourcc, Modifier: ModifierLinear})
		}
	}
}

func linearLast(m uint64) int {
	if m == ModifierLinear {
		return 1
	}
	return 0
}

func (d *vkDevice) ImportFormats() (own, foreign []DmabufFormat) {
	d.resMu.Lock()
	defer d.resMu.Unlock()
	if d.usable() != nil {
		return nil, nil
	}
	d.askImports()
	return d.importOwn, d.importForeign
}

func (d *vkDevice) Import(desc DmabufDescriptor) (*Imported, error) {
	d.resMu.Lock()
	defer d.resMu.Unlock()
	if err := d.usable(); err != nil {
		return nil, err
	}
	d.askImports()
	l, err := d.importLayout(&desc)
	if err != nil {
		return nil, fmt.Errorf("gpu: a dmabuf cannot be imported: %w", err)
	}
	if err := d.reach(l.FD); err != nil {
		return nil, fmt.Errorf("gpu: a dmabuf cannot be imported: %w", err)
	}
	m, err := d.importImage(l)
	if (err != nil || !m.mem.Local) && desc.Modifier == ModifierLinear && d.importBuffers {
		// The device does not sample the rows where they lie, or would
		// through its bus, each time it draws them: one copy costs less
		// (measured: a frame that samples 1280x720 pixels of system memory
		// takes the RTX 3060 Ti 1.0 ms, one that copies them first 0.5).
		switch buf, bufErr := d.importBuffer(l); {
		case bufErr == nil:
			if err == nil {
				m.destroy()
			}
			m, err = buf, nil
		case err != nil:
			err = fmt.Errorf("%w; %w", err, bufErr)
		}
	}
	if err != nil {
		// The descriptor is right, as far as importLayout can tell: what a
		// linear one means is known, and a tiled one is what the driver
		// makes of it.
		if desc.Modifier == ModifierLinear || !errors.Is(err, vk.ErrDmabufLayout) && !errors.Is(err, vk.ErrorInvalidDrmFormatModifierPlaneLayoutEXT) {
			err = unsupported(err)
		}
		return nil, d.check(fmt.Errorf("gpu: a dmabuf cannot be imported: %w", err))
	}
	m.kind.opaque = DmabufFormat{Fourcc: desc.Fourcc}.opaque()
	if m.mem.Image != 0 {
		if m.view, err = d.newView(m.mem.Image, vk.ImageViewType2D, l.Format, m.kind.opaque); err == nil {
			m.set, m.pool, err = d.newImageSet(m.view)
		}
		if err != nil {
			m.destroy()
			return nil, d.check(fmt.Errorf("gpu: %w", err))
		}
	}
	d.imports[m] = struct{}{}
	return newImported(d, &desc, m.copied, m), nil
}

// importLayout checks a descriptor and returns what it says to the driver.
// What it says is never trusted: a driver is handed only a layout that lies
// inside the dmabuf.
func (d *vkDevice) importLayout(desc *DmabufDescriptor) (*vk.DmabufLayout, error) {
	if !slices.Contains(importFourccs[:], desc.Fourcc) {
		return nil, unsupported(fmt.Errorf("the format %#08x %q (AR24, XR24, AB24 and XB24 are)", desc.Fourcc, DmabufFormat{Fourcc: desc.Fourcc}.fourccString()))
	}
	if desc.Width < 1 || desc.Height < 1 {
		return nil, fmt.Errorf("the size %dx%d", desc.Width, desc.Height)
	}
	if desc.Width > d.maxSize || desc.Height > d.maxSize {
		return nil, unsupported(fmt.Errorf("the size %dx%d: it must be between 1 and %d", desc.Width, desc.Height, d.maxSize))
	}
	if desc.Modifier == ModifierInvalid {
		return nil, unsupported(errors.New("a layout without an explicit modifier (DRM_FORMAT_MOD_INVALID)"))
	}
	if !slices.Contains(d.importOwn, DmabufFormat{Fourcc: desc.Fourcc, Modifier: desc.Modifier}) {
		return nil, unsupported(fmt.Errorf("%s does not import the format %q with the modifier %#x", d.info.Name, DmabufFormat{Fourcc: desc.Fourcc}.fourccString(), desc.Modifier))
	}
	format := exportVkFormat(desc.Fourcc)
	planes := 1 // of a linear layout only copied
	for _, m := range d.importMods[format] {
		if m.Modifier == desc.Modifier {
			planes = int(m.Planes)
			if desc.Width > int(m.MaxExtent.Width) || desc.Height > int(m.MaxExtent.Height) {
				return nil, unsupported(fmt.Errorf("the size %dx%d: with the modifier %#x it is at most %dx%d", desc.Width, desc.Height, desc.Modifier, m.MaxExtent.Width, m.MaxExtent.Height))
			}
		}
	}
	if len(desc.Planes) != planes {
		return nil, fmt.Errorf("%d planes: the modifier %#x has %d", len(desc.Planes), desc.Modifier, planes)
	}
	l := &vk.DmabufLayout{Format: format, Width: uint32(desc.Width), Height: uint32(desc.Height), Modifier: desc.Modifier, FD: desc.Planes[0].FD}
	// The dmabuf, and that it is the one of every plane.
	var first unix.Stat_t
	for i, p := range desc.Planes {
		var st unix.Stat_t
		if err := unix.Fstat(p.FD, &st); err != nil {
			return nil, fmt.Errorf("the descriptor %d of plane %d: %w", p.FD, i, err)
		}
		var fs unix.Statfs_t
		if err := unix.Fstatfs(p.FD, &fs); err != nil {
			return nil, fmt.Errorf("the descriptor %d of plane %d: %w", p.FD, i, err)
		}
		if uint32(fs.Type) != unix.DMA_BUF_MAGIC {
			return nil, fmt.Errorf("the descriptor %d of plane %d is not a dmabuf", p.FD, i)
		}
		if i == 0 {
			first = st
		} else if st.Dev != first.Dev || st.Ino != first.Ino {
			return nil, unsupported(fmt.Errorf("plane %d is in another dmabuf than plane 0", i))
		}
		if i == 0 {
			size, err := unix.Seek(p.FD, 0, unix.SEEK_END)
			if err != nil || size <= 0 {
				return nil, fmt.Errorf("the size of the dmabuf: %d, %w", size, err)
			}
			l.Size = uint64(size)
		}
		l.Planes = append(l.Planes, vk.DmabufPlane{Offset: uint64(p.Offset), Stride: uint64(p.Stride)})
		if uint64(p.Offset) >= l.Size || p.Stride == 0 {
			return nil, fmt.Errorf("plane %d at the offset %d with the stride %d, in a dmabuf of %d bytes", i, p.Offset, p.Stride, l.Size)
		}
	}
	// The first plane holds the pixels: whatever the layout, at least rows
	// of its stride.
	row, p := 4*uint64(desc.Width), l.Planes[0]
	if p.Stride < row {
		return nil, fmt.Errorf("rows of %d bytes with the stride %d", row, p.Stride)
	}
	if need := p.Offset + p.Stride*uint64(desc.Height-1) + row; need > l.Size { // of 32-bit values: no overflow
		return nil, fmt.Errorf("%d rows with the stride %d at the offset %d need %d bytes, the dmabuf has %d", desc.Height, p.Stride, p.Offset, need, l.Size)
	}
	if p.Stride%4 != 0 || p.Offset%4 != 0 {
		return nil, unsupported(fmt.Errorf("the stride %d and the offset %d, which must be multiples of 4", p.Stride, p.Offset))
	}
	return l, nil
}

// sampleStride is what the stride of a linear image must be a multiple of
// for a device to sample it as it lies. The drivers do not say: NVIDIA's
// (615) takes a stride of 1028 for 256 pixels, copies from it right, and
// samples other pixels than the ones there; multiples of 32 are right, and
// its own strides are multiples of 128. Intel samples any.
func (d *vkDevice) sampleStride() uint64 {
	if d.info.VendorID == 0x8086 {
		return 4
	}
	return 128
}

// importImage makes an image over the dmabuf.
func (d *vkDevice) importImage(l *vk.DmabufLayout) (*vkImported, error) {
	if !slices.ContainsFunc(d.importMods[l.Format], func(m vk.DmabufModifier) bool { return m.Modifier == l.Modifier }) {
		return nil, fmt.Errorf("%s samples no image with the modifier %#x", d.info.Name, l.Modifier)
	}
	if n := d.sampleStride(); l.Modifier == ModifierLinear && l.Planes[0].Stride%n != 0 {
		return nil, fmt.Errorf("%s samples a linear image with a stride that is a multiple of %d, not %d", d.info.Name, n, l.Planes[0].Stride)
	}
	mem, err := d.dev.ImportDmabufImage(d.mem, l, importUsage)
	if err != nil {
		return nil, err
	}
	return &vkImported{d: d, mem: mem, kind: imageKind{w: int(l.Width), h: int(l.Height), format: l.Format}}, nil
}

// importBuffer makes a buffer over the rows of a linear dmabuf.
func (d *vkDevice) importBuffer(l *vk.DmabufLayout) (*vkImported, error) {
	p := l.Planes[0]
	if p.Stride > math.MaxInt32 {
		return nil, fmt.Errorf("the stride %d", p.Stride)
	}
	size := p.Offset + p.Stride*uint64(l.Height-1) + 4*uint64(l.Width)
	mem, err := d.dev.ImportDmabufBuffer(d.mem, l.FD, size, l.Size, vk.BufferUsageTransferSrc)
	if err != nil {
		return nil, err
	}
	return &vkImported{d: d, mem: mem, kind: imageKind{w: int(l.Width), h: int(l.Height), format: l.Format}, copied: true,
		off: int(p.Offset), stride: int(p.Stride), size: int(size)}, nil
}

// ---------------------------------------------------------------------------
// Memory the device cannot reach
// ---------------------------------------------------------------------------

// The DRM ioctls of reach.
const (
	drmIoctlPrimeFDToHandle  = 0xc00c642e // DRM_IOCTL_PRIME_FD_TO_HANDLE
	drmIoctlI915GemSetDomain = 0x400c645f // DRM_IOCTL_I915_GEM_SET_DOMAIN
	i915GemDomainGTT         = 0x40       // I915_GEM_DOMAIN_GTT
)

// drmPrimeHandle is struct drm_prime_handle.
type drmPrimeHandle struct {
	handle, flags uint32
	fd            int32
}

// i915GemSetDomain is struct drm_i915_gem_set_domain.
type i915GemSetDomain struct{ handle, readDomains, writeDomain uint32 }

// reach returns an error when the device cannot reach the memory of a
// dmabuf that another device exported. The kernel's answer depends on the
// driver: NVIDIA's asks for the memory when it is imported, which is then a
// plain error. i915 takes any dmabuf, and asks for its pages when a
// submission uses it: the one of memory it cannot have (the video memory of
// an NVIDIA GPU) makes Mesa try for 17 seconds and lose the device. So for
// i915 the pages are asked for here, with the one request of its interface
// that does nothing else with them. Other drivers are trusted: amdgpu's and
// xe's are not known to do either, and no such device was there to ask.
func (d *vkDevice) reach(fd int) error {
	drm := d.info.DRM
	if !drm.HasRender || drmDriver(drm.RenderMajor, drm.RenderMinor) != "i915" || dmabufExporter(fd) == "i915" {
		return nil // another driver, or its own memory
	}
	node, err := openDRM(uint64(unix.Mkdev(uint32(drm.RenderMajor), uint32(drm.RenderMinor))))
	if err != nil {
		return nil // no node to ask with
	}
	defer unix.Close(node) // and with it the handle
	prime := &drmPrimeHandle{fd: int32(fd)}
	if err := ioctl(node, drmIoctlPrimeFDToHandle, unsafe.Pointer(prime)); err != nil {
		return unsupported(fmt.Errorf("%s does not take the descriptor: %w", d.info.Name, err))
	}
	domain := &i915GemSetDomain{handle: prime.handle, readDomains: i915GemDomainGTT}
	if err := ioctl(node, drmIoctlI915GemSetDomain, unsafe.Pointer(domain)); err != nil && err != unix.ENODEV {
		return unsupported(fmt.Errorf("%s cannot reach the memory, which another device holds (frames for another GPU need system memory): %w", d.info.Name, err))
	}
	return nil
}

func ioctl(fd int, req uintptr, arg unsafe.Pointer) error {
	for {
		_, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), req, uintptr(arg))
		switch errno {
		case 0:
			return nil
		case unix.EINTR, unix.EAGAIN: // as libdrm's drmIoctl
		default:
			return errno
		}
	}
}

// dmabufExporter returns the name of the driver that exported a dmabuf, as
// the kernel tells it ("i915"; "drm" for the ones that use the common
// code), or "".
func dmabufExporter(fd int) string {
	data, err := os.ReadFile(fmt.Sprintf("/proc/self/fdinfo/%d", fd))
	if err != nil {
		return ""
	}
	for line := range strings.Lines(string(data)) {
		if name, ok := strings.CutPrefix(line, "exp_name:"); ok {
			return strings.TrimSpace(name)
		}
	}
	return ""
}

// drmDriver returns the name of the kernel driver of a DRM node, or "".
func drmDriver(major, minor int64) string {
	link, err := os.Readlink(fmt.Sprintf("/sys/dev/char/%d:%d/device/driver", major, minor))
	if err != nil {
		return ""
	}
	return filepath.Base(link)
}

// openDRM opens the DRM node with a device number.
func openDRM(dev uint64) (int, error) {
	nodes, err := filepath.Glob("/dev/dri/renderD*")
	if err != nil {
		return -1, err
	}
	for _, name := range nodes {
		var st unix.Stat_t
		if unix.Stat(name, &st) == nil && uint64(st.Rdev) == dev {
			return unix.Open(name, unix.O_RDWR|unix.O_CLOEXEC, 0)
		}
	}
	return -1, unix.ENOENT
}
