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

// The article is a page of content as one writes it: a header with a menu,
// headings, text with every inline element, lists, a quote, code, a figure,
// a table, a grid of cards, and a document in Markdown.

const articleText = "Most programs on a desktop are pages: a few hundred words, a picture, a link to the next one. " +
	"They deserve to load in the time it takes to notice them, to be found by a search, to be read aloud and to be printed."

const articleMarkdown = `## Written in Markdown

A paragraph with **strong**, *emphasis*, ` + "`code`" + `, ~~deleted~~ text and [a link](https://example.com/docs "Documentation").

1. One
2. Two
   - nested
   - list
3. Three

- [x] done
- [ ] to do

> A quote of
> two lines.

` + "```go" + `
func main() {
	fmt.Println("a < b && c > d")
}
` + "```" + `

| Name | Size |
| :--- | ---: |
| page | 6 kB |
| program | 4 MB |

---

The end.
`

func photo() image.Image {
	m := image.NewNRGBA(image.Rect(0, 0, 160, 90))
	for y := range 90 {
		for x := range 160 {
			m.Set(x, y, color.NRGBA{uint8(x), uint8(2 * y), uint8(200 - x), 255})
		}
	}
	return m
}

const star = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M12 2l3.09 6.26L22 9.27l-5 4.87 1.18 6.88L12 17.77l-6.18 3.25L7 14.14 2 9.27l6.91-1.01L12 2z"/></svg>`

func card(title, text string) tela.Node {
	return Div(Role("article"), Class("group rounded-xl border bg-card p-6 text-card-foreground shadow-sm transition hover:-translate-y-0.5 hover:shadow-md motion-reduce:transform-none"),
		Icon(tela.Icon{SVG: star}, Class("size-5 text-amber-500 group-hover:rotate-12")),
		H3(Class("mt-4 font-semibold"), Text(title)),
		P(Class("mt-2 text-sm text-muted-foreground line-clamp-2"), Text(text)),
	)
}

func articlePage() tela.Node {
	link := func(href, text string) tela.Node {
		return A(Href(href), Class("text-sm font-medium text-muted-foreground hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring rounded-sm"), Text(text))
	}
	item := func(kids ...tela.Child) tela.Node { return Div(append([]tela.Child{Role("listitem")}, kids...)...) }
	return Fragment(
		Div(Role("banner"), Class("sticky top-0 z-10 border-b bg-background/80 backdrop-blur"),
			Div(Class("mx-auto flex h-14 max-w-3xl items-center gap-6 px-4"),
				Span(Class("font-bold"), Text("Tela")),
				Div(Role("navigation"), AriaLabel("Main"), Class("ml-auto flex gap-4"), link("/", "Home"), link("/docs/start", "Docs"), link("https://example.com", "Blog")),
			)),
		Div(Role("main"), Class("mx-auto max-w-3xl px-4 py-10 md:py-16"),
			H1(Class("text-4xl font-extrabold tracking-tight text-balance md:text-5xl"), Text("Pages that weigh what they say")),
			P(Class("mt-4 text-xl text-muted-foreground"), Text("The same nodes, as HTML.")),
			Div(Class("mt-6 flex items-center gap-3 text-sm text-muted-foreground"),
				Div(Class("size-10 rounded-full bg-linear-to-br from-sky-400 to-indigo-600")),
				Div(P(Class("font-medium text-foreground"), Text("Ada Lovelace")), P(Text("10 December, 6 minutes")))),
			P(Class("mt-10 mb-6 leading-7"), Text(articleText)),
			P(Class("mt-6 leading-7"), Text("Text with "), Strong(Text("strong")), Text(", "), Em(Text("emphasis")), Text(", "),
				Code(Class("rounded bg-muted px-1 py-0.5 text-sm"), Text("go build")), Text(", and "),
				A(Href("#lists"), Class("font-medium text-primary underline underline-offset-4"), Text("a link to a part")), Text(" of the page.")),
			H2(ID("lists"), Class("mt-12 border-b pb-2 text-3xl font-semibold tracking-tight"), Text("Lists")),
			Div(Role("list"), Class("my-6 ml-6 space-y-2"),
				item(Text("First, the text.")), item(Text("Second, "), Em(Text("the way it looks")), Text(".")), item(Class("text-muted-foreground"), Text("Third, nothing else."))),
			H2(Class("mt-12 text-3xl font-semibold"), Text("Quotes")),
			Div(Role("blockquote"), Class("mt-6 border-l-2 pl-6 italic"), Text("“After all,” he said, “everyone enjoys a good joke, so it's only fair that they should pay for the privilege.”")),
			Div(Class("mt-6 overflow-x-auto rounded-lg bg-zinc-950 p-4 font-mono text-sm whitespace-pre text-zinc-50 dark:bg-zinc-900"), Text("$ tela build -web .\n  index.html   6 kB\n")),
			P(Class("mt-6 w-40 rounded-md border p-2 text-sm"), Text("See https://example.com/a/page?of=2026-12-23 and/or "),
				A(Href("https://example.com"), Class("underline decoration-2 underline-offset-8"), Text("https://example.com/")), Text(" ( a note )!")),
			Div(Class("mt-8"),
				Img(Src(photo()), Alt("A gradient"), Class("aspect-video w-full rounded-xl border object-cover")),
				P(Class("mt-2 text-center text-sm text-muted-foreground"), Text("A picture, with its caption."))),
			H2(Class("mt-12 text-3xl font-semibold"), Text("Cards")),
			Div(Class("mt-6 grid gap-4 sm:grid-cols-2 lg:grid-cols-3"),
				card("Small", "A page of text is a few kilobytes, with everything that it shows on the first screen of the window and of the phone."),
				card("Found", "A search engine reads it."), card("Read", "A screen reader too.")),
			Div(Class("mt-8 flex flex-wrap gap-2 divide-x"), Fragment(Span(Class("px-2"), Text("one")), Span(Class("px-2"), Text("two")), Span(Class("px-2"), Text("three")))),
			Div(Class("mt-12"), kit.Markdown{Source: articleMarkdown}),
			Div(Dir("rtl"), Lang("ar"), Class("mt-10 rounded-md border-s-4 border-sky-500 bg-muted ps-4 pe-2 py-2"), Text("مرحبا بالعالم, right to left")),
			Div(Scheme(tela.Dark), Class("mt-10 rounded-lg bg-background p-6 text-foreground"), P(Text("Always dark")), P(Class("dark:text-sky-400 text-red-500"), Text("in both schemes"))),
		),
		Div(Role("contentinfo"), Class("border-t py-6 text-center text-sm text-muted-foreground"), Text("Made with Go.")),
	)
}

func articleApp() tela.App {
	theme := kit.Theme()
	return tela.App{Title: "Article", Theme: &theme, RootClass: "bg-background text-foreground", Root: tela.C(articlePage)}
}

func TestConformArticle(t *testing.T) {
	if os.Getenv("TELA_CHROMIUM") != "1" {
		t.Skip("TELA_CHROMIUM=1 compares the page with Chromium")
	}
	webhtmltest.Compare(t, webhtmltest.Screen{Name: "article", App: articleApp(), Height: 3600})
}
