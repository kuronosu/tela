package web

import (
	"image"
	"path/filepath"
	"reflect"
	"runtime"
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
		if got := platform.AcceptList(tc.filters); got != tc.accept {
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
	for e := platform.DropCopy; e <= platform.DropAll; e++ {
		if got := dropAllowed(effectAllowed(e)); got != e {
			t.Errorf("%v goes out as %q, which is %v", e, effectAllowed(e), got)
		}
	}
}

func TestOutgoing(t *testing.T) {
	entry := func(typ, s string) platform.DataEntry { return platform.DataEntry{Type: typ, Bytes: []byte(s)} }
	text, links := entry(platform.MIMEText, "é"), entry(platform.MIMEURIList, "https://telaui.dev/\r\n")
	path := func(p string) (string, string) {
		if runtime.GOOS == "windows" {
			p = "C:" + p
		}
		uri, err := platform.FileURI(p)
		if err != nil {
			t.Fatal(err)
		}
		return p, uri
	}
	spaced, spacedURI := path("/tmp/a b")
	plain, plainURI := path("/tmp/c")
	for _, tc := range []struct {
		in, want platform.Data
		file     string
	}{
		{platform.Data{text, links}, platform.Data{text, links}, ""},
		{platform.Data{entry(platform.MIMEPNG, "\x89PNG"), text}, platform.Data{{Type: platform.MIMEPNG}, text}, ""},
		{platform.Data{entry(platform.MIMEURIList, spacedURI+"\r\n"+plainURI+"\r\n"), text}, platform.Data{text}, filepath.FromSlash(spaced)},
		{platform.Data{entry(platform.MIMEURIList, "FILE"+plainURI[len("file"):]+"\r\nhttps://telaui.dev/\r\n")}, platform.Data{links}, filepath.FromSlash(plain)},
	} {
		got, file := outgoing(tc.in)
		if !reflect.DeepEqual(got, tc.want) || file != tc.file {
			t.Errorf("%q goes out as %q and the file %q, want %q and %q", tc.in, got, file, tc.want, tc.file)
		}
	}
}

func TestStraight(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 3, 2))
	copy(img.Pix[img.PixOffset(1, 1):], []byte{10, 20, 30, 255, 64, 32, 0, 128})
	got := straight(img.SubImage(image.Rect(1, 1, 3, 2)).(*image.RGBA))
	if want := []byte{10, 20, 30, 255, 128, 64, 0, 128}; got.Rect != image.Rect(0, 0, 2, 1) || !slices.Equal(got.Pix, want) {
		t.Errorf("%v %v, want %v", got.Rect, got.Pix, want)
	}
}
