package webhtml_test

import (
	"image"
	"image/color"
	"os"
	"testing"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/internal/webhtml/webhtmltest"
	"github.com/kuronosu/tela/kit"

	. "github.com/kuronosu/tela/h"
)

// The forms are what makes a page wider than a phone: fields in rows and
// grids, beside labels and buttons, whose own width is over 200 px.

func flat(w, h int) image.Image {
	m := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			m.Set(x, y, color.NRGBA{uint8(255 * x / w), uint8(255 * y / h), 160, 255})
		}
	}
	return m
}

func formsPage() tela.Node {
	field := func(class string) tela.Node {
		return Input(Placeholder("Name"), Class("h-9 rounded-md border px-3 text-base", class))
	}
	button := func(text string) tela.Node { return Button(Class("h-9 shrink-0 rounded-md border px-3"), Text(text)) }
	row := func(title string, kids ...tela.Child) tela.Node {
		return Div(Class("border-t py-2"), P(Class("text-xs text-muted-foreground"), Text(title)), Fragment(kids...))
	}
	area := func(class string) tela.Node { return Textarea(Class("rounded-md border p-2", class)) }
	pic := func(w, h int, class string) tela.Node { return Img(Src(flat(w, h)), Alt("A gradient"), Class(class)) }
	return Div(Class("flex flex-col gap-1 p-4"),
		row("a field and a button", Div(Class("flex gap-2"), field("w-full"), button("Subscribe"), button("Cancel"))),
		row("inside items that grow", Div(Class("flex gap-2"), Div(Class("flex-1"), field("w-full")), Div(Class("flex-1"), field("w-full")))),
		row("inside a column", Div(Class("flex gap-2"), Div(Class("flex flex-1 flex-col gap-1"), Text("First name"), field("w-full")), Div(Class("flex flex-1 flex-col gap-1"), Text("Last name"), field("w-full")))),
		row("inside a row in a row", Div(Class("flex gap-2"), Div(Class("flex flex-1 items-center gap-1 rounded-md border"), field("w-full border-0"), Text("USD")), button("Convert"), button("Swap"))),
		row("two columns", Div(Class("grid grid-cols-2 gap-2"), field("w-full"), field("w-full"), Div(field("w-full")), Div(field("w-full")))),
		row("a label and a field", Div(Class("grid grid-cols-[auto_1fr] items-center gap-2"), Text("A long label of a field"), field("w-full"), Text("Notes"), area("w-full"))),
		row("tracks as wide as their content", Div(Class("grid grid-cols-[auto_auto_auto] gap-2"), field("w-full"), field("w-full"), field("w-full"))),
		row("textareas", Div(Class("flex gap-2"), Div(Class("flex-1"), area("w-full")), Div(Class("flex-1"), area("w-full")))),
		row("textareas with lines", Div(Class("flex gap-2"), Textarea(DefaultValue("one\ntwo\n"), Class("flex-1 rounded-md border p-2 field-sizing-content")), Textarea(DefaultValue("one\ntwo"), Class("flex-1 self-start rounded-md border p-2 field-sizing-content")))),
		row("half of an item", Div(Class("flex gap-2"), Div(Class("flex-1"), field("w-1/2")), Div(Class("flex-1"), field("w-3/4 min-w-20")))),
		row("a field in text", Div(Class("flex gap-2"), P(Class("flex-1"), Text("For "), field("w-full"), Text(" people")), P(Class("flex-1"), Text("From "), field("w-full"), Text(" on")))),
		row("a picture in text", Div(Class("flex gap-2"), P(Class("flex-1"), Text("See "), pic(400, 100, "inline"), Text(" here")), P(Class("flex-1"), Text("and "), pic(400, 100, "inline"), Text(" there")))),
		row("pictures in items", Div(Class("flex gap-2"), Div(Class("flex-1"), pic(400, 100, "")), Div(Class("flex-1"), pic(400, 100, "w-full")))),
		row("pictures in columns", Div(Class("grid grid-cols-[1fr_1fr_auto] gap-2"), pic(400, 100, ""), pic(400, 100, "w-full"), button("Add"))),
		row("pictures with limits", Div(Class("flex h-24 gap-2"), pic(400, 100, "max-h-full max-w-20"), pic(100, 400, "max-h-full max-w-20"), pic(100, 400, "max-h-16 rounded-md border p-1"), pic(400, 100, "min-w-0 flex-1 object-contain"))),
		row("pictures in the middle", Div(Class("flex h-24 items-center gap-2"), pic(400, 100, "max-h-full max-w-20"), pic(100, 400, "max-h-full max-w-20"), pic(100, 400, "h-3/4 border p-2"), pic(400, 100, "max-h-10 max-w-40 border p-2"))),
		row("pictures in a column", Div(Class("flex flex-col items-start gap-2"), pic(400, 100, "max-h-10"), pic(100, 400, "max-h-20 max-w-10"), pic(400, 100, "max-w-40 border-4 p-2"))),
		row("pictures over a box", Div(Class("grid grid-cols-3 gap-2"),
			Div(Class("relative h-24 border"), pic(400, 100, "absolute max-h-full max-w-full")),
			Div(Class("relative h-24 border"), pic(100, 400, "absolute inset-0 m-auto max-h-full max-w-full")),
			Div(Class("relative h-24 border"), pic(400, 100, "absolute right-2 bottom-2 max-h-12 max-w-24 border p-1")))),
		row("kit", Div(Class("flex items-end gap-2"),
			kit.Field{Label: "Amount", Class: "flex-1", Children: kit.Input{}},
			kit.Field{Label: "Currency", Class: "flex-1", Children: kit.Input{}},
			kit.Button{Children: Text("Convert")})),
		row("kit, a note", Div(Class("flex gap-2"), Div(Class("flex-1"), kit.Textarea{Placeholder: "Notes"}), Div(Class("flex-1"), kit.Textarea{Placeholder: "Something longer"}))),
	)
}

func TestConformForms(t *testing.T) {
	if os.Getenv("TELA_CHROMIUM") != "1" {
		t.Skip("TELA_CHROMIUM=1 compares the page with Chromium")
	}
	theme := kit.Theme()
	app := tela.App{Title: "Forms", Theme: &theme, RootClass: "bg-background text-foreground", Root: tela.C(formsPage)}
	webhtmltest.Compare(t, webhtmltest.Screen{Name: "forms", App: app, Height: 2600})
}
