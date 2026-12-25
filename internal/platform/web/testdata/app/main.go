// Command app is the program live_test.go drives in a browser. It writes what
// happens to it in the page's array `log`, and the state of its fields in
// `state`.
package main

import (
	"fmt"
	"syscall/js"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/desktop"
	"github.com/kuronosu/tela/fonts/inter"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/internal/core"
	"github.com/kuronosu/tela/kit"
	"github.com/kuronosu/tela/router"
)

func log(format string, args ...any) {
	js.Global().Get("log").Call("push", fmt.Sprintf(format, args...))
}

func state(name string, v any) { js.Global().Get("state").Set(name, v) }

type field struct {
	Name, Type string
}

func (f field) Build() tela.Node {
	name := f.Name
	text, set := tela.UseState("")
	state(name, text)
	tela.UseUnsavedChanges(text == "unsaved")
	return Input(Class("h-8 w-44 border border-slate-400 px-1"), AriaLabel(name), Bind(text, set),
		OnCompositionEnd(func(e tela.CompositionEvent) { log("composed %s", e.Data) }), Type(f.Type))
}

func fields() tela.Node {
	note, setNote := tela.UseState("")
	state("note", note)
	return Div(Class("flex flex-row gap-2"),
		field{Name: "name", Type: "text"},
		field{Name: "email", Type: "email"},
		field{Name: "secret", Type: "password"},
		Textarea(Class("h-14 w-44 border border-slate-400"), AriaLabel("note"), Bind(note, setNote)))
}

func pad() tela.Node {
	return Div(Class("h-24 w-60 shrink-0 bg-sky-100"), Role("img"), AriaLabel("pad"),
		OnPointerDown(func(e tela.PointerEvent) { log("down %v %d %.0f,%.0f", e.Kind, e.Button, e.LocalX, e.LocalY) }),
		OnPointerMove(func(e tela.PointerEvent) {
			if e.Buttons != 0 {
				log("move %v %.0f,%.0f", e.Kind, e.LocalX, e.LocalY)
			}
		}),
		OnPointerUp(func(e tela.PointerEvent) { log("up %v %d %.0f,%.0f", e.Kind, e.Button, e.LocalX, e.LocalY) }),
		OnPointerCancel(func() { log("cancel") }))
}

func list() tela.Node {
	rows := []tela.Child{Class("h-40 w-60 shrink-0 overflow-y-auto border border-slate-400"), Role("list"), AriaLabel("rows"),
		OnScroll(func(e tela.ScrollEvent) { state("scroll", float64(e.ScrollTop)) })}
	for i := range 100 {
		rows = append(rows, Div(Class("h-6"), Role("listitem"), Text(fmt.Sprintf("Row %d", i))))
	}
	return Div(rows...)
}

// zoomed has the pinches and the fingers for itself, and hatch leaves the page
// a finger that goes up or down.
func zoomed() tela.Node {
	return Fragment(
		Div(Class("h-40 w-28 shrink-0 touch-none bg-lime-100"), Role("img"), AriaLabel("map"),
			OnPointerDown(func(e tela.PointerEvent) { log("map %v", e.Kind) }),
			OnWheel(func(e tela.WheelEvent) {
				log("map %v %.0f", e.Ctrl, e.DeltaY)
				e.PreventDefault()
			})),
		Div(Class("h-40 w-28 shrink-0 touch-pan-y bg-orange-100"), Role("img"), AriaLabel("hatch"),
			OnPointerDown(func(e tela.PointerEvent) {}), OnPointerMove(func(e tela.PointerEvent) {}),
			OnPointerCancel(func() { log("hatch cancel") })))
}

