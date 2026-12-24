//go:build !js

package web

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/kuronosu/tela/internal/wire"
	"github.com/kuronosu/tela/internal/ws"
)

// closing is how long a side that ended waits for the other one to say that it
// has everything, and leaving how long a client does that gave up.
const (
	closing = 5 * time.Second
	leaving = time.Second
)

// partSize is how much of a value a server sends in one message.
const partSize = 64 << 10

// carrier takes a socket over a connection, on either side of it.
type carrier struct {
	conn   *ws.Conn
	s      *socket
	server bool
	// message takes one that came, and lost makes the cause of a failure.
	message func(b []byte) error
	lost    func(err error) error
	closed  func(code int) error // the cause that a close is

	sending sync.Mutex // the parts of a value go together
	done    chan struct{}
	unhook  func() bool
}

// start reads until the connection ends. When ctx does, gone ends it, and with it
// a Send that waits.
func (c *carrier) start(ctx context.Context, gone func()) {
	c.done = make(chan struct{})
	c.unhook = context.AfterFunc(ctx, gone)
	go func() {
		defer close(c.done)
		for {
			b, err := c.conn.Read()
			if err == nil {
				err = c.message(b)
			}
			if err == nil {
				continue
			}
			if end, ok := errors.AsType[*ws.Closed](err); ok {
				c.s.end(c.closed(end.Code))
				return
			}
			bad, broken := errors.AsType[*ws.Violation](err)
			if broken {
				c.refuse(bad)
			}
			c.s.broken(c.lost)(err)
			if broken {
				c.conn.Discard()
			}
			c.conn.Drop() // a Send may be waiting
			return
		}
	}()
}

// broken ends the socket for the failure of its connection, with the cause that
// lost makes of it, unless it ended already.
func (s *socket) broken(lost func(error) error) func(error) {
	return func(err error) {
		select {
		case <-s.over:
		default:
			s.end(lost(err))
		}
	}
}

// refuse tells the other side what was wrong with a message of it.
func (c *carrier) refuse(v *ws.Violation) {
	if c.server {
		e := Errorf(Invalid, "a message of %s cannot be read: %s", c.s.d.name, v.What)
		if v.Code == ws.TooLarge {
			e = c.s.d.messageTooLarge(c.s.d.maxRequest)
		}
		c.fail(e)
	}
	c.conn.Close(v.Code)
}

// fail sends an error, the last thing that the client gets.
func (c *carrier) fail(e *Error) {
	if b, err := wire.Marshal(e); err == nil {
		c.sending.Lock()
		defer c.sending.Unlock()
		_ = c.conn.Write(fmt.Appendf(nil, `{"error":%s}`, b))
	}
}

func (c *carrier) write(msg []byte) error {
	if !utf8.Valid(msg) { // a MarshalJSON's
		msg = []byte(string([]rune(string(msg))))
	}
	c.sending.Lock()
	defer c.sending.Unlock()
	var err error
	if !c.server || len(msg) <= partSize {
		err = c.conn.Write(msg)
	} else {
		for len(msg) > 0 && err == nil {
			n, mark := min(partSize, len(msg)), "+"
			for n < len(msg) && !utf8.RuneStart(msg[n]) {
				n--
			}
			if n == len(msg) {
				mark = "="
			}
			err = c.conn.Write(append([]byte(mark), msg[:n]...))
			msg = msg[n:]
		}
	}
	if err != nil {
		<-c.s.over // Broken said why, or the reader is about to
	}
	return err
}

// end closes the connection, once the other side has what was sent or the time
// is over.
func (c *carrier) end(code int, within time.Duration) {
	t := time.AfterFunc(within, c.conn.Drop)
	c.conn.Close(code)
	<-c.done
	t.Stop()
	c.conn.Drop()
}

func (c *carrier) close(well bool) {
	c.unhook()
	if well {
		c.end(ws.Normal, closing)
	} else {
		c.end(ws.GoingAway, leaving)
	}
}

