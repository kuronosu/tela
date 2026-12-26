//go:build linux

package pipewire

import (
	"bytes"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/kuronosu/tela/internal/camera/device"
)

// server is a PipeWire in the test, with its session manager and its cameras.
type server struct {
	t    *testing.T
	dir  string
	stop func()

	mu      sync.Mutex
	cams    map[uint32]*cam
	clients map[*app]bool
	// link is called when an app has a port, on the goroutine that reads it.
	link func(*app)
}

// cam is a camera of a server.
type cam struct {
	props   [][2]string // of its global
	more    [][2]string // of its info
	formats [][]byte
}

// app is an app that is connected to it.
type app struct {
	*client
	s        *server
	registry uint32
	bound    map[uint32]uint32 // the proxy of each camera
	node     uint32            // its stream
	props    map[string]string
	offers   []object // the formats of its port
	stream   *stream  // what the test opened, if it needs it

	shared  uint32 // the pieces of memory
	act     []byte // the activation of the stream
	wake    int
	lead    []byte // and that of the camera
	leads   int
	io      []byte
	regions [][]byte // the first memory of each buffer
	parts   [][][]byte
}

func newServer(t *testing.T, cams map[uint32]*cam) *server {
	t.Helper()
	s := &server{t: t, cams: cams, clients: map[*app]bool{}}
	s.dir, s.stop = listen(t, s.accept)
	return s
}

// front is a camera that libcamera would give.
func front(formats ...[]byte) *cam {
	return &cam{
		props:   [][2]string{{"object.serial", "77"}, {"node.name", "cam"}, {"node.description", "A camera"}, {"media.class", "Video/Source"}, {"media.role", "Camera"}},
		more:    [][2]string{{"device.api", "libcamera"}, {"api.libcamera.location", "front"}},
		formats: formats,
	}
}

func (s *server) accept(nc *net.UnixConn) {
	a := &app{s: s, bound: map[uint32]uint32{}}
	a.client = newClient(s.t, nc, a.call)
	s.mu.Lock()
	s.clients[a] = true
	s.mu.Unlock()
	go func() {
		a.read()
		s.mu.Lock()
		delete(s.clients, a)
		s.mu.Unlock()
	}()
}

// each calls f with each app that follows the cameras.
func (s *server) each(f func(*app)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for a := range s.clients {
		if a.registry != 0 {
			f(a)
		}
	}
}

func (s *server) add(id uint32, c *cam) {
	s.mu.Lock()
	s.cams[id] = c
	s.mu.Unlock()
	s.each(func(a *app) { a.global(id, c) })
}

func (s *server) remove(id uint32) {
	s.mu.Lock()
	delete(s.cams, id)
	s.mu.Unlock()
	s.each(func(a *app) { a.send(a.registry, registryGlobalRemove, func(w *builder) { w.int(id) }) })
}

func (a *app) global(id uint32, c *cam) {
	a.send(a.registry, registryGlobal, func(w *builder) {
		w.int(id, 0x1c0)
		w.string(interfaceNode)
		w.int(3)
		mark := w.open(typeStruct)
		w.dict(c.props)
		w.close(mark)
	})
}

// info sends that of a camera.
func (a *app) info(id uint32, state int32, why string) {
	c := a.s.cams[id]
	a.send(a.bound[id], nodeInfo, func(w *builder) {
		w.int(id, 0, 1)
		w.long(7)
		w.int(0, 1)
		w.id(uint32(state))
		if why == "" {
			w.none()
		} else {
			w.string(why)
		}
		mark := w.open(typeStruct)
		w.dict(append(c.props[:len(c.props):len(c.props)], c.more...))
		w.close(mark)
		mark = w.open(typeStruct)
		w.int(0)
		w.close(mark)
	})
}

