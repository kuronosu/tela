//go:build linux

package v4l2

import (
	"cmp"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

// system is what the driver asks of the kernel. The tests have one with cameras of
// their own.
type system interface {
	// nodes returns the names of the nodes there are, video0, by their number.
	nodes() []string
	// identity returns what of a node is the same on another port, and "" when
	// the system does not say; index is the number of the node in its device.
	identity(node string) (id, index string)
	open(node string) (file, error)
	// watch calls changed when a node comes, goes or gets another owner. It
	// returns nil when it cannot.
	watch(changed func()) (stop func())
	// sandbox names the sandbox that the app runs in, or is "".
	sandbox() string
}

// file is an open node.
type file interface {
	ioctl(req uintptr, arg unsafe.Pointer) error
	mmap(offset int64, length int) ([]byte, error)
	munmap([]byte) error
	// wait blocks until there is a frame, the device fails, wake is called, or d
	// passes, and returns the events of poll: none for the last two.
	wait(d time.Duration) (int16, error)
	// wake ends the wait there is, or the next one.
	wake()
	close()
}

// linux is the system of the computer.
type linux struct{ dev, sys string }

var computer = linux{"/dev", "/sys/class/video4linux"}

// number returns the number of a node's name, video3.
func number(name string) (int, bool) {
	s, ok := strings.CutPrefix(name, "video")
	n, err := strconv.ParseUint(s, 10, 31)
	return int(n), ok && err == nil
}

func (l linux) nodes() []string {
	entries, _ := os.ReadDir(l.dev)
	var names []string
	for _, e := range entries {
		if _, ok := number(e.Name()); ok {
			names = append(names, e.Name())
		}
	}
	slices.SortFunc(names, func(a, b string) int {
		x, _ := number(a)
		y, _ := number(b)
		return cmp.Compare(x, y)
	})
	return names
}

// identity is made as udev makes the names in /dev/v4l/by-id, but from the same
// files that it reads: two equal cameras without a serial number have one name
// there, and a container has none. Chromium takes the path of the node, which is
// another after a reboot with two cameras.
func (l linux) identity(node string) (id, index string) {
	read := func(path ...string) string {
		b, _ := os.ReadFile(filepath.Join(path...))
		return strings.ToValidUTF8(strings.TrimSpace(string(b)), "")
	}
	index = read(l.sys, node, "index")
	// The device of a USB camera is one of the interfaces of what is plugged in.
	dir, err := filepath.EvalSymlinks(filepath.Join(l.sys, node, "device"))
	if err != nil {
		return "", index
	}
	up := filepath.Dir(dir)
	vendor, product := read(up, "idVendor"), read(up, "idProduct")
	if vendor == "" || product == "" {
		return "", index
	}
	id = "usb-" + vendor + ":" + product
	if serial := read(up, "serial"); serial != "" {
		id += "-" + serial
	}
	// One with an infrared camera too has them in two interfaces.
	return id + "-" + read(dir, "bInterfaceNumber"), index
}

func (l linux) sandbox() string {
	if _, err := os.Stat("/.flatpak-info"); err == nil {
		return "Flatpak"
	}
	if os.Getenv("SNAP") != "" {
		return "Snap"
	}
	return ""
}

func (l linux) watch(changed func()) (stop func()) {
	fd, err := unix.InotifyInit1(unix.IN_CLOEXEC | unix.IN_NONBLOCK)
	if err != nil {
		return nil
	}
	// udev gives a new node its owner after it makes it: IN_ATTRIB.
	if _, err := unix.InotifyAddWatch(fd, l.dev, unix.IN_CREATE|unix.IN_ATTRIB|unix.IN_DELETE|unix.IN_ONLYDIR); err != nil {
		unix.Close(fd)
		return nil
	}
	f := os.NewFile(uintptr(fd), "inotify")
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := f.Read(buf)
			if err != nil {
				return
			}
			ours := false
			for b := buf[:n]; len(b) >= unix.SizeofInotifyEvent; {
				// The kernel pads the names so that the events are aligned.
				ev := (*unix.InotifyEvent)(unsafe.Pointer(&b[0]))
				_, node := number(unix.ByteSliceToString(b[unix.SizeofInotifyEvent:][:ev.Len]))
				ours = ours || node || ev.Mask&unix.IN_Q_OVERFLOW != 0
				b = b[unix.SizeofInotifyEvent+int(ev.Len):]
			}
			if ours {
				changed()
			}
		}
	}()
	return func() { f.Close() }
}

// node is an open /dev/video*. It is a descriptor and not an os.File, whose poller
// asks the kernel for events from the moment it opens: a driver that has read()
// too starts the camera for that (vb2_core_poll), and one that does not stream
// answers an error, which the poller keeps.
type node struct{ fd, event int }

func (l linux) open(name string) (file, error) {
	fd, err := ignoringEINTR(func() (int, error) {
		return unix.Open(filepath.Join(l.dev, name), unix.O_RDWR|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	})
	if err != nil {
		return nil, err
	}
	event, err := unix.Eventfd(0, unix.EFD_CLOEXEC|unix.EFD_NONBLOCK)
	if err != nil {
		unix.Close(fd)
		return nil, err
	}
	return &node{fd, event}, nil
}

// ignoringEINTR repeats f: Go's scheduler sends signals.
func ignoringEINTR(f func() (int, error)) (int, error) {
	for {
		if n, err := f(); err != unix.EINTR {
			return n, err
		}
	}
}

func (n *node) ioctl(req uintptr, arg unsafe.Pointer) error {
	_, err := ignoringEINTR(func() (int, error) {
		if _, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(n.fd), req, uintptr(arg)); errno != 0 {
			return 0, errno
		}
		return 0, nil
	})
	return err
}

func (n *node) mmap(offset int64, length int) ([]byte, error) {
	return unix.Mmap(n.fd, offset, length, unix.PROT_READ, unix.MAP_SHARED)
}

func (n *node) munmap(b []byte) error { return unix.Munmap(b) }

func (n *node) wait(d time.Duration) (int16, error) {
	fds := []unix.PollFd{{Fd: int32(n.fd), Events: unix.POLLIN}, {Fd: int32(n.event), Events: unix.POLLIN}}
	end := time.Now().Add(d)
	_, err := ignoringEINTR(func() (int, error) { return unix.Poll(fds, int(max(0, time.Until(end)).Milliseconds())) })
	return fds[0].Revents, err
}

func (n *node) wake() { unix.Write(n.event, []byte{1, 0, 0, 0, 0, 0, 0, 0}) }

func (n *node) close() {
	unix.Close(n.fd)
	unix.Close(n.event)
}
