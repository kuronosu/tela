package core

import (
	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/style"
)

// Links in new tabs (ADR-360).
//
// In a browser, a click on a link (an A with a Href) with the primary
// modifier or Shift, Enter on it with them, and a middle click, are not the
// app's: they open the address in a tab or a window of its own, and this page
// stays as it is.
// Everywhere else there is nothing to open one in, and they are clicks like
// any other.
//
// The primary button's is still dispatched, as browsers do, and a handler
// that prevents it keeps the link closed. Tela's plain clicks have no default
// action, though, so the handlers of links just navigate and never needed to
// look at the event: those on the link that do not take it (h.OnClick with a
// func()) do not run, and package aria's hooks do not press. A middle click
// is no OnClick, and its presses and releases prevent it.

// opensTab reports whether a click with mods opens the link it is on in
// another tab or window. Alt is left out: browsers download with it.
func (t *Tree) opensTab(mods platform.Modifiers) bool {
	return mods&platform.ModAlt == 0 && (mods&platform.ModShift != 0 ||
		t.flavor.CmdOrCtrl(mods&platform.ModCtrl != 0, mods&platform.ModSuper != 0))
}

// tabs returns what opens tabs, nil outside a browser.
func (t *Tree) tabs() platform.History {
	if t.wv == nil {
		return nil
	}
	if b, ok := t.wv.host.backend.(platform.HistoryBackend); ok {
		return b.History()
	}
	return nil
}

// linkAt returns the link that a click at target activates, nil without one:
// the nearest at or above it, unless a control inside it has the click.
func linkAt(target *Element) *Element {
	for el := target; el != nil; el = el.styleParent() {
		if el.kind != elemPrimitive {
			continue
		}
		switch k := el.box.kind; {
		case isLink(el):
			if outermostDisabled(el) != nil {
				return nil
			}
			return el
		case k == style.KindButton || k == style.KindLabel || k.IsTextField():
			return nil
		}
	}
	return nil
}

func isLink(el *Element) bool { return el.box.kind == style.KindA && el.node.d.href != "" }

// tabLink returns the link that a click of me at target opens in another tab,
// or nil.
func (t *Tree) tabLink(target *Element, mods platform.Modifiers) *Element {
	if !t.opensTab(mods) || t.tabs() == nil {
		return nil
	}
	return linkAt(target)
}

// enterLink returns the link that keydown e at target opens in another tab, or nil.
func (t *Tree) enterLink(target *Element, e KeyboardEvent) *Element {
	if e.Key != KeyValue(platform.KeyEnter) || e.Repeat || target != t.foc.el {
		return nil
	}
	if link := t.tabLink(target, modsOf(e.Shift, e.Ctrl, e.Alt, e.Meta)); link == target {
		return link
	}
	return nil
}

// openTab opens the address of link as a click with mods does. An address
// the browser refuses (a scheme that runs code) opens nothing, as a link's
// does.
func (t *Tree) openTab(link *Element, mods platform.Modifiers) {
	if h := t.tabs(); h != nil && link.mounted {
		_ = h.Open(link.node.d.href, mods)
	}
}

// middlePress notes the link under a middle press that no handler prevented.
func (ps *pointerState) middlePress(t *Tree, target *Element, prevented bool) {
	ps.middle = nil
	if !prevented && ps.key.kind == platform.PointerMouse && t.tabs() != nil {
		ps.middle = linkAt(target)
	}
}

// middleRelease opens the link that a middle click pressed and released.
func (ps *pointerState) middleRelease(t *Tree, target *Element, prevented bool) {
	link := ps.middle
	ps.middle = nil
	if link == nil || prevented || ps.noClick || linkAt(target) != link {
		return
	}
	mods := ps.mods&platform.ModShift | platform.ModCtrl
	if t.flavor == platform.FlavorMac {
		mods = ps.mods&platform.ModShift | platform.ModSuper
	}
	t.openTab(link, mods)
}

func modsOf(shift, ctrl, alt, meta bool) (m platform.Modifiers) {
	for _, k := range [...]struct {
		held bool
		mod  platform.Modifiers
	}{{shift, platform.ModShift}, {ctrl, platform.ModCtrl}, {alt, platform.ModAlt}, {meta, platform.ModSuper}} {
		if k.held {
			m |= k.mod
		}
	}
	return m
}

// OpensTab reports whether e is a click that opens the link whose handler
// runs in another tab, unless a handler prevents it: a handler that would
// follow the link leaves it alone. False for the handlers of other elements.
// For packages h and aria.
func OpensTab(e MouseEvent) bool { return e.st != nil && e.st.onLink }

// KeyOpensTab is OpensTab for an Enter on the link that has the focus. For
// packages router and aria.
func KeyOpensTab(e KeyboardEvent) bool { return e.st != nil && e.st.onLink }

// PressOpensTab reports whether the click that press e of the element of r
// begins will open that element, a link, in another tab. For package aria.
func PressOpensTab(r ElementRef, e PointerEvent) bool {
	el := r.element()
	return el != nil && el.kind == elemPrimitive && isLink(el) &&
		el.tree.tabLink(el, modsOf(e.Shift, e.Ctrl, e.Alt, e.Meta)) == el
}
