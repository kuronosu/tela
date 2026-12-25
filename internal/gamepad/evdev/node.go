//go:build linux

package evdev

import (
	"bytes"
	"io"
	"math"
	"os"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

// event is struct input_event. Its time is two longs, also where time_t has 64
// bits on a 32-bit system.
type event struct {
	_     [2]uint
	Type  uint16
	Code  uint16
	Value int32
}

const eventSize = int(unsafe.Sizeof(event{}))

// effect is struct ff_effect with the rumble of its union.
type effect struct {
	Type            uint16
	ID              int16
	Direction       uint16
	TriggerButton   uint16
	TriggerInterval uint16
	Length, Delay   uint16 // ms; a length of 0 has no end
	_               uint16
	Strong, Weak    uint16
	_               [5]uint32
	_               uintptr // of the largest of the union, ff_periodic_effect
}

// absInfo is struct input_absinfo.
type absInfo struct{ Value, Min, Max, Fuzz, Flat, Resolution int32 }

// inputID is struct input_id.
type inputID struct{ Bus, Vendor, Product, Version uint16 }

// inputMask is struct input_mask.
type inputMask struct {
	Type, Size uint32
	Codes      uint64 // a pointer
}

// ior and iow are _IOR and _IOW of 'E', by asm-generic/ioctl.h: mips, ppc and
// sparc have other numbers, and no pads here.
func ior(nr, size uintptr) uintptr { return 2<<30 | size<<16 | 'E'<<8 | nr }
func iow(nr, size uintptr) uintptr { return 1<<30 | size<<16 | 'E'<<8 | nr }

const (
	nrID    = 0x02 // EVIOCGID
	nrName  = 0x06 // EVIOCGNAME
	nrProp  = 0x09 // EVIOCGPROP
	nrKey   = 0x18 // EVIOCGKEY
	nrBit   = 0x20 // EVIOCGBIT, plus the type
	nrAbs   = 0x40 // EVIOCGABS, plus the axis
	nrSetFF = 0x80 // EVIOCSFF
	nrMask  = 0x93 // EVIOCSMASK
)

// node is an open /dev/input/event*.
type node struct {
	f      *os.File
	conn   syscall.RawConn
	ioctl  func(req uintptr, arg unsafe.Pointer) error
	motors bool  // it has them, and is open for writing
	effect int16 // the kernel's id of the rumble, -1 before the first
}

// openNode opens a node. Reading is enough for a pad without its motors.
func openNode(path string) (*node, error) {
	motors := true
	f, err := os.OpenFile(path, os.O_RDWR|unix.O_NONBLOCK, 0)
	if err != nil {
		motors = false
		if f, err = os.OpenFile(path, os.O_RDONLY|unix.O_NONBLOCK, 0); err != nil {
			return nil, err
		}
	}
	return newNode(f, motors)
}

func newNode(f *os.File, motors bool) (*node, error) {
	conn, err := f.SyscallConn()
	if err != nil {
		f.Close()
		return nil, err
	}
	n := &node{f: f, conn: conn, motors: motors, effect: -1}
	n.ioctl = func(req uintptr, arg unsafe.Pointer) error {
		var errno unix.Errno
		err := conn.Control(func(fd uintptr) {
			for {
				// evdev gives EINTR when a signal comes while it waits for its
				// lock, and Go's scheduler sends signals.
				if _, _, errno = unix.Syscall(unix.SYS_IOCTL, fd, req, uintptr(arg)); errno != unix.EINTR {
					return
				}
			}
		})
		if err == nil && errno != 0 {
			err = errno
		}
		return err
	}
	return n, nil
}

// close also erases the rumble, which the kernel does for a file that closes.
// It waits for a read in progress, so no lock that read takes may be held.
func (n *node) close() { n.f.Close() }

// bits reads a set of n codes.
func (n *node) bits(nr uintptr, num int) (bitset, error) {
	b := newBitset(num)
	return b, n.ioctl(ior(nr, uintptr(len(b))*unsafe.Sizeof(b[0])), unsafe.Pointer(&b[0]))
}

func (n *node) caps() (*caps, error) {
	c := &caps{}
	var err error
	if c.keys, err = n.bits(nrBit+evKey, numKeys); err != nil {
		return nil, err
	}
	if c.rels, err = n.bits(nrBit+evRel, numRels); err != nil {
		return nil, err
	}
	if c.abs, err = n.bits(nrBit+evAbs, numAxes); err != nil {
		return nil, err
	}
	c.props, _ = n.bits(nrProp, numProps) // since Linux 2.6.38
	ff, err := n.bits(nrBit+evFF, numFF)
	n.motors = n.motors && err == nil && ff.has(ffRumble)
	for i := range c.ranges {
		if c.abs.has(i) {
			a := n.abs(i)
			c.ranges[i] = axisRange{a.Min, a.Max}
		}
	}
	var id inputID
	if err := n.ioctl(ior(nrID, unsafe.Sizeof(id)), unsafe.Pointer(&id)); err != nil {
		return nil, err
	}
	c.bus, c.vendor, c.product = id.Bus, id.Vendor, id.Product
	name := make([]byte, 256)
	if n.ioctl(ior(nrName, uintptr(len(name))), unsafe.Pointer(&name[0])) == nil {
		name, _, _ = bytes.Cut(name, []byte{0})
		c.name = strings.TrimSpace(strings.ToValidUTF8(string(name), ""))
	}
	if c.name == "" {
		c.name = "Gamepad"
	}
	return c, nil
}

// abs reads an axis; zeros if the device is gone, as the next read finds out.
func (n *node) abs(code int) (a absInfo) {
	n.ioctl(ior(nrAbs+uintptr(code), unsafe.Sizeof(a)), unsafe.Pointer(&a))
	return a
}

// sync reads the present state of the device. The kernel drops the events of
// keys that wait in the buffer; those of axes stay, and end in the same values.
func (n *node) sync(s *stream) {
	if keys, err := n.bits(nrKey, numKeys); err == nil {
		s.keys = keys
	}
	for _, i := range s.layout.abs {
		s.axes[i] = n.abs(i).Value
	}
}

// heard are the types of events that a pad is read for, one word of EV_CNT
// bits. It is a variable of the package for its address: inputMask holds it as
// a number.
var heard = [1]uint{1<<evKey | 1<<evAbs}

// listen says whether events come. Without them the kernel does not even wake
// the process, while the device stays open and its state right: a device that
// nobody has open stops, and the button held when it is opened again would come
// as a press. Before Linux 4.4 the events come and are dropped.
func (n *node) listen(on bool) {
	m := inputMask{Type: evSyn} // of types
	if on {
		m.Size = uint32(unsafe.Sizeof(heard))
		m.Codes = uint64(uintptr(unsafe.Pointer(&heard)))
	}
	n.ioctl(iow(nrMask, unsafe.Sizeof(m)), unsafe.Pointer(&m))
}

// read calls f with the events until the device goes or the node closes. The
// lock is held from before the events leave the kernel until f returns, so that
// a sync under it is never followed by events from before it.
func (n *node) read(lock sync.Locker, f func([]event)) error {
	buf := make([]event, 64)
	raw := unsafe.Slice((*byte)(unsafe.Pointer(&buf[0])), len(buf)*eventSize)
	once := func(fd uintptr) error {
		lock.Lock()
		defer lock.Unlock()
		k, err := unix.Read(int(fd), raw)
		if err == nil && k == 0 {
			err = io.EOF
		}
		if err == nil {
			f(buf[:k/eventSize])
		}
		return err
	}
	var err error
	closed := n.conn.Read(func(fd uintptr) bool {
		for {
			if err = once(fd); err != nil && err != unix.EINTR {
				return err != unix.EAGAIN
			}
		}
	})
	if closed != nil {
		return closed
	}
	return err
}

// rumble sets the motors for d.
func (n *node) rumble(low, high float32, d time.Duration) {
	if !n.motors {
		return
	}
	if d <= 0 || low <= 0 && high <= 0 {
		if n.effect >= 0 {
			n.play(0)
		}
		return
	}
	e := effect{Type: ffRumble, ID: n.effect, Strong: motor(low), Weak: motor(high)}
	// Never 0, which has no end; 0x7fff is the most that input.h allows.
	e.Length = uint16(max(1, min(d.Milliseconds(), math.MaxInt16)))
	if n.ioctl(iow(nrSetFF, unsafe.Sizeof(e)), unsafe.Pointer(&e)) != nil {
		return
	}
	n.effect = e.ID
	n.play(1)
}

func (n *node) play(times int32) {
	e := event{Type: evFF, Code: uint16(n.effect), Value: times}
	n.f.Write(unsafe.Slice((*byte)(unsafe.Pointer(&e)), eventSize))
}

func motor(v float32) uint16 { return uint16(math.Round(float64(max(0, min(v, 1))) * math.MaxUint16)) }