// call answers a method.
func (a *app) call(m call) {
	a.s.mu.Lock()
	defer a.s.mu.Unlock()
	switch {
	case m.id == idCore && m.op == coreSync:
		a.answer(m)
	case m.id == idCore && m.op == coreGetRegistry:
		m.int()
		a.registry = m.int()
		for id, c := range a.s.cams {
			a.global(id, c)
		}
	case m.id == idCore && m.op == coreCreateObject:
		if f := m.string(); f != "client-node" {
			a.t.Errorf("an object of %q", f)
		}
		_, _ = m.string(), m.int()
		a.props = m.dict()
		a.node = m.int()
	case a.registry != 0 && m.id == a.registry:
		id := m.int()
		_, _ = m.string(), m.int()
		a.bound[id] = m.int()
		if a.s.cams[id] != nil {
			a.info(id, 1, "")
		}
	case m.op == nodeEnumParams && m.id != a.node:
		for id, proxy := range a.bound {
			if proxy != m.id {
				continue
			}
			for i, f := range a.s.cams[id].formats {
				a.send(proxy, nodeParam, func(w *builder) {
					w.int(1)
					w.id(paramEnumFormat)
					w.int(uint32(i), uint32(i+1))
					w.b = append(w.b, f...)
				})
			}
		}
	case m.id == a.node && m.op == clientNodePortUpdate && a.offers == nil:
		m.int()
		m.int()
		m.int()
		for range m.int() {
			if o := m.object(); o.id == paramEnumFormat {
				a.offers = append(a.offers, o)
			}
		}
		if m.err != nil {
			a.t.Errorf("the port cannot be read: %v", m.err)
		}
		if a.s.link != nil {
			a.s.link(a)
		}
	}
}

// share gives the app a memory, and returns its number.
func (a *app) share(size int) (id uint32, b []byte) {
	fd, b := memfd(a.t, size)
	id = a.shared
	a.shared++
	a.send(idCore, coreAddMem, func(w *builder) {
		w.int(id)
		w.id(dataMemFd)
		w.fd(0)
		w.int(3)
	}, fd)
	return id, b
}

func eventfd(t *testing.T) int {
	fd, err := unix.Eventfd(0, unix.EFD_CLOEXEC|unix.EFD_NONBLOCK)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { unix.Close(fd) })
	return fd
}

const (
	activationWhole = 2312
	leader          = 55 // the ID of the node of the camera
)

// graph puts the stream in a graph that the camera leads.
func (a *app) graph() {
	var id uint32
	id, a.act = a.share(activationWhole)
	word(a.act, activationStatus).Store(statusInactive)
	word(a.act, activationServerVersion).Store(1)
	a.wake = eventfd(a.t)
	a.send(a.node, clientNodeTransport, func(w *builder) {
		w.fd(1)
		w.fd(0)
		w.int(id, 0, activationWhole)
	}, eventfd(a.t), a.wake)
	id, a.lead = a.share(activationWhole)
	word(a.lead, activationServerVersion).Store(1)
	word(a.lead, activationSize+positionDriver).Store(leader)
	a.leads = eventfd(a.t)
	a.send(a.node, clientNodeSetActivation, func(w *builder) {
		w.int(leader)
		w.fd(0)
		w.int(id, 0, activationWhole)
	}, a.leads)
	a.send(a.node, clientNodeSetIO, func(w *builder) {
		w.id(ioPosition)
		w.int(id, activationSize, 1000)
	})
}

// format sets that of the port, or none.
func (a *app) format(pod []byte) {
	a.send(a.node, clientNodePortSetParam, func(w *builder) {
		w.int(0, 0)
		w.id(paramFormat)
		w.int(0)
		if pod == nil {
			w.none()
		}
		w.b = append(w.b, pod...)
	})
}

// buffers gives the port n, each with a header and with parts of some sizes.
func (a *app) buffers(n int, sizes ...int) {
	const header = 32 + 8 // two metas
	type memory struct{ id, size uint32 }
	var list [][]memory
	a.regions, a.parts = nil, nil
	for range n {
		size := header + chunkSize*len(sizes)
		id, region := a.share(size)
		all := []memory{{id, uint32(size)}}
		a.regions = append(a.regions, region)
		var parts [][]byte
		for _, s := range sizes {
			id, b := a.share(s)
			all = append(all, memory{id, uint32(s)})
			parts = append(parts, b)
		}
		a.parts = append(a.parts, parts)
		list = append(list, all)
	}
	a.send(a.node, clientNodePortUseBuffers, func(w *builder) {
		w.int(0, 0, 0, 0, uint32(n))
		for _, b := range list {
			w.int(b[0].id, 0, b[0].size, 2)
			w.id(1)
			w.int(32)
			w.id(metaTurn)
			w.int(4)
			w.int(uint32(len(b) - 1))
			for _, p := range b[1:] {
				w.id(dataMemID)
				w.int(p.id, 1, 0, p.size)
			}
		}
	})
	id, io := a.share(ioBuffersSize)
	a.io = io
	a.send(a.node, clientNodePortSetIO, func(w *builder) {
		w.int(0, 0, 0)
		w.id(ioBuffers)
		w.int(id, 0, ioBuffersSize)
	})
}

