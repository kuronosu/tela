package web

import (
	"net/url"
	"strings"
)

// site is the part of the origin the app is served under.
type site struct {
	// base is the base path, without the slash at its end: "" for the root
	// of the origin, "/notes" for https://example.com/notes/.
	base string
}

// newSite returns the site of a page. baseHref is the absolute address of
// the page's <base href>, "" without one: its folder is the app's root, as
// the pages Tela builds declare it, so that a page served for any address of
// the app finds its files. A page without one is at the root of its origin,
// or in the folder of its file when the address names one ("/demo/x.html"),
// as pages opened from a static server are.
func newSite(baseHref, pagePath string) site {
	if baseHref != "" {
		if u, err := url.Parse(baseHref); err == nil {
			return site{folder(u.EscapedPath())}
		}
	}
	if strings.HasSuffix(pagePath, ".html") {
		return site{folder(pagePath)}
	}
	return site{}
}

// folder returns the folder of path without its last slash.
func folder(path string) string {
	i := strings.LastIndexByte(path, '/')
	if i <= 0 {
		return ""
	}
	return strings.TrimRight(path[:i], "/")
}

// location returns the app's location for the page's address.
func (s site) location(path, search, hash string) string {
	p := path
	if s.base != "" {
		if rest, ok := strings.CutPrefix(path, s.base); ok && (rest == "" || rest[0] == '/') {
			p = rest
		}
	}
	// The page's own file is the app's root.
	if p == "" || strings.HasSuffix(p, ".html") && strings.Count(p, "/") == 1 {
		p = "/"
	}
	// Two slashes would name another host.
	p = "/" + strings.TrimLeft(p, `/\`)
	return p + search + hash
}

// href returns the address of a location.
func (s site) href(location string) string { return s.base + location }
