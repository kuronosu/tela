package webhtml_test

import (
	"os"
	"testing"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/internal/webhtml/webhtmltest"
	"github.com/kuronosu/tela/kit"

	. "github.com/kuronosu/tela/h"
)

// Pictures with a ratio and no size of their own.
var (
	viewBoxWide = []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 48 16"><rect width="48" height="16" fill="#08f"/></svg>`)
	viewBoxTall = []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 48"><rect width="16" height="48" fill="#08f"/></svg>`)
)

func gapsPage() tela.Node {
	// Each case has a box of a size of its own, so that one that differs
	// moves no other.
	at := func(class string, kids ...tela.Child) tela.Node {
		return Div(append([]tela.Child{Class("h-40 w-60 shrink-0 border", class)}, kids...)...)
	}
	group := func(kids ...tela.Child) tela.Node { return Div(Class("flex flex-wrap gap-2"), Fragment(kids...)) }
	svg := func(class string) tela.Child {
		return Fragment(
			at("", Img(SrcBytes(viewBoxWide), Alt("wide"), Class(class))),
			at("", Img(SrcBytes(viewBoxTall), Alt("tall"), Class(class))),
			at("grid", Img(SrcBytes(viewBoxTall), Alt("tall"), Class(class))),
			at("relative", Img(SrcBytes(viewBoxTall), Alt("tall"), Class("absolute", class))),
			at("", Div(Class("w-fit border"), Img(SrcBytes(viewBoxWide), Alt("wide"), Class(class)))),
			at("", P(Text("In "), Img(SrcBytes(viewBoxWide), Alt("wide"), Class("inline", class)))),
		)
	}
	item := func(class string) tela.Child {
		return Fragment(
			at("flex", Img(SrcBytes(viewBoxTall), Alt("tall"), Class(class))),
			at("flex flex-col items-start", Img(SrcBytes(viewBoxTall), Alt("tall"), Class(class))),
		)
	}
	box := func(class string, kids ...tela.Child) tela.Node {
		return Div(Class("bg-red-500", class), Fragment(kids...))
	}
	var ch tela.Child = Fragment(
		// Pictures with only a viewBox. The ratio of a flex item counts its
		// padding, which Chromium leaves out.
		group(svg(""), item("")),
		group(svg("max-h-10"), item("max-h-10")),
		group(svg("max-w-20"), item("max-w-20")),
		group(svg("min-w-10 border-2 p-1")),
		group(svg("h-10"), item("h-10")),
		group(svg("w-10"), item("w-10")),
		// justify-self on blocks
		group(
			at("", box("justify-self-center", Text("Center"))), at("", box("justify-self-end", Text("End"))),
			at("", box("justify-self-start", Text("Start"))), at("", box("justify-self-stretch", Text("Stretch"))),
			at("", box("justify-self-center w-10 h-4")), at("", box("justify-self-end w-10 h-4")),
			at("", box("justify-self-end w-80 h-4")), at("", box("justify-self-center w-80 h-4")),
			at("", box("justify-self-end ml-4 mr-2 h-4 w-10")), at("", box("justify-self-end mx-auto h-4 w-10")),
			at("", box("justify-self-center flex", Text("A flex box"))),
			at("", box("justify-self-center max-w-10 h-4", Text("wide text here"))),
			at("justify-items-center", box("", Text("Items"))), at("justify-items-end", box("h-4 w-10"), box("justify-self-start", Text("Start"))),
			at("justify-items-center", Text("Plain text"), box("h-4 w-10")), at("justify-items-end", Button(Class("bg-red-500"), Text("Button")), box("h-4 w-10")),
			at("justify-items-center", Button(Class("block bg-red-500"), Text("Button"))), at("text-center", Button(Class("justify-self-end bg-red-500"), Text("Button"))),
			at("", Img(Src(flat(40, 20)), Alt("A gradient"), Class("justify-self-end"))), at("", Img(Src(flat(40, 20)), Alt("A gradient"), Class("justify-self-stretch"))),
			at("justify-items-center", P(Text("A paragraph"))), at("", box("mt-4 justify-self-end w-80 h-4")),
		),
		// a Button without classes for its content
		group(
			at("", Button(Class("h-9 border px-3"), Text("Button"))), at("", Button(Class("h-9"), Text("Button"))),
			at("flex items-start", Button(Class("h-9 border px-3"), Text("Button"))), at("grid items-start", Button(Class("h-9 border px-3"), Text("Button"))),
			at("", Button(Class("w-full h-9"), Text("Button"))), at("", Button(Class("h-9 text-left w-40"), Text("Button"))),
			at("", Button(Class("h-2"), Text("Button"))), at("", Button(Class("min-h-20"), Text("Button"))),
			at("", Button(Class("block h-9"), Text("Button"))), at("", Button(Class("flex h-9"), Text("Button"))),
			at("relative", Button(Class("absolute inset-x-2 h-9 bg-red-500"), Text("Button"))), at("relative", Button(Class("absolute inset-2 bg-red-500"), Text("Button"))),
			at("relative", Button(Class("absolute block inset-2 bg-red-500"), Text("Button"))), at("relative", Button(Class("absolute flex inset-2 bg-red-500"), Text("Button"))),
			at("flex", Button(Class("bg-red-500"), Text("Button"))), at("flex flex-col", Button(Class("bg-red-500"), Text("Button"))), at("grid", Button(Class("bg-red-500"), Text("Button"))),
			at("", Button(Class("h-20 content-start bg-red-500"), Text("Button"))), at("", Button(Class("h-20 content-end p-2 bg-red-500"), Text("Button"))),
			at("", box("h-20 content-center p-2", Text("A text"))), at("", box("h-20 content-end", Text("A text"))), at("", box("h-4 content-center", Text("A text"))),
			at("", Text("On a line "), Button(Class("h-20 bg-red-500"), Text("Button")), Text(" more")), at("flex items-baseline", Text("On a line "), Button(Class("h-20 bg-red-500"), Text("Button"))),
			at("", Button(Class("h-20 w-10 bg-red-500"), Text("Three words here now"))), at("", Button(Class("h-20 bg-red-500"), Text("With "), Span(Class("inline-block bg-white p-2"), Text("a box")))),
			at("", Button(Class("h-9"), Div(Class("bg-red-500"), Text("A div")))), at("", Button(Class("h-20"), Text("Two"), Div(Class("bg-red-500"), Text("A div")))),
		),
		// auto margins on a box that overflows
		group(
			at("relative", box("absolute inset-0 m-auto h-50 w-80")), at("relative", box("absolute inset-0 m-auto h-10 w-80")),
			at("relative", box("absolute inset-0 m-auto h-50 w-10")), at("relative", box("absolute inset-0 ml-auto h-10 w-80")),
			at("relative", box("absolute inset-0 mr-auto h-10 w-80")), at("relative", box("absolute inset-0 mt-auto h-50 w-10")),
			at("relative", box("absolute inset-2 mx-auto h-50 w-80")), at("relative", box("absolute inset-x-0 mx-auto w-80 h-4")),
			at("relative", Dir("rtl"), box("absolute inset-0 m-auto h-50 w-80")), at("relative", Dir("rtl"), box("absolute inset-0 ml-auto h-10 w-80")),
			at("flex", box("m-auto h-50 w-80 shrink-0")), at("flex", box("mt-auto h-50 w-10")), at("flex", box("mb-auto h-50 w-10")),
			at("flex flex-col", box("mx-auto h-10 w-80")), at("flex flex-col", box("ml-auto h-10 w-80")), at("flex flex-col", box("mr-auto h-10 w-80")),
			at("flex flex-col", Dir("rtl"), box("mx-auto h-10 w-80")), at("flex items-center", box("my-auto h-50 w-10")),
			at("flex flex-col", Dir("rtl"), box("ml-auto h-10 w-80")), at("flex flex-col", Dir("rtl"), box("mr-auto h-10 w-80")),
			at("flex flex-wrap-reverse", box("my-auto h-50 w-10")), at("flex flex-wrap-reverse", box("mt-auto h-50 w-10")),
			at("grid", box("m-auto h-50 w-80")), at("grid", box("ml-auto mt-auto h-50 w-80")),
			at("", box("mx-auto h-4 w-80")), at("", Dir("rtl"), box("mx-auto h-4 w-80")),
		),
		// absolute text with a ratio
		group(
			at("relative", P(Class("absolute aspect-square bg-red-500"), Text("Text"))),
			at("relative", P(Class("absolute aspect-video bg-red-500"), Text("Some words in it"))),
			at("relative", P(Class("absolute aspect-square w-10 bg-red-500"), Text("Some words in it"))),
			at("relative", P(Class("absolute aspect-square h-10 bg-red-500"), Text("Some words in it"))),
			at("relative", P(Class("absolute aspect-square inset-x-4 bg-red-500"), Text("Some words in it"))),
			at("relative", P(Class("absolute aspect-square inset-y-4 bg-red-500"), Text("Some words in it"))),
			at("relative", P(Class("absolute aspect-square inset-0 bg-red-500"), Text("Some words in it"))),
			at("relative", P(Class("absolute aspect-square top-2 left-2 p-2 bg-red-500"), Text("Some words in it"))),
			at("relative", P(Class("absolute aspect-square max-w-10 bg-red-500"), Text("Some words in it"))),
			at("relative", P(Class("absolute aspect-[4/1] bg-red-500"), Text("Some words in it that go over a line or two"))),
			at("relative", P(Class("absolute aspect-[4/1] min-h-0 bg-red-500"), Text("Some words in it that go over a line or two"))),
			at("relative", box("absolute aspect-square", Div(Class("h-4 w-20")))),
			at("relative", box("absolute aspect-square", Div(Class("h-20 w-4")))),
			at("relative", box("absolute aspect-square min-h-20", Text("Text"))),
		),
		// padding over the ratio's width
		group(
			at("", box("aspect-square h-4 p-4")), at("", box("aspect-square h-4 px-4")), at("flex items-start", box("aspect-square h-4 px-4")),
			at("flex", box("aspect-square h-4 px-4")), at("grid items-start", box("aspect-square h-4 px-4")), at("grid", box("aspect-square h-4 px-4 justify-self-start")),
			at("relative", box("absolute aspect-square h-4 px-4")), at("flex flex-col items-start", box("aspect-square h-4 px-4")),
			at("", box("aspect-square w-4 py-4")), at("", box("aspect-square w-4 py-4 min-h-0")), at("flex items-start", box("aspect-square w-4 py-4")),
			at("relative", box("absolute aspect-square w-4 py-4")), at("grid items-start", box("aspect-square w-4 py-4")),
			at("", P(Class("aspect-square h-4 px-4 bg-red-500"), Text("T"))), at("", box("aspect-square h-4 px-4 flex")), at("", box("aspect-square h-4 px-4 grid")),
			at("", Div(Class("w-fit"), box("aspect-square h-4 px-4"))), at("", box("aspect-square max-h-4 px-4 w-20")),
		),
	)
	return Div(Class("flex flex-col gap-2 p-4"), ch)
}

// TestConformGaps compares cases where Tela's layout differed from Chromium's
// (the cases of the sizes are fixtures of internal/layout).
func TestConformGaps(t *testing.T) {
	if os.Getenv("TELA_CHROMIUM") != "1" {
		t.Skip("TELA_CHROMIUM=1 compares the page with Chromium")
	}
	theme := kit.Theme()
	app := tela.App{Title: "Gaps", Theme: &theme, ColorScheme: tela.Light, RootClass: "bg-background text-foreground", Root: tela.C(gapsPage)}
	webhtmltest.Compare(t, webhtmltest.Screen{Name: "gaps", App: app, Widths: []int{1440}, Height: 6200, Edge: 0.6})
}
