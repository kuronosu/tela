//go:build linux

package wayland

import (
	"fmt"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/unix"
)

// The kernel's side of explicit synchronization (dmabufsync.go): timelines
// of DRM synchronization objects, made with the ioctls of a render node.
// A timeline is a counter that whoever holds its descriptor, the
// compositor too, moves forward when its GPU has finished something; it
// belongs to no driver.

// syncDevice makes timelines: a syncNode, or a test's.
type syncDevice interface {
	// newTimeline returns a timeline at point 1 and a descriptor of it,
	// which the caller closes.
	newTimeline() (t syncTimeline, fd int, err error)
	close()
}

// syncTimeline is one timeline. close leaves it to who else holds it.
type syncTimeline interface {
	reached(point uint64) bool
	close()
}

// openSyncDevice opens the render node of the device one of whose DRM nodes
// has these numbers. It fails where the kernel driver has no timelines, and
// where the process may not see the node. A variable for tests.
var openSyncDevice = func(major, minor uint32) (syncDevice, error) {
	nodes, err := filepath.Glob(fmt.Sprintf("/sys/dev/char/%d:%d/device/drm/renderD*", major, minor))
	if err != nil || len(nodes) == 0 {
		return nil, fmt.Errorf("no render node of the device %d:%d", major, minor)
	}
	fd, err := unix.Open("/dev/dri/"+filepath.Base(nodes[0]), unix.O_RDWR|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	n := &syncNode{fd: fd}
	c := drmGetCap{capability: drmCapSyncobjTimeline}
	if n.ioctl(drmIoctlGetCap, unsafe.Pointer(&c)) != nil || c.value == 0 {
		n.close()
		return nil, fmt.Errorf("the driver of the device %d:%d has no timelines", major, minor)
	}
	return n, nil
}

const (
	drmCapSyncobjTimeline = 0x14 // DRM_CAP_SYNCOBJ_TIMELINE

	drmIoctlGetCap                = 0xc010640c // DRM_IOCTL_GET_CAP
	drmIoctlSyncobjCreate         = 0xc00864bf // DRM_IOCTL_SYNCOBJ_CREATE
	drmIoctlSyncobjDestroy        = 0xc00864c0 // DRM_IOCTL_SYNCOBJ_DESTROY
	drmIoctlSyncobjHandleToFD     = 0xc01064c1 // DRM_IOCTL_SYNCOBJ_HANDLE_TO_FD, without the later point
	drmIoctlSyncobjQuery          = 0xc01864cb // DRM_IOCTL_SYNCOBJ_QUERY
	drmIoctlSyncobjTimelineSignal = 0xc01864cd // DRM_IOCTL_SYNCOBJ_TIMELINE_SIGNAL
)

// drmGetCap is struct drm_get_cap.
type drmGetCap struct{ capability, value uint64 }

// drmSyncobj is struct drm_syncobj_create and drm_syncobj_destroy.
type drmSyncobj struct{ handle, flags uint32 }

// drmSyncobjHandle is struct drm_syncobj_handle.
type drmSyncobjHandle struct {
	handle, flags uint32
	fd            int32
	pad           uint32
}

// drmSyncobjPoints is struct drm_syncobj_timeline_array: the addresses of
// the arrays are 64 bits on every architecture.
type drmSyncobjPoints struct {
	handles, points uint64
	count, flags    uint32
}

// syncNode is an open render node.
type syncNode struct{ fd int }

func (n *syncNode) close() { unix.Close(n.fd) }

func (n *syncNode) ioctl(req uintptr, arg unsafe.Pointer) error {
	for {
		_, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(n.fd), req, uintptr(arg))
		switch errno {
		case 0:
			return nil
		case unix.EINTR, unix.EAGAIN: // as libdrm's drmIoctl
		default:
			return errno
		}
	}
}

func (n *syncNode) newTimeline() (syncTimeline, int, error) {
	var c drmSyncobj
	if err := n.ioctl(drmIoctlSyncobjCreate, unsafe.Pointer(&c)); err != nil {
		return nil, -1, err
	}
	t := &syncobj{n: n, handle: c.handle}
	if _, err := t.at(drmIoctlSyncobjTimelineSignal, 1); err != nil {
		t.close()
		return nil, -1, err
	}
	h := drmSyncobjHandle{handle: c.handle}
	if err := n.ioctl(drmIoctlSyncobjHandleToFD, unsafe.Pointer(&h)); err != nil {
		t.close()
		return nil, -1, err
	}
	return t, int(h.fd), nil
}

// syncobj is a timeline of a syncNode. It is on the heap (a syncTimeline):
// the kernel is given the addresses of its fields.
type syncobj struct {
	n      *syncNode
	handle uint32
	point  uint64 // of the ioctl in progress
	args   drmSyncobjPoints
}

// at runs an ioctl on one point of the timeline and returns the point it
// leaves.
func (t *syncobj) at(req uintptr, point uint64) (uint64, error) {
	t.point = point
	t.args = drmSyncobjPoints{
		handles: uint64(uintptr(unsafe.Pointer(&t.handle))),
		points:  uint64(uintptr(unsafe.Pointer(&t.point))),
		count:   1,
	}
	err := t.n.ioctl(req, unsafe.Pointer(&t.args))
	return t.point, err
}

// reached reports whether everything up to a point was signaled. A kernel
// that does not answer has lost the device: nobody reads anything then.
func (t *syncobj) reached(point uint64) bool {
	at, err := t.at(drmIoctlSyncobjQuery, 0)
	return err != nil || at >= point
}

func (t *syncobj) close() {
	t.n.ioctl(drmIoctlSyncobjDestroy, unsafe.Pointer(&drmSyncobj{handle: t.handle}))
}
