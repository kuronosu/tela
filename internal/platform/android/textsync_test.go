package android

import (
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/internal/textdoc"
)

// phone is the Activity's side of the copy, and an app that does what it is
// told.
type phone struct {
	t    *testing.T
	s    textSync
	text string
	at   int // the caret, in bytes
	sel  int // what is selected before it
	mark string

	copy       textdoc.Doc // what the keyboard edits
	seq, taken int32
	restarts   int
	pending    *textUpdate
}

func newPhone(t *testing.T, text string) *phone {
	p := &phone{t: t, text: text, at: len(text)}
	p.focus()
	return p
}

func (p *phone) focus() {
	p.s.begin(true)
	p.set()
}

func (p *phone) set() {
	p.s.field.Set(&platform.TextInputState{Surrounding: &platform.SurroundingText{Text: p.text, Cursor: p.at, Anchor: p.at - p.sel}})
}

// edit is an edit of the keyboard, not yet at Go.
func (p *phone) edit(to textdoc.Doc) textEdit {
	p.seq++
	from := utf16.Encode([]rune(p.copy.Text))
	units := utf16.Encode([]rune(to.Text))
	head, tail := 0, 0
	for head < len(from) && head < len(units) && from[head] == units[head] {
		head++
	}
	for tail < len(from)-head && tail < len(units)-head && from[len(from)-1-tail] == units[len(units)-1-tail] {
		tail++
	}
	p.copy = to
	e := textEdit{seq: p.seq, taken: p.taken, head: int32(head), tail: int32(tail), middle: units[head : len(units)-tail],
		anchor: int32(to.Unit(to.Anchor)), cursor: int32(to.Unit(to.Cursor)), markStart: -1, markEnd: -1}
	if to.Marked() {
		e.markStart, e.markEnd = int32(to.Unit(to.MarkStart)), int32(to.Unit(to.MarkEnd))
	}
	return e
}

// handle has the app handle an edit. digits makes it refuse the rest.
func (p *phone) handle(e textEdit, digits bool) {
	for _, s := range p.s.edited(e) {
		if s.Select {
			p.at, p.sel = p.s.field.Head()+s.Cursor, s.Cursor-s.Anchor
			p.set()
			continue
		}
		p.s.field.Sent(s.Event)
		put := s.Event.Commit
		if digits && strings.Trim(put, "0123456789") != "" {
			put = ""
		}
		p.text = p.text[:p.at-p.sel-s.Event.DeleteBefore] + put + p.text[p.at+s.Event.DeleteAfter:]
		p.at += len(put) - p.sel - s.Event.DeleteBefore
		p.sel = 0
		p.mark = s.Event.Preedit
		p.set()
	}
}

// poll sends the app's field and has the Activity take it.
func (p *phone) poll() {
	if u, ok := p.s.update(p.taken); ok {
		p.pending = &u
	}
	if u := p.pending; u != nil && u.seq == p.seq {
		p.copy, p.taken = u.doc, u.id
		if u.restart {
			p.restarts++
		}
	}
	p.pending = nil
}

func (p *phone) check(text string, at int) {
	p.t.Helper()
	p.poll()
	if p.text != text || p.at != at {
		p.t.Errorf("the app has %q, caret %d; want %q, %d", p.text, p.at, text, at)
	}
	if d, _ := p.s.field.Doc(); !textdoc.Same(d, p.copy) {
		p.t.Errorf("the keyboard has %+v; the app %+v", p.copy, d)
	}
}

