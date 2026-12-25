package kit_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
	"github.com/kuronosu/tela/telatest"
)

// TestMarkdownFootnotes: the notes are a region at the end, in the order of
// their first references, with a link back to each; a note nothing refers to
// is left out, and a reference without one is text.
func TestMarkdownFootnotes(t *testing.T) {
	t.Parallel()
	a := mdMount(t, kit.Markdown{Source: "One[^b], two[^a], again[^b] and[^none].\n\n[^a]: Alpha.\n[^b]: Beta\n    goes on.\n\n    Second paragraph.\n[^unused]: Nothing.\n[^a]: Not this one.\n\nAfter.\n"})
	a.ExpectAria(`
		- paragraph:
		  - text: One
		  - link "Footnote 1":
		    - /url: "#fn-1"
		    - text: "1"
		  - text: ", two"
		  - link "Footnote 2":
		    - /url: "#fn-2"
		    - text: "2"
		  - text: ", again"
		  - link "Footnote 1":
		    - /url: "#fn-1"
		    - text: "1"
		  - text: and[^none].
		- paragraph: After.
		- region "Footnotes":
		  - separator
		  - list:
		    - listitem:
		      - paragraph: Beta goes on.
		      - paragraph:
		        - text: Second paragraph.
		        - link "Back to reference 1":
		          - /url: "#fnref-1"
		          - text: ↩︎
		        - link "Back to reference 1-2":
		          - /url: "#fnref-1-2"
		          - text: ↩︎ 2
		    - listitem:
		      - paragraph:
		        - text: Alpha.
		        - link "Back to reference 2":
		          - /url: "#fnref-2"
		          - text: ↩︎
	`)
}

// A note that does not end in a paragraph has its links back after it, a
// task in a note keeps the number its place in the source gives it, and a
// note inside another one is text.
func TestMarkdownFootnoteContents(t *testing.T) {
	t.Parallel()
	var got []int
	a := mdMount(t, kit.Markdown{
		Source:       "x[^c] y[^e]\n\n[^c]:\n    ```\n    code\n    ```\n\n[^e]: - [ ] in the note\n\n    [^f]: not a note\n\n- [ ] after it\n",
		OnToggleTask: func(i int, _ bool) { got = append(got, i) },
	})
	snap := a.AriaSnapshot()
	for _, want := range []string{"- code: code", `- link "Back to reference 1":`, `[^f]: not a note`} {
		if !strings.Contains(snap, want) {
			t.Errorf("the snapshot lacks %q:\n%s", want, snap)
		}
	}
	a.Click(telatest.ByRole("checkbox", "after it"))
	a.Click(telatest.ByRole("checkbox", "in the note"))
	if !slices.Equal(got, []int{1, 0}) {
		t.Errorf("the tasks toggled are %v, want [1 0]", got)
	}
}

// mdScrolled mounts a document in a window that it does not fit in.
func mdScrolled(t *testing.T, md kit.Markdown) *telatest.App {
	t.Helper()
	return telatest.MountFunc(t, func() tela.Node {
		return h.Div(h.Class("h-full overflow-y-auto"), md)
	}, telatest.Size(400, 200), telatest.Theme(kit.Theme()))
}

var mdFiller = strings.Repeat("Some text.\n\n", 30)

// TestMarkdownFootnoteLinks: a footnote's number takes the focus and the
// view to the note, and the note's arrow back to the number.
func TestMarkdownFootnoteLinks(t *testing.T) {
	t.Parallel()
	called := 0
	a := mdScrolled(t, kit.Markdown{
		Source: mdFiller + "Here[^n].\n\n" + mdFiller + "[^n]: The note.\n",
		OnLink: func(string) { called++ },
	})
	ref, back := telatest.ByRole("link", "Footnote 1"), telatest.ByRole("link", "Back to reference 1")
	a.Click(ref)
	a.ExpectFocused(telatest.ByRole("listitem", ""))
	if y := a.Bounds(back).Y; y < 0 || y > 200 {
		t.Errorf("the note is at %v of a window 200 high", y)
	}
	// By the keyboard, too.
	a.Press("Tab")
	a.ExpectFocused(back)
	a.Press("Enter")
	a.ExpectFocused(ref)
	if y := a.Bounds(ref).Y; y < -1 || y > 10 {
		t.Errorf("the reference is at %v, want at the top", y)
	}
	if called != 0 {
		t.Errorf("OnLink was called %d times", called)
	}
}

