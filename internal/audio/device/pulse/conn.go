//go:build linux

package pulse

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// callTimeout is how long a reply may take.
	callTimeout = 5 * time.Second
	// createTimeout is how long opening a stream may take: PipeWire answers
	// when its session manager has linked the stream to a device.
	// reopenTimeout is the same while other streams wait for their turn.
	createTimeout = 10 * time.Second
	reopenTimeout = 3 * time.Second
	// writeTimeout ends the connection to a server that does not read.
	writeTimeout = 5 * time.Second
)

var (
	// errLost is a connection that ended.
	errLost = errors.New("the connection to the sound server was lost")
	// errTimeout is a server that does not answer.
	errTimeout = errors.New("the sound server does not answer")
)

// reply takes the answer to a request, on the reader's goroutine: its
// message, or the error, the server's or that of the connection.
type reply func(*message, error)

// conn is a connection to a sound server. One goroutine reads it, blocked
// while the server has nothing to say, and calls replies and the methods of
// the streams; those must not wait for anything.
type conn struct {
	nc      net.Conn
	version atomic.Uint32
	// subscribed is called for an event about the devices, and lost once,
	// when the connection ends. Both are set before anything needs them,
	// by setHandlers.
	subscribed func()
	lost       func()

	wmu sync.Mutex // the writes, and out
	out packet

	mu      sync.Mutex
	err     error // why it ended
	tag     uint32
	pending map[uint32]reply
	// The streams by channel. The two directions count their own.
	outputs, inputs map[uint32]*stream
}

func newConn(nc net.Conn) *conn {
	c := &conn{
		nc:      nc,
		pending: map[uint32]reply{},
		outputs: map[uint32]*stream{},
		inputs:  map[uint32]*stream{},
	}
	c.version.Store(minVersion)
	go c.read()
	return c
}

// setHandlers sets what hears of the connection. It returns false if it ended
// before: lost will not be called.
func (c *conn) setHandlers(subscribed, lost func()) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err != nil {
		return false
	}
	c.subscribed, c.lost = subscribed, lost
	return true
}

func (c *conn) alive() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.err == nil
}

// send writes a request. on, which may be nil, gets its reply, or an error
// when the connection ends or has ended. args writes its arguments.
func (c *conn) send(cmd uint32, args func(*packet), on reply) {
	c.wmu.Lock()
	c.mu.Lock()
	err := c.err
	c.tag = (c.tag + 1) & 0x7FFFFFFF // never the server's own tag, 0xFFFFFFFF
	tag := c.tag
	if err == nil && on != nil {
		c.pending[tag] = on
	}
	c.mu.Unlock()
	if err == nil {
		c.out.reset()
		c.out.u32(cmd)
		c.out.u32(tag)
		args(&c.out)
		c.out.finish(controlChannel)
		c.write(c.out.b)
	}
	c.wmu.Unlock()
	if err != nil && on != nil {
		on(nil, err)
	}
}

// sendSamples writes a message of samples: b has room for the header before
// them. They replace the last back bytes that were sent.
func (c *conn) sendSamples(channel uint32, b []byte, back int) {
	putHeader(b, channel)
	putOffset(b, -int64(back))
	c.wmu.Lock()
	c.write(b)
	c.wmu.Unlock()
}

// write writes a message. An error ends the connection: the reader sees it
// and tells everyone.
func (c *conn) write(b []byte) {
	c.nc.SetWriteDeadline(time.Now().Add(writeTimeout))
	if _, err := c.nc.Write(b); err != nil {
		c.nc.Close()
	}
}

// call sends a request and waits for its reply, which got reads.
func (c *conn) call(cmd uint32, timeout time.Duration, args func(*packet), got func(*message)) error {
	done := make(chan error, 1)
	c.send(cmd, args, func(m *message, err error) {
		if err == nil && got != nil {
			got(m)
			err = m.err
		}
		done <- err
	})
	t := time.NewTimer(timeout)
	defer t.Stop()
	select {
	case err := <-done:
		return err
	case <-t.C:
		return errTimeout
	}
}

// close ends the connection.
func (c *conn) close(err error) {
	c.nc.Close()
	c.end(err)
}

