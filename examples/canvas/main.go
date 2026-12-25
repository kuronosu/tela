// Command canvas is three things drawn by Go functions with h.Canvas, the 2D
// drawing context of a browser's canvas, in one page of kit cards:
//
//   - an area chart (chart.go): a gradient under a smooth line, axes whose
//     labels are measured, a cursor that follows the pointer with its value
//     in a tooltip, and a spring when the series changes. The cursor is a
//     tela.Value that the draw reads, so moving it builds nothing.
//   - a particle field (particles.go): a simulation kept in a UseRef, moved
//     by Canvas.Delta and kept going by Canvas.RequestFrame, that is drawn to
//     the pointer. Paused, it asks for no frames; with reduced motion, it
//     starts paused.
//   - a sketch pad (sketch.go): freehand strokes kept in a Value, colors and
//     brush sizes, an eraser (CompositeDestinationOut), undo and clear.
//
// The page is gallery.go. The colors are the theme's tokens (theme.go,
// Canvas.Color), so the three follow the light and dark schemes. `tela
// snapshot ./examples/canvas` renders it without a window.
package main

import (
	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/kit"
)

// App is the window; the color scheme is the system's.
var App = kit.App(tela.App{
	Title:     "Tela — canvas",
	AppID:     "dev.telaui.canvas",
	Width:     1180,
	Height:    900,
	MinWidth:  520,
	MinHeight: 480,
	Theme:     &theme,
	Root:      Gallery{Probe: -1},
})

// Previews are the screens of `tela snapshot` and `tela inspect`: the page
// with its chart read at a point, its particles at rest and a drawing on the
// pad.
var Previews = tela.Previews{
	"Overview": {Root: Gallery{Still: true, Probe: 8, Doodle: true}},
}

func main() { tela.Main(App) }
