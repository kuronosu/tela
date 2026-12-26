//go:build linux

package pipewire

import (
	"fmt"
	"os"
	"sync/atomic"
	"unsafe"

	"golang.org/x/sys/unix"
)

// The types of memory: a descriptor to map, as it is asked for and shared, and the ID
// that it got in the connection, as a buffer has it. enum spa_data_type.
const (
	dataMemFd = 2
	dataMemID = 4
)

// mapping is a part of the memory that the server shares, in this process.
type mapping struct {
	all, b []byte
	// dma is the descriptor of a buffer that a device fills, or -1.
	dma int
}

// memory maps a part of a piece of memory, for this process to read, and to write if
// write is set. It is called on the goroutine of the connection.
func (c *conn) memory(id, offset, size uint32, write bool) (*mapping, error) {
	fd, ok := c.mem[id]
	if !ok {
		return nil, fmt.Errorf("memory %d, which was not shared", id)
	}
	// Beyond its end, reading it would be the end of the process.
	end, err := unix.Seek(fd, 0, unix.SEEK_END)
	if err != nil {
		return nil, err
	}
	if size == 0 || int64(offset)+int64(size) > end || int64(offset)+int64(size) > maxMemory {
		return nil, fmt.Errorf("%d bytes at %d of a memory of %d", size, offset, end)
	}
	before := int(offset) % os.Getpagesize()
	prot := unix.PROT_READ
	if write {
		prot |= unix.PROT_WRITE
	}
	all, err := unix.Mmap(fd, int64(offset)-int64(before), before+int(size), prot, unix.MAP_SHARED)
	if err != nil {
		return nil, err
	}
	m := &mapping{all: all, b: all[before:], dma: -1}
	if !write && syncDMA(fd, dmaStart) == nil {
		_ = syncDMA(fd, dmaEnd)
		if m.dma, err = unix.FcntlInt(uintptr(fd), unix.F_DUPFD_CLOEXEC, 0); err != nil {
			m.dma = -1
			m.free()
			return nil, err
		}
	}
	return m, nil
}

// maxMemory is the most of a memory that is mapped: a picture of 8192x8192 in RGBx, or
// all the buffers of a smaller one.
const maxMemory = 1 << 28

func (m *mapping) free() {
	if m == nil || m.all == nil {
		return
	}
	_ = unix.Munmap(m.all)
	if m.dma >= 0 {
		unix.Close(m.dma)
	}
	m.all, m.b, m.dma = nil, nil, -1
}

// What DMA_BUF_IOCTL_SYNC takes: where reading starts and where it ends.
const (
	dmaStart = 1
	dmaEnd   = 1 | 4
)

// syncDMA tells the kernel that the processor reads a buffer that a device fills, which
// on ARM it has in a cache. For any other memory it is an error.
func syncDMA(fd int, flags uint64) error {
	const dmaBufIoctlSync = 1<<30 | 8<<16 | 'b'<<8
	for {
		_, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), dmaBufIoctlSync, uintptr(unsafe.Pointer(&flags)))
		if errno == 0 {
			return nil
		}
		if errno != unix.EINTR && errno != unix.EAGAIN {
			return errno
		}
	}
}

// begin is before the memory is read, and end after it.
func (m *mapping) begin() { m.sync(dmaStart) }
func (m *mapping) end()   { m.sync(dmaEnd) }

func (m *mapping) sync(flags uint64) {
	if m.dma >= 0 {
		_ = syncDMA(m.dma, flags)
	}
}

// word is a number that the server and other programs write too.
func word(b []byte, offset int) *atomic.Uint32 {
	return (*atomic.Uint32)(unsafe.Pointer(&b[offset : offset+4][0]))
}

// time64 is a time, which only who has the turn writes.
func time64(b []byte, offset int) *uint64 {
	return (*uint64)(unsafe.Pointer(&b[offset : offset+8][0]))
}
