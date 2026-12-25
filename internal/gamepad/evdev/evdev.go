//go:build linux

// Package evdev reads the gamepads of Linux from /dev/input/event* (ADR-407),
// without libudev: inotify tells what is plugged in, and whoever has logged in
// may open a gamepad, by the uaccess rule of udev. Other nodes cannot be opened,
// or are closed as soon as they say what they are.
//
// References: the kernel's Documentation/input/gamepad.rst, linux/input.h and
// drivers/input/evdev.c, and SDL's SDL_sysjoystick.c.
//
// A pad that does not follow the specification, as some generic ones do not, is
// not here or has its buttons elsewhere: there is no SDL_GameControllerDB.
package evdev

import (
	"cmp"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"

	"github.com/kuronosu/tela/internal/gamepad"
)

// lastID is of the process: a driver that opens later must not repeat an ID.
var lastID atomic.Uint64

type driver struct {
	sink    gamepad.Sink
	dir     string
	open    func(path string) (*node, error)
	inotify *os.File // nil: without hot-plug
	wg      sync.WaitGroup

	mu     sync.Mutex
	nodes  map[string]*pad // by name, "event3"; nil for one that is not a pad
	active bool
	closed bool
}

type pad struct {
	id   gamepad.ID
	node *node
	stream
}

// Open returns the driver, or nil where there are no input devices, as in a
// container.
func Open(sink gamepad.Sink) gamepad.Driver {
	if d := newDriver(sink, "/dev/input", openNode); d != nil {
		return d
	}
	return nil
}

func newDriver(sink gamepad.Sink, dir string, open func(string) (*node, error)) *driver {
	d := &driver{sink: sink, dir: dir, open: open, nodes: map[string]*pad{}}
	// The watch goes first, so that nothing falls between it and the scan.
	// Without one, as when the user has no inotify instances left, the pads that
	// are there still work.
	d.inotify = watchDir(dir)
	if !d.scan() {
		if d.inotify != nil {
			d.inotify.Close()
		}
		return nil
	}
	if d.inotify != nil {
		d.wg.Go(d.watch)
	}
	return d
}

func watchDir(dir string) *os.File {
	fd, err := unix.InotifyInit1(unix.IN_CLOEXEC | unix.IN_NONBLOCK)
	if err != nil {
		return nil
	}
	if _, err := unix.InotifyAddWatch(fd, dir, unix.IN_CREATE|unix.IN_ATTRIB|unix.IN_DELETE|unix.IN_ONLYDIR); err != nil {
		unix.Close(fd)
		return nil
	}
	return os.NewFile(uintptr(fd), "inotify")
}

// number returns the number of a node's name, event3.
func number(name string) (int, bool) {
	s, ok := strings.CutPrefix(name, "event")
	n, err := strconv.ParseUint(s, 10, 31)
	return int(n), ok && err == nil
}

// scan tries every node, in the order in which they were plugged in. It
// reports whether the directory can be read.
func (d *driver) scan() bool {
	entries, err := os.ReadDir(d.dir)
	if err != nil {
		return false
	}
	entries = slices.DeleteFunc(entries, func(e os.DirEntry) bool { _, ok := number(e.Name()); return !ok })
	slices.SortFunc(entries, func(a, b os.DirEntry) int {
		x, _ := number(a.Name())
		y, _ := number(b.Name())
		return cmp.Compare(x, y)
	})
	for _, e := range entries {
		d.try(e.Name())
	}
	return true
}

// watch follows the directory.
func (d *driver) watch() {
	buf := make([]byte, 4096)
	for {
		n, err := d.inotify.Read(buf)
		if err != nil {
			return
		}
		for b := buf[:n]; len(b) >= unix.SizeofInotifyEvent; {
			// The kernel pads the names so that the events are aligned.
			ev := (*unix.InotifyEvent)(unsafe.Pointer(&b[0]))
			name := b[unix.SizeofInotifyEvent:][:ev.Len]
			b = b[unix.SizeofInotifyEvent+int(ev.Len):]
			switch s := unix.ByteSliceToString(name); {
			case ev.Mask&unix.IN_Q_OVERFLOW != 0:
				d.scan()
			case ev.Mask&unix.IN_DELETE != 0:
				d.remove(s, nil)
			case ev.Mask&(unix.IN_CREATE|unix.IN_ATTRIB) != 0:
				// A new node cannot be opened until udev gives it its owner,
				// which is IN_ATTRIB.
				d.try(s)
			}
		}
	}
}

// try opens a node that it does not know yet, and keeps it if it is a pad. One
// that cannot be opened is tried again when its attributes change.
func (d *driver) try(name string) {
	if _, ok := number(name); !ok {
		return
	}
	d.mu.Lock()
	_, known := d.nodes[name]
	skip := known || d.closed
	d.mu.Unlock()
	if skip {
		return
	}
	n, err := d.open(filepath.Join(d.dir, name))
	if err != nil {
		return
	}
	c, err := n.caps()
	if err != nil {
		n.close()
		return
	}
	var p *pad
	if isPad(c) {
		p = &pad{id: gamepad.ID(lastID.Add(1)), node: n, stream: stream{layout: newLayout(c), keys: newBitset(numKeys)}}
	} else {
		n.close()
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		if p != nil {
			n.close() // nothing reads it yet
		}
		return
	}
	d.nodes[name] = p
	if p == nil {
		return
	}
	d.sink.Connected(p.id, c.name)
	d.listen(p)
	d.wg.Go(func() {
		n.read(&d.mu, func(events []event) {
			if d.active && !d.closed && d.nodes[name] == p {
				p.feed(events, p.sync, d.tell(p))
			}
		})
		d.remove(name, p)
		n.close()
	})
}

func (p *pad) sync() { p.node.sync(&p.stream) }

func (d *driver) tell(p *pad) func(gamepad.State) {
	return func(s gamepad.State) { d.sink.State(p.id, s) }
}

// listen makes p's events come or not, as the driver is active, and tells how
// it is held now. d.mu is held.
func (d *driver) listen(p *pad) {
	p.node.listen(d.active)
	if d.active {
		p.sync()
		p.stream.tell(d.tell(p))
	}
}

// remove forgets a node; with a pad, only if it is still that one.
func (d *driver) remove(name string, only *pad) {
	d.mu.Lock()
	p := d.nodes[name]
	if d.closed || only != nil && p != only {
		d.mu.Unlock()
		return
	}
	delete(d.nodes, name)
	if p != nil {
		d.sink.Disconnected(p.id)
	}
	d.mu.Unlock()
	if p != nil {
		p.node.close()
	}
}

// SetActive is Driver's. It tells the changes before it returns.
func (d *driver) SetActive(active bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.active = active
	for _, p := range d.nodes {
		if p != nil {
			d.listen(p)
		}
	}
}

// Rumble is Driver's.
func (d *driver) Rumble(id gamepad.ID, low, high float32, dur time.Duration) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, p := range d.nodes {
		if p != nil && p.id == id {
			p.node.rumble(low, high, dur)
		}
	}
}

// Close is Driver's.
func (d *driver) Close() {
	d.mu.Lock()
	d.closed = true
	nodes := d.nodes
	d.nodes = nil
	d.mu.Unlock()
	if d.inotify != nil {
		d.inotify.Close()
	}
	for _, p := range nodes {
		if p != nil {
			p.node.close()
		}
	}
	d.wg.Wait()
}
