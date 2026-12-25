//go:build linux

// The protocol is that of PipeWire's module-protocol-native, Copyright © 2018 Wim
// Taymans, under the MIT license. See THIRD_PARTY.md.

package pipewire

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"golang.org/x/sys/unix"
)

const (
	// headerSize is that of a message: the ID of its object, its opcode in the 8 high
	// bits of the size of its body, its number, and its number of descriptors.
	headerSize = 16
	// maxMessage and maxFds are what a message may have: the first is the most for a
	// POD (SPA_POD_MAX_SIZE), and the second more than any event of these has.
	maxMessage = 1 << 20
	maxFds     = 256

	// patience is how long the server may take to answer.
	patience = 5 * time.Second
)

// The objects that every connection has.
const (
	idCore   = 0
	idClient = 1
)

// The methods and events that are used, by object.
const (
	coreHello        = 1
	coreSync         = 2
	corePong         = 3
	coreGetRegistry  = 5
	coreCreateObject = 6

	coreDone      = 1
	corePing      = 2
	coreError     = 3
	coreRemoveID  = 4
	coreAddMem    = 6
	coreRemoveMem = 7

	clientUpdateProperties = 2

	registryBind         = 1
	registryGlobal       = 0
	registryGlobalRemove = 1

	nodeEnumParams = 2
	nodeInfo       = 0
	nodeParam      = 1
)

// errNone is a computer without a server.
var errNone = errors.New("no PipeWire is running")

// remoteError is an error of the server's about an object.
type remoteError struct {
	errno unix.Errno
	says  string
}

func (e *remoteError) Error() string {
	if e.says == "" {
		return e.errno.Error()
	}
	return e.says
}
func (e *remoteError) Unwrap() error { return e.errno }

// message is an event. Its descriptors are closed after it, but those that fd took.
type message struct {
	of uint32 // the ID of the object
	op uint8
	reader
	fds []int
}

// takeFd takes the descriptor of the next value, or -1 for none.
func (m *message) takeFd() int {
	i := m.fd()
	if m.err != nil || i == -1 {
		return -1
	}
	if i < 0 || i >= int64(len(m.fds)) || m.fds[i] < 0 {
		m.fail()
		return -1
	}
	fd := m.fds[i]
	m.fds[i] = -1
	return fd
}

// proxy is what the client has of an object of the server's. Its methods run on the
// goroutine of the connection, and must not wait for the server.
type proxy interface {
	// event reads an event: one that cannot be read, or a returned error, ends the
	// connection.
	event(m *message) error
	// refused is an error of the server's about the object.
	refused(err *remoteError)
}

// conn is a connection to a PipeWire. A goroutine reads it, blocked while the server
// has nothing to say.
type conn struct {
	nc *net.UnixConn

	wmu sync.Mutex // the writes
	seq uint32
	out builder

	mu      sync.Mutex
	proxies map[uint32]proxy
	last    uint32 // the last ID that a proxy got
	syncs   map[uint32]chan struct{}
	synced  uint32

	mem map[uint32]int // the memory that the server shares; of the reader

	done chan struct{} // closed when it ended, because of err
	err  error
}

// newConn introduces the app to the server at the other end of nc, which it owns.
func newConn(nc *net.UnixConn, props [][2]string) *conn {
	c := &conn{
		nc:      nc,
		proxies: map[uint32]proxy{},
		last:    idClient,
		syncs:   map[uint32]chan struct{}{},
		mem:     map[uint32]int{},
		done:    make(chan struct{}),
	}
	c.send(idCore, coreHello, func(w *builder) { w.int(4) }) // PW_VERSION_CORE
	c.send(idClient, clientUpdateProperties, func(w *builder) {
		mark := w.open(typeStruct)
		w.dict(props)
		w.close(mark)
	})
	go c.read()
	return c
}

