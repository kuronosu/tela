package web

import (
	"unicode/utf8"

	"github.com/kuronosu/tela/internal/platform"
)

// The text field's edits are read from the element's text, not from its
// events: what an input event says differs between browsers, keyboards and
// languages (Android's keyboards replace the word before the caret, iOS
// sends no composition for its suggestions), and the text after it is the
// one thing they agree on. ProseMirror and CodeMirror read Android's edits
// the same way.

// mirrored is the text of the hidden element as Tela wrote it, or as the
// last edit left it: the field's committed text around the caret and its
// selection, in bytes. Without surrounding text (a password), it is anchor
// alone: a character to delete, so that Backspace is an edit there too.
type mirrored struct {
	Text       string
	Start, End int
	Anchored   bool
	// Skipped are the code points of the field before Text.
	Skipped int
}

// anchor is the invisible text (zero width space) of a mirrored field
// without text of its own.
const anchor = "\u200b"

// mirrorLimit bounds the text given to the element: enough context for a
// keyboard, and no copy of a long document at every key.
const mirrorLimit = 4000

// mirror returns the element's text for the state st.
func mirror(st *platform.TextInputState) mirrored {
	s := st.Surrounding
	if s == nil {
		return mirrored{Text: anchor, Start: len(anchor), End: len(anchor), Anchored: true}
	}
	lo, hi := min(s.Cursor, s.Anchor), max(s.Cursor, s.Anchor)
	text, skipped := s.Text, 0
	if len(text) > 2*mirrorLimit {
		if hi-lo > mirrorLimit {
			// A selection too long to mirror: its end, which is what
			// typing replaces.
			lo = hi
			for i := 0; i < mirrorLimit || !utf8.RuneStart(text[lo]); i++ {
				lo--
			}
		}
		from, to := max(lo-mirrorLimit, 0), min(hi+mirrorLimit, len(text))
		for !utf8.RuneStart(text[from]) {
			from++
		}
		for to < len(text) && !utf8.RuneStart(text[to]) {
			to--
		}
		skipped = utf8.RuneCountInString(text[:from])
		text, lo, hi = text[from:to], lo-from, hi-from
	}
	return mirrored{Text: text, Start: lo, End: hi, Skipped: skipped}
}

// edit is what changed in the element: bytes of the committed text deleted
// before and after the caret, the text inserted there, and whether the
// selection was deleted with nothing in its place.
type edit struct {
	Before, After int
	Insert        string
	// DeleteSelection: the selection went away with nothing in its place.
	DeleteSelection bool
	// Cursor is the caret, in Insert.
	Cursor int
}

// diff returns the edit that turned m into the text next with the caret at
// cursor.
func (m mirrored) diff(next string, cursor int) edit {
	base, c := m.Text[:m.Start]+m.Text[m.End:], m.Start
	cursor = min(max(cursor, 0), len(next))
	if m.Start != m.End && next == m.Text {
		if cursor == m.End {
			// The selection typed over with the same text.
			return edit{Insert: m.Text[m.Start:m.End], Cursor: m.End - m.Start}
		}
		return edit{Cursor: 0}
	}
	p := 0
	for p < c && p < len(next) && base[p] == next[p] {
		p++
	}
	for p > 0 && (p < len(next) && !utf8.RuneStart(next[p]) || p < len(base) && !utf8.RuneStart(base[p])) {
		p--
	}
	q := 0
	for q < len(base)-c && q < len(next)-p && base[len(base)-1-q] == next[len(next)-1-q] {
		q++
	}
	for q > 0 && (!utf8.RuneStart(base[len(base)-q]) || !utf8.RuneStart(next[len(next)-q])) {
		q--
	}
	e := edit{Before: c - p, After: len(base) - q - c, Insert: next[p : len(next)-q]}
	e.Cursor = min(max(cursor-p, 0), len(e.Insert))
	e.DeleteSelection = m.Start != m.End && e.Insert == ""
	return e
}

// empty reports an edit that changed nothing.
func (e edit) empty() bool {
	return e.Before == 0 && e.After == 0 && e.Insert == "" && !e.DeleteSelection
}

// apply returns m after e's deletions, and with its insertion when commit is
// set: the committed text that the next edit starts from.
func (m mirrored) apply(e edit, commit bool) mirrored {
	base, c := m.Text[:m.Start]+m.Text[m.End:], m.Start
	ins := ""
	if commit {
		ins = e.Insert
	}
	head := base[:c-e.Before]
	return mirrored{Text: head + ins + base[c+e.After:], Start: len(head) + len(ins), End: len(head) + len(ins), Anchored: m.Anchored, Skipped: m.Skipped}
}
