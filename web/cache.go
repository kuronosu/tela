package web

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/kuronosu/tela/internal/core"
)

// The answers that the app holds (TanStack Query's QueryClient), by function and
// request: what several components show is asked for once, and shown at once
// when a screen comes back. The state belongs to the UI thread.

// keepUnused is how long an answer that nothing shows is kept.
const keepUnused = 5 * time.Minute

type cache struct {
	o       core.Owner // of the app's main window
	entries map[string]*entry
	// resets counts them: no answer from before one is shown again.
	resets int
	// page are the answers that came with the page (answers.go), born when the
	// app started with them, and old whether they may be out of date.
	page map[string]answer
	born time.Duration
	old  bool
	// changed is when a function was last invalidated or reset, by name, "" for
	// all of them. The browser may have answers from before it that no entry has:
	// of a screen that is not shown any more, or of before the page was loaded.
	changed map[string]time.Duration
}

type cacheKey struct{}

func cacheOf(o core.Owner) *cache {
	return o.Shared(cacheKey{}, func() any {
		c := &cache{o: o.Main(), entries: map[string]*entry{}, born: o.Now(), changed: map[string]time.Duration{}}
		// Before a reload: the browser may still have answers from then.
		for name, ago := range changedBefore() {
			c.changed[name] = c.born - ago
		}
		var data []byte
		data, c.old = pageData(o)
		c.page = readAnswers(data)
		return c
	}).(*cache)
}

// entry is one request of one function and its latest answer.
type entry struct {
	c    *cache
	d    *decl
	key  string
	body []byte // the request, encoded
	// decode makes a value of the function's result type.
	decode func([]byte) (any, error)

	// server is the server's latest answer, and shown what the screen has: with
	// the changes of the optimistic mutations on it. has: there is one.
	server, shown any
	has           bool
	err           error
	at            time.Duration // when it came, on the app's clock
	invalid       bool          // out of date, whatever its age
	given         bool          // it came with the page (answers.go)
	layers        []*layer
	uses          map[*viewer]struct{} // the UseQuery calls that show it
	unusedSince   time.Duration

	// cancel ends the fetch in flight, nil without one; run tells its answer
	// from that of an earlier one.
	cancel func()
	run    int
}

// viewer is a UseQuery call that shows an entry.
type viewer struct {
	changed func() // builds its component again
	off     bool   // not Enabled: it shows the answer and never asks for it
	back    func() // asks again, when its window has the focus or the computer the network back
	left    bool   // the window lost the focus once
	ask     func() // asks again: the interval passed
	missed  bool   // it passed while nobody saw the window
}

// layer is an optimistic change to an entry, until the server's answer has it.
type layer struct {
	apply   func(old any) any
	pending bool // its mutation has not ended
}

// entry returns the entry of a request, making it.
func (c *cache) entry(d *decl, body []byte, decode func([]byte) (any, error)) *entry {
	key := d.name + "?" + string(body)
	e := c.entries[key]
	if e == nil || e.old() {
		c.sweep()
		e = &entry{c: c, d: d, key: key, body: body, decode: decode, uses: map[*viewer]struct{}{}, unusedSince: c.o.Now()}
		e.invalid = c.changedWithin(d.name, d.maxAge) || c.changedWithin("", d.maxAge)
		c.entries[key] = e
		if ctx, ok := c.o.Markup(); ok || c.page != nil {
			if c.o.Now()-c.born > pageFresh {
				c.page = nil
			}
			e.ahead(ctx)
		}
	}
	return e
}

// sweep forgets what nothing showed for a while. There is no timer for it: it
// runs when there is something new to keep, or one more that nothing shows.
func (c *cache) sweep() {
	maps.DeleteFunc(c.entries, func(_ string, e *entry) bool { return e.old() })
}

func (e *entry) old() bool {
	return len(e.uses) == 0 && e.cancel == nil && e.c.o.Now()-e.unusedSince > keepUnused
}

// changedWithin reports whether name was invalidated less than age ago.
func (c *cache) changedWithin(name string, age time.Duration) bool {
	at, ok := c.changed[name]
	return ok && c.o.Now()-at < age
}

func (c *cache) invalidate(name string) {
	c.note(name)
	maps.DeleteFunc(c.page, func(_ string, a answer) bool { return a.Name == name })
	for _, e := range c.entries {
		if e.d.name == name {
			e.invalid = true
			if e.wanted() {
				e.fetch(anew)
			} else {
				e.stop() // its answer would be the old one
			}
		}
	}
}

