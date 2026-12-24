package web

import (
	"context"
	"fmt"
	"reflect"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/internal/core"
	"github.com/kuronosu/tela/internal/wire"
)

// QueryResult is what [UseQuery] returns, with TanStack Query's names. It is
// comparable when T is.
type QueryResult[T any] struct {
	// Data is the latest answer, with the changes of the [Optimistic]
	// mutations in progress; the zero value before the first one.
	Data T
	// Err is why the latest request failed, nil after one that worked. Data
	// stays.
	Err error
	// IsPending is whether there is nothing to show yet: no answer and no
	// error.
	IsPending bool
	// IsFetching is whether a request is in flight, the first one or one that
	// brings Data up to date.
	IsFetching bool
	// IsPlaceholder is whether Data is of the previous request
	// ([KeepPreviousData]).
	IsPlaceholder bool

	e *entry
}

// Refetch asks again now, keeping Data meanwhile. Call it from a handler.
func (r QueryResult[T]) Refetch() {
	if r.e == nil {
		panic("web: Refetch called on a zero QueryResult; use the one web.UseQuery returned")
	}
	r.e.c.o.Post(func() { r.e.fetch(anew) })
}

// QueryOption configures [UseQuery].
type QueryOption func(*queryOptions)

type queryOptions struct {
	off       bool
	stale     time.Duration
	interval  time.Duration
	keepsPrev bool
}

// StaleTime is how long an answer counts as up to date: until then it is not
// asked for again when another component shows it or the window gets the focus.
// The default is 0, always.
func StaleTime(d time.Duration) QueryOption { return func(o *queryOptions) { o.stale = d } }

// Enabled(false) makes [UseQuery] wait: for the text of a search, for the answer
// to another query. IsPending is true meanwhile, IsFetching is not.
func Enabled(on bool) QueryOption { return func(o *queryOptions) { o.off = !on } }

// RefetchInterval asks again every d while the window can be seen: not while it
// is hidden or minimized, or its tab is not the one shown, and then once when it
// is seen again. For what changes all the time, a [Stream] costs less.
func RefetchInterval(d time.Duration) QueryOption {
	return func(o *queryOptions) { o.interval = d }
}

// KeepPreviousData shows the answer to the previous request until the new one's
// comes, with IsPlaceholder set: the next page of a table, the results of a
// search as it is typed.
func KeepPreviousData() QueryOption { return func(o *queryOptions) { o.keepsPrev = true } }

