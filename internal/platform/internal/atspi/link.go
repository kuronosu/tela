//go:build linux

package atspi

import (
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/godbus/dbus/v5"

	"github.com/kuronosu/tela/internal/platform"
)

// Hypertext and Hyperlink. An element with text of its own and links in its
// lines, and nothing else, has them all in its text, and the links as its
// children: GTK 4's form of it, for a GtkLabel (4.22). Chromium puts U+FFFC in
// the place of each link instead, and leaves the reader to look for its words:
// Orca does it for a web page, but where it reads an object of any other app
// (the _generate_text_line of its speech generator) it drops the character. It
// says "link" after the words of each link that Hypertext names there
// (_adjust_for_links), but not in a web page: so it expects them in the text.

// linkSuffix ends the path of a link as Hypertext gives it, which is the same
// object as the path without it: libatspi has one table of accessibles and
// hyperlinks by path, where a second of the other kind takes the place of the
// first and breaks who asks for that one. ATK's bridge has two paths too.
const linkSuffix = "_link"

// linkSpan is a link in the text of an exposed node, its characters.
type linkSpan struct {
	id         platform.AccessID
	start, end int
}

func isLink(n *platform.AccessNode) bool { return n.Kind == platform.AccessElement && n.Role == "link" }

// textLink reports whether n is a link in a line of text, with words alone.
func (v *view) textLink(n *platform.AccessNode) bool {
	return isLink(n) && n.Has(platform.AccessInline) && v.foldable(n)
}

// linkedText reports whether element n holds text of its own and links in it,
// and nothing else. One with a link alone, as the items of a menu of a site,
// has nothing to say but the link.
func (v *view) linkedText(n *platform.AccessNode) bool {
	text, links := false, false
	return v.onlyText(n, func(c *platform.AccessNode) bool {
		if c.Kind == platform.AccessText {
			text = text || strings.TrimSpace(c.Text) != ""
			return true
		}
		links = true
		return v.textLink(c)
	}) && text && links
}

// linksIn returns the links in the text of n (linkedText).
func (v *view) linksIn(n *platform.AccessNode) []linkSpan {
	var out []linkSpan
	at := 0
	v.eachFolded(n, func(c *platform.AccessNode, gap bool) {
		if gap {
			at++
		}
		start := at
		at += utf8.RuneCountInString(c.Text)
		p, _ := v.tree.Parent(c.ID)
		for p != n.ID {
			if pn, _ := v.tree.Node(p); isLink(pn) {
				break
			}
			p, _ = v.tree.Parent(p)
		}
		switch i := len(out) - 1; {
		case p == n.ID:
		case i >= 0 && out[i].id == p:
			out[i].end = at
		default:
			out = append(out, linkSpan{p, start, at})
		}
	})
	return out
}

// --- org.a11y.atspi.Hypertext ---

// hypertext reports whether x has the interface: also without links now, as
// libatspi keeps the interfaces it read for good and one may come later (an
// answer that is being written).
func hypertext(x *vnode) bool {
	return x.hasText && x.n.Kind == platform.AccessElement && !textField(x.n)
}

func (c *call) hypertext(name string) ([]any, error) {
	links := c.v.links
	if name == "GetNLinks" {
		return []any{int32(len(links))}, nil
	}
	i, err := c.int(0)
	if err != nil {
		return nil, err
	}
	switch name {
	case "GetLink":
		if i < 0 || i >= len(links) {
			return []any{c.b.nullRef()}, nil
		}
		link := c.b.ref(c.w, c.s.node(links[i].id))
		link.Path += linkSuffix
		return []any{link}, nil
	case "GetLinkIndex": // -1 where there is none
		return []any{int32(slices.IndexFunc(links, func(l linkSpan) bool { return i >= l.start && i < l.end }))}, nil
	}
	return nil, unknownMethod(ifaceHypertext, name)
}

// --- org.a11y.atspi.Hyperlink ---

// linkProps says where the link is in the text of its parent, -1 for one that
// stands apart.
func (c *call) linkProps() map[string]dbus.Variant {
	at := linkSpan{start: -1, end: -1}
	if p := c.s.node(c.v.parent); p != nil && c.v.index < len(p.links) {
		at = p.links[c.v.index] // its children are its links
	}
	return map[string]dbus.Variant{"NAnchors": dbus.MakeVariant(int32(1)),
		"StartIndex": dbus.MakeVariant(int32(at.start)), "EndIndex": dbus.MakeVariant(int32(at.end))}
}

// hyperlink says where a link leads: one anchor, the link itself.
func (c *call) hyperlink(name string) ([]any, error) {
	if name == "IsValid" {
		return []any{true}, nil
	}
	i, err := c.int(0)
	if err != nil {
		return nil, err
	}
	switch name {
	case "GetObject":
		if i != 0 {
			return []any{c.b.nullRef()}, nil
		}
		return []any{c.b.ref(c.w, c.v)}, nil
	case "GetURI":
		if i != 0 {
			return []any{""}, nil
		}
		return []any{c.v.n.URL}, nil
	}
	return nil, unknownMethod(ifaceHyperlink, name)
}
