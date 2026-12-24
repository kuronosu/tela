package webhtml

import (
	"slices"
	"testing"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/fonts/inter"
	"github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/internal/core"
	"github.com/kuronosu/tela/internal/stdfonts"
)

// TestPageFonts: a page of a server names the program's fonts as one that was
// made with them does, without having them.
func TestPageFonts(t *testing.T) {
	files := map[string][][]byte{}
	for _, s := range stdfonts.Sources() {
		files[s.Family] = s.Data
	}
	srcs := core.WebFonts(func(family string) [][]byte { return files[family] })
	if len(srcs) != len(files) {
		t.Fatalf("%d families, want %d", len(srcs), len(files))
	}
	page, err := PageFonts(srcs)
	if err != nil {
		t.Fatal(err)
	}
	node := core.NodeOf(tela.C(func() tela.Node {
		return h.Div(h.P(h.Text("Hello, Łódź ")), h.P(h.Class("font-mono italic"), h.Text("مرحبا")), h.Button(h.OnClick(func() {}), h.Text("x")))
	}))
	for _, own := range [][]core.Font{nil, {core.Font(inter.Sans)}} {
		with, err := New(Options{Fonts: own, Defaults: slices.Clone(srcs), Still: true, Base: "/"}).Render(node, "/")
		if err != nil {
			t.Fatal(err)
		}
		r := New(Options{Fonts: own, PageFonts: page, Served: true, Base: "/"})
		without, err := r.Render(node, "/")
		if err != nil {
			t.Fatal(err)
		}
		if with.CSS != without.CSS || with.Head() != without.Head() {
			t.Errorf("with %d fonts of its own the page has\n%s\nwant\n%s", len(own), without.Head(), with.Head())
		}
		for _, a := range r.Fonts() {
			if (a.Data == nil) != (len(own) == 0 || !slices.ContainsFunc(own, func(f core.Font) bool { return hasFile(f, a.Name) })) {
				t.Errorf("%s has %d bytes", a.Name, len(a.Data))
			}
		}
	}
}

// hasFile reports whether f has the font file with a name, whole or cut.
func hasFile(f core.Font, name string) bool {
	set, _ := readFonts([]core.Font{f}, nil, true, nil)
	return slices.ContainsFunc(set.faces, func(x face) bool { return x.file.Name == name })
}