// UseQuery shows the answer of a function, kept up to date:
//
//	notes := web.UseQuery(ListNotes, Filter{Folder: folder})
//	switch {
//	case notes.IsPending:
//	    return kit.Spinner{}
//	case notes.Err != nil && len(notes.Data) == 0:
//	    return Div(Text(notes.Err.Error()), Button(OnClick(notes.Refetch), Text("Try again")))
//	}
//	return NoteList{notes.Data}
//
// Every component that asks for the same function with an equal request shares
// one answer and one call. What is known is shown from the first build, and
// asked for again if it is not up to date ([StaleTime]): when the component
// mounts, when the window or the tab gets the focus back, when a browser has a
// network again, and after an [Invalidates] or an Invalidate. A request that nobody shows any more is
// cancelled, and its answer is kept for five minutes. A new req shows its own
// answer; do not change Data, which others show too.
func UseQuery[Req, Resp any](f *QueryFunc[Req, Resp], req Req, opts ...QueryOption) QueryResult[Resp] {
	if f == nil {
		panic("web.UseQuery(nil, ...): pass a function declared with web.Query")
	}
	var o queryOptions
	for _, opt := range opts {
		opt(&o)
	}
	owner := core.CurrentOwner()
	body, err := f.d.encodeRequest(&req) // perf: once per build; a few hundred nanoseconds
	e := cacheOf(owner).entry(f.d, body, func(b []byte) (any, error) {
		var v Resp
		if err := wire.Unmarshal(b, &v); err != nil {
			return nil, fmt.Errorf("web: %s: the result cannot be read: %w", f.d.name, err)
		}
		return v, nil
	})
	if err != nil { // a type that declare refuses in dev mode
		e.err, o.off = err, true
	}

	core.QuietHooks(true) // in a page that is being made, inPage does the work
	_, build := tela.UseState(0)
	view := tela.UseOnce(func() *viewer {
		return &viewer{changed: func() { build.Update(func(n int) int { return n + 1 }) }}
	})
	_, seen := e.uses[view]
	tela.UseEffect(func() func() {
		e.uses[view], view.off = struct{}{}, o.off
		if e.c.entries[e.key] == nil { // swept between the build and now
			e.c.entries[e.key] = e
		}
		if !o.off && e.stale(o.stale) {
			e.fetch(shown, view)
		}
		return func() {
			delete(e.uses, view)
			if len(e.uses) == 0 {
				e.unusedSince, e.given = e.c.o.Now(), false
				e.stop()
				e.c.sweep()
			}
		}
	}, e, o.off)

	// Back from another window or tab, which is when a user looks again; not the
	// focus that a window gets when it opens.
	win := tela.UseWindow()
	view.back = func() { // the latest build's; tela.UseCallback brings reflect.MakeFunc
		if !o.off && e.stale(o.stale) {
			e.fetch(shown)
		}
	}
	interval := o.interval
	if o.off {
		interval = 0
	}
	view.ask = func() {
		if view.missed = owner.Paused(); !view.missed && interval > 0 {
			e.fetch(due)
		}
	}
	tela.UseMount(func() func() {
		d, ok := core.DesktopOf(win)
		if !ok {
			return nil
		}
		return d.WatchNetwork(func(online bool) {
			if online {
				view.back()
			}
		})
	})
	tela.UseMount(func() func() {
		focused := win.State().Focused
		return owner.OnWindowState(func(s tela.WindowState) {
			if view.missed {
				view.ask()
			}
			if s.Focused && !focused && view.left {
				view.back()
			}
			view.left = view.left || focused && !s.Focused
			focused = s.Focused
		})
	})
	tela.UseInterval(interval, view.ask)

	previous := tela.UseRef(previousData[Resp]{})
	core.QuietHooks(false)

	r := QueryResult[Resp]{e: e}
	ctx, page := owner.Markup()
	if page {
		loading, every := e.inPage(view, ctx != nil && !o.off, o.interval)
		core.NoteMarkup(loading, true)
		core.NoteMarkup(every, false)
	}
	r.Err, r.IsPending = e.err, !e.has && e.err == nil
	// The first build says what the effect after it does.
	r.IsFetching = e.cancel != nil || !page && !seen && !o.off && e.stale(o.stale) && !e.waits()
	switch {
	case e.has:
		r.Data, _ = e.shown.(Resp) // a nil of an interface type is the zero value
		previous.Current = previousData[Resp]{true, r.Data, e.c.resets}
	case o.keepsPrev && previous.Current.has && previous.Current.resets == e.c.resets && e.err == nil:
		r.Data, r.IsPending, r.IsPlaceholder = previous.Current.data, false, true
	}
	return r
}

// inPage is what UseQuery does in a page that is being made, by a server or by
// "tela build -web": no effect runs, so the build asks, and the page is made
// again with the answer. The browser's program is what keeps it up to date, and a
// page is not given one for that alone. It returns what does need one, "" for
// nothing: an answer that is not there, and asking again every interval.
func (e *entry) inPage(view *viewer, ask bool, interval time.Duration) (loading, every string) {
	e.uses[view] = struct{}{}
	if ask && !e.has && e.err == nil {
		e.fetch(shown, view)
	}
	if !e.has && e.err == nil {
		loading = "web.UseQuery"
	}
	if interval > 0 {
		every = "web.RefetchInterval"
	}
	return loading, every
}

type previousData[T any] struct {
	has    bool
	data   T
	resets int // cache.resets when it was shown
}

// MutationResult is what [UseMutation] returns, with TanStack Query's names.
type MutationResult[Req, Resp any] struct {
	// Data is the result of the latest Mutate that worked.
	Data Resp
	// Err is why the latest Mutate failed, nil while the next one runs.
	Err error
	// IsPending is whether the latest Mutate has not ended: disable the
	// button.
	IsPending bool
	// IsSuccess is whether the latest Mutate worked: show what follows, or go
	// there with a router.Navigate.
	IsSuccess bool

	m *mutation[Req, Resp]
}

// Mutate sends req. done, if given, gets the result on the UI thread, to close a
// dialog, empty a form or go to another screen; it is not called when the
// component is gone by then, so that it does not move a user who left. What must
// happen all the same goes in [OnSettled]. The mutation goes on without its
// component. Mutate is safe from any goroutine.
func (r MutationResult[Req, Resp]) Mutate(req Req, done ...func(resp Resp, err error)) {
	if r.m == nil {
		panic("web: Mutate called on a zero MutationResult; use the one web.UseMutation returned")
	}
	r.m.owner.Post(func() { r.m.start(req, done) })
}

