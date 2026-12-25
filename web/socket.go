package web

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"reflect"
	"sync"
	"time"

	"github.com/kuronosu/tela/internal/core"
	"github.com/kuronosu/tela/internal/wire"
)

// The protocol of a Socket, the same for the browser and a desktop client:
//
//	GET <base>_tela/fn/<name>?q=<JSON>   a WebSocket, with the request
//
// Each message is a text of its own:
//
//	[<JSON>]          a value, from either side
//	+<text>  =<text>  from the server, a part of a large value, and the last one:
//	                  a browser's program sees whole messages only, and would
//	                  take one that is still coming for silence
//	{}                from the server, the first: the handler starts
//	{"error": ...}    from the server, the last
//	(nothing)         from the server, now and then: it is there
//
// and then the closing handshake: 1000 when the function of that side returned,
// 1001 when the server stops. No compression: a cursor is smaller than what the
// extension adds to it, and it keeps some 300 KB for each connection.

// maxOpening is how long the q of a Socket may be: it is in the URL, which gets
// 8 KB from servers and proxies.
const maxOpening = 4000

// What waits for a Receive: when it is this much, the sender waits, and the
// socket ends when nothing was received for inboxTime: whatever the other side
// says meanwhile, that it leaves for one, is not heard. A browser's program
// cannot make the server wait, so there it ends at eight times as much.
const (
	inboxLength = 256
	inboxBytes  = 1 << 20
)

var inboxTime = time.Minute // a variable for the tests

// passIt is what a proxy that is not set for it needs.
const passIt = "a proxy in front of the server has to pass WebSockets on (nginx: proxy_http_version 1.1 and the headers Upgrade and Connection)"

// lingering is how long the ctx of a handler goes on after the other side ended
// well, while a message it sent before is worked on: it may be the one that saves.
const lingering = 5 * time.Second

// SocketFunc is a function of the server that talks with its caller, declared
// with [Socket].
//
// A call opens the socket, runs fn with it, and closes it when fn returns. Do it
// on a goroutine:
//
//	tela.UseGo(func(ctx context.Context) {
//	    err := Live(ctx, id, func(ctx context.Context, c *web.Conn[Move, Event]) error {
//	        go sendMoves(ctx, c)
//	        for {
//	            e, err := c.Receive()
//	            if err != nil {
//	                return err
//	            }
//	            show(e)
//	        }
//	    }, web.Reconnect(nil))
//	    ...
//	}, id)
//
// It returns what fn returns, but when the socket ended before fn did, why it
// ended: nil when the handler returned nil, the error of the handler or of its
// middleware, or an [Unavailable] one when the connection was lost. The ctx of fn
// ends with the socket. An error from before the handler, such as [Unauthorized]
// of a middleware, comes without a run of fn.
//
// With [Reconnect] fn runs again, from its start, after a lost connection: it
// sends again what the server must know. Where a call goes is what
// [QueryFunc] says.
//
// A handler of the screen, such as h.OnPointerMove, does not send: it leaves the
// value for sendMoves in a channel with room for one, in place of the one that
// is there. When the network is slower than the pointer, the old ones are the
// ones that do not go. The example does it.
type SocketFunc[Req, In, Out any] func(ctx context.Context, req Req, fn func(ctx context.Context, c *Conn[In, Out]) error, opts ...StreamOption) error

// Socket declares a function that sends and receives for as long as it is open:
// the cursors of a shared document, a game, a chat. Req opens it, In is what the
// client sends and Out what the server does.
//
//	var Live = web.Socket[BoardID, Move, Event]("board.live")
//
// It is a WebSocket. When only the server has news, a [Stream] is simpler, and
// what the client changes now and then goes by a [Mutation], which has an
// answer. A Socket is for what goes both ways many times a second.
//
// [MaxRequest] is the size of one message of the client. The request goes in the
// URL and has room for about 3 KB.
func Socket[Req, In, Out any](name string, opts ...FuncOption) SocketFunc[Req, In, Out] {
	d := declare(kindSocket, name, reflect.TypeFor[Req](), reflect.TypeFor[Out](), opts)
	if core.DevNow() {
		if err := wire.Check(reflect.TypeFor[In]()); err != nil {
			panic(fmt.Sprintf("web.Socket(%q): the message of the client cannot cross to a server: %v", name, err))
		}
	}
	return socketFunc[Req, In, Out](d)
}

