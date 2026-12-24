// Package ws is the part of the WebSocket protocol (RFC 6455) that package web
// needs outside a browser: a server's and a client's end of a connection, with
// text messages, the closing handshake, and what notices that the other side is
// gone (ADR-357). It has no extensions and no binary messages, and imports
// nothing from Tela.
package ws

import (
	"bufio"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"slices"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"
)

// Codes of a close (RFC 6455, 7.4.1).
const (
	Normal        = 1000
	GoingAway     = 1001
	ProtocolError = 1002
	Unsupported   = 1003
	NoCode        = 1005 // the other side gave none; it is never sent
	BadData       = 1007
	TooLarge      = 1009
)

const (
	opMore  = 0
	opText  = 1
	opBin   = 2
	opClose = 8
	opPing  = 9
	opPong  = 10
	final   = 0x80
)

// Options are what an end of a connection does.
type Options struct {
	// Client masks what it sends, and refuses what is masked.
	Client bool
	// Limit is the size of the largest message that Read takes; negative for
	// no limit.
	Limit int64
	// Ping is how often it asks the other side whether it is there, and sends
	// an empty message, for a browser's program, which sees no ping. 0: never.
	Ping time.Duration
	// Silence is how long it waits for the other side to say something, a pong
	// for one, while Read runs: the time between two calls is this program's.
	Silence time.Duration
	// Stall is how long one write may take, where the connection has deadlines.
	Stall time.Duration
	// Broken, unless nil, is told of a write that failed, a ping's too, after
	// which the connection is closed: Read finds out only when it is called. It
	// must not wait.
	Broken func(err error)
}

// Closed is the error of Read after the other side closed the socket.
type Closed struct {
	Code   int
	Reason string
}

func (e *Closed) Error() string { return fmt.Sprintf("closed with the code %d %s", e.Code, e.Reason) }

// Violation is the error of Read for bytes that break the protocol or a limit.
// Code is what to close with.
type Violation struct {
	Code int
	What string
}

func (e *Violation) Error() string { return "websocket: " + e.What }

var (
	// ErrSilent is the error of Read when Options.Silence passed.
	ErrSilent = errors.New("the other side went silent")
	// ErrClosed is the error of Write after a close was sent, which is also what
	// a Read that returns a *Closed does.
	ErrClosed = errors.New("the socket is closed")
)

// Conn is one end of a connection. Read is for one goroutine; the rest may be
// called from any.
type Conn struct {
	rwc io.ReadWriteCloser
	br  *bufio.Reader
	o   Options

	start   time.Time
	heard   atomic.Int64 // when, since start
	reading atomic.Bool
	silent  atomic.Bool
	// written counts the bytes sent, and passed those that were before the last
	// ping that got its pong: the rest may still be on its way.
	written, passed atomic.Int64

	write  chan struct{} // of one, the lock of a write; a Mutex would stop a test's clock
	closed error         // of what is sent now, nil while it can be; under write

	mu    sync.Mutex
	watch *time.Timer
	over  bool
	pong  []byte // the answer that waits, nil for none; only the last counts

	wake chan struct{}
	done chan struct{}
	keep sync.WaitGroup
}

// New returns an end of the connection rwc, whose handshake is over. br reads
// from it, and may have bytes already. Drop frees what it holds.
func New(rwc io.ReadWriteCloser, br *bufio.Reader, o Options) *Conn {
	c := &Conn{rwc: rwc, br: br, o: o, start: time.Now(), write: make(chan struct{}, 1), wake: make(chan struct{}, 1), done: make(chan struct{})}
	if o.Silence > 0 {
		c.mu.Lock()
		c.watch = time.AfterFunc(o.Silence, c.check)
		c.mu.Unlock()
	}
	c.keep.Go(c.keeper)
	return c
}

// keeper sends the pings and the pongs. Read does not: while a write waits for
// the other side to read, it must go on reading, or two ends that both write
// would wait for each other.
func (c *Conn) keeper() {
	var tick <-chan time.Time
	if c.o.Ping > 0 {
		t := time.NewTicker(c.o.Ping)
		defer t.Stop()
		tick = t.C
	}
	for {
		select {
		case <-tick:
			// The empty message goes with the ping, in one packet.
			_ = c.send(func(b []byte) []byte {
				at := binary.BigEndian.AppendUint64(nil, uint64(c.written.Load()))
				return appendFrame(appendFrame(b, final|opPing, at, c.o.Client), final|opText, nil, c.o.Client)
			})
		case <-c.wake:
			c.mu.Lock()
			p := c.pong
			c.pong = nil
			c.mu.Unlock()
			if p != nil {
				_ = c.send(func(b []byte) []byte { return appendFrame(b, final|opPong, p, c.o.Client) })
			}
		case <-c.done:
			return
		}
	}
}

// inFlight is how much of what was sent may be waiting on a slow connection. A
// pong comes after all that was sent before its ping, so check gives a second
// more for each slowest bytes, 16 at most.
const (
	inFlight = 256 << 10
	slowest  = 16 << 10
)

