package core

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/kuronosu/tela/internal/style"
)

// A page shows the first screen of an app as HTML until its program runs
// (ADR-352), and a visitor does not wait to use it. Links are the browser's;
// the rest is noted by the script of the page (internal/webdist/ahead.js) and
// given to the app with its first frame (ADR-355): the text typed in the
// fields, the focus with its selection, and the last button pressed, once.
// What cannot be matched for certain is dropped.

// aheadRef is an element of the page: its place among the fields or the
// buttons, how many there are, and its words.
type aheadRef struct {
	button bool
	at, of int
	words  string
	// Of a field: its text, and the selection in UTF-16 code units, which is
	// -1 for a field that says none.
	value      string
	start, end int
}

// aheadState is what the visitor did.
type aheadState struct {
	fields       []aheadRef
	focus, click *aheadRef
}

// takeAhead gives the app the fields and the focus, before its first frame is
// drawn.
func (h *Host) takeAhead(s aheadState) {
	h.ahead = &s
	if len(s.fields) == 0 && s.focus == nil {
		return
	}
	t, m := h.tree, h.win.Metrics()
	t.SetScale(float32(m.Scale))
	t.Frame() // what can take the focus depends on the styles
	for _, f := range s.fields {
		if el := t.findAhead(f); el != nil {
			_ = t.fillElement(el, f.value) // what a read-only field refuses is dropped
		}
	}
	f := s.focus
	if f == nil {
		return
	}
	el := t.findAhead(*f)
	if el == nil || !t.focusable(el) {
		return
	}
	if t.focusElement(el); f.start >= 0 && el.box.fld != nil {
		t.selectInField(el.box.fld, codePoints(f.value, f.start), codePoints(f.value, f.end))
	}
}

// pressAhead presses the button, once its app is laid out.
func (h *Host) pressAhead() {
	c := h.ahead.click
	h.ahead.click = nil
	if el := h.tree.findAhead(*c); el != nil {
		_ = h.tree.clickElement(el) // not a disabled one
	}
}

// findAhead returns the element of the app that r is in its page, nil without
// certainty: the one at its place with its words when there are as many as
// there, else the only one with them.
func (t *Tree) findAhead(r aheadRef) *Element {
	var all []*Element
	var walk func(el *Element)
	walk = func(el *Element) {
		for _, c := range el.children {
			if c.kind == elemPrimitive && !c.node.d.chrome {
				if k := c.box.kind; r.button && k == style.KindButton || !r.button && k.IsTextField() {
					all = append(all, c)
				}
			}
			walk(c)
		}
	}
	walk(t.root)
	words := bare(r.words)
	if len(all) == r.of && r.at >= 0 && r.at < len(all) && t.aheadWords(all[r.at]) == words {
		return all[r.at]
	}
	var found *Element
	for _, el := range all {
		if words != "" && t.aheadWords(el) == words {
			if found != nil {
				return nil
			}
			found = el
		}
	}
	return found
}

// aheadWords are the words of an element as the page's script reads them.
func (t *Tree) aheadWords(el *Element) string {
	d := el.node.d
	if a := d.aria; a != nil {
		label := a.label
		if a.labelFn != nil {
			label = a.labelFn()
		}
		if label != "" {
			return bare(label)
		}
	}
	if f := el.box.fld; f != nil {
		return bare(f.props().placeholder)
	}
	return bare(textContent(el))
}

// bare leaves out the spaces: a page has others between elements.
func bare(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, s)
}

// codePoints turns an offset in UTF-16 code units of s into one in code
// points.
func codePoints(s string, units int) int {
	n := 0
	for _, r := range s {
		if units <= 0 {
			break
		}
		units--
		if r > 0xffff && r != utf8.RuneError {
			units--
		}
		n++
	}
	return n
}