func (c *conn) end(err error) {
	c.mu.Lock()
	if c.err != nil {
		c.mu.Unlock()
		return
	}
	c.err = err
	pending, lost := c.pending, c.lost
	c.pending = nil
	c.mu.Unlock()
	for _, on := range pending {
		on(nil, err)
	}
	if lost != nil {
		lost()
	}
}

// attach routes the messages of a channel to a stream, and detach ends it.
func (c *conn) attach(s *stream, channel uint32) {
	c.mu.Lock()
	s.routes(c)[channel] = s
	c.mu.Unlock()
}

func (c *conn) detach(s *stream, channel uint32) {
	c.mu.Lock()
	if m := s.routes(c); m[channel] == s {
		delete(m, channel)
	}
	c.mu.Unlock()
}

func (c *conn) output(channel uint32) *stream {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.outputs[channel]
}

func (c *conn) input(channel uint32) *stream {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.inputs[channel]
}

// read is the reader's goroutine.
func (c *conn) read() {
	err := c.readAll()
	c.nc.Close()
	c.end(fmt.Errorf("%w: %w", errLost, err))
}

func (c *conn) readAll() error {
	r := bufio.NewReaderSize(c.nc, 16<<10)
	header := make([]byte, headerSize)
	var buf []byte // the last message, used again for the next
	var m message
	for {
		if _, err := io.ReadFull(r, header); err != nil {
			return err
		}
		size, channel := binary.BigEndian.Uint32(header), binary.BigEndian.Uint32(header[4:])
		if size > maxMessage || binary.BigEndian.Uint32(header[16:])&0xFF000000 != 0 {
			return errProtocol // or shared memory, which was not offered
		}
		if int(size) > cap(buf) {
			buf = make([]byte, size)
		}
		buf = buf[:size]
		if _, err := io.ReadFull(r, buf); err != nil {
			return err
		}
		if channel != controlChannel {
			if s := c.input(channel); s != nil {
				s.captured(buf)
			}
			continue
		}
		m = message{b: buf}
		c.command(&m)
		if m.err != nil {
			return m.err
		}
	}
}

// command handles a command of the server's.
func (c *conn) command(m *message) {
	cmd, tag := m.u32(), m.u32()
	switch cmd {
	case cmdReply, cmdError:
		c.mu.Lock()
		on := c.pending[tag]
		delete(c.pending, tag)
		c.mu.Unlock()
		if on == nil {
			return
		}
		if cmd == cmdError {
			on(nil, serverError(m.u32()))
			return
		}
		on(m, nil)
	case cmdRequest:
		if s, n := c.output(m.u32()), m.u32(); s != nil {
			s.wanted(int(n))
		}
	case cmdStarted:
		if s := c.output(m.u32()); s != nil {
			s.started()
		}
	case cmdUnderflow:
		if s := c.output(m.u32()); s != nil {
			s.underflow()
		}
	case cmdPlaybackAttrChanged:
		s := c.output(m.u32())
		m.u32() // the length of the whole buffer
		target := m.u32()
		m.u32()
		m.u32()
		if lat := m.usec(); s != nil && m.err == nil {
			s.resized(target, lat)
		}
	case cmdPlaybackMoved, cmdRecordMoved:
		channel := m.u32()
		m.u32() // index
		name := m.string()
		suspended := m.bool()
		m.u32()
		target := m.u32()
		s := c.input(channel)
		if cmd == cmdPlaybackMoved {
			s = c.output(channel)
			m.u32()
			m.u32()
		}
		if lat := m.usec(); s != nil && m.err == nil {
			s.moved(name, suspended, target, lat)
		}
	case cmdPlaybackSuspended, cmdRecordSuspended:
		channel := m.u32()
		s := c.input(channel)
		if cmd == cmdPlaybackSuspended {
			s = c.output(channel)
		}
		if suspended := m.bool(); s != nil && m.err == nil {
			s.suspended(suspended)
		}
	case cmdPlaybackKilled:
		if s := c.output(m.u32()); s != nil {
			s.killed()
		}
	case cmdRecordKilled:
		if s := c.input(m.u32()); s != nil {
			s.killed()
		}
	case cmdSubscribeEvent:
		c.mu.Lock()
		f := c.subscribed
		c.mu.Unlock()
		if f != nil {
			f()
		}
	}
}