// note records that the answers of a function, or of all for "", changed now.
func (c *cache) note(name string) {
	c.changed[name] = c.o.Now()
	noteChanged(name)
}

// reset forgets the answers of functions, or of all without any.
func (c *cache) reset(queries []AnyQuery) {
	c.resets++
	c.page = nil
	for _, q := range queries {
		c.note(q.query().name)
	}
	if len(queries) == 0 {
		c.note("")
	}
	for k, e := range c.entries {
		if len(queries) > 0 && !slices.ContainsFunc(queries, func(q AnyQuery) bool { return q.query() == e.d }) {
			continue
		}
		e.stop()
		if len(e.uses) == 0 {
			delete(c.entries, k)
			continue
		}
		e.server, e.shown, e.has, e.err, e.layers, e.invalid = nil, nil, false, nil, nil, true
		if e.wanted() {
			e.fetch(anew)
		} else {
			e.changed()
		}
	}
}

// wanted reports whether a UseQuery call that is Enabled shows the entry.
func (e *entry) wanted() bool {
	for v := range e.uses {
		if !v.off {
			return true
		}
	}
	return false
}

// stale reports whether the answer is to be asked for again when it is shown.
func (e *entry) stale(age time.Duration) bool {
	if e.given && !e.invalid && e.c.o.Now()-e.at < pageFresh {
		return false
	}
	return !e.has || e.err != nil || e.invalid || e.c.o.Now()-e.at >= age
}

// waits reports whether a mutation that changes the entry has not ended: an
// answer from before it would undo the change on the screen, so none is asked
// for until then.
func (e *entry) waits() bool {
	for _, l := range e.layers {
		if l.pending {
			return true
		}
	}
	return false
}

func (e *entry) stop() {
	if e.cancel != nil {
		e.cancel()
		e.cancel = nil
		e.run++
	}
}

// reason is why an answer is asked for.
type reason uint8

const (
	// shown: a component shows it and it is not up to date. The browser's cache
	// may answer (MaxAge), and a request in flight will do.
	shown reason = iota
	// due: its interval passed. A request in flight will do.
	due
	// anew: the app knows that it changed. A request in flight may have been
	// answered before that.
	anew
)

// fetch asks for the answer; by, unless nil, is the viewer that knows already.
func (e *entry) fetch(why reason, by ...*viewer) {
	if e.waits() || e.cancel != nil && why != anew {
		return
	}
	e.stop()
	e.run++
	run, fresh := e.run, e.invalid || why != shown
	cancel := e.c.o.Go("a web.UseQuery request to "+e.d.name, func(ctx context.Context) {
		out, err := e.d.roundTrip(ctx, e.body, fresh)
		noteAnswer(ctx, e, out, err)
		var v any
		if err == nil {
			v, err = e.decode(out)
		}
		e.c.o.Post(func() { e.answered(run, v, err) })
	})
	e.cancel = cancel
	e.changed(by...)
}

func (e *entry) answered(run int, v any, err error) {
	if e.run != run {
		return // stopped, or asked again since
	}
	e.cancel = nil
	e.err, e.given = err, false
	if err == nil {
		e.server, e.has, e.invalid, e.at = v, true, false, e.c.o.Now()
		// It was asked for after every mutation ended (waits), so it has their
		// changes.
		e.layers = nil
	}
	e.show()
}

// show applies the optimistic changes and builds the components again.
func (e *entry) show() {
	e.shown = e.server
	for _, l := range e.layers {
		if e.has {
			e.shown = l.apply(e.shown)
		}
	}
	e.changed()
}

func (e *entry) changed(but ...*viewer) {
	for v := range e.uses {
		if !slices.Contains(but, v) {
			v.changed()
		}
	}
}

// change puts an optimistic change on every answer to a function, and returns
// what ends it.
func (c *cache) change(name string, apply func(e *entry, old any) any) (end func(ok bool)) {
	type put struct {
		e *entry
		l *layer
	}
	var puts []put
	for _, e := range c.entries {
		if e.d.name != name || !e.has {
			continue
		}
		l := &layer{pending: true, apply: func(old any) any { return apply(e, old) }}
		e.stop() // an answer from before the mutation
		e.layers = append(e.layers, l)
		puts = append(puts, put{e, l})
		e.show()
	}
	return func(ok bool) {
		for _, p := range puts {
			p.l.pending = false
			if !ok {
				p.e.drop(p.l)
			}
		}
	}
}

// drop takes a change back.
func (e *entry) drop(l *layer) {
	for i, x := range e.layers {
		if x == l {
			e.layers = append(e.layers[:i:i], e.layers[i+1:]...)
			e.show()
			return
		}
	}
}
