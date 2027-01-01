//go:build !telacpu && (linux || windows) && (amd64 || arm64)

package gpu

import (
	"errors"
	"sync/atomic"
	"unsafe"

	"github.com/kuronosu/tela/internal/vk"
)

// The memory the Vulkan device imports (import.go): what dmabufs on Linux
// (vulkan_import_linux.go, ADR-316) and Direct3D textures on Windows
// (vulkan_import_windows.go, ADR-345) share. Both are images or buffers
// another API draws into, taken from it and given back around every read,
// sampled where they lie or copied, once per frame, into a texture of the
// device's.

// importUsage is how a sampled image is used: by the shaders, and copied
// from to read it back.
const importUsage = vk.ImageUsageSampled | vk.ImageUsageTransferSrc

// bgraFormat is the Vulkan format of B, G, R, A in memory: the DRM formats
// XRGB8888 and ARGB8888, DXGI_FORMAT_B8G8R8A8_UNORM. A copy into it
// converts (a blit).
const bgraFormat = vk.FormatB8G8R8A8Unorm

// vkImported is imported memory.
type vkImported struct {
	d *vkDevice
	// mem is an image, or for some copied ones a buffer.
	mem *vk.ImportedMemory
	// kind is the texture's the memory is drawn from: the image's, or the
	// one a copied one is copied into (whose format, for an _SRGB Direct3D
	// texture, is the UNORM twin of the image's).
	kind imageKind
	// copied: drawn from a texture it is copied into (Imported.copied),
	// from the rows of a buffer or, bit for bit, from an image.
	copied bool
	// view and set are the sampled image's. A copied one has none.
	view vk.ImageView
	set  vk.DescriptorSet
	pool *imagePool
	// off and stride place the rows of a buffer, and size is the buffer's.
	off, stride, size int
	// keyed: every submission that reads it acquires the keyed mutex of
	// the Direct3D texture with key, and releases it with key.
	keyed  bool
	key    uint64
	closed atomic.Bool // set under d.mu
}

var _ Importer = (*vkDevice)(nil)

// ---------------------------------------------------------------------------
// Closing
// ---------------------------------------------------------------------------

func (m *vkImported) open() bool { return !m.closed.Load() && !m.d.closed }

func (m *vkImported) close() {
	d := m.d
	// Every submission is waited for under the locks: none reads the memory
	// once they are taken, and no frame that does is about to be submitted.
	d.resMu.Lock()
	defer d.resMu.Unlock()
	d.mu.Lock()
	defer d.mu.Unlock()
	if m.closed.Load() || d.closed {
		return
	}
	m.closed.Store(true)
	delete(d.imports, m)
	if d.lost.Load() {
		// Work may still run: the memory goes when the device is closed,
		// which waits for it.
		d.held = append(d.held, m.destroy)
		return
	}
	m.destroy()
}

// destroy destroys the buffer's objects. Nothing that reads them is in
// flight.
func (m *vkImported) destroy() {
	d := m.d
	if m.pool != nil {
		d.freeImageSet(m.set, m.pool)
		m.set, m.pool = 0, nil
	}
	if m.view != 0 {
		d.dev.DestroyImageView(m.view)
		m.view = 0
	}
	d.dev.DestroyImported(m.mem)
}

// ---------------------------------------------------------------------------
// Drawing
// ---------------------------------------------------------------------------

// checkImports returns an error when a frame reads an imported buffer the
// device does not have.
func (d *vkDevice) checkImports(f *Frame) error {
	check := func(im *Imported, copied bool) error {
		m, ok := im.mem.(*vkImported)
		if !ok || m.d != d || im.copied != copied || m.copied != copied {
			return errors.New("gpu: a frame reads a buffer imported by another device")
		}
		if !m.open() {
			return errors.New("gpu: a frame reads an imported buffer that was closed")
		}
		return nil
	}
	for _, im := range f.Imports {
		if err := check(im, false); err != nil {
			return err
		}
	}
	for i := range f.Images {
		if im := f.Images[i].From; im != nil {
			if err := check(im, true); err != nil {
				return err
			}
		}
	}
	return nil
}

// importFamily is the queue family of whoever else uses imported memory.
func (d *vkDevice) importFamily() uint32 {
	if d.foreign {
		return vk.QueueFamilyForeignEXT
	}
	return vk.QueueFamilyExternal
}

