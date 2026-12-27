package uikit

import (
	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/internal/textdoc"
	"github.com/kuronosu/tela/internal/utf16x"
)

// typing is the text field with the focus as UIKit's text input knows it
// (UITextInput, textinput_ios.go). UIKit asks and edits on the main thread,
// where the app runs too, so an edit has been handled when its call returns:
// then doc is what the app has, or the app did something else and UIKit is
// told (UITextInputDelegate).
//
// Its offsets are UTF-16 units of doc.
type typing struct {
	field textdoc.Field
	doc   textdoc.Doc
}

// begin starts a field.
func (t *typing) begin(st *platform.TextInputState) {
	*t = typing{}
	t.field.Set(st)
	t.doc, _ = t.field.Doc()
}

// edit makes d the document and returns what the app must be told.
func (t *typing) edit(d textdoc.Doc) []textdoc.Step {
	from := t.doc
	t.doc = d
	return textdoc.Steps(from, d)
}

// length is the document's.
func (t *typing) length() int { return utf16x.Len(t.doc.Text) }

// clamp brings an offset into the document.
func (t *typing) clamp(at int) int { return min(max(at, 0), t.length()) }

// span is the text from one offset to another, in any order.
func (t *typing) span(from, to int) (start, end int) {
	return t.doc.Byte(min(from, to)), t.doc.Byte(max(from, to))
}

func (t *typing) text(from, to int) string {
	start, end := t.span(from, to)
	return t.doc.Text[start:end]
}

func (t *typing) selection() (start, end int) {
	lo, hi := t.doc.Selection()
	return t.doc.Unit(lo), t.doc.Unit(hi)
}

func (t *typing) marked() (start, end int, ok bool) {
	return t.doc.Unit(t.doc.MarkStart), t.doc.Unit(t.doc.MarkEnd), t.doc.Marked()
}

// selected returns the document with another selection. One that leaves the
// composition ends it.
func (t *typing) selected(from, to int) textdoc.Doc {
	d := t.doc
	d.Anchor, d.Cursor = t.span(from, to)
	if d.Marked() && !d.Composing() {
		d = d.Unmark()
	}
	return d
}

func (t *typing) replaced(from, to int, s string) textdoc.Doc {
	start, end := t.span(from, to)
	return t.doc.Replace(start, end, s)
}

// composed returns the document with s as the composition and n units of it
// from at selected.
func (t *typing) composed(s string, at, n int) textdoc.Doc {
	return t.doc.Mark(s, utf16x.ToByte(s, at), utf16x.ToByte(s, at+n))
}

// other returns the app's document when it is not the one UIKit has.
func (t *typing) other() (d textdoc.Doc, ok bool) {
	d, known := t.field.Doc()
	return d, known && !textdoc.Same(d, t.doc)
}
