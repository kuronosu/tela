package core

import (
	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/style"
)

// tellEdgeColor gives v's window the color of its background after a present,
// when the window asks for it and the color changed.
func (v *winView) tellEdgeColor() {
	w, ok := v.win.(platform.EdgeColorer)
	if !ok {
		return
	}
	if c := v.tree.edgeColor().NRGBA8(); c != v.edge {
		v.edge = c
		w.SetEdgeColor(c)
	}
}

// edgeColor is the color behind the content at the edges of the window: the
// canvas, and over it the backgrounds of the boxes that fill the viewport, as
// a page's own background and the scrim of a dialog. Images, gradients and
// rounded corners do not count.
func (t *Tree) edgeColor() gfx.Color {
	c := t.CanvasColor()
	if t.rootBox != nil {
		c = t.edgeOver(c, t.rootBox)
	}
	c.A = 1
	return c
}

func (t *Tree) edgeOver(c gfx.Color, bx *Box) gfx.Color {
	for _, k := range bx.kids {
		cs := k.pcs
		if cs == nil || cs.Opacity <= 0 || !cs.Transform.IsIdentity() {
			continue
		}
		r := windowRect(k)
		if r.X0 > 1 || r.Y0 > 1 || r.X1 < t.viewport.W-1 || r.Y1 < t.viewport.H-1 {
			continue
		}
		below := c
		if cs.Visibility == style.VisibilityVisible {
			c = mixColor(c, cs.BackgroundColor.Clamp(), cs.BackgroundColor.Clamp().A)
		}
		c = mixColor(below, t.edgeOver(c, k), min(cs.Opacity, 1))
	}
	return c
}

// mixColor is a, with b over it as opaque as f says.
func mixColor(a, b gfx.Color, f float32) gfx.Color {
	return gfx.Color{R: a.R + (b.R-a.R)*f, G: a.G + (b.G-a.G)*f, B: a.B + (b.B-a.B)*f, A: 1}
}
