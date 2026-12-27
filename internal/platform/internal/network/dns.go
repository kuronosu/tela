package network

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"time"
)

// Dial returns the Dial of a net.Resolver whose queries the system answers: ask
// gives it one and waits for the answer, until a moment that may be zero. A phone
// has no /etc/resolv.conf, where Go looks for the servers.
func Dial(ask func(query []byte, until time.Time) ([]byte, error)) func(ctx context.Context, network, address string) (net.Conn, error) {
	return func(context.Context, string, string) (net.Conn, error) { return &dnsConn{ask: ask}, nil }
}

// dnsConn is what net's own resolver takes for a TCP connection to a DNS
// server: it writes a query after its length and reads the answer likewise. No
// network is behind it. The resolver uses a connection for one query, from one
// goroutine.
type dnsConn struct {
	ask           func(query []byte, until time.Time) ([]byte, error)
	until         time.Time
	query, answer []byte
	asked         bool
}

var _ net.Conn = (*dnsConn)(nil)

func (c *dnsConn) Write(b []byte) (int, error) {
	c.query = append(c.query, b...)
	return len(b), nil
}

func (c *dnsConn) Read(b []byte) (int, error) {
	if !c.asked {
		c.asked = true
		if len(c.query) < 2 || int(binary.BigEndian.Uint16(c.query)) != len(c.query)-2 {
			return 0, errors.New("network: DNS: not one whole query")
		}
		a, err := c.ask(c.query[2:], c.until)
		if err != nil {
			return 0, err
		}
		c.answer = append(binary.BigEndian.AppendUint16(nil, uint16(len(a))), a...)
	}
	if len(c.answer) == 0 {
		return 0, io.EOF
	}
	n := copy(b, c.answer)
	c.answer = c.answer[n:]
	return n, nil
}

func (c *dnsConn) Close() error                       { return nil }
func (c *dnsConn) LocalAddr() net.Addr                { return dnsAddr{} }
func (c *dnsConn) RemoteAddr() net.Addr               { return dnsAddr{} }
func (c *dnsConn) SetDeadline(t time.Time) error      { c.until = t; return nil }
func (c *dnsConn) SetReadDeadline(t time.Time) error  { c.until = t; return nil }
func (c *dnsConn) SetWriteDeadline(t time.Time) error { return nil }

type dnsAddr struct{}

func (dnsAddr) Network() string { return "tcp" }
func (dnsAddr) String() string  { return "system" }
