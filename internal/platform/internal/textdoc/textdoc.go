// Package textdoc is the text field as a phone's keyboard sees it, and the
// way from what the keyboard did to it to the events of the platform
// contract (ADR-382).
//
// The keyboards of Android and iOS edit a document: they read the text around
// the caret, mark a part of it as the composition, replace a word they
// corrected and move the selection. The contract has events relative to the
// caret (platform.IMEEvent) and the committed text of the app's field
// (platform.SurroundingText). So each side keeps a [Doc]: the keyboard edits
// one, [Steps] turns the difference into events, and [Field] is the one of the
// app, compared with the other once the app has handled them. The text after
// an edit is the one thing all keyboards agree on; package web reads the edits
// of browsers the same way.
//
// Offsets are bytes of UTF-8 here. The systems count UTF-16 code units:
// [FromUnits], [Doc.Unit] and [Doc.Byte] convert.
package textdoc

import (
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/utf16x"
)

// Doc is a field's text with the composition in its place.
type Doc struct {
	Text string
	// Anchor and Cursor are the selection; the caret is at Cursor.
	Anchor, Cursor int
	// MarkStart and MarkEnd are the composition, none when equal.
	MarkStart, MarkEnd int
}

// Selection returns the selection in order.
func (d Doc) Selection() (start, end int) {
	return min(d.Anchor, d.Cursor), max(d.Anchor, d.Cursor)
}

// Marked reports whether there is a composition.
func (d Doc) Marked() bool { return d.MarkStart < d.MarkEnd }

// Unit returns the UTF-16 offset of the byte offset o.
func (d Doc) Unit(o int) int { return utf16x.FromByte(d.Text, o) }

// Byte returns the byte offset of the UTF-16 offset u.
func (d Doc) Byte(u int) int { return utf16x.ToByte(d.Text, u) }

// FromUnits returns the document of a system's text and offsets in UTF-16;
// without a composition markStart is negative. A surrogate without its other
// half becomes U+FFFD, which is one unit too, so the offsets stay right.
func FromUnits(units []uint16, anchor, cursor, markStart, markEnd int) Doc {
	d := Doc{Text: string(utf16.Decode(units))}
	d.Anchor, d.Cursor = d.Byte(anchor), d.Byte(cursor)
	if markStart >= 0 && markStart < markEnd {
		d.MarkStart, d.MarkEnd = d.Byte(markStart), d.Byte(markEnd)
	}
	return d
}

// Replace puts s in the place of the bytes [start, end), with the caret after
// it. A composition ends.
func (d Doc) Replace(start, end int, s string) Doc {
	at := start + len(s)
	return Doc{Text: d.Text[:start] + s + d.Text[end:], Anchor: at, Cursor: at}
}

// place is where typed text goes: the composition, or else the selection.
func (d Doc) place() (start, end int) {
	if d.Marked() {
		return d.MarkStart, d.MarkEnd
	}
	return d.Selection()
}

// Insert types s, in the place of the composition or of the selection.
func (d Doc) Insert(s string) Doc {
	start, end := d.place()
	return d.Replace(start, end, s)
}

// Mark makes s the composition, in the place of the one before or of the
// selection, with the bytes [from, to) of s selected.
func (d Doc) Mark(s string, from, to int) Doc {
	at, end := d.place()
	d = d.Replace(at, end, s)
	d.Anchor, d.Cursor = at+from, at+to
	if s != "" {
		d.MarkStart, d.MarkEnd = at, at+len(s)
	}
	return d
}

// Unmark ends the composition and keeps its text.
func (d Doc) Unmark() Doc {
	d.MarkStart, d.MarkEnd = 0, 0
	return d
}

// DeleteBackward deletes the selection, or the character before the caret. A
// composition with something left goes on.
func (d Doc) DeleteBackward() Doc {
	start, end := d.Selection()
	if start == end {
		for start > 0 {
			_, n := utf8.DecodeLastRuneInString(d.Text[:start])
			if start -= n; breaks(d.Text, start) {
				break
			}
		}
	}
	r := d.Replace(start, end, "")
	if d.Marked() && start >= d.MarkStart && end <= d.MarkEnd && end-start < d.MarkEnd-d.MarkStart {
		r.MarkStart, r.MarkEnd = d.MarkStart, d.MarkEnd-(end-start)
	}
	return r
}

// view is a document as the contract tells it: the committed text, and the
// composition at the caret. One the caret is not in is only the keyboard's
// note of the word it may replace, and committed text for the app.
type view struct {
	text           string
	anchor, cursor int
	mark           string // the composition; the caret is where it goes
	from, to       int    // the selection in mark
}

func (d Doc) view() view {
	lo, hi := d.Selection()
	if d.Marked() && lo >= d.MarkStart && hi <= d.MarkEnd {
		return view{text: d.Text[:d.MarkStart] + d.Text[d.MarkEnd:], anchor: d.MarkStart, cursor: d.MarkStart,
			mark: d.Text[d.MarkStart:d.MarkEnd], from: lo - d.MarkStart, to: hi - d.MarkStart}
	}
	return view{text: d.Text, anchor: d.Anchor, cursor: d.Cursor}
}

// Composing reports whether the app has a composition when its field is d.
func (d Doc) Composing() bool { return d.view().mark != "" }

// Same reports whether a and b are the same for the app.
func Same(a, b Doc) bool { return a.view() == b.view() }

// Step is one thing to tell the app: an IMEEvent, or with Select a selection
// to make (platform.TextFieldHandler).
type Step struct {
	Select         bool
	Anchor, Cursor int // in Doc.Text
	Event          platform.IMEEvent
	// Before is Event.DeleteBefore in characters, for a field whose text is
	// not known and gets Backspace keys.
	Before int
}

