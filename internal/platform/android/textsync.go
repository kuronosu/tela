package android

import (
	"slices"
	"unicode/utf16"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/internal/textdoc"
)

// The keyboard must be answered at once, on Android's main thread, about the
// text around the caret, and that thread does not wait for Go. So the
// Activity has a copy of the focused field (TextField.java), which the
// keyboard reads and edits:
//
//   - Each edit goes to Go with a number, as what changed in the copy, and
//     becomes events for the app (textdoc.Steps).
//   - Once the app has handled them, its field is compared with the copy. If
//     it holds something else (it refused the text, the user moved the caret,
//     another field has the focus) Go sends its own, with the number of the
//     last edit it knows. The Activity takes it only if it has none newer:
//     what the user typed meanwhile is not lost, and the comparison after
//     that edit sends the field again.
//
// So the copy may be behind the app for some milliseconds, and never for
// good.

// textSync is Go's side of the copy, on the UI thread.
type textSync struct {
	field textdoc.Field
	open  bool // a field has the focus

	// The copy as of its last edit, and as the app is told of it.
	units []uint16
	doc   textdoc.Doc
	seq   int32 // the number of that edit
	// quiet: the composition is a word that was there before. A keyboard
	// makes one of the word at the caret as soon as the caret is there, to
	// correct it. A composition for the app would begin with the word deleted,
	// so what the keyboard does with this one is plain edits.
	quiet bool

	sent    []textUpdate // the updates since that edit, which it may have taken
	last    int32        // the number of the last update
	session int32        // of the first update for this field
	restart bool         // the keyboard must start over with the next update
	begun   int32        // the last update that says so
}

// textUpdate is the app's field, sent to the copy.
type textUpdate struct {
	id, seq int32 // seq is the last edit it knows
	units   []uint16
	doc     textdoc.Doc
	restart bool // the keyboard must start over: this is another field
}

// textEdit is what the keyboard did to the copy, in UTF-16 units.
type textEdit struct {
	seq        int32
	taken      int32 // the number of the last update the copy took
	head, tail int32 // the units before and after what changed
	middle     []uint16
	// The selection, and the composition, -1 without one.
	anchor, cursor, markStart, markEnd int32
}

// begin starts a field, or ends the one there was.
func (s *textSync) begin(open bool) {
	s.field, s.open = textdoc.Field{}, open
	s.session, s.restart = s.last+1, open
}

// edited takes an edit and returns what the app must be told.
func (s *textSync) edited(e textEdit) []textdoc.Step {
	for _, u := range s.sent {
		if u.id == e.taken {
			s.units, s.doc, s.quiet = u.units, u.doc, false
		}
	}
	from, n := s.doc, int32(len(s.units))
	head := min(max(e.head, 0), n)
	tail := min(max(e.tail, 0), n-head)
	s.units = slices.Concat(s.units[:head], e.middle, s.units[n-tail:])
	d := textdoc.FromUnits(s.units, int(e.anchor), int(e.cursor), int(e.markStart), int(e.markEnd))
	s.quiet = d.Marked() && (s.quiet || !from.Marked() && len(d.Text) <= len(from.Text) &&
		from.Text[:d.MarkEnd] == d.Text[:d.MarkEnd])
	if s.quiet {
		d = d.Unmark()
	}
	s.doc = d
	// The copy has not taken what was sent before this edit, and will not.
	s.seq, s.sent = e.seq, nil
	if !s.open {
		return nil
	}
	if e.taken < s.session {
		s.restart = true // an edit of the field before this one
		return nil
	}
	if _, known := s.field.Doc(); known && from.Composing() && !s.field.Composing() {
		// The app ended the composition (a tap elsewhere in the text) and the
		// keyboard did not know yet: its text has no place any more.
		return nil
	}
	return textdoc.Steps(from, s.doc)
}

// update returns what the copy must be told, if anything, when the app has
// handled every edit. taken is the last update the copy took.
func (s *textSync) update(taken int32) (u textUpdate, ok bool) {
	if !s.open {
		return u, false
	}
	restart := s.restart || s.begun > taken
	d, known := s.field.Doc()
	have := s.doc
	if n := len(s.sent); n > 0 {
		have = s.sent[n-1].doc
	}
	// A password is not told: the copy has what the user typed, for the
	// keyboard to delete.
	if !restart && (!known || textdoc.Same(have, d)) {
		return u, false
	}
	s.last++
	u = textUpdate{id: s.last, seq: s.seq, units: utf16.Encode([]rune(d.Text)), doc: d, restart: restart}
	if restart {
		s.begun = u.id
	}
	s.restart = false
	s.sent = append(s.sent, u)
	return u, true
}

// inputField is the number of a field for Shim.field: its purpose, plus 256
// for one of several lines, or -1 without one.
func inputField(st *platform.TextInputState) int32 {
	if st == nil {
		return -1
	}
	n := int32(st.Purpose)
	if st.Multiline {
		n += 256
	}
	return n
}

// unpack takes n UTF-16 units, at most 4, out of v, the first in its low
// bits; pack puts up to 4 into one. Text crosses to Java like this: a string
// would need calls back into it.
func unpack(to []uint16, v uint64, n int32) []uint16 {
	for range min(n, 4) {
		to = append(to, uint16(v))
		v >>= 16
	}
	return to
}

func pack(units []uint16) uint64 {
	var v uint64
	for i, u := range units[:min(len(units), 4)] {
		v |= uint64(u) << (16 * i)
	}
	return v
}
