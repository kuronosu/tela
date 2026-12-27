//go:build cgobindings

package uikit

import (
	"strconv"
	"time"

	"github.com/ebitengine/purego/objc"

	"github.com/kuronosu/tela/internal/platform"
)

// The system's edit menu (platform.EditMenuer): a UIEditMenuInteraction of the
// view, which iOS 16 brought, as Flutter's. The commands are those that UIKit
// suggests for the view, the first responder of a text field, so that Paste is
// the system's own: iOS lets it read the pasteboard without a question.
//
// UIKit shows no menu for a view that is not the first responder, and TelaView
// is only that of a field, with the keyboard. For static text there is another
// view over it while the menu shows, TelaMenuView, which draws nothing, lets
// the touches through and takes no text.

// editMenu is the menu of the window.
type editMenu struct {
	want  *platform.EditMenu // nil for none
	shown *platform.EditMenu // what UIKit has, nil without a menu
	// serial tells the menus apart: UIKit tells late that one goes away.
	serial int
	// last are the commands of the one that UIKit closed, and closed when: a
	// command may run after its menu is gone.
	last   platform.EditItems
	closed time.Duration
	// host is the view of the menu that shows, and text the one for static text.
	host, text   objc.ID
	interactions map[objc.ID]objc.ID // of each view
	blocks       map[platform.EditItems]objc.Block
}

// interaction returns the interaction of a view, which keeps it.
func (m *editMenu) interaction(view objc.ID) objc.ID {
	i, ok := m.interactions[view]
	if !ok {
		i = send(send(class("UIEditMenuInteraction"), "alloc"), "initWithDelegate:", view)
		send(view, "addInteraction:", i)
		if m.interactions == nil {
			m.interactions = map[objc.ID]objc.ID{}
		}
		m.interactions[view] = i
	}
	return i
}

// menuHost returns the view for a menu, the first responder.
func (b *Backend) menuHost() objc.ID {
	if objc.Send[bool](b.view, sel("isFirstResponder")) {
		return b.view
	}
	m := &b.menu
	if m.text == 0 {
		m.text = send(send(class("TelaMenuView"), "alloc"), "init")
	}
	if send(m.text, "superview") == 0 {
		m.text.Send(sel("setFrame:"), objc.Send[cgRect](b.view, sel("bounds")))
		send(b.view, "addSubview:", m.text)
	}
	send(m.text, "becomeFirstResponder")
	return m.text
}

// menuGone gives the keys back to the controller after the menu of static text.
func (b *Backend) menuGone() {
	m := &b.menu
	if m.text == 0 || send(m.text, "superview") == 0 {
		return
	}
	was := objc.Send[bool](m.text, sel("isFirstResponder"))
	send(m.text, "removeFromSuperview")
	if was {
		send(b.controller, "becomeFirstResponder")
	}
}

var editCommands = [...]struct {
	item     platform.EditItems
	selector string
	word     string // UIKit's key for its title
}{
	{platform.EditCut, "cut:", "Cut"},
	{platform.EditCopy, "copy:", "Copy"},
	{platform.EditPaste, "paste:", "Paste"},
	{platform.EditSelectAll, "selectAll:", "Select All"},
}

var _ platform.EditMenuer = (*Window)(nil)

// HasEditMenu: see platform.EditMenuer.
func (w *Window) HasEditMenu() bool { return class("UIEditMenuInteraction") != 0 }

// SetEditMenu: see platform.EditMenuer. The pump shows it, once UIKit has the
// text field.
func (w *Window) SetEditMenu(m *platform.EditMenu) {
	if !w.Closed() {
		w.b.menu.want = m
		w.b.signal()
	}
}

// syncMenu shows the menu that the window asked for.
func (b *Backend) syncMenu() {
	m := &b.menu
	want := m.want
	if w := b.open(); w == nil || !b.shown {
		want = nil
	}
	switch {
	case want == nil && m.shown == nil:
		if b.Now()-m.closed > time.Second/2 {
			b.menuGone() // not before the command that closed it
		}
		return
	case want != nil && m.shown != nil && *want == *m.shown:
		return
	case b.inText || b.showing || b.unsent > 0 || b.view == 0:
		b.signal() // UIKit does not have the field yet
		return
	}
	was := m.shown
	if was != nil && want != nil && !objc.Send[bool](m.host, sel("isFirstResponder")) {
		send(m.interaction(m.host), "dismissMenu") // a field took the keys: another view
		m.shown = nil
		b.signal()
		return
	}
	m.shown = want
	switch {
	case want == nil:
		send(m.interaction(m.host), "dismissMenu")
		b.menuGone()
	case was == nil:
		m.host = b.menuHost()
		m.serial++
		at := cgPoint{X: float64(want.Area.X + want.Area.W/2), Y: float64(want.Area.Y + want.Area.H/2)}
		send(m.interaction(m.host), "presentEditMenuWithConfiguration:",
			send(class("UIEditMenuConfiguration"), "configurationWithIdentifier:sourcePoint:", nsString(strconv.Itoa(m.serial)), at))
	default:
		if was.Items != want.Items {
			send(m.interaction(m.host), "reloadVisibleMenu")
		}
		send(m.interaction(m.host), "updateVisibleMenuPositionAnimated:", false)
	}
}

