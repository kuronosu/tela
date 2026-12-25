package web

import (
	"slices"
	"testing"

	"github.com/kuronosu/tela/internal/platform"
)

func TestAcceptList(t *testing.T) {
	for want, patterns := range map[string][]string{"": {"*.png", "*"}, ".png,.gz": {"*.png", "*.tar.gz"}} {
		if got := acceptList([]platform.FileFilter{{Name: "x", Patterns: patterns}}); got != want {
			t.Errorf("%q: accept %q, want %q", patterns, got, want)
		}
	}
}

func TestDragTypes(t *testing.T) {
	got := dragTypes([]string{"text/uri-list", "text/plain", "text/html", "Files", "Text"})
	if want := []string{platform.MIMEURIList, platform.MIMEText, platform.MIMEHTML}; !slices.Equal(got, want) {
		t.Errorf("types %q, want %q", got, want)
	}
	for s, want := range map[string]platform.DropEffect{
		"none": 0, "copy": platform.DropCopy, "copyMove": platform.DropCopy | platform.DropMove,
		"linkMove": platform.DropLink | platform.DropMove, "all": platform.DropAll, "uninitialized": platform.DropAll,
	} {
		if got := dropAllowed(s); got != want {
			t.Errorf("%s allows %v, want %v", s, got, want)
		}
	}
}
