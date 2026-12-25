//go:build linux

package pipewire

import (
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// client is what a fake server has of an app: its messages, and how to answer them.
type client struct {
	t  *testing.T
	nc *net.UnixConn
	in chan call
	// onCall sees each call, on the goroutine that reads them. It may be nil.
	onCall func(call)
}

// call is a method that the app called.
type call struct {
	id  uint32
	op  uint8
	seq uint32
	reader
}

func newClient(t *testing.T, nc *net.UnixConn, onCall func(call)) *client {
	c := &client{t: t, nc: nc, in: make(chan call, 100), onCall: onCall}
	t.Cleanup(func() { nc.Close() })
	return c
}

// read gives each message to onCall, until the app leaves.
func (c *client) read() {
	defer close(c.in)
	var all []byte
	buf := make([]byte, 64<<10)
	for {
		n, err := c.nc.Read(buf)
		if err != nil {
			return
		}
		all = append(all, buf[:n]...)
		for len(all) >= headerSize {
			word := order.Uint32(all[4:])
			end := headerSize + int(word&0xffffff)
			if len(all) < end {
				break
			}
			r := reader{b: append([]byte(nil), all[headerSize:end]...)}
			m := call{order.Uint32(all), uint8(word >> 24), order.Uint32(all[8:]), r.inside()}
			if m.err != nil {
				c.t.Errorf("a message that is no struct: %x", all[:end])
			}
			all = all[end:]
			if c.onCall != nil {
				c.onCall(m)
			} else {
				c.in <- m
			}
		}
	}
}

// next is the next call.
func (c *client) next() call {
	c.t.Helper()
	select {
	case m, ok := <-c.in:
		if !ok {
			c.t.Fatal("the app left")
		}
		return m
	case <-time.After(5 * time.Second):
		c.t.Fatal("the app calls nothing")
	}
	panic("unreachable")
}

// packet is an event as the bytes of its message.
func packet(id uint32, op uint8, fds int, args func(*builder)) []byte {
	var w builder
	w.u32(id, 0, 0, uint32(fds))
	mark := w.open(typeStruct)
	args(&w)
	w.close(mark)
	order.PutUint32(w.b[4:], uint32(op)<<24|uint32(len(w.b)-headerSize))
	return w.b
}

// send sends an event. An error is that of an app that left.
func (c *client) send(id uint32, op uint8, args func(*builder), fds ...int) {
	var oob []byte
	if len(fds) > 0 {
		oob = unix.UnixRights(fds...)
	}
	_, _, _ = c.nc.WriteMsgUnix(packet(id, op, len(fds), args), oob, nil)
}

// answer is the end of a sync.
func (c *client) answer(m call) {
	id, n := m.int(), m.int()
	c.send(idCore, coreDone, func(w *builder) { w.int(id, n) })
}

// fd writes the index of a descriptor.
func (w *builder) fd(i uint64) {
	w.u32(8, typeFd)
	w.b = order.AppendUint64(w.b, i)
}

// pair returns both ends of a connection.
func pair(t *testing.T) (app, server *net.UnixConn) {
	t.Helper()
	fds, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	var ends [2]*net.UnixConn
	for i, fd := range fds {
		f := os.NewFile(uintptr(fd), "")
		nc, err := net.FileConn(f)
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		ends[i] = nc.(*net.UnixConn)
		t.Cleanup(func() { nc.Close() })
	}
	return ends[0], ends[1]
}

// listen makes a socket where the apps of the test find a server, and calls accept with
// each that comes.
func listen(t *testing.T, accept func(*net.UnixConn)) (dir string, stop func()) {
	t.Helper()
	dir, err := os.MkdirTemp("", "tela-pw") // the path of a socket is short
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	home(t, dir)
	return dir, serve(t, dir, accept)
}

func serve(t *testing.T, dir string, accept func(*net.UnixConn)) (stop func()) {
	t.Helper()
	l, err := net.Listen("unix", filepath.Join(dir, "pipewire-0"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			nc, err := l.Accept()
			if err != nil {
				return
			}
			accept(nc.(*net.UnixConn))
		}
	}()
	return func() { l.Close() }
}

// home makes dir where the server is, so that no test finds the user's.
func home(t *testing.T, dir string) {
	t.Setenv("PIPEWIRE_REMOTE", "")
	t.Setenv("PIPEWIRE_RUNTIME_DIR", dir)
	t.Setenv("XDG_RUNTIME_DIR", dir)
}

// memfd returns a memory to share, and what it has.
func memfd(t *testing.T, size int) (fd int, b []byte) {
	t.Helper()
	fd, err := unix.MemfdCreate("tela-test", unix.MFD_CLOEXEC)
	if err != nil {
		t.Fatal(err)
	}
	if err := unix.Ftruncate(fd, int64(size)); err != nil {
		t.Fatal(err)
	}
	b, err = unix.Mmap(fd, 0, size, unix.PROT_READ|unix.PROT_WRITE, unix.MAP_SHARED)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = unix.Munmap(b)
		unix.Close(fd)
	})
	return fd, b
}