func socketFunc[Req, In, Out any](d *decl) SocketFunc[Req, In, Out] {
	return declares(SocketFunc[Req, In, Out](func(ctx context.Context, req Req, fn func(ctx context.Context, c *Conn[In, Out]) error, opts ...StreamOption) error {
		if d.tells(ctx) {
			return nil
		}
		if fn == nil {
			panic("web: " + d.name + " takes the function that uses the socket, a func(ctx context.Context, c *web.Conn[In, Out]) error")
		}
		return d.converse(ctx, &req, opts, func(ctx context.Context, s *socket) error { return fn(ctx, &Conn[In, Out]{s}) })
	}))
}

func (f SocketFunc[Req, In, Out]) socket() *decl {
	return declOf(kindSocket, reflect.ValueOf(f), func(ctx context.Context) {
		var req Req
		_ = f(ctx, req, nil)
	})
}

// Conn is one side of an open [Socket]: it sends values of type S and receives
// values of type R. Its methods may be used from several goroutines at once,
// and end with the function that got it.
type Conn[S, R any] struct{ s *socket }

// Send sends v. It waits while the network does not take more, so call it on a
// goroutine, as [QueryFunc]: a browser's program panics, in dev mode, for one
// in a handler of the screen, which leaves the value for a goroutine that sends
// (see [SocketFunc]).
//
// An error is the end of the socket, as in Receive, but for a value that cannot
// be sent: one that is over [MaxRequest] ([TooLarge]), for one.
func (c *Conn[S, R]) Send(v S) error {
	b, err := c.s.d.encodeMessage(&v)
	if err != nil {
		return err
	}
	return c.s.send(b)
}

// Receive waits for the next value. Its error is the end of the socket, after
// everything that came before it: io.EOF when the function of the other side
// returned, and else what went wrong. Return it, whichever it is:
//
//	for {
//	    m, err := c.Receive()
//	    if err != nil {
//	        return err
//	    }
//	    ...
//	}
//
// Receive all the time, on a goroutine that does nothing slow: a socket whose
// messages wait for a minute ends (in a browser, when 2048 or 8 MB of them do).
func (c *Conn[S, R]) Receive() (v R, err error) {
	b, err := c.s.receive()
	if err != nil {
		return v, err
	}
	if err := wire.Unmarshal(b, &v); err != nil {
		var none R
		wrong := Errorf(Invalid, "a message of %s cannot be read: %v", c.s.d.name, err)
		if end := c.s.end(wrong); end.cause == error(wrong) {
			return none, end
		}
		return none, wrong // the last ones of a side that left
	}
	return v, nil
}

// Handle gives the function its handler, where [QueryFunc.Handle] says. The
// socket is open until h returns, and what h returns is what the client's call
// does: nil, or an error as in any other handler. ctx ends when the client left,
// or its network did, which the server notices in less than a minute.
//
//	Live.Handle(func(ctx context.Context, id BoardID, c *web.Conn[Event, Move]) error {
//	    events, leave := boards.Join(id)
//	    defer leave()
//	    go func() {
//	        for e := range events {
//	            if c.Send(e) != nil {
//	                return
//	            }
//	        }
//	    }()
//	    for {
//	        m, err := c.Receive()
//	        if err != nil {
//	            return err
//	        }
//	        boards.Apply(id, m)
//	    }
//	})
//
// Receive on one goroutine and send on another, as here: two sides that only
// send wait for each other. A client that is slow makes Send wait; what is meant
// for many clients goes through a queue for each, with an end.
//
// The middleware of [Use] runs before the socket opens, and h after: a cookie is
// set in the first, or by another function. Who was let in stays until h returns,
// also when their session ends.
func (f SocketFunc[Req, In, Out]) Handle(h func(ctx context.Context, req Req, c *Conn[Out, In]) error) {
	d := f.socket()
	d.handle(sockets(d, h))
}

