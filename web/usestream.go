package web

import (
	"context"
	"fmt"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/internal/core"
	"github.com/kuronosu/tela/internal/wire"
)

// StreamResult is what [UseStream] returns. It is comparable when Event is.
type StreamResult[Event any] struct {
	// Last is the last event, the zero value until one comes. It stays when the
	// connection is lost and when the stream ends.
	Last Event
	// Err is why it does not listen, nil while it does. An [Unavailable] one is
	// a lost connection, or a server that did not answer: it calls again by
	// itself, and Err is nil once the server lets it in. Any other, such as
	// [Unauthorized], ended the stream.
	Err error
	// IsConnected is whether the server let it in and it listens, even if no
	// event came yet. With a nil Err it is false before that, and after a
	// handler that returned nil, which ended the stream.
	IsConnected bool
}

// UseStream listens to a function while the component is mounted, and shows its
// last event:
//
//	price := web.UseStream(Prices, symbol)
//	return Div(
//	    Textf("%.2f", price.Last.Amount),
//	    If(!price.IsConnected, Text("Connecting…")),
//	    If(price.Err != nil, P(Textf("%v", price.Err))),
//	)
//
// Several events may come between two frames, and Last has the last one. on, if
// given, gets each of them, in order, on the UI thread, where it sets state or
// tells a query that its answer is old:
//
//	web.UseStream(NoteChanges, web.None{}, func(int64) { ListNotes.Invalidate() })
//
// It is the on of the latest build, and is not called once the component is gone.
//
// After a lost connection it calls again with the same request, as [Reconnect]
// does. Events sent meanwhile are lost, so the first one should say how things
// are, not only what changed. Any other error of the handler ends the stream, and
// so does a return: to call again, change req or mount the component again with
// another Key.
//
// A new req, one that is not equal as JSON, ends the call and starts another: Last
// goes back to the zero value, and nothing of the old one is seen any more. Each
// component has a call of its own, also with an equal req: call it once, in the
// component above those that show it.
//
// In a page that the server makes ([Pages]) it does not listen, and the program
// of the page does.
func UseStream[Req, Event any](f StreamFunc[Req, Event], req Req, on ...func(Event)) StreamResult[Event] {
	d := f.stream()
	owner := core.CurrentOwner()
	body, err := d.encodeRequest(&req) // perf: once per build, as in UseQuery

	core.QuietHooks(true) // in a page that is being made, NoteMarkup says it
	_, build := tela.UseState(0)
	l := tela.UseOnce(func() *listener[Event] { return &listener[Event]{} })
	if key := d.name + "?" + string(body); l.now == nil || l.now.key != key {
		l.now = &listening[Event]{key: key, StreamResult: StreamResult[Event]{Err: err}}
	}
	l.on = on
	now := l.now
	// In the frame that takes the component away: UseGo's cleanup is after it,
	// and an event could come between them.
	tela.UseLayoutEffect(func() func() { return func() { l.now = nil } }, tela.Once)
	tela.UseGo(func(ctx context.Context) {
		if err != nil { // a type that declare refuses in dev mode
			return
		}
		change := func(f func()) {
			owner.Post(func() {
				if l.now == now { // else of an old request, or the component is gone
					f()
					build.Update(func(n int) int { return n + 1 })
				}
			})
		}
		opts := streamOptions{
			reconnect: true,
			opened:    func() { change(func() { now.IsConnected, now.Err = true, nil }) },
			dropped:   func(err error) { change(func() { now.IsConnected, now.Err = false, err }) },
		}
		err := d.listenTo(ctx, body, opts, func(raw []byte) error {
			var ev Event
			if err := wire.Unmarshal(raw, &ev); err != nil {
				return fmt.Errorf("web: %s: an event cannot be read: %w", d.name, err)
			}
			change(func() {
				now.Last = ev
				for _, on := range l.on {
					if on != nil {
						on(ev)
					}
				}
			})
			return nil
		})
		if ctx.Err() == nil { // else nobody is to know
			change(func() { now.IsConnected, now.Err = false, err })
		}
	}, now)
	core.QuietHooks(false)
	if _, page := owner.Markup(); page {
		core.NoteMarkup("web.UseStream", false)
	}
	return now.StreamResult
}

// listener is what a UseStream call keeps; UI thread.
type listener[Event any] struct {
	now *listening[Event] // nil once the component is gone
	on  []func(Event)     // the latest build's
}

// listening is one request of a listener and what came of it. A new request has
// a new one, so what the old call still says changes nothing that is seen.
type listening[Event any] struct {
	StreamResult[Event]
	key string
}
