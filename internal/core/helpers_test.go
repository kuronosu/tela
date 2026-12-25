package core

import (
	"fmt"
	"image"
	"strings"
	"testing"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/gfx/raster"
	"github.com/kuronosu/tela/internal/stdfonts"
	"github.com/kuronosu/tela/internal/style"
)

// Element constructors in the shape of package h.

func div(c ...Child) Node    { return Primitive(style.KindDiv, c...) }
func span(c ...Child) Node   { return Primitive(style.KindSpan, c...) }
func p(c ...Child) Node      { return Primitive(style.KindP, c...) }
func h1(c ...Child) Node     { return Primitive(style.KindH1, c...) }
func button(c ...Child) Node { return Primitive(style.KindButton, c...) }
func strong(c ...Child) Node { return Primitive(style.KindStrong, c...) }
func em(c ...Child) Node     { return Primitive(style.KindEm, c...) }
func code(c ...Child) Node   { return Primitive(style.KindCode, c...) }
func img(c ...Child) Node    { return Primitive(style.KindImg, c...) }

// nd returns the content of n, a node made by a constructor.
func nd(n Node) *desc { return n.(node).d }

// testFonts is shared by the tests: the standard (deterministic) fonts only.
var testFonts = stdfonts.NewCollection()

// newTestTree returns a tree of the given viewport with root mounted,
// with dev messages collected in *logs.
func newTestTree(t testing.TB, w, h float32, root Node, logs *[]string) *Tree {
	t.Helper()
	cfg := Config{Fonts: testFonts}
	if logs != nil {
		cfg.Log = func(m string) { *logs = append(*logs, m) }
	}
	tr := NewTree(cfg)
	tr.SetViewport(gfx.Size{W: w, H: h})
	tr.Mount(root)
	return tr
}

// find returns the inspect node with the given key, depth first.
func find(n *InspectNode, key string) *InspectNode {
	if n.Key == key {
		return n
	}
	for i := range n.Children {
		if f := find(&n.Children[i], key); f != nil {
			return f
		}
	}
	return nil
}

// mustFind returns the box with key after a frame.
func mustFind(t testing.TB, tr *Tree, key string) *InspectNode {
	t.Helper()
	root := tr.Inspect()
	n := find(&root, key)
	if n == nil {
		t.Fatalf("no box with key %q in\n%s", key, dump(&root))
	}
	return n
}

// dump formats an inspect tree for failure messages.
func dump(n *InspectNode) string {
	var sb strings.Builder
	var walk func(n *InspectNode, depth int)
	walk = func(n *InspectNode, depth int) {
		fmt.Fprintf(&sb, "%s%s key=%q rect=(%g,%g %gx%g)", strings.Repeat("  ", depth), n.Kind, n.Key,
			n.Rect.X0, n.Rect.Y0, n.Rect.Width(), n.Rect.Height())
		if n.Text != "" {
			fmt.Fprintf(&sb, " text=%q lines=%d", n.Text, n.Lines)
		}
		sb.WriteByte('\n')
		for i := range n.Children {
			walk(&n.Children[i], depth+1)
		}
	}
	walk(n, 0)
	return sb.String()
}

// likeMounted shows the content of steps one after the other in one tree,
// and checks that its boxes and pixels end as those of a tree mounted with the
// last one: that no frame keeps what the change made stale.
func likeMounted(t *testing.T, w, h float32, steps ...func() Node) {
	t.Helper()
	show := func(steps []func() Node) (string, *image.RGBA) {
		var set func(int)
		tr := newTestTree(t, w, h, Component(func() Node {
			i, s := UseStateSet(0)
			set = s
			return steps[i]()
		}), nil)
		fb := image.NewRGBA(image.Rect(0, 0, int(w), int(h)))
		var r raster.Renderer
		for i := range steps {
			if i > 0 {
				set(i)
			}
			tr.Frame()
			tr.RasterizeFrame(fb, &r, i == 0)
		}
		root := tr.Inspect()
		return dump(&root), fb
	}
	got, gotPix := show(steps)
	want, wantPix := show(steps[len(steps)-1:])
	if got != want {
		t.Errorf("the boxes after the change:\n%s\nin a tree mounted with it:\n%s", got, want)
	}
	if p, ok := firstDiff(gotPix, wantPix); !ok {
		t.Errorf("the pixel at %v after the change is %v, in a tree mounted with it %v", p, gotPix.RGBAAt(p.X, p.Y), wantPix.RGBAAt(p.X, p.Y))
	}
}

func near(a, b, eps float32) bool { return a-b <= eps && b-a <= eps }