func (a *app) command(id uint32) {
	a.send(a.node, clientNodeCommand, func(w *builder) {
		w.close(w.open(typeObject, commandNode, id))
	})
}

// started waits until the stream is ready for its turn.
func (a *app) started() {
	waitFor(a.t, "the node to start", func() bool {
		return word(a.act, activationStatus).Load() == statusFinished && word(a.act, activationDriver).Load() == leader
	})
}

// shoot gives the picture of a buffer, whose parts have rows of some strides, and waits
// for the turn of the stream to end.
func (a *app) shoot(n int, flags uint32, strides ...int) {
	a.t.Helper()
	for i, s := range strides {
		at := a.regions[n][40+i*chunkSize:]
		word(at, 0).Store(0)
		word(at, 4).Store(uint32(len(a.parts[n][i])))
		word(at, 8).Store(uint32(int32(s)))
		word(at, 12).Store(flags)
	}
	word(a.io, 4).Store(uint32(n))
	word(a.io, 0).Store(ioHaveData)
	if !a.turn() {
		a.t.Fatal("the stream did not take its turn")
	}
	if got := word(a.io, 0).Load(); got != ioNeedData {
		a.t.Errorf("the status of the buffers is %d", got)
	}
}

// turn gives the stream one, and returns whether it woke the camera after it.
func (a *app) turn() bool {
	word(a.lead, activationPending).Store(1)
	word(a.lead, activationStatus).Store(statusNotTriggered)
	word(a.act, activationStatus).Store(statusTriggered)
	_, _ = unix.Write(a.wake, order.AppendUint64(nil, 1))
	return a.woken()
}

func (a *app) woken() bool {
	poll := []unix.PollFd{{Fd: int32(a.leads), Events: unix.POLLIN}}
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); {
		if n, _ := unix.Poll(poll, 100); n > 0 {
			var b [8]byte
			_, _ = unix.Read(a.leads, b[:])
			return word(a.lead, activationStatus).Load() == statusTriggered
		}
	}
	return false
}

// is writes a format with one of each value.
func is(id, code, width, height uint32, more ...uint32) []byte {
	var w builder
	mark := w.open(typeObject, objectFormat, id)
	w.prop(formatMediaType)
	w.id(mediaVideo)
	w.prop(formatMediaSubtype)
	if code == 0 {
		w.id(subtypeMJPG)
	} else {
		w.id(subtypeRaw)
		w.prop(formatVideo)
		w.id(code)
	}
	w.prop(formatSize)
	w.pair(typeRectangle, width, height)
	w.prop(formatRate)
	w.pair(typeFraction, 30, 1)
	for i := 0; i+1 < len(more); i += 2 { // the colors
		w.prop(more[i])
		w.id(more[i+1])
	}
	w.close(mark)
	return w.b
}

// shots gets what a stream gives.
type shots struct {
	frames chan device.Frame
	failed chan error
	n      atomic.Int32
}

func (s *shots) config() device.Config {
	return device.Config{
		Frame: func(f device.Frame) {
			s.n.Add(1)
			select {
			case s.frames <- f:
			default:
				f.Done()
			}
		},
		Failed: func(err error) { s.failed <- err },
	}
}

func newShots() *shots {
	return &shots{frames: make(chan device.Frame, 10), failed: make(chan error, 2)}
}

func (s *shots) next(t *testing.T) *device.Frame {
	t.Helper()
	select {
	case f := <-s.frames:
		return &f
	case err := <-s.failed:
		t.Fatalf("the stream ended: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("no picture")
	}
	panic("unreachable")
}

func (s *shots) end(t *testing.T) error {
	t.Helper()
	select {
	case err := <-s.failed:
		return err
	case <-time.After(5 * time.Second):
		t.Fatal("the stream did not end")
		return nil
	}
}

func fill(b []byte, v ...byte) { copy(b, bytes.Repeat(v, len(b)/len(v)+1)) }
