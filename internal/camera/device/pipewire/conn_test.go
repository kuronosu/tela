//go:build linux

package pipewire

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// connect returns a connection to a fake server, which reads its first two messages.
func connect(t *testing.T) (*conn, *client) {
	t.Helper()
	app, server := pair(t)
	c := newConn(app, [][2]string{{"application.name", "test"}})
	t.Cleanup(func() {
		c.close()
		<-c.done
	})
	s := newClient(t, server, nil)
	go s.read()
	if m := s.next(); m.id != idCore || m.op != coreHello || m.int() != 4 {
		t.Fatalf("the first message is %+v", m)
	}
	if m := s.next(); m.id != idClient || m.op != clientUpdateProperties || m.seq != 1 || m.dict()["application.name"] != "test" {
		t.Fatalf("the second message is %+v", m)
	}
	return c, s
}

func TestHello(t *testing.T) {
	app, server := pair(t)
	c := newConn(app, nil)
	defer c.close()
	got := make([]byte, 40)
	if _, err := server.Read(got); err != nil {
		t.Fatal(err)
	}
	// The object 0, the method 1 with 24 bytes, the number 0, no descriptors, and a
	// struct with the int 4.
	const want = "00000000" + "18000001" + "00000000" + "00000000" +
		"10000000" + "0e000000" + "04000000" + "04000000" + "04000000" + "00000000"
	if hex.EncodeToString(got) != want {
		t.Errorf("%x, want %s", got, want)
	}
}

// ended waits for the end of a connection, and returns why.
func ended(t *testing.T, c *conn) error {
	t.Helper()
	select {
	case <-c.done:
		return c.err
	case <-time.After(5 * time.Second):
		t.Fatal("the connection goes on")
		return nil
	}
}

