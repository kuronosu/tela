//go:build !telacpu && (linux || windows) && (amd64 || arm64)

package vk

import (
	"fmt"
	"unsafe"
)

// Importing Direct3D textures on Windows (ADR-345): images whose memory an
// application allocated with Direct3D 11 or 12 and shared by an NT handle.
// VK_KHR_external_memory_win32 has the import ([ImportMemoryWin32HandleInfoKHR])
// and vkGetMemoryWin32HandlePropertiesKHR, the memory types a handle can be
// imported as ([Device.GetMemoryWin32HandlePropertiesKHR]);
// VK_KHR_win32_keyed_mutex the acquire and release of a Direct3D 11
// texture's keyed mutex around a submission
// ([Win32KeyedMutexAcquireReleaseInfoKHR], chained to a [SubmitInfo]).
//
// [Win32MemoryExtensions] lists what a device must enable,
// [Instance.ExternalImageFormat] what it imports, and
// [Device.ImportWin32Image] makes an image of a handle. They compile on
// Linux too, where no device has the extensions, as surface.go's do.
//
// A handle stays the application's: importing it does not take it over
// (the Vulkan specification: "Importing memory from a Windows handle does
// not transfer ownership of the handle"), and the memory imported holds the
// resource after the handle is closed.

// Win32MemoryExtensions returns the names of the device extensions the
// import of Direct3D textures needs, to enable at vkCreateDevice, and
// whether the device has them: VK_KHR_external_memory_win32 on a Vulkan 1.1
// device (external memory and dedicated allocations are core there), and
// VK_KHR_win32_keyed_mutex when the device has it (keyed reports that).
func Win32MemoryExtensions(info *DeviceInfo) (names []string, keyed, ok bool) {
	if info.APIVersion < APIVersion1_1 || !info.HasExtension(KhrExternalMemoryWin32ExtensionName) {
		return nil, false, false
	}
	names = []string{KhrExternalMemoryWin32ExtensionName}
	if info.HasExtension(KhrWin32KeyedMutexExtensionName) {
		names = append(names, KhrWin32KeyedMutexExtensionName)
		keyed = true
	}
	return names, keyed, true
}

// GetMemoryWin32HandlePropertiesKHR is vkGetMemoryWin32HandlePropertiesKHR:
// the memory types (a bit per type) that an NT handle of a kind can be
// imported as. It returns [ErrorExtensionNotPresent] when the device was
// created without VK_KHR_external_memory_win32, and
// [ErrorInvalidExternalHandle] for a handle the driver does not know.
func (d *Device) GetMemoryWin32HandlePropertiesKHR(handleType ExternalMemoryHandleTypeFlags, handle uintptr) (uint32, error) {
	if d.fn.GetMemoryWin32HandlePropertiesKHR == 0 {
		return 0, ErrorExtensionNotPresent
	}
	p := &MemoryWin32HandlePropertiesKHR{SType: StructureTypeMemoryWin32HandlePropertiesKHR}
	r := call4(d.fn.GetMemoryWin32HandlePropertiesKHR, uintptr(d.h), uintptr(handleType), handle, uintptr(unsafe.Pointer(p)))
	return p.MemoryTypeBits, result(r)
}

// ExternalImageFormat returns what the device says of a 2D image of a
// format and usage with optimal tiling whose memory is a handle of a kind
// (vkGetPhysicalDeviceImageFormatProperties2 with
// VkPhysicalDeviceExternalImageFormatInfo): the features of that memory
// (importable, dedicated only) and the limits of the image. It returns
// [ErrorFormatNotSupported] when no such image exists, and
// [ErrorExtensionNotPresent] on Vulkan 1.0.
func (i *Instance) ExternalImageFormat(pd PhysicalDevice, format Format, usage ImageUsageFlags, handle ExternalMemoryHandleTypeFlags) (ExternalMemoryProperties, ImageFormatProperties, error) {
	ext := &PhysicalDeviceExternalImageFormatInfo{
		SType:      StructureTypePhysicalDeviceExternalImageFormatInfo,
		HandleType: handle,
	}
	info := &PhysicalDeviceImageFormatInfo2{
		SType:  StructureTypePhysicalDeviceImageFormatInfo2,
		PNext:  unsafe.Pointer(ext),
		Format: format,
		Type:   ImageType2D,
		Tiling: ImageTilingOptimal,
		Usage:  usage,
	}
	extProps := &ExternalImageFormatProperties{SType: StructureTypeExternalImageFormatProperties}
	props := &ImageFormatProperties2{SType: StructureTypeImageFormatProperties2, PNext: unsafe.Pointer(extProps)}
	if err := i.GetPhysicalDeviceImageFormatProperties2(pd, info, props); err != nil {
		return ExternalMemoryProperties{}, ImageFormatProperties{}, err
	}
	return extProps.ExternalMemoryProperties, props.ImageFormatProperties, nil
}