// Steps returns what turns the app's field from one document into another. It
// prefers one event at the caret, which is one input for the app and one step
// for Undo.
func Steps(from, to Doc) []Step {
	a, b := from.view(), to.view()
	if a == b {
		return nil
	}
	var out []Step
	sel := func(anchor, cursor int) {
		if a.anchor != anchor || a.cursor != cursor {
			out = append(out, Step{Select: true, Anchor: anchor, Cursor: cursor})
			a.anchor, a.cursor = anchor, cursor
		}
	}
	// send tells e and follows what the app does with it.
	send := func(e platform.IMEEvent) {
		lo, hi := min(a.anchor, a.cursor), max(a.anchor, a.cursor)
		out = append(out, Step{Event: e, Before: utf8.RuneCountInString(a.text[lo-e.DeleteBefore : lo])})
		at := lo - e.DeleteBefore + len(e.Commit)
		a = view{text: a.text[:lo-e.DeleteBefore] + e.Commit + a.text[hi+e.DeleteAfter:], anchor: at, cursor: at,
			mark: e.Preedit, from: e.CursorStart, to: e.CursorEnd}
	}
	compose := func(e platform.IMEEvent) platform.IMEEvent {
		e.Preedit, e.CursorStart, e.CursorEnd = b.mark, b.from, b.to
		return e
	}

	if a.mark != "" || b.mark != "" || a.text != b.text {
		start, aEnd, bEnd := changed(a.text, b.text)
		lo, hi := min(a.anchor, a.cursor), max(a.anchor, a.cursor)
		e, ok := atCaret(a, b)
		// An edit somewhere else would take the text up to the caret with it.
		ok = ok && (a.mark != "" || e.DeleteBefore+e.DeleteAfter+len(e.Commit) <= aEnd-start+bEnd-start)
		if ok && lo < hi && e.Commit == "" && b.mark == "" {
			// An event that puts nothing in the place of the selection
			// leaves it.
			sel(hi, hi)
			e, ok = atCaret(a, b)
		}
		if ok {
			send(compose(e))
		} else {
			if a.mark != "" {
				send(platform.IMEEvent{Commit: a.mark})
				start, aEnd, bEnd = changed(a.text, b.text)
			}
			switch {
			case start < bEnd:
				sel(start, aEnd)
				send(platform.IMEEvent{Commit: b.text[start:bEnd]})
			case start < aEnd:
				sel(aEnd, aEnd)
				send(platform.IMEEvent{DeleteBefore: aEnd - start})
			}
			if b.mark != "" {
				sel(b.cursor, b.cursor)
				send(compose(platform.IMEEvent{}))
			}
		}
	}
	if b.mark == "" {
		sel(b.anchor, b.cursor)
	}
	return out
}

// atCaret returns the event that turns the text of a into the one of b: what
// it deletes around the caret, or the selection, and what it puts there. ok
// is false when the composition of b goes somewhere else.
func atCaret(a, b view) (e platform.IMEEvent, ok bool) {
	lo, hi := min(a.anchor, a.cursor), max(a.anchor, a.cursor)
	rest := a.text[hi:]
	// The text put in ends at the caret of b if it can.
	end := max(b.anchor, b.cursor)
	if tail := b.text[end:]; len(tail) > len(rest) || rest[len(rest)-len(tail):] != tail {
		if b.mark != "" {
			return e, false
		}
		n := 0
		for n < len(rest) && n < len(b.text) && rest[len(rest)-1-n] == b.text[len(b.text)-1-n] {
			n++
		}
		for n > 0 && !(breaks(rest, len(rest)-n) && breaks(b.text, len(b.text)-n)) {
			n--
		}
		end = len(b.text) - n
	}
	n := 0
	for n < lo && n < end && a.text[n] == b.text[n] {
		n++
	}
	for n > 0 && n < min(lo, end) && !(breaks(a.text, n) && breaks(b.text, n)) {
		n--
	}
	return platform.IMEEvent{DeleteBefore: lo - n, DeleteAfter: len(rest) - (len(b.text) - end), Commit: b.text[n:end]}, true
}

// changed returns the part of a that is another in b: from start to aEnd in a
// and to bEnd in b, whole characters.
func changed(a, b string) (start, aEnd, bEnd int) {
	for start < len(a) && start < len(b) && a[start] == b[start] {
		start++
	}
	for !(breaks(a, start) && breaks(b, start)) {
		start--
	}
	n := 0
	for n < len(a)-start && n < len(b)-start && a[len(a)-1-n] == b[len(b)-1-n] {
		n++
	}
	for !(breaks(a, len(a)-n) && breaks(b, len(b)-n)) {
		n--
	}
	return start, len(a) - n, len(b) - n
}

// breaks reports whether a caret can be at o: between two characters as a
// reader counts them. The rules of Unicode need tables that the layers above
// have; this may say no between two characters (two flags), never yes inside
// one, but for conjoining jamo and Indic conjuncts.
func breaks(s string, o int) bool {
	if o <= 0 || o >= len(s) {
		return true
	}
	if !utf8.RuneStart(s[o]) {
		return false
	}
	const joiner = '\u200d'
	next, _ := utf8.DecodeRuneInString(s[o:])
	prev, _ := utf8.DecodeLastRuneInString(s[:o])
	flag := func(r rune) bool { return r >= 0x1f1e6 && r <= 0x1f1ff }
	switch {
	case next < 0x300:
		return !(next == '\n' && prev == '\r')
	case prev == joiner, next == joiner, unicode.Is(unicode.M, next), next >= 0x1f3fb && next <= 0x1f3ff:
		return false
	}
	return !(flag(prev) && flag(next))
}