func controls() tela.Node {
	n, setN := tela.UseState(0)
	volume, setVolume := tela.UseState(50.0)
	moving, setMoving := tela.UseState(false)
	state("scheme", fmt.Sprint(tela.UseColorScheme()))
	state("reduced", tela.UseReducedMotion())
	state("suspended", tela.UseWindow().State().Suspended)
	open, setOpen := tela.UseState(false)
	on, setOn := tela.UseState(false)
	state("count", n)
	state("volume", volume)
	state("online", desktop.UseOnline())
	state("awake", fmt.Sprint(desktop.UseKeepAwake(on)))
	return Div(Class("flex flex-row items-center gap-3"),
		Button(Class("h-8 rounded bg-slate-200 px-3"), OnClick(func() { setN.Set(n + 1) }), Text(fmt.Sprintf("Count %d", n))),
		Button(Class("h-8 rounded bg-slate-200 px-3"), OnClick(func() {
			log("copied %v", desktop.WriteClipboardText("from the app"))
		}), Text("Copy")),
		Button(Class("h-8 rounded bg-slate-200 px-3"), OnClick(func() { setOpen.Set(true) }), Text("Open")),
		Button(If(moving, Class("animate-pulse")), Class("h-8 rounded bg-slate-200 px-3"), OnClick(func() { setMoving.Set(true) }), Text("Animate")),
		kit.Checkbox{Checked: &on, OnCheckedChange: func(v bool) { setOn.Set(v) }, AriaLabel: "news"},
		kit.Slider{Class: "w-40", Value: &volume, OnValueChange: func(v float64) { setVolume.Set(v) }, AriaLabel: "volume"},
		Span(AriaLive("polite"), Text(fmt.Sprintf("%d so far", n))),
		If(open, tela.Window{Title: "Second", Width: 300, Height: 160, OnClose: func() { setOpen.Set(false) }, Root: tela.C(second)}),
	)
}

func second() tela.Node {
	n, set := tela.UseState(0)
	state("second", n)
	return Div(Class("h-full bg-white p-4"),
		Button(Class("h-8 rounded bg-amber-200 px-3"), OnClick(func() { set.Set(n + 1) }), Text(fmt.Sprintf("In the window %d", n))))
}

func routes() tela.Node {
	loc := router.UseLocation()
	state("location", loc.String())
	return Div(Class("flex flex-row gap-3"),
		router.Link{To: "/notes/3?edit=1#top", Text: "Third note"},
		router.Link{To: "/about", Text: "About"},
		Span(Text(loc.String())),
		tela.C(once))
}

// once is a button that is gone when it is pressed, as the item of a menu that
// closes or a row that is removed.
func once() tela.Node {
	gone, setGone := tela.UseState(false)
	return If(!gone, Button(Class("rounded bg-slate-200 px-3"), OnClick(func() { setGone.Set(true) }), Text("Once")))
}

func app() tela.Node {
	return router.Router{Children: Div(Class("flex h-full flex-col gap-3 bg-white p-3 text-sm text-slate-900"),
		OnKeyDown(func(e tela.KeyboardEvent) {
			log("key %s", e.Key)
			if e.Key == "F9" {
				log("mail %v", tela.OpenURL("mailto:ana@example.com"))
			}
		}),
		tela.C(controls), tela.C(fields),
		Div(Class("flex flex-row gap-3"), tela.C(pad), tela.C(list), tela.C(zoomed)),
		tela.C(routes),
		Div(Class("mt-auto flex justify-end"), Div(Class("h-6 w-40 bg-slate-100"), WindowDrag(), Role("img"), AriaLabel("caption")),
			Button(Class("size-6 bg-rose-300"), AriaLabel("corner"))))}
}

func main() {
	js.Global().Set("log", js.Global().Get("Array").New())
	js.Global().Set("state", js.Global().Get("Object").New())
	if ms := js.Global().Get("gpuReopen"); ms.Truthy() {
		core.GPUReopen = time.Duration(ms.Int()) * time.Millisecond
	}
	tela.Main(tela.App{Title: "Live test", AppID: "dev.telaui.live", Fonts: []tela.Font{inter.Sans}, Root: tela.C(app)})
}