// check closes the connection when nothing was heard for too long.
func (c *Conn) check() {
	// Before heard, which Read stores first: a Read that begins here is not taken
	// for one that has waited since the last.
	reading := c.reading.Load()
	limit := c.o.Silence
	if c.o.Ping > 0 {
		limit += time.Duration(min(c.written.Load()-c.passed.Load(), inFlight)) * time.Second / slowest
	}
	left := limit - (time.Since(c.start) - time.Duration(c.heard.Load()))
	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case c.over:
	case !reading:
		c.watch.Reset(limit)
	case left > 0:
		c.watch.Reset(left)
	default:
		c.silent.Store(true)
		_ = c.rwc.Close()
	}
}

func (c *Conn) hear() { c.heard.Store(int64(time.Since(c.start))) }

// full fills p.
func (c *Conn) full(p []byte) error {
	for len(p) > 0 {
		n, err := c.br.Read(p)
		if n > 0 {
			c.hear()
		}
		if p = p[n:]; err != nil && len(p) > 0 {
			return err
		}
	}
	return nil
}

// Read waits for the next message, which is valid UTF-8. An empty one is the
// other side's sign of life. After an error, which may be a *Closed, a
// *Violation or ErrSilent, there is nothing more to read.
func (c *Conn) Read() ([]byte, error) {
	c.hear()
	c.reading.Store(true)
	defer c.reading.Store(false)
	b, err := c.read()
	if err != nil && c.silent.Load() {
		err = ErrSilent
	}
	return b, err
}

func (c *Conn) read() ([]byte, error) {
	msg, begun := []byte{}, false
	for {
		var h [8]byte
		if err := c.full(h[:2]); err != nil {
			return nil, err
		}
		fin, op, n, masked := h[0]&final != 0, h[0]&0x0f, int64(h[1]&0x7f), h[1]&0x80 != 0
		switch {
		case h[0]&0x70 != 0:
			return nil, &Violation{ProtocolError, "a reserved bit is set, and no extension was agreed"}
		case masked == c.o.Client:
			return nil, &Violation{ProtocolError, "a client masks its frames, and a server does not"}
		case op >= opClose && (!fin || n > 125):
			return nil, &Violation{ProtocolError, "a control frame is in parts or too long"}
		}
		switch n {
		case 126:
			if err := c.full(h[:2]); err != nil {
				return nil, err
			}
			if n = int64(binary.BigEndian.Uint16(h[:2])); n < 126 {
				return nil, &Violation{ProtocolError, "a length is longer than it needs to be"}
			}
		case 127:
			if err := c.full(h[:8]); err != nil {
				return nil, err
			}
			if n = int64(binary.BigEndian.Uint64(h[:8])); n < 1<<16 { // negative with the top bit
				return nil, &Violation{ProtocolError, "a length is out of its range"}
			}
		}
		var key [4]byte
		if masked {
			if err := c.full(key[:]); err != nil {
				return nil, err
			}
		}
		switch op {
		case opClose, opPing, opPong:
			p := make([]byte, n)
			if err := c.full(p); err != nil {
				return nil, err
			}
			mask(p, key, 0)
			if err := c.control(op, p); err != nil {
				return nil, err
			}
			continue
		case opText, opMore:
			if begun != (op == opMore) {
				return nil, &Violation{ProtocolError, "the parts of a message are out of order"}
			}
			begun = true
		case opBin:
			return nil, &Violation{Unsupported, "a binary message"}
		default:
			return nil, &Violation{ProtocolError, "a frame of an unknown kind"}
		}
		if c.o.Limit >= 0 && n > c.o.Limit-int64(len(msg)) {
			return nil, &Violation{TooLarge, "a message is too large"}
		}
		var err error
		if msg, err = c.payload(msg, n, key); err != nil {
			return nil, err
		}
		if !fin {
			continue
		}
		if !utf8.Valid(msg) {
			return nil, &Violation{BadData, "a message is not UTF-8"}
		}
		return msg, nil
	}
}

// payload adds the n bytes of a frame to msg. It makes room as they come: a
// length is only what the other side says.
func (c *Conn) payload(msg []byte, n int64, key [4]byte) ([]byte, error) {
	for at := 0; n > 0; {
		part := int(min(n, max(4<<10, int64(len(msg)))))
		from := len(msg)
		msg = slices.Grow(msg, part)[:from+part]
		if err := c.full(msg[from:]); err != nil {
			return nil, err
		}
		mask(msg[from:], key, at)
		at += part
		n -= int64(part)
	}
	return msg, nil
}

