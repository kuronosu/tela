package router

import (
	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/internal/core"
)

// Link is a link that navigates the [Router] when it is activated, by a
// click or by Enter with the focus on it, as React Router's <Link>. It is
// an A element, so it is a "link" for the accessibility tree and the
// pointer shows the hand over it, and a tab stop with a focus ring (the
// current text color; add focus-visible: classes in Class for another).
// Its Href is the resolved path, in a browser with the base path of the site
// before it, and it is the current page
// (aria-current="page") when that is the location's path.
//
//	router.Link{To: "/notes/3", Class: "underline", Text: "Groceries"}
//
// In a browser, a click or Enter with Ctrl (Command on macOS) or Shift, or a
// click with the middle button, opens the address in another tab or window
// instead.
//
// To resolves like [Navigator.To]: relative to the route the link is in.
type Link struct {
	// To is the destination: "/notes/3", "edit", "../4", "?page=2".
	To string
	// Replace replaces the current history entry instead of adding one.
	Replace bool
	// Class adds Tailwind classes to the element.
	Class string
	// Text is the text of the link. Children is drawn in its place, for
	// contents that are not plain text: an icon, a row of a list.
	Text     string
	Children tela.Node
}

// linkClass is the base look: a ring around the link when the keyboard
// focuses it, in the color of its text.
const linkClass = "rounded-sm outline-none focus-visible:ring-2 focus-visible:ring-current focus-visible:ring-offset-2"

// Build renders the element.
func (l Link) Build() tela.Node {
	nav := UseNavigate()
	target := nav.resolve(l.To, nav.loc)
	activate := func() {
		nav.set.Update(func(hs history) history {
			loc := nav.resolve(l.To, hs.current())
			if l.Replace {
				return hs.replace(loc)
			}
			return nav.addr.goTo(hs, loc)
		})
	}
	content := l.Children
	if content == nil && l.Text != "" {
		content = h.Text(l.Text)
	}
	current := ""
	if target.Path == nav.loc.Path {
		current = "page"
	}
	return h.A(h.Href(nav.addr.href(target)), h.TabIndex(0), h.Class(linkClass, l.Class), h.AriaCurrent(current),
		h.OnClick(activate),
		h.OnKeyDown(func(e tela.KeyboardEvent) {
			if e.Key == tela.KeyEnter && !e.Repeat && !e.Ctrl && !e.Alt && !e.Meta && !core.KeyOpensTab(e) {
				e.PreventDefault()
				activate()
			}
		}),
		content)
}
