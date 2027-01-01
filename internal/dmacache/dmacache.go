//go:build linux

// Package dmacache flushes the CPU's cache for a dma-buf whose kernel driver
// does not.
//
// A program that maps a dma-buf brackets what it reads and writes with
// DMA_BUF_IOCTL_SYNC, and the driver that made the buffer flushes the CPU's
// cache where the GPU does not see it. i915 does not on the GPUs of Meteor
// Lake and Arrow Lake, whose CPU and GPU share no cache: Mesa makes the
// memory it exports with a cache policy of its own (I915_GEM_CREATE_EXT_SET_PAT,
// index 1, which is not coherent), and i915 takes every policy of a program's
// but the uncached one as coherent (i915_gem_object_set_pat_index), so that
// i915_gem_clflush_object returns without flushing. The CPU reads the lines
// it had, and the GPU does not see those the CPU wrote: on an Arc Graphics
// (Linux 7.3, Mesa 26.3, 2027-01-01), 39 of 40 frames that the GPU drew and
// the CPU read were wrong, 40 of 40 the other way round, and none with Flush.
// What a GPU reads of what a GPU drew is right.
package dmacache

import (
	"bytes"
	"os"
	"strconv"
)

// Incoherent reports whether the CPU's reads and writes of a dma-buf need
// Flush beside DMA_BUF_IOCTL_SYNC: i915 made it, on a processor that can
// flush. It is so too on GPUs of i915 that share the CPU's cache, where the
// flush is not needed: it costs 0.4 ms for a frame of 1920x1080 on one, and
// telling them apart takes their device.
func Incoherent(fd int) bool {
	if !canFlush {
		return false
	}
	info, err := os.ReadFile("/proc/self/fdinfo/" + strconv.Itoa(fd))
	return err == nil && exporter(info) == "i915"
}

// exporter returns the name of the driver that made the dma-buf that info,
// its file of /proc/self/fdinfo, describes, and "" for another file.
func exporter(info []byte) string {
	for line := range bytes.Lines(info) {
		if name, ok := bytes.CutPrefix(line, []byte("exp_name:")); ok {
			return string(bytes.TrimSpace(name))
		}
	}
	return ""
}

// Flush writes the lines of the CPU's cache that hold mem to the memory and
// drops them: before the CPU reads what a device wrote, between the start of
// DMA_BUF_IOCTL_SYNC and the first read, and after it wrote what a device
// will read, before the end. It does nothing where canFlush is false.
func Flush(mem []byte) {
	if canFlush && len(mem) > 0 {
		flush(mem)
	}
}