// Reset forgets Data and Err, as before the first Mutate.
func (r MutationResult[Req, Resp]) Reset() {
	if r.m != nil {
		r.m.owner.Post(func() { r.m.run++; r.m.set.Set(mutationState[Resp]{}) })
	}
}

// MutationOption configures [UseMutation].
type MutationOption interface{ option() mutationOption }

type mutationOption struct {
	queries []AnyQuery
	// change is of Optimistic: it puts the change of req on the answers to
	// queries[0]. req is its type of request.
	change func(c *cache, req any) (end func(ok bool))
	// settled is of OnSettled, with the types req and resp.
	settled   func(resp any, err error, req any)
	req, resp reflect.Type
	// reset is of Resets: forget the answers to queries, or all without any.
	reset bool
}

func (o mutationOption) option() mutationOption { return o }

// Invalidates asks again for what [UseQuery] shows of these functions when the
// mutation ends, failed or not: the server knows what it did. The rest of their
// answers is asked for when it is next shown.
func Invalidates(queries ...AnyQuery) MutationOption { return mutationOption{queries: queries} }

// Resets forgets the answers of these functions when the mutation worked, or
// those of every function without any, and asks again for what is shown, which is
// pending until then. It is for signing in and out: [Invalidates] would show what
// the last user saw until the answer for the new one comes.
//
//	out := web.UseMutation(SignOut, web.Resets())
func Resets(queries ...AnyQuery) MutationOption { return mutationOption{queries: queries, reset: true} }

// OnSettled calls f on the UI thread when a Mutate ends, failed or not, with what
// it sent: TanStack Query's onSettled of useMutation. Unlike the done of Mutate
// it is called once for each Mutate, even when the component is gone by then, as
// when a dialog closed or the user went to another screen:
//
//	upload := web.UseMutation(Upload, web.OnSettled(func(f File, err error, sent NewFile) {
//	    if err != nil {
//	        toast.Error("Could not upload " + sent.Name)
//	    }
//	}))
//
// It runs before done, with the f of the latest build before the Mutate. What f
// captured of the component may be gone with it: setting its state does nothing
// then. It is not called when the app ends first.
func OnSettled[Req, Resp any](f func(resp Resp, err error, req Req)) MutationOption {
	if f == nil {
		panic("web.OnSettled(nil): pass the function to call when the mutation ends")
	}
	return mutationOption{
		req:  reflect.TypeFor[Req](),
		resp: reflect.TypeFor[Resp](),
		settled: func(resp any, err error, req any) {
			r, _ := resp.(Resp) // a nil of an interface type is the zero value
			q, _ := req.(Req)
			f(r, err, q)
		},
	}
}

// Optimistic shows the change at once, before the server confirms it, in every
// answer to query that the app holds: change gets the answer, the request that
// it answers and the one of the mutation, and returns the new answer. It must
// not write to old, which it takes back if the mutation fails: make a copy.
//
//	add := web.UseMutation(AddNote, web.Optimistic(ListNotes,
//	    func(old []Note, f Filter, n NewNote) []Note {
//	        if f.Folder != n.Folder {
//	            return old
//	        }
//	        return append(slices.Clone(old), Note{Title: n.Title})
//	    }))
//
// When the mutation ends the query is asked for again ([Invalidates]), and its
// answer takes the place of the change.
func Optimistic[QReq, QResp, Req any](query *QueryFunc[QReq, QResp], change func(old QResp, q QReq, req Req) QResp) MutationOption {
	if query == nil || change == nil {
		panic("web.Optimistic: pass a function declared with web.Query and the function that changes its answer")
	}
	return mutationOption{
		queries: []AnyQuery{query},
		req:     reflect.TypeFor[Req](),
		change: func(c *cache, req any) func(bool) {
			return c.change(query.d.name, func(e *entry, old any) any {
				var q QReq
				if query.d.decodeRequest(e.body, &q) != nil {
					return old // it was encoded from a QReq
				}
				o, _ := old.(QResp)
				return change(o, q, req.(Req))
			})
		},
	}
}

type mutationState[Resp any] struct {
	data    Resp
	err     error
	pending bool
	done    bool
}