func TestSync(t *testing.T) {
	c, s := connect(t)
	s.send(idCore, corePing, func(w *builder) { w.int(7, 8) })
	if m := s.next(); m.op != corePong || m.int() != 7 || m.int() != 8 {
		t.Errorf("no pong: %+v", m)
	}
	done := make(chan error)
	go func() { done <- c.sync(context.Background()) }()
	m := s.next()
	if m.op != coreSync {
		t.Fatalf("no sync: %+v", m)
	}
	s.send(idCore, coreDone, func(w *builder) { w.int(0, 99) }) // of nobody
	s.answer(m)
	if err := <-done; err != nil {
		t.Error(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := c.sync(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("a sync that was cancelled: %v", err)
	}
	s.next() // the one that was cancelled
	go func() { done <- c.sync(context.Background()) }()
	s.next()
	s.nc.Close()
	if err := <-done; err == nil {
		t.Error("a sync with a server that left")
	}
	if err := c.sync(context.Background()); err == nil {
		t.Error("a sync after the end")
	}
}

// heard is a proxy that keeps its events.
type heard struct {
	mu   sync.Mutex
	got  []string
	fds  []int
	errs []error
	new  chan struct{}
}

func (h *heard) event(m *message) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.got = append(h.got, m.string())
	if m.op == 1 {
		h.fds = append(h.fds, m.takeFd())
	}
	h.new <- struct{}{}
	return nil
}

func (h *heard) refused(err *remoteError) {
	h.errs = append(h.errs, err)
	h.new <- struct{}{}
}

func (h *heard) wait(t *testing.T) {
	t.Helper()
	select {
	case <-h.new:
	case <-time.After(5 * time.Second):
		t.Fatal("no event")
	}
}

func TestEvents(t *testing.T) {
	c, s := connect(t)
	h := &heard{new: make(chan struct{}, 10)}
	id := c.create(idCore, coreGetRegistry, h, func(w *builder) { w.int(3) })
	if m := s.next(); id != 2 || m.op != coreGetRegistry || m.int() != 3 || m.int() != id {
		t.Fatalf("the call of a new object, %d: %+v", id, m)
	}

	// Two messages in one write, and one in many, with a long string.
	long := strings.Repeat("long ", 20000)
	text := func(s string) func(*builder) { return func(w *builder) { w.string(s) } }
	both := append(packet(id, 0, 0, text("one")), packet(id, 0, 0, text("two"))...)
	_, _ = s.nc.Write(append(both, packet(77, 0, 0, text("of nobody"))...))
	b := packet(id, 0, 0, text(long))
	for len(b) > 0 {
		n := min(7001, len(b))
		_, _ = s.nc.Write(b[:n])
		b = b[n:]
	}
	for range 3 {
		h.wait(t)
	}
	h.mu.Lock()
	if len(h.got) != 3 || h.got[0] != "one" || h.got[1] != "two" || h.got[2] != long {
		t.Errorf("%d events: %.40q", len(h.got), h.got)
	}
	h.mu.Unlock()

	// Descriptors: each message gets its own.
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	oob := unix.UnixRights(int(w.Fd()), int(r.Fd()))
	with := func(name string) []byte {
		return packet(id, 1, 1, func(w *builder) {
			w.string(name)
			w.fd(0)
		})
	}
	_, _, _ = s.nc.WriteMsgUnix(append(with("w"), with("r")...), oob, nil)
	h.wait(t)
	h.wait(t)
	w.Close()
	if len(h.fds) != 2 || h.fds[0] < 0 || h.fds[1] < 0 {
		t.Fatalf("the descriptors %v", h.fds)
	}
	_, _ = unix.Write(h.fds[0], []byte("hello"))
	got := make([]byte, 5)
	_, _ = r.Read(got)
	if string(got) != "hello" {
		t.Errorf("%q came through the first descriptor", got)
	}
	closeAll(h.fds)

	// Errors.
	s.send(idCore, coreError, func(w *builder) {
		w.int(id, 0, uint32(0xffffffff-uint32(unix.EBUSY)+1))
		w.string("it is busy")
	})
	h.wait(t)
	if len(h.errs) != 1 || !errors.Is(h.errs[0], unix.EBUSY) || h.errs[0].Error() != "it is busy" {
		t.Errorf("the errors %v", h.errs)
	}
	s.send(idCore, coreError, func(w *builder) {
		w.int(idCore, 0, uint32(0xffffffff-uint32(unix.EPROTO)+1))
		w.string("go away")
	})
	if err := ended(t, c); !errors.Is(err, unix.EPROTO) {
		t.Errorf("the error of the connection: %v", err)
	}
}

// TestHostile sends what no server does: each ends the connection.
func TestHostile(t *testing.T) {
	head := func(id, word, fds uint32) []byte {
		var w builder
		w.u32(id, word, 0, fds)
		return w.b
	}
	for name, b := range map[string][]byte{
		"a message that is too long":       head(0, 0xffffff, 0),
		"too many descriptors":             head(0, 16, maxFds+1),
		"descriptors that did not come":    packet(idCore, corePing, 1, func(w *builder) { w.int(1, 1) }),
		"no struct":                        append(head(0, 8, 0), 4, 0, 0, 0, 4, 0, 0, 0),
		"a struct longer than its message": append(head(0, 8, 0), 9, 0, 0, 0, typeStruct, 0, 0, 0),
		"an empty message":                 head(0, uint32(coreDone)<<24, 0),
		"another type":                     packet(idCore, corePing, 0, func(w *builder) { w.string("1") }),
		"memory without its descriptor": packet(idCore, coreAddMem, 0, func(w *builder) {
			w.int(1)
			w.id(dataMemFd)
			w.fd(0)
			w.int(0)
		}),
	} {
		t.Run(name, func(t *testing.T) {
			c, s := connect(t)
			_, _ = s.nc.Write(b)
			t.Log(ended(t, c))
		})
	}
}

// own is a call that runs on the goroutine of the connection.
type own func()

func (f own) event(*message) error { f(); return nil }
func (own) refused(*remoteError)   {}

func TestMemory(t *testing.T) {
	c, s := connect(t)
	page := os.Getpagesize()
	fd, b := memfd(t, 2*page)
	for i := range b {
		b[i] = byte(i / 8)
	}
	s.send(idCore, coreAddMem, func(w *builder) {
		w.int(5)
		w.id(dataMemFd)
		w.fd(0)
		w.int(0)
	}, fd)
	do := func(f func()) {
		t.Helper()
		done := make(chan struct{})
		id := c.create(idCore, coreGetRegistry, own(func() { f(); close(done) }), func(w *builder) { w.int(3) })
		s.next()
		s.send(id, 0, func(*builder) {})
		select {
		case <-done:
		case <-c.done:
			t.Fatal(c.err)
		}
	}
	do(func() {
		m, err := c.memory(5, uint32(page)+16, 64, true)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(m.b[:64], b[page+16:][:64]) {
			t.Errorf("%x, want %x", m.b[:64], b[page+16:][:64])
		}
		word(m.b, 0).Store(0x01020304)
		if order.Uint32(b[page+16:]) != 0x01020304 {
			t.Error("what is written does not come")
		}
		m.free()
		m.free()
		for _, bad := range [][3]uint32{{6, 0, 8}, {5, 0, 0}, {5, 0, uint32(2*page) + 1}, {5, uint32(2 * page), 1}, {5, 0xfffffff0, 0xfffffff0}} {
			if m, err := c.memory(bad[0], bad[1], bad[2], false); err == nil {
				t.Errorf("%v was mapped", bad)
				m.free()
			}
		}
	})
	s.send(idCore, coreRemoveMem, func(w *builder) { w.int(5) })
	do(func() {
		if _, err := c.memory(5, 0, 8, false); err == nil {
			t.Error("a memory that was taken away")
		}
	})
}

func TestNoServer(t *testing.T) {
	dir := t.TempDir()
	home(t, dir)
	if got := sockets(); len(got) != 2 || got[0] != dir+"/pipewire-0" {
		t.Errorf("the sockets %v", got)
	}
	t.Setenv("PIPEWIRE_REMOTE", dir+"/other")
	if got := sockets(); len(got) != 1 || got[0] != dir+"/other" {
		t.Errorf("the socket of PIPEWIRE_REMOTE %v", got)
	}
	if _, err := dial(context.Background()); !errors.Is(err, errNone) {
		t.Errorf("without a server: %v", err)
	}
}
