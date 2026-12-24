package router

import (
	"slices"
	"testing"

	"github.com/kuronosu/tela/h"
)

func TestStaticPaths(t *testing.T) {
	page := h.Div()
	v := routesView{routes: []Route{
		{Path: "/", Element: page},
		{Path: "docs", Children: []Route{{Path: "start", Element: page}, {Path: ":name", Element: page}}},
		{Path: "team", Element: page, Children: []Route{{Index: true, Element: page}, {Path: "/team/jobs", Element: page}}},
		{Element: page, Children: []Route{{Path: "about", Element: page}}},
		{Path: "files/*", Element: page},
		{Path: "*", Element: page},
	}}
	want := []string{"/", "/about", "/docs/start", "/team", "/team/jobs", "*"}
	if got := v.StaticPaths(); !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	want = []string{"/", "/about", "/docs/:name", "/docs/start", "/files/*", "/team", "/team/jobs"}
	if got := v.RoutePatterns(); !slices.Equal(slices.Sorted(slices.Values(got)), want) {
		t.Errorf("the patterns are %q, want %q", got, want)
	}
}

// A path that a browser would read as another host never leaves the router.
func TestNoOtherHost(t *testing.T) {
	from := Location{Path: "/a/b"}
	for to, want := range map[string]string{
		"//evil.example/x":              "/evil.example/x",
		"///evil.example":               "/evil.example",
		`/\evil.example`:                "/evil.example",
		`\\evil.example`:                "/evil.example",
		"/\t/evil.example":              "/evil.example",
		"\n//evil.example?q=//x#//y":    "/evil.example?q=//x#//y",
		`/./\evil.example`:              "/./%5Cevil.example",
		"/.\t/\\evil.example":           "/./%5Cevil.example",
		`/x/../\evil.example/p?q=\1#\2`: `/x/../%5Cevil.example/p?q=\1#\2`,
		`./\evil.example`:               "/evil.example",
		"/ok//twice":                    "/ok//twice",
		"/sign-in?next=//evil.example":  "/sign-in?next=//evil.example",
	} {
		if got := resolveTo(to, nil, from).String(); got != want {
			t.Errorf("%q goes to %q, want %q", to, got, want)
		}
	}
}

// A route with parameters has the pages that its Prerender lists.
func TestStaticPathsPrerender(t *testing.T) {
	page := h.Div()
	v := routesView{routes: []Route{
		{Path: "posts/:slug", Element: page, Prerender: []Params{{"slug": "tea"}, {"slug": "green milk"}, {"slug": "tea"}}},
		{Path: ":lang", Children: []Route{{Path: "docs/*", Element: page, Prerender: []Params{{"lang": "es", "*": "a/b"}}}}},
		{Path: "none/:id", Element: page},
	}}
	want := []string{"/es/docs/a/b", "/posts/green milk", "/posts/tea"}
	if got := v.StaticPaths(); !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	for _, r := range []Route{
		{Path: "a/:id", Element: page, Prerender: []Params{{"other": "x"}}},
		{Path: "a/:id", Element: page, Prerender: []Params{{"id": "x/y"}}},
		{Path: "a/*", Element: page, Prerender: []Params{{"*": "../x"}}},
		{Path: "a", Element: page, Prerender: []Params{{}}},
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s %v: no panic", r.Path, r.Prerender)
				}
			}()
			routesView{routes: []Route{r}}.StaticPaths()
		}()
	}
}
