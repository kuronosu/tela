package router

import (
	"slices"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/internal/core"
	"github.com/kuronosu/tela/internal/platform"
)

// address keeps the history of a Router and that of the page the app runs
// in, in a browser, the same: the Router's state is the truth between two
// builds, and what changed in it is told to the page after each; the moves of
// the browser's own buttons replace it.
type address struct {
	page platform.History // nil outside a browser
	// at is what the page has, or will when its moves arrive, and moves
	// the indexes that moves of ours go to.
	at    history
	moves []int
}

// useAddress returns the page's address for the Router that builds, and the
// history it starts at.
func useAddress(initial string, moved func(history)) (*address, history) {
	ref := tela.UseRef[*address](nil)
	page := core.UseHistory(func(e platform.HistoryEvent) {
		if h, ok := ref.Current.arrived(e); ok {
			moved(h)
		}
	})
	if ref.Current != nil {
		return ref.Current, history{}
	}
	a := &address{page: page}
	ref.Current = a
	if page == nil {
		return a, newHistory(initial)
	}
	a.at.Entries, a.at.Index = page.Entries()
	if initial != "" && len(a.at.Entries) == 1 && a.at.Entries[0] == "/" {
		// The site's root, and not a page the user asked for.
		return a, newHistory(initial) // sync tells the page
	}
	return a, a.at
}

// maxEntries is how many entries a history keeps: Chromium's
// kMaxSessionHistoryEntries.
const maxEntries = 50

// push is h.push, which drops the oldest entry of a history that is full when
// it is only the app's: the browser bounds a page's.
func (a *address) push(h history, loc Location) history {
	h = h.push(loc)
	if n := len(h.Entries) - maxEntries; a.page == nil && n > 0 {
		h.Entries, h.Index = h.Entries[n:], h.Index-n
	}
	return h
}

// goTo pushes loc, or replaces the current entry when it is the same
// location, as a click on the link of the page one is on does.
func (a *address) goTo(h history, loc Location) history {
	if h.current() == loc {
		return h.replace(loc)
	}
	return a.push(h, loc)
}

// arrived takes a move of the page, and returns the history after it unless
// the Router made it.
func (a *address) arrived(e platform.HistoryEvent) (history, bool) {
	if len(a.moves) > 0 && a.moves[0] == e.Index {
		a.moves = a.moves[1:]
		return history{}, false
	}
	a.moves = nil
	a.at.Entries, a.at.Index = a.page.Entries()
	return a.at, true
}

// sync tells the page what the Router did: the moves, and the entries that
// are not the page's.
func (a *address) sync(h history) {
	if a.page == nil || h.Index == a.at.Index && slices.Equal(h.Entries, a.at.Entries) {
		return
	}
	i := a.at.Index
	move := func(to int) {
		if to != i {
			a.moves = append(a.moves, to)
			a.page.Go(to - i)
			i = to
		}
	}
	old := a.at.Entries
	first := 0 // the first entry that is not the page's
	for first < len(old) && first < len(h.Entries) && old[first] == h.Entries[first] {
		first++
	}
	if n := len(h.Entries); first == n && n < len(old) && n > 1 {
		first-- // the last one again, which drops what the page has after it
	}
	switch {
	case first == len(h.Entries):
		move(h.Index)
	case len(old) == len(h.Entries) && slices.Equal(old[first+1:], h.Entries[first+1:]):
		move(first) // one replaced
		a.page.Replace(h.Entries[first])
		move(h.Index)
	default:
		// A push drops what the page has after it, a Replace does not.
		if rest := h.Entries[first:]; first == 0 || first == i && (len(rest) > 1 || i == len(old)-1) {
			move(first)
			a.page.Replace(h.Entries[first])
			first++
		} else {
			move(first - 1)
		}
		for _, loc := range h.Entries[first:] {
			a.page.Push(loc)
			i++
		}
		// The current entry is the last one pushed, or a move after.
		i = len(h.Entries) - 1
		move(h.Index)
	}
	a.at = h
}

// href is the address of loc as a link shows it.
func (a *address) href(loc Location) string {
	if a == nil || a.page == nil {
		return loc.String()
	}
	return a.page.Href(loc.String())
}
