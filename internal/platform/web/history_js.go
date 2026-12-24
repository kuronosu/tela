package web

import (
	"fmt"
	"strings"
	"syscall/js"
	"time"

	"github.com/kuronosu/tela/internal/platform"
)

// history is the page's address and session history as the app's.
//
// The state object of each entry holds its place among the app's entries and
// the locations before it, so that a page that is loaded again, or come back
// to, knows how far back it can go.
type history struct {
	b    *Backend
	ls   listeners
	api  js.Value
	site site
	s    platform.SessionEntries
	// moving: a Go is on its way; after are the changes that wait for it.
	moving bool
	after  []func()
	limit  *time.Timer
	// memory: the page has no history of its own (a sandboxed frame, a
	// file), and the entries are only here.
	memory bool
}

var _ platform.History = (*history)(nil)

// keptEntries bounds the locations an entry's state holds: browsers bound
// its size (2 MB in Firefox before 2021).
const keptEntries = 50

func newHistory(b *Backend) *history {
	h := &history{b: b, api: global.Get("history")}
	base := ""
	if document.Call("querySelector", "base[href]").Truthy() {
		base = document.Get("baseURI").String()
	}
	h.site = newSite(base, global.Get("location").Get("pathname").String())
	h.load()
	h.ls.on(global, "popstate", func(js.Value) { h.arrived(); b.pump() })
	return h
}

// load reads the entries from the current one's state.
func (h *history) load() {
	here := h.here()
	if i, es, ok := h.state(); ok {
		h.s.Reset(append(es, here), i)
		return
	}
	h.s.Reset([]string{here}, 0)
	h.stamp(here)
}

// here is the location of the current entry: as the app gave it, or that of
// the page's address, which browsers percent-encode.
func (h *history) here() string {
	if st := h.api.Get("state"); st.Type() == js.TypeObject && st.Get("telaAt").Type() == js.TypeString {
		if loc := st.Get("telaAt").String(); strings.HasPrefix(loc, "/") {
			return loc
		}
	}
	l := global.Get("location")
	return h.site.location(l.Get("pathname").String(), l.Get("search").String(), l.Get("hash").String())
}

// state reads the current entry's state: its index, and the locations of the
// entries before it, as many as its index.
func (h *history) state() (index int, before []string, ok bool) {
	st := h.api.Get("state")
	if st.Type() != js.TypeObject || st.Get("telaIndex").Type() != js.TypeNumber {
		return 0, nil, false
	}
	index = st.Get("telaIndex").Int()
	list := st.Get("telaBefore")
	n := 0
	if list.Truthy() {
		n = list.Length()
	}
	if index < 0 || index > 1<<20 {
		return 0, nil, false
	}
	for i := range index {
		loc := "/" // older than what is kept
		if j := i - (index - n); j >= 0 {
			loc = list.Index(j).String()
		}
		before = append(before, loc)
	}
	return index, before, true
}

// stateOf makes the state of the current entry.
func (h *history) stateOf() js.Value {
	es, i := h.s.Entries()
	before := global.Get("Array").New()
	for _, loc := range es[max(0, i-keptEntries):i] {
		before.Call("push", loc)
	}
	return props("telaIndex", i, "telaBefore", before, "telaAt", es[i])
}

// stamp gives the current entry its state and the address of location.
func (h *history) stamp(location string) { h.call("replaceState", location) }

func (h *history) call(method, location string) {
	if h.memory {
		return
	}
	if try(func() { h.api.Call(method, h.stateOf(), "", h.site.href(location)) }) != nil {
		h.memory = true
	}
}

// Entries: see platform.History.
func (h *history) Entries() ([]string, int) { return h.s.Entries() }

// Href: see platform.History.
func (h *history) Href(location string) string {
	platform.CheckLocation("Href", location)
	return h.site.href(location)
}

// Open: see platform.History.
func (h *history) Open(address string, mods platform.Modifiers) error {
	var uri string
	if err := try(func() { uri = global.Get("URL").New(address, document.Get("baseURI")).Get("href").String() }); err != nil {
		return fmt.Errorf("web: Open(%q): %w", address, err)
	}
	return h.b.openLink("Open", uri, "noopener", mods)
}

// Push: see platform.History.
func (h *history) Push(location string) {
	platform.CheckLocation("Push", location)
	h.change(func() { h.s.Push(location); h.call("pushState", location) })
}

// Replace: see platform.History.
func (h *history) Replace(location string) {
	platform.CheckLocation("Replace", location)
	h.change(func() { h.s.Replace(location); h.stamp(location) })
}

// change runs f, after a move on its way.
func (h *history) change(f func()) {
	if h.moving {
		h.after = append(h.after, f)
		return
	}
	f()
}

// Go: see platform.History.
func (h *history) Go(delta int) {
	h.change(func() {
		d := h.s.Clamp(delta)
		if d == 0 {
			return
		}
		h.moving = true
		if h.memory {
			h.b.loop.Post(func() {
				es, i := h.s.Entries()
				h.arrive(i+d, es[i+d])
			})
			h.b.signal()
			return
		}
		h.api.Call("go", d)
		// A browser may drop the move (another navigation).
		h.limit = h.b.after(time.Second, h.moved)
	})
}

// arrived follows a popstate event.
func (h *history) arrived() {
	loc := h.here()
	if i, before, ok := h.state(); ok {
		if es, _ := h.s.Entries(); i >= len(es) {
			// Forward, past a page that was loaded again in the middle.
			h.s.Reset(append(before, loc), i)
		}
		h.arrive(i, loc)
		return
	}
	// An address the user typed or a link of the page around the app: only
	// the hash can change without loading the page.
	h.s.Push(loc)
	h.stamp(loc)
	_, i := h.s.Entries()
	h.arrive(i, loc)
}

func (h *history) arrive(index int, location string) {
	h.s.Arrive(index, location)
	h.b.loop.Enqueue(nil, platform.HistoryEvent{Location: location, Index: index})
	h.moved()
}

// moved runs the changes that waited for a move.
func (h *history) moved() {
	if h.limit != nil {
		h.limit.Stop()
		h.limit = nil
	}
	h.moving = false
	for len(h.after) > 0 && !h.moving {
		f := h.after[0]
		h.after = h.after[1:]
		f()
	}
}