// take records the barrier that takes an imported image from whoever drew
// it, into a layout: from the general layout, the one other APIs leave and
// read, with its pixels kept.
func (m *vkImported) take(cb vk.CommandBuffer, to vk.ImageLayout) {
	d := m.d
	stage, access := layoutSync(to)
	b := transition(m.mem.Image, vk.ImageLayoutGeneral, to, 0, access)
	b.SubresourceRange = planeRange
	b.SrcQueueFamilyIndex, b.DstQueueFamilyIndex = d.importFamily(), d.info.GraphicsQueueFamily
	d.dev.CmdPipelineBarrier(cb, vk.PipelineStageTopOfPipe, stage, 0, nil, nil, []vk.ImageMemoryBarrier{b})
}

// give records the barrier that gives it back.
func (m *vkImported) give(cb vk.CommandBuffer, from vk.ImageLayout) {
	d := m.d
	stage, _ := layoutSync(from)
	b := transition(m.mem.Image, from, vk.ImageLayoutGeneral, 0, 0)
	b.SubresourceRange = planeRange
	b.SrcQueueFamilyIndex, b.DstQueueFamilyIndex = d.info.GraphicsQueueFamily, d.importFamily()
	d.dev.CmdPipelineBarrier(cb, stage, vk.PipelineStageBottomOfPipe, 0, nil, nil, []vk.ImageMemoryBarrier{b})
}

// planeRange is the one subresource of an image with a modifier, or of a
// Direct3D texture.
var planeRange = vk.ImageSubresourceRange{AspectMask: vk.ImageAspectColor, LevelCount: 1, LayerCount: 1}

// takeImports records what takes the buffers a frame samples.
func (d *vkDevice) takeImports(cb vk.CommandBuffer, f *Frame) {
	for _, im := range f.Imports {
		im.mem.(*vkImported).take(cb, vk.ImageLayoutShaderReadOnlyOptimal)
	}
}

// giveImports records what gives them back.
func (d *vkDevice) giveImports(cb vk.CommandBuffer, f *Frame) {
	for _, im := range f.Imports {
		im.mem.(*vkImported).give(cb, vk.ImageLayoutShaderReadOnlyOptimal)
	}
}

// bufferBarriers returns what takes a copied buffer from whoever drew it,
// and what gives it back.
func (m *vkImported) bufferBarriers() (take, give vk.BufferMemoryBarrier) {
	d := m.d
	take = vk.BufferMemoryBarrier{
		SType:               vk.StructureTypeBufferMemoryBarrier,
		DstAccessMask:       vk.AccessTransferRead,
		SrcQueueFamilyIndex: d.importFamily(),
		DstQueueFamilyIndex: d.info.GraphicsQueueFamily,
		Buffer:              m.mem.Buffer,
		Size:                vk.WholeSize,
	}
	give = take
	give.DstAccessMask = 0
	give.SrcQueueFamilyIndex, give.DstQueueFamilyIndex = take.DstQueueFamilyIndex, take.SrcQueueFamilyIndex
	return take, give
}

// copyImport records the copy of a copied buffer's pixels, or a copied
// image's, into the texture of an image, which is in the layout of a copy's
// destination.
func (d *vkDevice) copyImport(cb vk.CommandBuffer, m *vkImported, into vk.Image) {
	extent := vk.Extent3D{Width: uint32(m.kind.w), Height: uint32(m.kind.h), Depth: 1}
	if m.mem.Buffer == 0 {
		// An image of the same size whose format has the texture's bytes:
		// copied as they are.
		m.take(cb, vk.ImageLayoutTransferSrcOptimal)
		d.dev.CmdCopyImage(cb, m.mem.Image, vk.ImageLayoutTransferSrcOptimal, into, vk.ImageLayoutTransferDstOptimal, []vk.ImageCopy{{
			SrcSubresource: colorLayers,
			DstSubresource: colorLayers,
			Extent:         extent,
		}})
		m.give(cb, vk.ImageLayoutTransferSrcOptimal)
		return
	}
	take, give := m.bufferBarriers()
	d.dev.CmdPipelineBarrier(cb, vk.PipelineStageTopOfPipe, vk.PipelineStageTransfer, 0, nil, []vk.BufferMemoryBarrier{take}, nil)
	d.dev.CmdCopyBufferToImage(cb, m.mem.Buffer, into, vk.ImageLayoutTransferDstOptimal, []vk.BufferImageCopy{{
		BufferOffset:     uint64(m.off),
		BufferRowLength:  uint32(m.stride / 4),
		ImageSubresource: colorLayers,
		ImageExtent:      extent,
	}})
	d.dev.CmdPipelineBarrier(cb, vk.PipelineStageTransfer, vk.PipelineStageBottomOfPipe, 0, nil, []vk.BufferMemoryBarrier{give}, nil)
}