// allows reports whether the menu has the command of a selector.
func (b *Backend) allows(action objc.SEL) (platform.EditItems, bool) {
	m := &b.menu
	for _, c := range editCommands {
		switch {
		case sel(c.selector) != action:
		case m.shown != nil:
			return c.item, m.shown.Items&c.item != 0
		default:
			return c.item, m.last&c.item != 0 && b.Now()-m.closed < time.Second
		}
	}
	return 0, false
}

// chosen runs a command of the menu. It reads the pasteboard here, inside the
// paste that the system let through.
func (b *Backend) chosen(item platform.EditItems) {
	w := b.open()
	h, ok := b.handler.(platform.EditMenuHandler)
	if w == nil || !ok {
		return
	}
	var s string
	if item == platform.EditPaste {
		s, _ = b.clip.data().Text()
	}
	b.loop.Post(func() { h.EditMenuChosen(w, item, s) })
	b.pump()
}

// menuItems returns the elements of the menu, from those that UIKit suggests.
func (b *Backend) menuItems(suggested objc.ID) objc.ID {
	out := send(class("NSMutableArray"), "array")
	for _, c := range editCommands {
		if b.menu.shown == nil || b.menu.shown.Items&c.item == 0 {
			continue
		}
		item := findCommand(suggested, sel(c.selector))
		if item == 0 {
			title := send(send(class("NSBundle"), "bundleForClass:", class("UIView")),
				"localizedStringForKey:value:table:", nsString(c.word), objc.ID(0), objc.ID(0))
			item = send(class("UIAction"), "actionWithTitle:image:identifier:handler:", title, objc.ID(0), objc.ID(0), b.menu.block(b, c.item))
		}
		send(out, "addObject:", item)
	}
	return out
}

// block returns the handler of an action, which lives as long as the program.
func (m *editMenu) block(b *Backend, item platform.EditItems) objc.Block {
	if m.blocks == nil {
		m.blocks = map[platform.EditItems]objc.Block{}
	}
	f, ok := m.blocks[item]
	if !ok {
		f = objc.NewBlock(func(_ objc.Block, _ objc.ID) { b.chosen(item) })
		m.blocks[item] = f
	}
	return f
}

// findCommand looks for the UICommand of a selector in an array of
// UIMenuElement, whose menus have others.
func findCommand(elements objc.ID, action objc.SEL) objc.ID {
	for i := range objc.Send[int](elements, selCount) {
		e := elements.Send(selObjectAtIndex, i)
		switch {
		case isA(e, "UICommand"):
			if objc.Send[objc.SEL](e, sel("action")) == action {
				return e
			}
		case isA(e, "UIMenu"):
			if c := findCommand(send(e, "children"), action); c != 0 {
				return c
			}
		}
	}
	return 0
}

// menuMethods are the methods of both views: of UIEditMenuInteractionDelegate and
// UIResponderStandardEditActions. super gives the view's class.
func menuMethods(super func() objc.Class) []objc.MethodDef {
	type def = objc.MethodDef
	out := []def{
		{Cmd: sel("editMenuInteraction:menuForConfiguration:suggestedActions:"), Fn: func(_ objc.ID, _ objc.SEL, _, _, suggested objc.ID) objc.ID {
			return send(class("UIMenu"), "menuWithChildren:", app.menuItems(suggested))
		}},
		{Cmd: sel("editMenuInteraction:targetRectForConfiguration:"), Fn: func(objc.ID, objc.SEL, objc.ID, objc.ID) cgRect {
			var a platform.Rect
			if m := app.menu.shown; m != nil {
				a = m.Area
			}
			return cgRect{X: float64(a.X), Y: float64(a.Y), W: float64(a.W), H: float64(a.H)}
		}},
		{Cmd: sel("editMenuInteraction:willDismissMenuForConfiguration:animator:"), Fn: func(_ objc.ID, _ objc.SEL, _, config, _ objc.ID) {
			m := &app.menu
			if m.shown == nil || goString(send(send(config, "identifier"), "description")) != strconv.Itoa(m.serial) {
				return // the app hid it
			}
			m.last, m.closed = m.shown.Items, app.Now()
			m.want, m.shown = nil, nil
			if h, ok := app.handler.(platform.EditMenuHandler); ok {
				if w := app.open(); w != nil {
					app.loop.Post(func() { h.EditMenuClosed(w) })
					app.pump()
				}
			}
		}},
		// Only while the menu shows, whose commands are UIKeyCommands too, and
		// not for the shortcuts of a keyboard with keys, which the app has as
		// keys.
		{Cmd: sel("canPerformAction:withSender:"), Fn: func(self objc.ID, cmd, action objc.SEL, sender objc.ID) bool {
			if item, ok := app.allows(action); item != 0 {
				return ok && app.held.Len() == 0
			}
			return objc.SendSuper2[bool](self, super(), cmd, action, sender)
		}},
	}
	for _, c := range editCommands {
		out = append(out, def{Cmd: sel(c.selector), Fn: func(objc.ID, objc.SEL, objc.ID) { app.chosen(c.item) }})
	}
	return out
}
