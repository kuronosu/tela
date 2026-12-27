package textdoc

import "github.com/kuronosu/tela/internal/platform"

// Field is the app's field: its state (platform.Window.SetTextInput) and the
// composition of the events it has handled.
type Field struct {
	st   *platform.SurroundingText
	mark string
	from int
	to   int
	// The part of the text the keyboard gets: without the first head bytes
	// and the last tail.
	head, tail int
}

// limit bounds the text a keyboard gets on each side of the caret, so that a
// key in a long document costs what it does in a short one.
const limit = 4000

// Set takes the app's state, nil without a field.
func (f *Field) Set(st *platform.TextInputState) {
	if st == nil {
		*f = Field{}
		return
	}
	f.st = st.Surrounding
	if s := f.st; s != nil {
		lo, hi := min(s.Cursor, s.Anchor), max(s.Cursor, s.Anchor)
		end := len(s.Text) - f.tail
		switch size := end - f.head; {
		case len(s.Text) <= 2*limit:
			f.head, f.tail = 0, 0
		case size > 4*limit || lo < f.head+limit/4 && f.head > 0 || hi > end-limit/4 && f.tail > 0 ||
			!breaks(s.Text, f.head) || !breaks(s.Text, end):
			// The selection may be all of it: the end is where the caret is.
			head := max(s.Cursor-limit, 0)
			for head > 0 && !breaks(s.Text, head) {
				head--
			}
			end := min(s.Cursor+limit, len(s.Text))
			for !breaks(s.Text, end) {
				end++
			}
			f.head, f.tail = head, len(s.Text)-end
		}
	}
}

// Sent is called before the app handles e.
func (f *Field) Sent(e platform.IMEEvent) {
	f.mark, f.from, f.to = e.Preedit, e.CursorStart, e.CursorEnd
}

// Reset is called when the app ended the composition itself.
func (f *Field) Reset() { f.Sent(platform.IMEEvent{}) }

// Composing reports whether the app has a composition.
func (f *Field) Composing() bool { return f.mark != "" }

// Head is where Doc begins in the app's text.
func (f *Field) Head() int { return f.head }

// Doc returns the field as a keyboard should see it, and false when the app
// does not tell its text (a password).
func (f *Field) Doc() (Doc, bool) {
	s := f.st
	if s == nil {
		return Doc{}, false
	}
	text := s.Text[f.head : len(s.Text)-f.tail]
	in := func(o int) int { return min(max(o-f.head, 0), len(text)) }
	d := Doc{Text: text, Anchor: in(s.Anchor), Cursor: in(s.Cursor)}
	if f.mark != "" {
		d = d.Mark(f.mark, max(f.from, 0), max(f.to, 0))
	}
	return d, true
}