// ---------------------------------------------------------------------------
// Keyed mutexes
// ---------------------------------------------------------------------------

// keyedTimeout is how long, in milliseconds, a submission waits for the
// application to release a keyed mutex. The application releases it before
// Submit (ADR-345), so a submission waits only for a texture the
// application holds against the rule; what Vulkan then does is not
// defined, and drivers draw the pixels as they are.
const keyedTimeout = 100

// keyedSync is a VkWin32KeyedMutexAcquireReleaseInfoKHR and its arrays.
type keyedSync struct {
	info     vk.Win32KeyedMutexAcquireReleaseInfoKHR
	mems     []vk.DeviceMemory
	keys     []uint64
	timeouts []uint32
}

// keyedChain returns what a submission that reads the imports ms chains to
// its VkSubmitInfo to acquire the keyed mutexes among them, and release
// them, or nil when none has one: the dmabufs never do.
func keyedChain(ms ...*vkImported) unsafe.Pointer {
	var s *keyedSync
	for _, m := range ms {
		if !m.keyed {
			continue
		}
		if s == nil {
			s = &keyedSync{}
		}
		dup := false
		for _, mem := range s.mems {
			dup = dup || mem == m.mem.Memory
		}
		if dup {
			continue
		}
		s.mems = append(s.mems, m.mem.Memory)
		s.keys = append(s.keys, m.key)
		s.timeouts = append(s.timeouts, keyedTimeout)
	}
	if s == nil {
		return nil
	}
	n := uint32(len(s.mems))
	s.info = vk.Win32KeyedMutexAcquireReleaseInfoKHR{
		SType:            vk.StructureTypeWin32KeyedMutexAcquireReleaseInfoKHR,
		AcquireCount:     n,
		PAcquireSyncs:    &s.mems[0],
		PAcquireKeys:     &s.keys[0],
		PAcquireTimeouts: &s.timeouts[0],
		ReleaseCount:     n,
		PReleaseSyncs:    &s.mems[0],
		PReleaseKeys:     &s.keys[0],
	}
	return unsafe.Pointer(&s.info)
}

// frameChain is keyedChain of the imports a frame reads: the ones it
// samples, and the ones copied into the images it creates.
func (d *vkDevice) frameChain(f *Frame, created []stagedImage) unsafe.Pointer {
	var ms []*vkImported
	for _, im := range f.Imports {
		ms = append(ms, im.mem.(*vkImported))
	}
	for _, c := range created {
		if c.up.From != nil {
			ms = append(ms, c.up.From.mem.(*vkImported))
		}
	}
	return keyedChain(ms...)
}

// ---------------------------------------------------------------------------
// Reading back
// ---------------------------------------------------------------------------

// pixels reads the buffer back, with objects of its own: it may run while
// the device's goroutine records or draws.
func (m *vkImported) pixels() []byte {
	d := m.d
	d.mu.Lock()
	defer d.mu.Unlock()
	if m.closed.Load() || d.closed || d.lost.Load() {
		return nil
	}
	out, err := m.read()
	if err != nil {
		_ = d.check(err) // a lost device stays lost; there is no other use for the error
		return nil
	}
	return out
}