// Fake returns the server's side of the function for [WithFakes].
func (f SocketFunc[Req, In, Out]) Fake(h func(ctx context.Context, req Req, c *Conn[Out, In]) error) Fake {
	d := f.socket()
	return Fake{d.name, sockets(d, h)}
}

// Name returns the name the function was declared with.
func (f SocketFunc[Req, In, Out]) Name() string { return f.socket().name }

func sockets[Req, In, Out any](d *decl, h func(context.Context, Req, *Conn[Out, In]) error) runner {
	if h == nil {
		panic("web: " + d.name + ": Handle and Fake take the function that talks, a func(ctx context.Context, req Req, c *web.Conn[Out, In]) error")
	}
	return func(ctx context.Context, body []byte, l link) ([]byte, error) {
		var req Req
		if err := d.decodeRequest(body, &req); err != nil {
			return nil, err
		}
		if err := l.open(); err != nil {
			return nil, err
		}
		return nil, l.socket.outcome(h(ctx, req, &Conn[Out, In]{l.socket}))
	}
}

func (d *decl) messageTooLarge(limit int64) *Error {
	return Errorf(TooLarge, "a message of %s is over its limit of %d bytes (web.MaxRequest)", d.name, limit)
}

// encodeMessage returns v as a message.
func (d *decl) encodeMessage(v any) ([]byte, error) {
	if core.DevNow() {
		d.warnLost("message", v)
	}
	b, err := wire.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("web: %s: the message cannot be sent: %w", d.name, err)
	}
	return append(append(append(make([]byte, 0, len(b)+2), '['), b...), ']'), nil
}

// ending is the error of a socket that ended, for its own function.
type ending struct {
	// cause is why; nil when the function of the other side returned.
	cause error
}

func (e *ending) Error() string {
	if e.cause == nil {
		return "web: the other side ended the socket"
	}
	return e.cause.Error()
}

func (e *ending) Unwrap() error {
	if e.cause == nil {
		return io.EOF
	}
	return e.cause
}

var errReturned = errors.New("web: the socket was used after the function that got it returned")

// socket is one side of an open Socket, whatever carries it.
type socket struct {
	d *decl
	// limit is the size of a value that goes out, 0 for none.
	limit int64
	// write takes a message to the other side, and waits while it must.
	write func(msg []byte) error
	// cancel ends the ctx of the function that uses the socket.
	cancel context.CancelFunc
	// opened is closed by the server's first message, over with the end.
	opened, over chan struct{}

	mu     sync.Mutex
	change sync.Cond // of what follows
	begun  bool      // opened is closed
	parts  []byte    // of a value that is not whole
	inbox  [][]byte
	size   int  // of the inbox
	taken  int  // how many were received
	atWork bool // the function has the last message of the inbox
	ended  *ending
	linger *time.Timer
}

func newSocket(d *decl, cancel context.CancelFunc) *socket {
	s := &socket{d: d, cancel: cancel, opened: make(chan struct{}), over: make(chan struct{})}
	s.change.L = &s.mu
	return s
}

// send sends an encoded message.
func (s *socket) send(msg []byte) error {
	notOnUI("the Send of " + s.d.name)
	if s.limit > 0 && int64(len(msg)-2) > s.limit {
		return s.d.messageTooLarge(s.limit)
	}
	s.mu.Lock()
	end := s.ended
	s.mu.Unlock()
	if end != nil {
		return end
	}
	if err := s.write(msg); err != nil {
		return s.end(err)
	}
	return nil
}

// receive returns the JSON of the next value, or the *ending.
func (s *socket) receive() ([]byte, error) {
	notOnUI("the Receive of " + s.d.name)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.atWork = false
	for len(s.inbox) == 0 && s.ended == nil {
		s.change.Wait()
	}
	if len(s.inbox) == 0 {
		s.cancel()
		return nil, s.ended
	}
	b := s.inbox[0]
	s.inbox[0] = nil
	s.inbox = s.inbox[1:]
	s.size -= len(b)
	s.taken++
	s.atWork = true
	s.change.Broadcast()
	return b, nil
}