// mutation is what a UseMutation call keeps; UI thread.
type mutation[Req, Resp any] struct {
	f       *MutationFunc[Req, Resp]
	owner   core.Owner
	set     tela.Setter[mutationState[Resp]]
	opts    []mutationOption // the latest build's
	run     int
	mounted bool
	at      int // in a page that is being made (sentTo)
}

// UseMutation gives a component a function that changes something, with the
// state of the latest call:
//
//	add := web.UseMutation(AddNote, web.Invalidates(ListNotes))
//	return Form(OnSubmit(func() {
//	    add.Mutate(NewNote{Title: title}, func(n Note, err error) {
//	        if err == nil {
//	            setTitle.Set("")
//	        }
//	    })
//	}),
//	    Input(AriaLabel("Title"), Bind(title, setTitle)),
//	    Button(Disabled(add.IsPending), Text("Add")),
//	    If(add.Err != nil, P(Textf("%v", add.Err))),
//	)
//
// [Invalidates], [Optimistic] and [Resets] say what it changes of what the app
// shows, and [OnSettled] what to do when it ends, component or not. [SubmitTo] is
// for a form that a browser can send without the program.
func UseMutation[Req, Resp any](f *MutationFunc[Req, Resp], opts ...MutationOption) MutationResult[Req, Resp] {
	if f == nil {
		panic("web.UseMutation(nil, ...): pass a function declared with web.Mutation")
	}
	owner := core.CurrentOwner().Main()
	st, set := tela.UseState(mutationState[Resp]{})
	m := tela.UseOnce(func() *mutation[Req, Resp] {
		return &mutation[Req, Resp]{f: f, owner: owner, set: set, at: placeInPage(owner, f.d.name)}
	})
	m.f, m.opts = f, m.opts[:0]
	for _, o := range opts {
		o := o.option()
		what := "web.Optimistic"
		if o.settled != nil {
			what = "web.OnSettled"
		}
		if o.req != nil && o.req != reflect.TypeFor[Req]() {
			panic(fmt.Sprintf("web.UseMutation(%s): the function of %s takes a %s, and the request of %s is a %s", f.d.name, what, o.req, f.d.name, reflect.TypeFor[Req]()))
		}
		if o.resp != nil && o.resp != reflect.TypeFor[Resp]() {
			panic(fmt.Sprintf("web.UseMutation(%s): the function of %s takes a %s, and the result of %s is a %s", f.d.name, what, o.resp, f.d.name, reflect.TypeFor[Resp]()))
		}
		m.opts = append(m.opts, o)
	}
	core.QuietHooks(true)
	tela.UseMount(func() func() {
		m.mounted = true
		return func() { m.mounted = false }
	})
	core.QuietHooks(false)
	if ctx, page := owner.Markup(); page {
		if s := m.sentTo(ctx); s != nil {
			st.err, st.done = s.err, s.err == nil
			if st.done {
				st.err = wire.Unmarshal(s.out, &st.data)
			}
		}
	}
	return MutationResult[Req, Resp]{Data: st.data, Err: st.err, IsPending: st.pending, IsSuccess: st.done, m: m}
}

func (m *mutation[Req, Resp]) start(req Req, done []func(Resp, error)) {
	m.run++
	// What the build may change while the goroutine runs.
	run, f, opts, c := m.run, m.f, append([]mutationOption(nil), m.opts...), cacheOf(m.owner)
	var ends []func(bool)
	for _, o := range opts {
		if o.change != nil {
			ends = append(ends, o.change(c, req))
		}
	}
	m.set.Update(func(s mutationState[Resp]) mutationState[Resp] {
		s.err, s.pending, s.done = nil, true, false
		return s
	})
	m.owner.Go("a web.UseMutation request to "+f.d.name, func(ctx context.Context) {
		resp, err := f.Call(ctx, req)
		m.owner.Post(func() {
			for _, end := range ends {
				end(err == nil)
			}
			for _, o := range opts {
				if o.reset {
					if err == nil {
						c.reset(o.queries)
					}
					continue
				}
				for _, q := range o.queries {
					c.invalidate(q.query().name)
				}
			}
			for _, o := range opts {
				if o.settled != nil {
					o.settled(resp, err, req)
				}
			}
			if !m.mounted {
				return
			}
			if m.run == run {
				m.set.Update(func(s mutationState[Resp]) mutationState[Resp] {
					s.err, s.pending, s.done = err, false, err == nil
					if err == nil {
						s.data = resp
					}
					return s
				})
			}
			for _, told := range done {
				told(resp, err)
			}
		})
	})
}
