package main

import (
	"fmt"
	"testing"

	"github.com/kuronosu/tela/telatest"
)

func mount(t *testing.T, opts ...telatest.Option) *telatest.App {
	t.Helper()
	opts = append([]telatest.Option{telatest.Size(800, 450)}, opts...)
	return telatest.Mount(t, Hello{}, opts...)
}

func TestText(t *testing.T) {
	app := mount(t)
	for _, s := range []string{"Hello, Tela.", "Interfaces, woven with Go."} {
		if app.Count(telatest.ByText(s, telatest.Exact())) != 1 {
			t.Errorf("text %q not found once", s)
		}
	}
}

// TestFits is what `tela verify` asks of the screen: the colors have enough
// contrast and no text is cut off, at the App's size, narrow and with the
// text at twice its size.
func TestFits(t *testing.T) {
	for name, opts := range map[string][]telatest.Option{
		"window": nil,
		"narrow": {telatest.Size(360, 450)},
		"large":  {telatest.TextScale(2)},
		"dark":   {telatest.Dark()},
	} {
		t.Run(name, func(t *testing.T) {
			mount(t, opts...).ExpectAccessible(telatest.WithRules("color-contrast", "text-clipped", "text-overlap"))
		})
	}
}

// TestGolden is the screen at scale 1 and 2; the x2 one is docs/images/hello.png.
func TestGolden(t *testing.T) {
	for _, scale := range []float64{1, 2} {
		t.Run(fmt.Sprintf("x%g", scale), func(t *testing.T) {
			mount(t, telatest.Scale(scale)).Golden(fmt.Sprintf("hello_x%g.png", scale))
		})
	}
}
