package router

import (
	"fmt"
	"slices"
	"strings"
)

// StaticPaths returns the paths of the table of a router.Routes that name
// one page each, sorted: those without parameters and splats, "/", "/about",
// and those that Route.Prerender makes, "/posts/tea"; and "*" at the end when a route takes every other path. A route without an
// Element, which only groups its children, shows nothing and is none. It is
// what writes a file per page (ADR-352).
func (v routesView) StaticPaths() []string {
	var bs []branch
	flatten(v.routes, &bs, nil, "")
	var out []string
	rest := false
	for _, b := range bs {
		last := b.metas[len(b.metas)-1].route
		if last.Element == nil {
			continue
		}
		if strings.Trim(b.path, "/") == "*" {
			rest = true
			continue
		}
		segs := strings.Split(strings.Trim(b.path, "/"), "/")
		if slices.ContainsFunc(segs, func(s string) bool { return s == "*" || isParam(s) }) {
			for _, ps := range last.Prerender {
				out = append(out, prerendered(b.path, segs, ps))
			}
			continue
		}
		if len(last.Prerender) > 0 {
			panic(fmt.Sprintf("router: the route %q has a Prerender and no parameters: it has one page already; remove Prerender", b.path))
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

// prerendered returns the path of the page of a pattern with the parameters ps.
func prerendered(pattern string, segs []string, ps Params) string {
	out := make([]string, 0, len(segs))
	for _, s := range segs {
		name, param := s, s == "*" || isParam(s)
		if !param {
			out = append(out, s)
			continue
		}
		name = strings.TrimPrefix(name, ":")
		v, ok := ps[name]
		// A splat takes several segments, each with the limits of one.
		parts := []string{v}
		if s == "*" {
			parts = strings.Split(v, "/")
		}
		if !ok || slices.ContainsFunc(parts, func(p string) bool {
			return p == "" || p == "." || p == ".." || strings.ContainsAny(p, `/\?#%`)
		}) {
			panic(fmt.Sprintf("router: the Prerender %v of the route %q has no value of %q that can be a file of a static site: give each parameter a text without /, \\, ?, # and %%", ps, pattern, name))
		}
		out = append(out, v)
	}
	return "/" + strings.Join(out, "/")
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
