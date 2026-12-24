package platform

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// The history of a page (platform contract v21, ADR-350): where a backend
// runs inside a browser, the page has an address the user reads, shares and
// reloads, and a history the browser's back and forward buttons move in. A
// backend that has one implements [HistoryBackend]. See "History" in the
// package documentation.

// HistoryBackend is an optional interface of a [Backend] whose app has an
// address and a history of its own.
type HistoryBackend interface {
	// History returns the app's history, or nil when it has none. It is
	// the same value for the backend's life.
	History() History
}

// History is the address and the session history of the app. Locations are
// "path?query#hash" inside the app's site: the path starts with "/" and
// does not have the site's base path (an app served under
// https://example.com/notes/ is at "/" there, and "/3" is
// https://example.com/notes/3). They are as the address has them, percent
// encoded. Methods must be called on the UI thread.
type History interface {
	// Entries returns the locations of the app's entries, oldest first,
	// and the index of the current one. There is always at least one. The
	// entries after the current one are only those this run of the app
	// made: a page reloaded in the middle of its history does not know
	// them, though the browser's forward button does. The slice is the
	// caller's.
	Entries() (entries []string, index int)
	// Push adds an entry for location after the current one, dropping
	// those that followed it, and makes it current. An invalid location
	// panics ([CheckLocation]).
	Push(location string)
	// Replace changes the location of the current entry.
	Replace(location string)
	// Go moves delta entries, back when negative, as far as the history
	// goes inside the app: it never leaves the page. The move is
	// asynchronous, and arrives as a [HistoryEvent]; 0 does nothing. A
	// Push or Replace called before it arrives runs after it.
	Go(delta int)
	// Href returns the address of location as a link shows it: with the
	// site's base path ("/notes/3"), or absolute.
	Href(location string) string
	// Open opens address, as the Href of a link has it (relative to the
	// page, or absolute), without leaving this page, where the browser puts
	// the links that are clicked with mods held: another tab with the
	// primary modifier, another window with Shift. It must be called while
	// an event of the user is handled, or the browser may stop it, without
	// telling. An address that is not one of a page is given to the
	// application of its scheme (mailto:), and one that runs code
	// (javascript:) is an error.
	Open(address string, mods Modifiers) error
}

// HistoryEvent is delivered, with a nil Window, when the current entry
// changed otherwise than by Push and Replace: the browser's back and
// forward buttons, [History].Go, or an address the user edited (only its
// hash can change without loading the page again). Entries reflects it
// already.
type HistoryEvent struct {
	// Location is the current entry's.
	Location string
	// Index is its place in Entries.
	Index int
}

func (HistoryEvent) isEvent() {}

// CheckLocation panics with an actionable message if location is not one
// that History.Push and Replace take: it must start with a single "/" (two
// would name another host), and hold valid UTF-8 without control
// characters.
func CheckLocation(method, location string) {
	switch {
	case !strings.HasPrefix(location, "/") || strings.HasPrefix(location, "//") || strings.HasPrefix(location, `/\`):
		panic(fmt.Sprintf("platform: History.%s(%q): a location is a path inside the app that starts with one slash, such as \"/notes/3?edit=1\"", method, location))
	case !utf8.ValidString(location) || strings.ContainsFunc(location, func(r rune) bool { return r < 0x20 || r == 0x7f }):
		panic(fmt.Sprintf("platform: History.%s(%q): a location is valid UTF-8 without control characters; percent-encode them", method, location))
	}
}

// SessionEntries is the bookkeeping of a [History]: the entries the app
// knows and the current one, as a browser keeps them. Backends embed the
// rules here so that they agree. The zero value has no entry; start with
// Reset.
type SessionEntries struct {
	list  []string
	index int
}

// Reset starts from entries with the one at index current.
func (s *SessionEntries) Reset(entries []string, index int) {
	s.list, s.index = append([]string(nil), entries...), index
}

// Entries returns a copy of the entries, and the current one's index.
func (s *SessionEntries) Entries() ([]string, int) { return append([]string(nil), s.list...), s.index }

// Current returns the location of the current entry.
func (s *SessionEntries) Current() string { return s.list[s.index] }

// Push drops the entries after the current one and adds location.
func (s *SessionEntries) Push(location string) {
	s.list = append(s.list[:s.index+1:s.index+1], location)
	s.index++
}

// Replace changes the current entry.
func (s *SessionEntries) Replace(location string) { s.list[s.index] = location }

// Clamp returns the part of delta that stays inside the known entries.
func (s *SessionEntries) Clamp(delta int) int {
	return min(max(delta, -s.index), len(s.list)-1-s.index)
}

// Arrive makes index current with location, as the browser reports it: an
// entry after the known ones (forward after a reload) extends them, those
// in between unknown and taken as the same location.
func (s *SessionEntries) Arrive(index int, location string) {
	index = max(index, 0)
	for len(s.list) <= index {
		s.list = append(s.list, location)
	}
	s.index = index
	s.list[index] = location
}