// control takes a control frame, which may come between the parts of a message.
func (c *Conn) control(op byte, p []byte) error {
	switch op {
	case opPing:
		c.mu.Lock()
		c.pong = p
		c.mu.Unlock()
		select {
		case c.wake <- struct{}{}:
		default:
		}
	case opPong:
		if len(p) == 8 { // one of the keeper's
			at := min(int64(binary.BigEndian.Uint64(p)), c.written.Load())
			c.passed.Store(max(at, c.passed.Load()))
		}
	case opClose:
		e := &Closed{Code: NoCode}
		if len(p) > 0 {
			if len(p) == 1 {
				return &Violation{ProtocolError, "a close with half a code"}
			}
			e.Code, e.Reason = int(binary.BigEndian.Uint16(p)), string(p[2:])
			switch {
			case e.Code >= 1000 && e.Code <= 1014 && (e.Code < 1004 || e.Code > 1006), e.Code >= 3000 && e.Code <= 4999:
			default:
				return &Violation{ProtocolError, "a close with a code that is none"}
			}
			if !utf8.ValidString(e.Reason) {
				return &Violation{BadData, "the reason of a close is not UTF-8"}
			}
		}
		c.Close(e.Code)
		return e
	}
	return nil
}

// send writes the frames that add appends.
func (c *Conn) send(add func([]byte) []byte) error {
	c.write <- struct{}{}
	defer func() { <-c.write }()
	if c.closed != nil {
		return c.closed
	}
	return c.flush(add)
}

var buffers = sync.Pool{New: func() any { return new([]byte) }}

// flush is send with the lock held.
func (c *Conn) flush(add func([]byte) []byte) error {
	buf := buffers.Get().(*[]byte)
	b := add((*buf)[:0])
	if d, ok := c.rwc.(interface{ SetWriteDeadline(time.Time) error }); ok && c.o.Stall > 0 {
		_ = d.SetWriteDeadline(time.Now().Add(c.o.Stall))
	}
	n, err := c.rwc.Write(b)
	c.written.Add(int64(n))
	if cap(b) <= 128<<10 { // a large one is not worth keeping
		*buf = b
		buffers.Put(buf)
	}
	if err != nil {
		// Part of a frame may have gone: nothing can follow it.
		c.closed = err
		_ = c.rwc.Close()
		if c.o.Broken != nil {
			c.o.Broken(err)
		}
	}
	return err
}

// Write sends a message, which must be UTF-8, and waits while the network does
// not take it.
func (c *Conn) Write(msg []byte) error {
	return c.send(func(b []byte) []byte { return appendFrame(b, final|opText, msg, c.o.Client) })
}

// Close tells the other side that nothing more comes, once. It answers with a
// close of its own, which Read returns; Drop ends the connection.
func (c *Conn) Close(code int) {
	c.write <- struct{}{}
	defer func() { <-c.write }()
	if c.closed != nil {
		return
	}
	var p []byte
	if code != NoCode {
		p = binary.BigEndian.AppendUint16(nil, uint16(code))
	}
	if c.flush(func(b []byte) []byte { return appendFrame(b, final|opClose, p, c.o.Client) }) == nil {
		c.closed = ErrClosed
	}
}

// Discard reads what comes after an error of Read, to no use but this: a
// connection that is closed with unread bytes is reset, and the other side may
// lose what was sent to it last.
func (c *Conn) Discard() { _, _ = io.Copy(io.Discard, c.br) }

// Drop closes the connection, which ends a Read and a Write that wait, and
// returns when nothing of c runs on its own.
func (c *Conn) Drop() {
	c.mu.Lock()
	if !c.over {
		c.over = true
		if c.watch != nil {
			c.watch.Stop()
		}
		close(c.done)
	}
	c.mu.Unlock()
	_ = c.rwc.Close()
	c.keep.Wait()
}

// appendFrame appends a frame with the first byte first, masked with a random
// key or not at all.
func appendFrame(b []byte, first byte, payload []byte, masked bool) []byte {
	b = append(b, first)
	var bit byte
	if masked {
		bit = 0x80
	}
	switch n := len(payload); {
	case n < 126:
		b = append(b, bit|byte(n))
	case n < 1<<16:
		b = binary.BigEndian.AppendUint16(append(b, bit|126), uint16(n))
	default:
		b = binary.BigEndian.AppendUint64(append(b, bit|127), uint64(n))
	}
	if !masked {
		return append(b, payload...)
	}
	var key [4]byte
	_, _ = rand.Read(key[:]) // it never fails
	b = append(b, key[:]...)
	from := len(b)
	b = append(b, payload...)
	mask(b[from:], key, 0)
	return b
}

// mask masks or unmasks b, which starts at the byte at of its frame.
func mask(b []byte, key [4]byte, at int) {
	if key == [4]byte{} {
		return
	}
	k := [4]byte{key[at&3], key[(at+1)&3], key[(at+2)&3], key[(at+3)&3]}
	word := uint64(binary.LittleEndian.Uint32(k[:]))
	word |= word << 32
	i := 0
	for ; i+8 <= len(b); i += 8 {
		binary.LittleEndian.PutUint64(b[i:], binary.LittleEndian.Uint64(b[i:])^word)
	}
	for ; i < len(b); i++ {
		b[i] ^= k[i&3]
	}
}
