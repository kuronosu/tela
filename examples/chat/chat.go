package main

import (
	"time"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
)

// replyDelay is how long the other side "types" before the reply arrives.
const replyDelay = 1800 * time.Millisecond

// Chat is the whole screen. Clock says what time it is for the messages you
// send and for the seed data; nil is time.Now, and the tests pass their own.
type Chat struct{ Clock func() time.Time }

func (c Chat) Build() tela.Node {
	now := c.Clock
	if now == nil {
		now = time.Now
	}
	store, dispatch := tela.UseReducer(reduce, tela.UseOnce(func() Store { return Seed(now()) }))
	// Whether a phone shows the conversation, rather than the list. A wider
	// window shows both, whatever it says.
	reading, setReading := tela.UseState(false)
	back := tela.UseElementRef()
	leave := tela.UseCallback(func() {
		setReading.Set(false)
		dispatch.Dispatch(Action{Kind: Leave, ID: store.Active})
	})
	do := tela.UseCallback(func(a Action) {
		if a.Kind == Select {
			setReading.Set(true)
		}
		if a.Kind == Send || a.Kind == Reply { // the actions that make a message
			a.At = now()
		}
		dispatch.Dispatch(a)
	})

	// While someone is typing, a reply is due: UseTimeout waits for it on the
	// frame clock, and starts over if the pending reply changes (you wrote
	// again). A zero duration cancels it.
	due, wait := store.Pending(), time.Duration(0)
	if due.ID != "" {
		wait = replyDelay
	}
	tela.UseTimeout(wait, func() { do.Fn()(Action{Kind: Reply, ID: due.ID}) }, due)

	open := store.Find(store.Active)
	// The same tree at every width: in a window under 640 px a class hides
	// one of the two.
	return Div(Class("flex h-screen overflow-hidden"),
		OnKeyDown(func(e tela.KeyboardEvent) {
			// The back button has no size where both show.
			if e.Key == tela.KeyEscape && back.Bounds().Width > 0 {
				e.PreventDefault()
				leave.Fn()()
			}
		}),
		Sidebar{Convs: store.Convs, Active: store.Active, Today: store.Today, Unread: store.Unread(), Hidden: reading, Do: do},
		// Keyed by conversation: each one opens with a fresh list, scrolled to
		// its end, and a fresh composer.
		Div(Key(open.ID), Class("flex min-w-0 flex-1 flex-col"), If(!reading, Class("max-[640px]:hidden")),
			kit.StyleProvider{Style: &touchMenus, Children: Header{Person: open.Person, Muted: open.Muted, Typing: open.Typing, Do: do, Back: leave, BackRef: back}},
			Messages{Person: open.Person, Thread: open.Thread, Typing: open.Typing, Today: store.Today},
			Composer{ID: open.ID, Name: open.Name, Draft: open.Draft, Do: do},
		),
	)
}
