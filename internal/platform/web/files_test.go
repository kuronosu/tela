package web

import (
	"slices"
	"testing"

	"github.com/kuronosu/tela/internal/platform"
)

func TestDialogOptions(t *testing.T) {
	filter := func(patterns ...string) platform.FileFilter {
		return platform.FileFilter{Name: "x", Patterns: patterns}
	}
	for _, tc := range []struct {
		filters      []platform.FileFilter
		name         string
		accept, save string
	}{
		{nil, "", "", "untitled"},
		{[]platform.FileFilter{filter("*.png", "*.jpg"), filter("*.webp")}, "", ".png,.jpg,.webp", "untitled.png"},
		{[]platform.FileFilter{filter("*.png"), filter("*")}, "a.png", "", "a.png"},
		{[]platform.FileFilter{filter("*.tar.gz")}, "/tmp/x/a.tar.gz", ".gz", "a.tar.gz"},
		{[]platform.FileFilter{filter("Make*")}, `C:\a\b.txt`, "", "b.txt"},
		{[]platform.FileFilter{filter("*.[ch]")}, "..", "", "untitled"},
	} {
		if got := acceptList(tc.filters); got != tc.accept {
			t.Errorf("%v: accept %q, want %q", tc.filters, got, tc.accept)
		}
		if got := saveName(platform.FileDialogOptions{Name: tc.name, Filters: tc.filters}); got != tc.save {
			t.Errorf("%v, %q: the name %q, want %q", tc.filters, tc.name, got, tc.save)
		}
	}
}

func TestDistinctNames(t *testing.T) {
	got := distinct([]string{"a.txt", "b", "a.txt", "a-2.txt", "a.txt", "b"})
	if want := []string{"a.txt", "b", "a-2.txt", "a-2-2.txt", "a-3.txt", "b-2"}; !slices.Equal(got, want) {
		t.Errorf("names %q, want %q", got, want)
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
