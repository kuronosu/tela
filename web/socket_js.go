//go:build js

package web

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"syscall/js"
	"time"
)

// waiting is how much the browser may have to send still when a Send adds to it.
// It is little, so that the values of a pointer are dropped by the app, which
// knows which ones are old, and do not wait here.
const waiting = 16 << 10

// browserSocket takes a socket over the browser's WebSocket.
type browserSocket struct {
	s    *socket
	ws   js.Value
	free func()
}

// openSocket asks the server for the socket s.
func openSocket(ctx context.Context, at string, s *socket) (_ peer, err error) {
	defer func() {
		// A constructor that throws: there is none, or the page is of https and
		// the server is not.
		switch v := recover().(type) {
		case nil:
		case js.Error:
			err = remoteErrorOf(ctx, Unimplemented, v, true)
		default:
			panic(v)
		}
	}()
	ws := js.Global().Get("WebSocket").New("ws" + strings.TrimPrefix(at, "http"))
	watch := time.AfterFunc(silence, func() { s.end(unreached(ctx, errors.New("the server went silent"))) })
	up, down := make(chan struct{}), make(chan struct{})
	on := map[string]js.Func{
		"onopen": js.FuncOf(func(js.Value, []js.Value) any { close(up); return nil }),
		"onmessage": js.FuncOf(func(_ js.Value, a []js.Value) any {
			watch.Reset(silence)
			if v := a[0].Get("data"); v.Type() == js.TypeString {
				s.fromServer([]byte(v.String()), false)
			}
			return nil
		}),
		"onclose": js.FuncOf(func(_ js.Value, a []js.Value) any {
			watch.Stop()
			close(down)
			select {
			case <-up:
				s.end(closedWith(ctx, a[0].Get("code").Int()))
			default: // refused says it
			}
			return nil
		}),
	}
	for name, f := range on {
		ws.Set(name, f)
	}
	// A browser keeps a page that someone left as it is, to go back to it, with
	// its WebSocket open and the server's pings answered: this one ends, and
	// Reconnect opens another when the page is back.
	left := js.FuncOf(func(js.Value, []js.Value) any {
		s.end(Errorf(Unavailable, "the page was left"))
		ws.Call("close", 1000)
		return nil
	})
	page := js.Global().Get("window") // none in node
	if page.Truthy() {
		page.Call("addEventListener", "pagehide", left)
	}
	p := &browserSocket{s: s, ws: ws, free: func() {
		watch.Stop()
		if page.Truthy() {
			page.Call("removeEventListener", "pagehide", left)
		}
		left.Release()
		for name, f := range on {
			ws.Set(name, nil)
			f.Release()
		}
	}}
	select {
	case <-up:
	case <-down:
	case <-s.over:
	case <-ctx.Done():
	}
	select {
	case <-up: // whatever came after
		return p, nil
	default:
	}
	select {
	case <-s.over:
		err = s.ended.cause
	case <-ctx.Done():
		err = ctx.Err()
	default:
		err = refused(ctx, s.d, at)
	}
	p.close(false)
	return nil, err
}

// refused says why a WebSocket did not open, which the browser does not: it asks
// for the same without one.
func refused(ctx context.Context, d *decl, at string) error {
	asking, cancel := context.WithTimeout(ctx, grace)
	defer cancel()
	r := request{method: "GET", url: at, headers: map[string]string{"Accept": jsonType}, call: true}
	resp, err := transport(asking, &r)
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case err != nil && theServer() != nil:
		return unreached(ctx, fmt.Errorf("%w; so it looks when the server does not have this page in web.TrustOrigins, too", err))
	case err != nil:
		return unreached(ctx, err)
	}
	defer resp.body.Close()
	if resp.status == 426 { // it is there, and got the request
		return remoteErrorOf(ctx, Unavailable, errors.New("the server answers, and the WebSocket to it does not open: "+passIt), true)
	}
	return d.answered(ctx, resp, &r, "no result")
}

func (p *browserSocket) write(msg []byte) error {
	// The browser takes everything at once, and says only how much it holds.
	for pause := 4 * time.Millisecond; p.ws.Get("bufferedAmount").Int() > waiting; pause = min(2*pause, 50*time.Millisecond) {
		select {
		case <-time.After(pause):
		case <-p.s.over:
			return errReturned // or what ended it, which came first
		}
	}
	if p.ws.Get("readyState").Int() != 1 {
		<-p.s.over // its close is on its way
		return errReturned
	}
	p.ws.Call("send", string(msg))
	return nil
}

// close leaves the rest to the browser, which sends what it has first.
func (p *browserSocket) close(bool) {
	p.free()
	p.ws.Call("close", 1000)
}