// put adds a value to the inbox. When that is full it waits, if it can.
func (s *socket) put(b []byte, waits bool) {
	s.mu.Lock()
	full := func(times int) bool {
		return s.ended == nil && len(s.inbox) > 0 && (len(s.inbox) >= times*inboxLength || s.size+len(b) > times*inboxBytes)
	}
	behind := !waits && full(8)
	if waits && full(1) {
		var late *time.Timer
		last := s.taken
		late = time.AfterFunc(inboxTime, func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			if s.taken != last {
				last = s.taken
				late.Reset(inboxTime)
				return
			}
			behind = true
			s.change.Broadcast()
		})
		for full(1) && !behind {
			s.change.Wait()
		}
		late.Stop()
	}
	if s.ended == nil && !behind {
		s.inbox = append(s.inbox, b)
		s.size += len(b)
		s.change.Broadcast()
	}
	s.mu.Unlock()
	if behind {
		logWarn("web: " + s.d.name + ": the socket ended because this side did not Receive for too long; receive on a goroutine that does nothing slow")
		s.end(Errorf(Unavailable, "messages came faster than they were received"))
	}
}

// fromServer takes a message of the server.
func (s *socket) fromServer(b []byte, waits bool) {
	if len(b) == 0 {
		return // it is there
	}
	whole := b
	switch b[0] {
	case '+':
		s.parts = append(s.parts, b[1:]...)
		return
	case '=':
		whole, s.parts = append(s.parts, b[1:]...), nil
	case '{':
		var m message
		if wire.Unmarshal(b, &m) == nil {
			if m.Error != nil {
				s.end(m.Error)
			} else if !s.begun {
				s.begun = true
				close(s.opened)
			}
			return
		}
	}
	if v, ok := value(whole); ok {
		s.put(v, waits)
	} else {
		s.end(remoteErrorOf(context.Background(), Unimplemented, fmt.Errorf("%s got %.40q, which is no message of a web.Socket", s.d.name, b), true))
	}
}

// value returns the JSON that the message b has.
func value(b []byte) ([]byte, bool) {
	if len(b) < 3 || b[0] != '[' || b[len(b)-1] != ']' {
		return nil, false
	}
	return b[1 : len(b)-1], true
}

// end ends the socket for this side: a Send fails now, and a Receive after the
// messages that came. The first cause counts, and end returns it for the
// function that uses the socket.
func (s *socket) end(cause error) *ending {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ended != nil {
		return s.ended
	}
	s.ended = &ending{cause}
	close(s.over)
	s.change.Broadcast()
	if cause == nil && (s.atWork || len(s.inbox) > 0) {
		s.linger = time.AfterFunc(lingering, s.cancel)
	} else {
		s.cancel()
	}
	return s.ended
}

// outcome is the error of the function that used the socket and returned err:
// the cause of the end, when it came first and err does not say more. For a
// server's side whose client is gone it is errLeft, which nobody gets.
func (s *socket) outcome(err error) error {
	s.mu.Lock()
	end := s.ended
	s.mu.Unlock()
	if end != nil {
		var e *ending
		if err == nil || errors.Is(err, context.Canceled) || errors.As(err, &e) && e == end {
			return end.cause
		}
	}
	return err
}

// finish ends the socket when its function returned.
func (s *socket) finish() {
	s.end(errReturned)
	s.mu.Lock()
	s.inbox, s.size = nil, 0
	if s.linger != nil {
		s.linger.Stop()
	}
	s.change.Broadcast()
	s.mu.Unlock()
	s.cancel()
}

// peer is what carries a socket to a server (socket_http.go, socket_js.go).
type peer interface {
	write(msg []byte) error
	// close ends it: well, after all that was sent, or because the caller gave
	// up and waits for nothing.
	close(well bool)
}