// TestMarkdownHeadingAnchors: a link to "#anchor" goes to the heading that
// GitHub would give that anchor; OnLink has the other "#..." links.
func TestMarkdownHeadingAnchors(t *testing.T) {
	t.Parallel()
	var got []string
	src := "[a](#über-uns-v2_x--y) [b](#setup-1) [c](#Setup) [d](#nothing) [e](#%C3%BCber-uns-v2_x--y)\n\n" +
		mdFiller + "## Über uns! (v2_x) & y\n\n" + mdFiller + "## Setup\n\n" + mdFiller + "## `Set`up\n\n" + mdFiller
	a := mdScrolled(t, kit.Markdown{Source: src, OnLink: func(href string) { got = append(got, href) }})
	top := func(name string, nth int) {
		t.Helper()
		l := telatest.ByRole("heading", name).Nth(nth)
		a.ExpectFocused(l)
		if y := a.Bounds(l).Y; y < -1 || y > 1 {
			t.Errorf("heading %q is at %v, want at the top", name, y)
		}
	}
	a.Click(telatest.ByRole("link", "a"))
	top("Über uns! (v2_x) & y", 0)
	a.Click(telatest.ByRole("link", "b"))
	top("Setup", 1)
	a.Click(telatest.ByRole("link", "e"))
	top("Über uns! (v2_x) & y", 0)
	a.Click(telatest.ByRole("link", "c"))
	a.Click(telatest.ByRole("link", "d"))
	if want := []string{"#Setup", "#nothing"}; !slices.Equal(got, want) {
		t.Errorf("OnLink got %q, want %q", got, want)
	}
}

// TestUseMarkdown: the headings of a document, and going to one from an effect
// and from a handler.
func TestUseMarkdown(t *testing.T) {
	t.Parallel()
	src := "# The `guide`\n\n" + mdFiller + "> ## Setup\n\n" + mdFiller + "Setup[^n]\n---\n\n[^n]: Note.\n\n###### ![Logo](https://x.org/x.png)\n"
	var doc *kit.MarkdownDoc
	early, late := true, false
	a := telatest.MountFunc(t, func() tela.Node {
		source, set := tela.UseState(src)
		doc = kit.UseMarkdown(source)
		tela.UseMemo(func() bool { early = doc.ScrollTo("setup"); return true })
		tela.UseEffectDo(func() { late = doc.ScrollTo("#setup") }, 0)
		return h.Div(h.Class("h-full overflow-y-auto"), kit.Markdown{Doc: doc},
			kit.Button{Text: "Change", OnClick: func() { set.Set("# Other") }})
	}, telatest.Size(400, 200), telatest.Theme(kit.Theme()))
	want := []kit.MarkdownHeading{{Level: 1, Text: "The guide", Anchor: "the-guide"}, {Level: 2, Text: "Setup", Anchor: "setup"},
		{Level: 2, Text: "Setup", Anchor: "setup-1"}, {Level: 6, Text: "Logo"}}
	if got := doc.Headings(); !slices.Equal(got, want) {
		t.Errorf("the headings are %+v, want %+v", got, want)
	}
	if early || !late {
		t.Errorf("ScrollTo returned %v in the first build and %v in the effect", early, late)
	}
	top := func(name string, nth int) {
		t.Helper()
		l := telatest.ByRole("heading", name).Nth(nth)
		a.ExpectFocused(l)
		if y := a.Bounds(l).Y; y < -1 || y > 1 {
			t.Errorf("heading %q is at %v, want at the top", name, y)
		}
	}
	top("Setup", 0)
	if !doc.ScrollTo("the-guide") {
		t.Error("no heading the-guide")
	}
	a.Advance(0)
	top("The guide", 0)
	for _, none := range []string{"", "#", "nothing", "Setup"} {
		if doc.ScrollTo(none) {
			t.Errorf("ScrollTo(%q) found a heading", none)
		}
	}
	old := doc
	a.Click(telatest.ByRole("button", "Change"))
	if doc == old || len(doc.Headings()) != 1 || old.ScrollTo("the-guide") {
		t.Errorf("the document did not follow its source: %+v", doc.Headings())
	}
}

// The text of a heading leaves an image out, and not a word that is its alt too.
func TestMarkdownHeadingWithAnImage(t *testing.T) {
	t.Parallel()
	telatest.MountFunc(t, func() tela.Node {
		doc := kit.UseMarkdown("# My logo is ![*logo*](https://x.org/x.png)new")
		if got := doc.Headings()[0]; got.Text != "My logo is new" || got.Anchor != "my-logo-is-new" {
			t.Errorf("the heading is %+v", got)
		}
		return kit.Markdown{Doc: doc}
	})
}

// A document looks the same as a Source and as a Doc, whose headings have a ref.
func TestMarkdownDocLooksTheSame(t *testing.T) {
	t.Parallel()
	shot := func(root func() tela.Node) []byte {
		return telatest.MountFunc(t, root, telatest.Size(480, 900), telatest.Theme(kit.Theme())).Screenshot().Pix
	}
	if !slices.Equal(shot(func() tela.Node { return kit.Markdown{Source: mdDocument} }),
		shot(func() tela.Node { return kit.Markdown{Doc: kit.UseMarkdown(mdDocument)} })) {
		t.Error("the Doc is drawn otherwise")
	}
}
