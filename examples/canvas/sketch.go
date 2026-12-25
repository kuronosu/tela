package main

import (
	"math"
	"slices"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"

	"github.com/kuronosu/tela/examples/canvas/icons"
)

// pt is a point of a stroke, in the canvas's pixels.
type pt struct{ X, Y float64 }

// stroke is what one press, drag and release drew: the theme token of its
// ink (so that it follows the color scheme), its width, whether it erases,
// and where the pointer was.
type stroke struct {
	Ink   string
	Width float64
	Erase bool
	Pts   []pt
}

// sketch is what is drawn on the pad, and what can be done with it. Its copies
// share it.
type sketch struct {
	// strokes is read by the draw: a stroke grows without a build, and only
	// the canvas is painted again.
	strokes *tela.Value[[]stroke]
	// inked changes only when the pad goes from empty to drawn on, or back, so
	// what reads it isn't built while someone draws.
	inked   *tela.Value[bool]
	drawing *tela.Ref[bool] // a stroke is in progress
}

// useSketch makes a sketch that starts with some strokes. It is a hook.
func useSketch(start []stroke) sketch {
	return sketch{tela.UseValue(start), tela.UseValue(len(start) > 0), tela.UseRef(false)}
}

// begin starts a stroke.
func (s sketch) begin(first stroke) {
	s.drawing.Current = true
	s.inked.Set(true)
	s.strokes.Update(func(all []stroke) []stroke { return append(slices.Clip(all), first) })
}

// extend takes the stroke in progress to a point.
func (s sketch) extend(to pt) {
	if !s.drawing.Current {
		return
	}
	s.strokes.Update(func(all []stroke) []stroke {
		if len(all) == 0 {
			return all
		}
		last := all[len(all)-1]
		last.Pts = append(slices.Clip(last.Pts), to)
		return append(slices.Clip(all[:len(all)-1]), last)
	})
}

// end lets go of the stroke in progress.
func (s sketch) end() { s.drawing.Current = false }

// undo takes back the last stroke. It ends the one in progress: what the
// pointer draws next must not go on the stroke before it.
func (s sketch) undo() {
	s.end()
	all := s.strokes.Latest()
	all = slices.Clip(all[:max(len(all)-1, 0)])
	s.strokes.Set(all)
	s.inked.Set(len(all) > 0)
}

func (s sketch) clear() {
	s.end()
	s.strokes.Set(nil)
	s.inked.Set(false)
}

// drawStrokes draws the pad: every stroke over the one before it, smooth
// through the middle of each pair of points. An eraser stroke takes away what
// is under it (CompositeDestinationOut), whatever its color: what shows
// afterwards is the pad's own background, which is not part of the canvas.
func drawStrokes(c *tela.Canvas, strokes []stroke) {
	if len(strokes) == 0 {
		c.Font.Size = 14
		c.FillStyle = c.Color("muted-foreground")
		c.TextAlign, c.TextBaseline = tela.TextAlignCenter, tela.BaselineMiddle
		c.FillText("Draw here with the pointer", c.Width/2, c.Height/2)
		return
	}
	c.LineCap, c.LineJoin = tela.CapRound, tela.JoinRound
	for _, s := range strokes {
		c.Save()
		c.LineWidth = s.Width
		ink := c.Color(s.Ink)
		if s.Erase {
			c.GlobalCompositeOperation = tela.CompositeDestinationOut
			ink = tela.Black
		}
		c.StrokeStyle, c.FillStyle = ink, ink
		c.BeginPath()
		p := s.Pts
		if len(p) == 1 { // a click: a dot
			c.Arc(p[0].X, p[0].Y, s.Width/2, 0, 2*math.Pi)
			c.Fill()
			c.Restore()
			continue
		}
		c.MoveTo(p[0].X, p[0].Y)
		for i := 1; i < len(p)-1; i++ {
			c.QuadraticCurveTo(p[i].X, p[i].Y, (p[i].X+p[i+1].X)/2, (p[i].Y+p[i+1].Y)/2)
		}
		c.LineTo(p[len(p)-1].X, p[len(p)-1].Y)
		c.Stroke()
		c.Restore()
	}
}

// The inks and the brushes, in the order of their buttons.
var inks = []struct{ Key, Name, Class string }{
	{"foreground", "Ink", "bg-foreground"},
	{"chart-1", "Indigo", "bg-chart-1"},
	{"chart-3", "Pink", "bg-chart-3"},
	{"chart-4", "Amber", "bg-chart-4"},
	{"chart-5", "Green", "bg-chart-5"},
}

var brushes = []struct {
	Width float64
	Name  string
	Dot   string
}{
	{3, "Thin", "size-[3px]"},
	{6, "Medium", "size-[6px]"},
	{12, "Thick", "size-[12px]"},
}

