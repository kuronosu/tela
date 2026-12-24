package headless

import "github.com/kuronosu/tela/internal/platform"

// History is the fake browser's history (Options.History). Its methods are
// safe from any goroutine; the platform.History ones follow the platform
// contract.
type History struct {
	b *Backend
	s platform.SessionEntries // guarded by b.mu
	// moves counts the moves that wait in the loop: Push and Replace called
	// meanwhile run after them.
	moves int
	// Base is the base path Href adds ("/notes").
	base string
}

var (
	_ platform.HistoryBackend = (*Backend)(nil)
	_ platform.History        = (*History)(nil)
)

func newHistory(b *Backend, location string) *History {
	platform.CheckLocation("headless.Options.History", location)
	h := &History{b: b}
	h.s.Reset([]string{location}, 0)
	return h
}

// History returns the backend's history as an app sees it, nil without
// Options.History.
func (b *Backend) History() platform.History {
	if b.history == nil {
		return nil
	}
	return b.history
}

// FakeHistory returns the fake browser's history, or nil without
// Options.History.
func (b *Backend) FakeHistory() *History { return b.history }

// Entries: see platform.History.
func (h *History) Entries() ([]string, int) {
	h.b.mu.Lock()
	defer h.b.mu.Unlock()
	return h.s.Entries()
}

// Push: see platform.History.
func (h *History) Push(location string) {
	platform.CheckLocation("Push", location)
	h.change(func() { h.s.Push(location) })
}

// Replace: see platform.History.
func (h *History) Replace(location string) {
	platform.CheckLocation("Replace", location)
	h.change(func() { h.s.Replace(location) })
}

// change runs f now, or after the moves in the queue.
func (h *History) change(f func()) {
	h.b.mu.Lock()
	defer h.b.mu.Unlock()
	if h.moves == 0 {
		f()
		return
	}
	h.b.loop.Post(func() {
		h.b.mu.Lock()
		defer h.b.mu.Unlock()
		f()
	})
}

// Go moves in the history, as the app does and as the browser's buttons do:
// the move arrives through the loop.
func (h *History) Go(delta int) {
	if delta == 0 {
		return
	}
	h.b.mu.Lock()
	h.moves++
	h.b.loop.Post(func() {
		h.b.mu.Lock()
		defer h.b.mu.Unlock()
		h.moves--
		if d := h.s.Clamp(delta); d != 0 {
			es, i := h.s.Entries()
			h.arrive(i+d, es[i+d])
		}
	})
	h.b.mu.Unlock()
	h.b.signal()
}

// Visit is the user giving the page another address without loading it again
// (another hash): a new entry for location.
func (h *History) Visit(location string) {
	platform.CheckLocation("Visit", location)
	h.b.mu.Lock()
	h.s.Push(location)
	_, i := h.s.Entries()
	h.b.loop.Enqueue(nil, platform.HistoryEvent{Location: location, Index: i})
	h.b.mu.Unlock()
	h.b.signal()
}

// SetBase sets the base path that Href adds ("/notes"), as a site served
// under it has.
func (h *History) SetBase(base string) {
	h.b.mu.Lock()
	defer h.b.mu.Unlock()
	h.base = base
}

// Open records the address in Backend.Opened, as it is given.
func (h *History) Open(address string, _ platform.Modifiers) error {
	return desktop{h.b}.open(OpenRequest{Target: address})
}

// Href: see platform.History.
func (h *History) Href(location string) string {
	platform.CheckLocation("Href", location)
	h.b.mu.Lock()
	defer h.b.mu.Unlock()
	return h.base + location
}

// arrive makes the entry at index current; b.mu is held.
func (h *History) arrive(index int, location string) {
	h.s.Arrive(index, location)
	h.b.loop.Enqueue(nil, platform.HistoryEvent{Location: location, Index: index})
}