// converse is a whole call of a Socket: it runs fn with each connection, until
// one ends for another reason than a loss.
func (d *decl) converse(ctx context.Context, req any, opts []StreamOption, fn func(context.Context, *socket) error) error {
	notOnUI("a call of " + d.name)
	var o streamOptions
	for _, f := range opts {
		f(&o)
	}
	body, err := d.encodeRequest(req)
	if err != nil {
		return err
	}
	q := url.QueryEscape(string(body))
	if len(q) > maxOpening {
		return Errorf(TooLarge, "the request that opens %s goes in a URL, and is too large for one: send the rest as the first message", d.name)
	}
	app := appOf(ctx)
	run, base, err := d.target(app)
	if err != nil {
		return err
	}
	wait := backoff{first: time.Second, max: 30 * time.Second}
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		begin := time.Now()
		opened := false
		talk := func(ctx context.Context, s *socket) error { opened = true; return fn(ctx, s) }
		var err error
		if run != nil {
			err = d.localSocket(ctx, app, run, body, talk)
		} else {
			err = d.remoteSocket(ctx, base+funcPath+d.name+"?q="+q, talk)
		}
		switch {
		case err == nil:
			return nil
		case ctx.Err() != nil:
			return ctx.Err()
		case !o.reconnect || !errors.Is(err, Unavailable):
			return err
		}
		if opened && time.Since(begin) > 10*time.Second {
			wait.reset() // it was a connection, and not one more attempt
		}
		if o.dropped != nil {
			o.dropped(err)
		}
		if !wait.sleep(ctx) {
			return ctx.Err()
		}
	}
}

// use runs fn with an open socket. Whoever gives up ctx ends it at once.
func (s *socket) use(ctx, inner context.Context, fn func(context.Context, *socket) error) error {
	stop := context.AfterFunc(ctx, func() { s.end(ctx.Err()) })
	defer stop()
	defer s.finish()
	select {
	case <-s.opened:
	case <-s.over:
		select {
		case <-s.opened: // before it ended
		default:
			if err := s.outcome(nil); err != nil {
				return err
			}
			return unreached(ctx, errors.New("the socket closed before the handler started"))
		}
	}
	return s.outcome(fn(inner, s))
}

// remoteSocket runs fn with a connection to the server at url.
func (d *decl) remoteSocket(ctx context.Context, url string, fn func(context.Context, *socket) error) error {
	inner, cancel := context.WithCancel(ctx)
	defer cancel()
	s := newSocket(d, cancel)
	s.limit = d.maxRequest
	p, err := openSocket(ctx, url, s)
	if err != nil {
		return err
	}
	s.write = p.write
	defer func() { p.close(ctx.Err() == nil) }()
	return s.use(ctx, inner, fn)
}

// localSocket runs fn with a handler in this program, which gets the end as it
// does on a server: its ctx is not the caller's.
func (d *decl) localSocket(ctx context.Context, app *appState, run runner, body []byte, fn func(context.Context, *socket) error) error {
	inner, cancel := context.WithCancel(ctx)
	defer cancel()
	hctx, begin := d.localLastingContext(ctx, app)
	hctx, stop := context.WithCancel(context.WithoutCancel(hctx))
	client, server := newSocket(d, cancel), newSocket(d, stop)
	client.limit = d.maxRequest
	to := func(s *socket) func([]byte) error {
		return func(msg []byte) error {
			s.put(msg[1:len(msg)-1], true)
			return nil
		}
	}
	client.write, server.write = to(server), to(client)
	go func() {
		_, err := d.invoke(hctx, run, body, link{socket: server, open: func() error {
			begin()
			close(client.opened)
			return nil
		}})
		server.finish()
		if e, ok := errors.AsType[*Error](err); ok {
			client.end(e)
		} else {
			client.end(nil)
		}
	}()
	defer server.end(nil)
	defer context.AfterFunc(ctx, func() {
		client.end(ctx.Err()) // before the handler's end does
		server.end(nil)       // fn may be waiting to send
	})()
	return client.use(ctx, inner, fn)
}

// closedWith is the end that the server's close is, nil when its function
// returned.
func closedWith(ctx context.Context, code int) error {
	switch code {
	case 1000:
		return nil
	case 1001:
		return Errorf(Unavailable, "the server is restarting")
	case 1009:
		return &Error{Code: TooLarge, Message: TooLarge.Error()}
	}
	return unreached(ctx, fmt.Errorf("the connection was lost (code %d)", code))
}
