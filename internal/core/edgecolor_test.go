package core

import (
	"image/color"
	"testing"

	"github.com/kuronosu/tela/internal/platform"
)

func TestEdgeColor(t *testing.T) {
	white := color.NRGBA{255, 255, 255, 255}
	black := color.NRGBA{0, 0, 0, 255}
	for _, c := range []struct {
		name string
		root Node
		want color.NRGBA
	}{
		{"nothing", div(), white},
		{"a page", div(Class("h-full bg-black")), black},
		{"a card", div(Class("h-full p-4"), div(Class("h-full bg-black"))), white},
		{"a page that scrolls", div(Class("h-full overflow-y-auto"), div(Class("h-[900px] bg-black"))), black},
		{"a scrim", div(Class("h-full bg-white"), div(Class("fixed inset-0 bg-black/50"))), color.NRGBA{128, 128, 128, 255}},
		{"a page half there", div(Class("h-full bg-black opacity-50")), color.NRGBA{128, 128, 128, 255}},
		{"a hidden page", div(Class("h-full bg-black invisible")), white},
	} {
		x := newKeys(t, c.root, 400, 200)
		if got := x.h.Tree().edgeColor().NRGBA8(); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
	if platform.LightColor(black) || !platform.LightColor(white) {
		t.Error("LightColor")
	}
}