func TestTextSync(t *testing.T) {
	t.Run("typing", func(t *testing.T) {
		p := newPhone(t, "año 😀")
		p.check("año 😀", 9)
		if p.restarts != 1 {
			t.Errorf("%d restarts, want 1", p.restarts)
		}
		// Three edits before Go sees the first.
		a, b := p.edit(p.copy.Mark("h", 1, 1)), p.edit(p.copy.Mark("hi", 2, 2))
		c := p.edit(p.copy.Insert("hi "))
		for _, e := range []textEdit{a, b, c} {
			p.handle(e, false)
			p.poll()
		}
		p.check("año 😀hi ", 12)
		if p.restarts != 1 {
			t.Errorf("%d restarts, want 1", p.restarts)
		}
	})
	t.Run("a correction in the middle", func(t *testing.T) {
		p := newPhone(t, "año teh fin")
		p.poll()
		d := p.copy
		d.MarkStart, d.MarkEnd = 5, 8 // only noted: the caret is not there
		p.handle(p.edit(d), false)
		p.check("año teh fin", 12)
		p.handle(p.edit(p.copy.Insert("the")), false)
		p.check("año the fin", 8)
	})
	t.Run("the word at the caret is corrected", func(t *testing.T) {
		p := newPhone(t, "one two")
		p.poll()
		d := p.copy
		d.MarkStart, d.MarkEnd = 4, 7
		e := p.edit(d)
		if steps := p.s.edited(e); len(steps) != 0 {
			t.Errorf("the app is told of the keyboard's mark: %+v", steps)
		}
		if _, ok := p.s.update(p.taken); ok {
			t.Error("the keyboard loses its mark")
		}
		p.handle(p.edit(p.copy.Mark("twos", 4, 4)), false)
		if p.mark != "" || p.text != "one twos" {
			t.Errorf("a letter more: %q and the composition %q", p.text, p.mark)
		}
		p.handle(p.edit(p.copy.Insert("too ")), false)
		p.handle(p.edit(p.copy.Mark("x", 1, 1)), false)
		if p.mark != "x" || p.text != "one too " {
			t.Errorf("the next word: %q and the composition %q", p.text, p.mark)
		}
	})
	t.Run("the app refuses", func(t *testing.T) {
		p := newPhone(t, "12")
		p.poll()
		p.handle(p.edit(p.copy.Insert("x")), true)
		p.check("12", 2)
		p.handle(p.edit(p.copy.Insert("3")), true)
		p.check("123", 3)
	})
	t.Run("the caret moves while the user types", func(t *testing.T) {
		p := newPhone(t, "one two")
		p.poll()
		e := p.edit(p.copy.Insert("x"))
		p.at = 3
		p.set()
		p.poll() // too late: the edit is newer
		p.handle(e, false)
		p.check("onex two", 4)
	})
	t.Run("a tap ends the composition", func(t *testing.T) {
		p := newPhone(t, "ab")
		p.poll()
		p.handle(p.edit(p.copy.Mark("か", 3, 3)), false)
		p.check("ab", 2)
		e := p.edit(p.copy.Mark("かん", 6, 6))
		p.text, p.at, p.mark = "abか", 1, ""
		p.s.field.Reset()
		p.set()
		p.handle(e, false)
		p.check("abか", 1)
	})
	t.Run("another field", func(t *testing.T) {
		p := newPhone(t, "one")
		p.poll()
		e := p.edit(p.copy.Insert("x"))
		p.s.begin(false)
		p.text, p.at = "two", 3
		p.focus()
		p.poll()
		p.handle(e, false) // of the field before
		p.check("two", 3)
		if p.restarts != 2 {
			t.Errorf("%d restarts, want 2", p.restarts)
		}
	})
	t.Run("a password", func(t *testing.T) {
		p := newPhone(t, "")
		p.s.begin(true)
		p.s.field.Set(&platform.TextInputState{Purpose: platform.TextPurposePassword})
		p.poll()
		steps := p.s.edited(p.edit(p.copy.Insert("ñ")))
		if len(steps) != 1 || steps[0].Event.Commit != "ñ" {
			t.Fatalf("a letter: %+v", steps)
		}
		if _, ok := p.s.update(p.taken); ok {
			t.Error("the copy of a password is replaced")
		}
		steps = p.s.edited(p.edit(p.copy.DeleteBackward()))
		if len(steps) != 1 || steps[0].Before != 1 {
			t.Errorf("a deletion: %+v", steps)
		}
	})
}

func TestPack(t *testing.T) {
	units := utf16.Encode([]rune("a😀ñz"))
	var got []uint16
	for i := 0; i < len(units); i += 4 {
		got = unpack(got, pack(units[i:]), int32(len(units)-i))
	}
	if string(utf16.Decode(got)) != "a😀ñz" {
		t.Errorf("%q", string(utf16.Decode(got)))
	}
}