// Win32Image describes an image whose memory is a Direct3D texture.
type Win32Image struct {
	// HandleType is [ExternalMemoryHandleTypeD3D11Texture] or
	// [ExternalMemoryHandleTypeD3D12Resource], and Handle the NT handle,
	// which stays the caller's.
	HandleType ExternalMemoryHandleTypeFlags
	Handle     uintptr
	// Format, Width and Height must be the texture's: Vulkan takes them as
	// they are given.
	Format        Format
	Width, Height uint32
	Usage         ImageUsageFlags
}

// ImportWin32Image creates a 2D image of optimal tiling, one mip level, one
// layer and one sample over the memory of a Direct3D texture, with an
// allocation of its own (which such memory always needs). mem are the
// memory properties of the physical device. The image starts in
// [ImageLayoutUndefined]: a barrier from [ImageLayoutGeneral] that takes it
// from [QueueFamilyExternal] keeps its pixels. The device must have been
// created with the extensions of [Win32MemoryExtensions].
func (d *Device) ImportWin32Image(mem *PhysicalDeviceMemoryProperties, w *Win32Image) (*ImportedMemory, error) {
	external := &ExternalMemoryImageCreateInfo{
		SType:       StructureTypeExternalMemoryImageCreateInfo,
		HandleTypes: w.HandleType,
	}
	out := &ImportedMemory{}
	fail := func(what string, err error) (*ImportedMemory, error) {
		d.DestroyImported(out)
		return nil, fmt.Errorf("vk: importing a %dx%d Direct3D texture: %s: %w", w.Width, w.Height, what, err)
	}
	if w.Handle == 0 {
		return fail("checking the handle", ErrorInvalidExternalHandle)
	}
	var err error
	if out.Image, err = d.CreateImage(&ImageCreateInfo{
		SType:         StructureTypeImageCreateInfo,
		PNext:         unsafe.Pointer(external),
		ImageType:     ImageType2D,
		Format:        w.Format,
		Extent:        Extent3D{Width: w.Width, Height: w.Height, Depth: 1},
		MipLevels:     1,
		ArrayLayers:   1,
		Samples:       SampleCount1,
		Tiling:        ImageTilingOptimal,
		Usage:         w.Usage,
		SharingMode:   SharingModeExclusive,
		InitialLayout: ImageLayoutUndefined,
	}); err != nil {
		out.Image = 0
		return fail("creating the image", err)
	}
	req := d.GetImageMemoryRequirements(out.Image)
	bits := req.MemoryTypeBits
	// The types the handle can be imported as, when the driver says: some
	// do not for the handles of textures, and the import itself tells.
	switch b, err := d.GetMemoryWin32HandlePropertiesKHR(w.HandleType, w.Handle); {
	case err == ErrorDeviceLost, err == ErrorInvalidExternalHandle:
		return fail("reading the memory types of the handle", err)
	case err == nil && b&bits == 0:
		// The driver lists the types the handle can be imported as, and the
		// image takes none of them.
		return fail("choosing a memory type", fmt.Errorf("the handle imports as %#x and the image takes %#x", b, req.MemoryTypeBits))
	case err == nil:
		bits &= b
	}
	typ, local := mem.FindMemoryType(bits, MemoryPropertyDeviceLocal)
	if !local {
		var ok bool
		if typ, ok = mem.FindMemoryType(bits, 0); !ok {
			return fail("choosing a memory type", fmt.Errorf("the image takes none (%#x)", req.MemoryTypeBits))
		}
	}
	dedicated := &MemoryDedicatedAllocateInfo{SType: StructureTypeMemoryDedicatedAllocateInfo, Image: out.Image}
	imp := &ImportMemoryWin32HandleInfoKHR{
		SType:      StructureTypeImportMemoryWin32HandleInfoKHR,
		PNext:      unsafe.Pointer(dedicated),
		HandleType: w.HandleType,
		Handle:     w.Handle,
	}
	// The memory of a texture is the image's whole: AllocationSize must be
	// the size the image requires (VUID-VkMemoryAllocateInfo-allocationSize-01742).
	if out.Memory, err = d.AllocateMemory(&MemoryAllocateInfo{
		SType:           StructureTypeMemoryAllocateInfo,
		PNext:           unsafe.Pointer(imp),
		AllocationSize:  req.Size,
		MemoryTypeIndex: typ,
	}); err != nil {
		out.Memory = 0
		return fail("importing the memory", err)
	}
	out.Local = local
	if err := d.BindImageMemory(out.Image, out.Memory, 0); err != nil {
		return fail("binding the memory", err)
	}
	return out, nil
}