// sockets are where the server listens: PIPEWIRE_REMOTE, a path or a name.
func sockets() []string {
	name := os.Getenv("PIPEWIRE_REMOTE")
	if name == "" {
		name = "pipewire-0"
	}
	if filepath.IsAbs(name) {
		return []string{name}
	}
	var list []string
	for _, v := range []string{"PIPEWIRE_RUNTIME_DIR", "XDG_RUNTIME_DIR"} {
		if dir := os.Getenv(v); dir != "" {
			list = append(list, filepath.Join(dir, name))
			break
		}
	}
	return append(list, filepath.Join("/run/pipewire", name)) // that of a system
}

// dial connects to the server of the user. Without one its error is errNone.
func dial(ctx context.Context) (*conn, error) {
	why := errNone
	for _, path := range sockets() {
		d := net.Dialer{Timeout: patience}
		nc, err := d.DialContext(ctx, "unix", path)
		if err == nil {
			return newConn(nc.(*net.UnixConn), about()), nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if !errors.Is(err, os.ErrNotExist) && !errors.Is(err, unix.ECONNREFUSED) {
			why = err
		}
	}
	return nil, why
}

// about is what the server and its tools know of the app.
func about() [][2]string {
	exe, _ := os.Executable()
	name := filepath.Base(exe)
	return [][2]string{
		{"application.name", name},
		{"application.process.binary", name},
		{"application.process.id", strconv.Itoa(os.Getpid())},
	}
}

// send writes a message with a struct of what args writes. If it cannot, the
// connection ends.
func (c *conn) send(id uint32, op uint8, args func(*builder)) {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	c.write(id, op, args)
}

// write is send, with c.wmu held.
func (c *conn) write(id uint32, op uint8, args func(*builder)) {
	w := &c.out
	w.b = w.b[:0]
	w.u32(id, 0, c.seq, 0)
	mark := w.open(typeStruct)
	args(w)
	w.close(mark)
	order.PutUint32(w.b[4:], uint32(op)<<24|uint32(len(w.b)-headerSize))
	c.seq = (c.seq + 1) & 0x3fffffff
	_ = c.nc.SetWriteDeadline(time.Now().Add(patience))
	if _, err := c.nc.Write(w.b); err != nil {
		c.nc.Close() // the reader tells everyone
	}
}

// create asks the server for a new object, whose ID the call writes the last.
func (c *conn) create(id uint32, op uint8, p proxy, args func(*builder)) uint32 {
	c.wmu.Lock() // the IDs have to reach the server in their order
	defer c.wmu.Unlock()
	c.mu.Lock()
	c.last++
	made := c.last
	c.proxies[made] = p
	c.mu.Unlock()
	c.write(id, op, func(w *builder) {
		args(w)
		w.int(made)
	})
	return made
}

// sync waits until the server has read what was sent, and its events were handled.
func (c *conn) sync(ctx context.Context) error {
	done := make(chan struct{})
	c.mu.Lock()
	c.synced++
	n := c.synced
	c.syncs[n] = done
	c.mu.Unlock()
	c.send(idCore, coreSync, func(w *builder) { w.int(idCore, n) })
	ctx, cancel := context.WithTimeoutCause(ctx, patience, errors.New("PipeWire does not answer"))
	defer cancel()
	select {
	case <-done:
		return nil
	case <-c.done:
		return c.err
	case <-ctx.Done():
		return context.Cause(ctx)
	}
}

// close ends the connection, and with it what the server has of it. It does not wait
// for the reader.
func (c *conn) close() { c.nc.Close() }

// read handles the events until the connection ends.
func (c *conn) read() {
	var fds []int
	err := c.events(&fds)
	c.nc.Close()
	closeAll(fds)
	for _, fd := range c.mem {
		unix.Close(fd)
	}
	if errors.Is(err, net.ErrClosed) {
		err = net.ErrClosed
	}
	c.err = fmt.Errorf("the connection to PipeWire ended: %w", err)
	close(c.done)
}

func closeAll(fds []int) {
	for _, fd := range fds {
		if fd >= 0 {
			unix.Close(fd)
		}
	}
}

func (c *conn) events(fds *[]int) error {
	buf := make([]byte, 0, 16<<10)
	oob := make([]byte, unix.CmsgSpace(4*maxFds))
	for {
		b := buf
		for len(b) >= headerSize {
			word := order.Uint32(b[4:])
			size, n := int(word&0xffffff), order.Uint32(b[12:])
			if size > maxMessage || n > maxFds {
				return fmt.Errorf("a message of %d bytes and %d descriptors", size, n)
			}
			if len(b) < headerSize+size {
				break
			}
			// A descriptor comes with the first byte of its message, or before.
			if int(n) > len(*fds) {
				return errors.New("a message without its descriptors")
			}
			m := &message{of: order.Uint32(b), op: uint8(word >> 24), reader: reader{b: b[headerSize:][:size]}, fds: (*fds)[:n:n]}
			*fds = (*fds)[n:]
			err := c.handle(m)
			closeAll(m.fds)
			if err != nil {
				return err
			}
			b = b[headerSize+size:]
		}
		buf = buf[:copy(buf[:cap(buf)], b)]
		if len(buf) == cap(buf) {
			buf = append(make([]byte, 0, 2*cap(buf)), buf...)
		}
		n, oobn, flags, _, err := c.nc.ReadMsgUnix(buf[len(buf):cap(buf)], oob)
		if err := takeFds(fds, oob[:oobn]); err != nil {
			return err
		}
		if err != nil {
			return err
		}
		if n == 0 {
			return errors.New("the server left")
		}
		if flags&unix.MSG_CTRUNC != 0 || len(*fds) > maxFds {
			return errors.New("too many descriptors")
		}
		buf = buf[:len(buf)+n]
	}
}

// takeFds adds the descriptors of a read.
func takeFds(fds *[]int, oob []byte) error {
	if len(oob) == 0 {
		return nil
	}
	msgs, err := unix.ParseSocketControlMessage(oob)
	if err != nil {
		return err
	}
	for i := range msgs {
		if got, err := unix.ParseUnixRights(&msgs[i]); err == nil {
			*fds = append(*fds, got...)
		}
	}
	return nil
}

// handle gives an event to its object. Those of the client and of what is not known
// say nothing that is needed. The body is a struct; what a newer server puts after it
// is not read.
func (c *conn) handle(m *message) error {
	m.reader = m.inside()
	if m.err != nil {
		return m.err
	}
	if m.of == idCore {
		return c.core(m)
	}
	c.mu.Lock()
	p := c.proxies[m.of]
	c.mu.Unlock()
	if p == nil {
		return nil
	}
	if err := p.event(m); err != nil {
		return err
	}
	return m.err
}

func (c *conn) core(m *message) error {
	switch m.op {
	case coreDone:
		_, n := m.int(), m.int()
		c.mu.Lock()
		if done := c.syncs[n]; done != nil && m.err == nil {
			close(done)
			delete(c.syncs, n)
		}
		c.mu.Unlock()
	case corePing:
		id, n := m.int(), m.int()
		c.send(idCore, corePong, func(w *builder) { w.int(id, n) })
	case coreError:
		id, _, res, says := m.int(), m.int(), int32(m.int()), m.string()
		c.mu.Lock()
		p := c.proxies[id]
		c.mu.Unlock()
		err := &remoteError{unix.Errno(-res), says}
		if p != nil && m.err == nil {
			p.refused(err)
		} else if id == idCore {
			return err
		}
	case coreRemoveID:
		// The ID is free again, but none is used twice.
		c.mu.Lock()
		delete(c.proxies, m.int())
		c.mu.Unlock()
	case coreAddMem:
		id, _, fd := m.int(), m.id(), m.takeFd()
		if fd < 0 || len(c.mem) >= maxMem {
			return errors.New("memory that cannot be used")
		}
		if old, ok := c.mem[id]; ok {
			unix.Close(old)
		}
		c.mem[id] = fd
	case coreRemoveMem:
		if id := m.int(); m.err == nil {
			if fd, ok := c.mem[id]; ok {
				unix.Close(fd)
				delete(c.mem, id)
			}
		}
	}
	return m.err
}

// maxMem is how many pieces of memory the server may share at a time. A stream has one
// for each buffer, and a few more.
const maxMem = 512
