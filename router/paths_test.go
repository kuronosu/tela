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
}