// openSocket asks the server for the socket s.
func openSocket(ctx context.Context, at string, s *socket) (peer, error) {
	asking, cancel := context.WithCancel(ctx)
	defer cancel() // it is of the handshake alone
	var quiet atomic.Bool
	watch := time.AfterFunc(silence, func() { quiet.Store(true); cancel() })
	defer watch.Stop()
	key := ws.NewKey()
	r := request{method: "GET", url: at, headers: ws.Headers(key), call: true, socket: true}
	resp, err := transport(asking, &r)
	switch {
	case quiet.Load():
		return nil, unreached(ctx, ws.ErrSilent)
	case err != nil:
		return nil, failed(ctx, err)
	case resp.status != http.StatusSwitchingProtocols:
		defer resp.body.Close()
		return nil, s.d.answered(ctx, resp, &r, "no result")
	}
	lost := func(err error) error { return unreached(ctx, err) }
	conn, err := ws.Client(resp.body, resp.header, key, ws.Options{Limit: -1, Silence: silence, Broken: s.broken(lost)})
	if err != nil {
		resp.body.Close()
		return nil, remoteErrorOf(ctx, Unimplemented, err, true)
	}
	c := &carrier{conn: conn, s: s,
		message: func(b []byte) error { s.fromServer(b, true); return nil },
		lost:    lost,
		closed:  func(code int) error { return closedWith(ctx, code) },
	}
	c.start(ctx, func() {
		s.end(ctx.Err()) // before the server's answer to the close does
		c.end(ws.GoingAway, leaving)
	})
	return c, nil
}

// notASocket is the answer to a request for a Socket that is none.
func notASocket(name string) *Error {
	return Errorf(Unavailable, "%s is a web.Socket, and the request came without the headers of a WebSocket: %s", name, passIt)
}

// serveSocket answers a request for a WebSocket, whose origin was checked. A
// browser's program cannot read why one was refused, so what the app has to say
// comes through the socket: it is accepted, and ends with the error.
func (h *handler) serveSocket(w *clientWriter, r *http.Request, name string, d *decl, run runner, e *Error) {
	if status, err := ws.Check(r); err != nil {
		w.Header().Set("Sec-WebSocket-Version", "13")
		writeError(w, status, Errorf(Invalid, "%v", err))
		return
	}
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		writeError(w, 0, Errorf(Invalid, "the URL's query cannot be read"))
		return
	}
	switch {
	case e != nil:
		d = &decl{name: name} // for the connection that says it
	case d.kind != kindSocket:
		e = Errorf(Unimplemented, "%s is a web.%s on this server; the client may be of another version", name, d.kind)
	case len(r.URL.RawQuery) > maxOpening+len("q="):
		e = d.tooLarge()
	}

	x := newExchange(w, r)
	ctx, cancel := context.WithCancel(withExchange(r.Context(), x))
	defer cancel()
	s := newSocket(d, cancel)
	left := func(err error) error { return fmt.Errorf("%w: %w", errLeft, err) } // not the handler's failure
	stops := serverStops(r)
	stopped := func() { s.end(left(errors.New("the server stops"))) }
	defer context.AfterFunc(stops, stopped)()

	var c *carrier
	open := func(greeting []byte) error {
		x.begin()
		conn, err := ws.Accept(w, r, ws.Options{Limit: max(d.maxRequest, 0) + 2, Ping: heartbeat, Silence: silence, Stall: slowTime, Broken: s.broken(left)})
		if errors.Is(err, http.ErrNotSupported) {
			slog.Error("web: " + name + " cannot open: the http.ResponseWriter of a middleware around web.Handler has no Hijack and no Unwrap")
			writeError(w, 0, Errorf(Internal, "%s", Internal.Error()))
		}
		if err != nil {
			return left(err)
		}
		c = &carrier{conn: conn, s: s, server: true, lost: left, closed: func(int) error { return nil }}
		c.message = func(b []byte) error {
			v, ok := value(b)
			if !ok {
				return &ws.Violation{Code: ws.Unsupported, What: "it is not one of a web.Socket"}
			}
			s.put(v, true)
			return nil
		}
		s.write = c.write
		// The greeting goes first, also when the client spoke before it and is
		// refused.
		c.sending.Lock()
		defer c.sending.Unlock()
		c.start(stops, func() {
			stopped() // before the client's answer to the close does
			c.end(ws.GoingAway, closing)
		})
		if greeting != nil {
			if err := conn.Write(greeting); err != nil {
				return left(err)
			}
		}
		return nil
	}
	if e == nil {
		_, err := d.invoke(ctx, run, []byte(q.Get("q")), link{socket: s, open: func() error { return open([]byte("{}")) }})
		e, _ = errors.AsType[*Error](err) // else it ended, or the client left
	}
	s.finish()
	if c == nil && open(nil) != nil {
		return
	}
	c.unhook()
	switch {
	case stops.Err() != nil:
		c.end(ws.GoingAway, closing)
		return
	case e != nil:
		c.fail(e)
	}
	c.end(ws.Normal, closing)
}