// eraserScale makes the eraser wider than the brush of the same name.
const eraserScale = 2.5

// SketchCard is the pad with its tools. Doodle puts the drawing of the
// previews on it.
type SketchCard struct{ Doodle bool }

func (sc SketchCard) Build() tela.Node {
	var start []stroke
	if sc.Doodle {
		start = doodle
	}
	pad := useSketch(start)
	tool, setTool := tela.UseState("pen")
	ink, setInk := tela.UseState(inks[1].Key)
	width, setWidth := tela.UseState(brushes[1].Width)

	press := func(e tela.PointerEvent) {
		first := stroke{Ink: ink, Width: width, Erase: tool == "eraser", Pts: []pt{under(e)}}
		if first.Erase {
			first.Width *= eraserScale
		}
		pad.begin(first)
	}

	tools := kit.ToggleGroup[string]{
		AriaLabel: "Tool", Variant: kit.Outline, Size: kit.Sm, DisallowEmptySelection: true,
		Value: &tool, OnValueChange: setTool.Set,
		Items: []kit.ToggleGroupItem[string]{
			{Value: "pen", Label: "Pen", Icon: icons.Pencil},
			{Value: "eraser", Label: "Eraser", Icon: icons.Eraser},
		},
	}
	return kit.Card{
		TitleLevel: 2,
		Class:      "min-w-0", HeaderClass: tight, ContentClass: tight, FooterClass: tight,
		TitleContent: cardTitle(icons.PenLine, "Sketch pad"),
		Description:  "Draw, erase and undo. Ctrl+Z works too.",
		Action:       History{pad},
		Props: OnKeyDown(func(e tela.KeyboardEvent) {
			if e.CmdOrCtrl() && e.Key == "z" {
				e.PreventDefault()
				pad.undo()
			}
		}),
		Children: Canvas(func(c *tela.Canvas) { drawStrokes(c, pad.strokes.Get()) },
			Class("block h-44 w-full cursor-crosshair rounded-lg border border-border bg-muted/40",
				"outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50"),
			TestID("sketch"), Role("img"), AriaLabel("Sketch pad"), TabIndex(0),
			OnPointerDown(press),
			OnPointerMove(func(e tela.PointerEvent) { pad.extend(under(e)) }),
			OnPointerUp(pad.end),
			OnPointerCancel(pad.end)),
		Footer: Div(Class("flex flex-wrap items-center gap-x-3 gap-y-2"),
			tools,
			kit.ToggleGroup[string]{AriaLabel: "Color", Variant: kit.Outline, Size: kit.Sm, DisallowEmptySelection: true,
				Value: &ink, OnValueChange: func(k string) { setInk.Set(k); setTool.Set("pen") }, Items: inkItems(), ItemClass: "px-2.5"},
			kit.ToggleGroup[float64]{AriaLabel: "Brush", Variant: kit.Outline, Size: kit.Sm, DisallowEmptySelection: true,
				Value: &width, OnValueChange: setWidth.Set, Items: brushItems(), ItemClass: "px-2.5"}),
	}
}

// under returns where the pointer is on the canvas: LocalX and LocalY are where
// it draws, inside its border.
func under(e tela.PointerEvent) pt { return pt{float64(e.LocalX), float64(e.LocalY)} }

func inkItems() []kit.ToggleGroupItem[string] {
	items := make([]kit.ToggleGroupItem[string], len(inks))
	for i, k := range inks {
		items[i] = kit.ToggleGroupItem[string]{Value: k.Key, AriaLabel: k.Name,
			Children: Span(Class("size-3.5 rounded-full " + k.Class))}
	}
	return items
}

func brushItems() []kit.ToggleGroupItem[float64] {
	items := make([]kit.ToggleGroupItem[float64], len(brushes))
	for i, b := range brushes {
		items[i] = kit.ToggleGroupItem[float64]{Value: b.Width, AriaLabel: b.Name,
			Children: Span(Class("rounded-full bg-current " + b.Dot))}
	}
	return items
}

// History is the undo and clear buttons, which are off while there is nothing
// to take back.
type History struct{ Sketch sketch }

func (hs History) Build() tela.Node {
	empty := !hs.Sketch.inked.Get()
	return Div(Class("flex items-center gap-1"),
		kit.Button{Variant: kit.Ghost, Size: kit.Sm, Icon: icons.Undo2, Disabled: empty, OnClick: hs.Sketch.undo, Text: "Undo"},
		kit.Button{Variant: kit.Ghost, Size: kit.Sm, Icon: icons.Trash2, Disabled: empty, OnClick: hs.Sketch.clear, Text: "Clear"})
}
