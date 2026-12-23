package router

import (
	"slices"
	"strings"
)

// StaticPaths returns the paths of the table of a router.Routes that name
// one page each, without parameters and splats, sorted: "/", "/about"; and
// "*" at the end when a route takes every other path. A route without an
// Element, which only groups its children, shows nothing and is none. It is
// what writes a file per page (ADR-352).
func (v routesView) StaticPaths() []string {
	var bs []branch
	flatten(v.routes, &bs, nil, "")
	var out []string
	rest := false
	for _, b := range bs {
		if b.metas[len(b.metas)-1].route.Element == nil {
			continue
		}
		if strings.Trim(b.path, "/") == "*" {
			rest = true
			continue
		}
		segs := strings.Split(strings.Trim(b.path, "/"), "/")
		if slices.ContainsFunc(segs, func(s string) bool { return s == "*" || isParam(s) }) {
			continue
		}
		out = append(out, "/"+strings.Join(segs, "/"))
	}
	slices.Sort(out)
	out = slices.Compact(out)
	if rest {
		out = append(out, "*")
	}
	return out
}

// RoutePatterns returns the addresses that the table has, for a server that
// is asked for others too: "/", "/notes/:id", "/files/*". The route of every
// other address, "*", is not one, nor is a route that only groups others.
func (v routesView) RoutePatterns() []string {
	var bs []branch
	flatten(v.routes, &bs, nil, "")
	var out []string
	for _, b := range bs {
		if p := "/" + strings.Trim(b.path, "/"); p != "/*" && b.metas[len(b.metas)-1].route.Element != nil {
			out = append(out, p)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}
