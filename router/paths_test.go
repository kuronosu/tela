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