// read is pixels, under the lock.
//
// perf: every read makes a command buffer and a buffer of the size of the
// image: a window that stays on the CPU rasterizer pays that per frame.
func (m *vkImported) read() ([]byte, error) {
	d := m.d
	dev := d.dev
	w, h := m.kind.w, m.kind.h
	buffer := m.mem.Buffer != 0
	n := 4 * w * h
	if buffer {
		n = m.size - m.off
	}
	var buf hostBuffer
	pool, err := dev.CreateCommandPool(&vk.CommandPoolCreateInfo{
		SType:            vk.StructureTypeCommandPoolCreateInfo,
		QueueFamilyIndex: d.info.GraphicsQueueFamily,
	})
	if err != nil {
		return nil, err
	}
	fence := vk.Fence(0)
	free := func() {
		d.destroyBuffer(&buf)
		if fence != 0 {
			dev.DestroyFence(fence)
		}
		dev.DestroyCommandPool(pool) // frees the command buffer
	}
	defer func() {
		if free != nil {
			free()
		}
	}()
	if fence, err = dev.CreateFence(&vk.FenceCreateInfo{SType: vk.StructureTypeFenceCreateInfo}); err != nil {
		fence = 0
		return nil, err
	}
	if err := d.newBuffer(&buf, n, vk.BufferUsageTransferDst); err != nil {
		return nil, err
	}
	cbs, err := dev.AllocateCommandBuffers(&vk.CommandBufferAllocateInfo{
		SType:              vk.StructureTypeCommandBufferAllocateInfo,
		CommandPool:        pool,
		Level:              vk.CommandBufferLevelPrimary,
		CommandBufferCount: 1,
	})
	if err != nil {
		return nil, err
	}
	cb := cbs[0]
	if err := dev.BeginCommandBuffer(cb, &vk.CommandBufferBeginInfo{
		SType: vk.StructureTypeCommandBufferBeginInfo,
		Flags: vk.CommandBufferUsageOneTimeSubmit,
	}); err != nil {
		return nil, err
	}
	if buffer {
		take, give := m.bufferBarriers()
		dev.CmdPipelineBarrier(cb, vk.PipelineStageTopOfPipe, vk.PipelineStageTransfer, 0, nil, []vk.BufferMemoryBarrier{take}, nil)
		dev.CmdCopyBuffer(cb, m.mem.Buffer, buf.buf, []vk.BufferCopy{{SrcOffset: uint64(m.off), Size: uint64(n)}})
		dev.CmdPipelineBarrier(cb, vk.PipelineStageTransfer, vk.PipelineStageBottomOfPipe, 0, nil, []vk.BufferMemoryBarrier{give}, nil)
	} else {
		m.take(cb, vk.ImageLayoutTransferSrcOptimal)
		dev.CmdCopyImageToBuffer(cb, m.mem.Image, vk.ImageLayoutTransferSrcOptimal, buf.buf, []vk.BufferImageCopy{{
			ImageSubresource: colorLayers,
			ImageExtent:      vk.Extent3D{Width: uint32(w), Height: uint32(h), Depth: 1},
		}})
		m.give(cb, vk.ImageLayoutTransferSrcOptimal)
	}
	dev.CmdPipelineBarrier(cb, vk.PipelineStageTransfer, vk.PipelineStageHost, 0, []vk.MemoryBarrier{{
		SType:         vk.StructureTypeMemoryBarrier,
		SrcAccessMask: vk.AccessTransferWrite,
		DstAccessMask: vk.AccessHostRead,
	}}, nil, nil)
	if err := dev.EndCommandBuffer(cb); err != nil {
		return nil, err
	}
	if err := dev.QueueSubmit(d.queue, []vk.SubmitInfo{{
		SType:              vk.StructureTypeSubmitInfo,
		PNext:              keyedChain(m),
		CommandBufferCount: 1,
		PCommandBuffers:    &cb,
	}}, fence); err != nil {
		return nil, err
	}
	if err := d.wait(fence); err != nil {
		// As in submitWith: the work may still run.
		d.lost.Store(true)
		d.held = append(d.held, free)
		free = nil
		return nil, err
	}
	stride := 4 * w
	if buffer {
		stride = m.stride
	}
	out := make([]byte, 4*w*h)
	for y := range h {
		copy(out[4*w*y:4*w*(y+1)], buf.bytes[stride*y:])
	}
	if m.kind.format == bgraFormat {
		for i := 0; i < len(out); i += 4 {
			out[i], out[i+2] = out[i+2], out[i]
		}
	}
	if m.kind.opaque {
		for i := 3; i < len(out); i += 4 {
			out[i] = 255
		}
	}
	return out, nil
}
