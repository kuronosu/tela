package core

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/style"
)

// A page shows the first screen of an app as HTML until its program runs
// (ADR-352), and a visitor does not wait to use it. Links are the browser's;
// the rest is noted by the script of the page (internal/webdist/ahead.js) and
// given to the app with its first frame (ADR-355): the text typed in the
// fields, the focus with its selection, the last button pressed, once, and how
// far the page and the scroll containers in it are scrolled.
// What cannot be matched for certain is dropped.

// aheadRef is an element of the page: its place among the fields or the
// buttons, how many there are, and its words.
type aheadRef struct {
	button bool
	at, of int
	words  string
	// Of a field: its name and its text (the path of a file), whether it is
	// checked, and the selection
	// in UTF-16 code units, which is -1 for a field that says none.
	name, value string
	checked     bool
	start, end  int
}

// aheadScroll is how far a scroll container of the page is scrolled (its
// scrollLeft and scrollTop): the page itself with at -1, or the one at its
// place among those that the user can scroll, with its accessible label.
type aheadScroll struct {
	at, of int
	words  string
	pos    gfx.Point
}

// aheadState is what the visitor did.
type aheadState struct {
	scrolled     []aheadScroll
	fields       []aheadRef
	focus, click *aheadRef
}

// takeAhead gives the app the fields, the focus and the scrolling, once, and reports whether
// there were any. The page is in use, with the keyboard's focus, until the first
// frame takes its place, which may wait for fonts (awaitsFonts), so this is just
// before; or at the first press on the app, which lies over the page and has
// the keyboard from then on.
func (h *Host) takeAhead(v *winView) bool {
	if v != h.main || h.ahead != nil {
		return false
	}
	s := h.readAhead()
	h.ahead = &s
	if len(s.fields) == 0 && s.focus == nil && len(s.scrolled) == 0 {
		return false
	}
	t, m := h.tree, h.win.Metrics()
	t.SetScale(float32(m.Scale))
	t.Frame() // what can take the focus depends on the styles
	for _, f := range s.fields {
		el := t.findAhead(f)
		if el == nil {
			continue
		}
		if _, c := pageField(el); c == nil {
			_ = t.fillElement(el, f.value) // what a read-only field refuses is dropped
		} else if outermostDisabled(el) == nil {
			if (c.Kind == ChoiceCheckbox || c.Kind == ChoiceRadio) && !f.checked {
				f.value = ""
			}
			c.Set(f.value)
			t.flushNested()
		}
	}
	if f := s.focus; f != nil {
		if el := t.findAhead(*f); el != nil && t.focusable(el) {
			t.focusElement(el)
			if f.start >= 0 && el.box.fld != nil {
				t.selectInField(el.box.fld, codePoints(f.value, f.start), codePoints(f.value, f.end))
			}
		}
	}
	t.scrollAhead(s.scrolled)
	return true
}

// scrollAhead scrolls the app to where the page is, at once also where it
// scrolls smoothly.
func (t *Tree) scrollAhead(to []aheadScroll) {
	if len(to) == 0 {
		return
	}
	t.scr.reveal = nil // the focus is where the visitor left it
	var all []*scroller
	t.walkAhead(t.root, func(el *Element) {
		if s := el.box.scr; s != nil && (s.userX || s.userY) && el.box != t.rootBox && el.box.fld == nil {
			all = append(all, s)
		}
	})
	for _, a := range to {
		var s *scroller
		switch {
		case a.at < 0:
			s = t.rootBox.scr
		case len(all) == a.of && a.at < len(all) && t.aheadLabel(all[a.at].box.el) == bare(a.words):
			s = all[a.at]
		}
		if s != nil {
			s.stop()
			t.setScroll(s, s.flip(a.pos))
		}
	}
}

// walkAhead calls f with the elements below el, in the order of the page.
func (t *Tree) walkAhead(el *Element, f func(*Element)) {
	for _, c := range el.children {
		if c.kind == elemPrimitive && !c.node.d.chrome {
			f(c)
		}
		t.walkAhead(c, f)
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
// there, else the only one with them. For the words of a choice (choice.go) it has
// its name and, of a radio, what it sends.
func (t *Tree) findAhead(r aheadRef) *Element {
	var all []*Element
	t.walkAhead(t.root, func(el *Element) {
		k := el.box.kind
		_, c := pageField(el)
		if field := c != nil || k.IsTextField(); r.button && !field && k == style.KindButton || !r.button && field {
			all = append(all, el)
		}
	})
	words := bare(r.words)
	is := func(el *Element) bool {
		if name, c := pageField(el); c != nil {
			return name == r.name && (c.Kind != ChoiceRadio || c.Value == r.value)
		}
		return t.aheadWords(el) == words
	}
	if len(all) == r.of && r.at >= 0 && r.at < len(all) && is(all[r.at]) {
		return all[r.at]
	}
	var found *Element
	for _, el := range all {
		if (words != "" || !r.button && el.node.d.choice != nil) && is(el) {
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
	if label := t.aheadLabel(el); label != "" {
		return label
	}
	if f := el.box.fld; f != nil {
		return bare(f.props().placeholder)
	}
	return bare(textContent(el))
}

// aheadLabel is the element's AriaLabel, bare.
func (t *Tree) aheadLabel(el *Element) string {
	a := el.node.d.aria
	switch {
	case a == nil:
		return ""
	case a.labelFn != nil:
		return bare(a.labelFn())
	}
	return bare(a.label)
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
