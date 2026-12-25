// Portions of this file follow goldmark's HTML renderer (renderer/html), which
// decodes the escapes and entities of a text the same way, Copyright (c) 2019
// Yusuke Inuzuka, licensed under the MIT License, and Tailwind CSS
// Typography's "prose" defaults, Copyright (c) Tailwind Labs, Inc., licensed
// under the MIT License.
// See THIRD_PARTY.md.

package kit

import (
	"bufio"
	"bytes"
	"cmp"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/yuin/goldmark/ast"
	east "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/aria"
	"github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/i18n"
	"github.com/kuronosu/tela/internal/core"
	"github.com/kuronosu/tela/internal/gfm"
)

// MarkdownStyle is the recipe of [Markdown]: the look of a document, as
// Tailwind Typography's prose scaled to an app, in the theme's tokens, so
// that it follows the color scheme and the kit's style.
type MarkdownStyle struct {
	// Root is the box of the whole document: the base text size, line
	// height and color that every block inherits.
	Root string
	// Paragraph is a paragraph and a block of text in a list item. Its
	// bottom margin is what makes copied text have a blank line between
	// paragraphs (at least half the font size), and
	// whitespace-pre-line is what makes a hard line break a break.
	Paragraph string
	// H1 to H6 are the headings, with the margins that set them off.
	H1, H2, H3, H4, H5, H6 string
	// Blockquote is a quotation; its blocks are inside it.
	Blockquote string
	// List is an ordered or unordered list (a column of items).
	List string
	// Item is one item: the marker and the body in a row.
	Item string
	// ItemBody holds the blocks of an item.
	ItemBody string
	// Tight and Loose are added to the blocks of an item of a tight list
	// (no blank line between its items) and of a loose one, to set the
	// space between them (the block's own bottom margin comes first).
	Tight, Loose string
	// Marker is the marker of an item: the bullet's box and the number.
	Marker string
	// BulletDisc, BulletCircle and BulletSquare are the shapes of the
	// bullets of a list, by depth: the first level, the second, and the
	// others.
	BulletDisc, BulletCircle, BulletSquare string
	// Number is the number of an ordered item, after Marker.
	Number string
	// Task is the checkbox of a task-list item. A task whose list has no
	// OnToggleTask is read-only: TaskReadOnly is added to it.
	Task, TaskReadOnly string
	// Code is a code span; CodeBlock the box of a code block (it
	// scrolls sideways) and CodeBlockCode its text, in monospace with the
	// whitespace kept.
	Code, CodeBlock, CodeBlockCode string
	// Link is a link; Strikethrough is struck text.
	Link, Strikethrough string
	// Rule is a thematic break.
	Rule string
	// Image is an image of the app's assets; ImageAlt is the alt text that
	// takes the place of any other image.
	Image, ImageAlt string
	// Table is the box of a table (it scrolls sideways) and Grid the table
	// itself, whose column tracks the component adds; Head is a header
	// cell, Cell a body cell and LastRow is added to the cells of the last
	// row.
	Table, Grid, Head, Cell, LastRow string
	// HTML is a raw HTML block, shown as the text it is.
	HTML string
	// FootnoteRef is the number in the text that links to a footnote, after
	// Link. Footnotes is the box of the notes at the end.
	FootnoteRef, Footnotes string
}

func init() {
	defaultStyle.Markdown = MarkdownStyle{
		Root:      "min-w-0 text-sm leading-6 break-words text-foreground",
		Paragraph: "mb-4 whitespace-pre-line last:mb-0",
		H1:        "mt-6 mb-4 text-2xl leading-tight font-semibold tracking-tight first:mt-0 last:mb-0",
		H2:        "mt-6 mb-3 border-b border-border pb-2 text-xl leading-tight font-semibold tracking-tight first:mt-0 last:mb-0",
		H3:        "mt-5 mb-2 text-lg leading-snug font-semibold tracking-tight first:mt-0 last:mb-0",
		H4:        "mt-4 mb-2 text-base font-semibold first:mt-0 last:mb-0",
		H5:        "mt-4 mb-1.5 text-sm font-semibold first:mt-0 last:mb-0",
		H6:        "mt-4 mb-1.5 text-sm font-semibold text-muted-foreground first:mt-0 last:mb-0",

		Blockquote: "mb-4 border-s-[3px] border-border ps-4 text-muted-foreground italic last:mb-0",
		List:       "mb-4 flex flex-col gap-1.5 last:mb-0",
		Item:       "flex items-start gap-2",
		ItemBody:   "flex min-w-0 flex-1 flex-col",
		Tight:      "mb-1.5 last:mb-0",
		Loose:      "mb-3 last:mb-0",
		Marker:     "shrink-0 text-muted-foreground select-none",
		// A bullet is 6 px, centered on the first line (24 px).
		BulletDisc:   "mt-[9px] size-1.5 rounded-full bg-muted-foreground",
		BulletCircle: "mt-[9px] size-1.5 rounded-full border border-muted-foreground",
		BulletSquare: "mt-[9px] size-1.5 bg-muted-foreground",
		Number:       "text-end tabular-nums",
		Task:         "mt-1",
		TaskReadOnly: "disabled:cursor-default disabled:opacity-100",

		Code:          "rounded bg-muted px-[0.3em] py-[0.15em] font-mono text-[0.875em] font-medium",
		CodeBlock:     "mb-4 w-full overflow-x-auto rounded-lg border border-border bg-muted/50 last:mb-0",
		CodeBlockCode: "block w-max min-w-full p-4 font-mono text-[0.8125rem] leading-relaxed whitespace-pre",

		Link:          "rounded-sm font-medium text-primary underline underline-offset-4 outline-none hover:text-primary/80 focus-visible:ring-[3px] focus-visible:ring-ring/50",
		Strikethrough: "line-through",
		Rule:          "mt-2 mb-6 h-px w-full shrink-0 bg-border",
		Image:         "inline-block max-w-full rounded-md align-middle",
		ImageAlt:      "text-muted-foreground italic",

		Table:   "mb-4 w-full overflow-x-auto rounded-lg border border-border last:mb-0",
		Grid:    "grid w-full",
		Head:    "border-b border-border bg-muted/50 px-3 py-2 font-medium",
		Cell:    "border-b border-border px-3 py-2",
		LastRow: "border-b-0",
		HTML:    "mb-4 font-mono text-[0.8125rem] whitespace-pre-wrap last:mb-0",

		FootnoteRef: "inline-block align-text-top text-[0.75em] leading-none no-underline hover:underline",
		Footnotes:   "text-xs leading-5 text-muted-foreground",
	}
}

// Markdown renders CommonMark with GitHub's extensions (tables, task lists,
// strikethrough, autolinks and footnotes) as Tela elements, in the look of Tailwind
// Typography's prose at the size of an app, in the theme's tokens. The
// text is selectable as any static text is, and a selection that crosses
// blocks copies a blank line between paragraphs and one line break between
// list items and table cells.
//
//	kit.Markdown{Source: "# Notes\n\nSome **bold** text and a [link](https://tela.dev).\n\n- [x] Done\n- [ ] To do\n"}
//
// The source is parsed once each time Source changes; a rebuild with the
// same Source builds the elements again (it is proportional to the size of
// the document) but parses nothing.
//
// What a document draws:
//
//   - headings as H1 to H6, with their level for assistive technologies;
//     paragraphs; emphasis, strong text and strikethrough; code spans and
//     fenced or indented code blocks in monospace with the whitespace kept
//     (no syntax highlighting; a block scrolls sideways instead of
//     wrapping); blockquotes; thematic breaks; hard and soft line breaks;
//   - ordered lists, which start at their first number, unordered lists,
//     nested up to 25 deep; a task-list item is a checkbox, read-only
//     unless OnToggleTask is set;
//   - tables, with the alignment of their columns;
//   - footnotes: "[^1]" is a small raised number that links to the note that
//     "[^1]: text" defines, and the notes are a region named "Footnotes" at
//     the end of the document, numbered in the order of their first
//     references, each with a link back to every reference. A note nothing
//     refers to is left out, and a reference without a note is its text. The
//     names of the region and of the links are the built-in labels
//     "tela.markdown.footnotes", "tela.markdown.footnote" and
//     "tela.markdown.footnoteBack" of [tela.Labels];
//   - links within the document: each heading has the anchor GitHub gives it
//     (its text in lower case, without punctuation, with "-" for each space,
//     and "-1", "-2"... for the ones that repeat), and a link to "#anchor"
//     moves the focus to the heading and scrolls it to the top of what
//     scrolls the document. OnLink is not called for it; a "#..." that names
//     no heading of the document is a link like any other;
//   - links (an A with Href) and autolinks, activated by a press or by
//     Enter: OnLink is called with the destination, or without it the
//     destination is opened with [tela.OpenURL] (but see the links within the
//     document, above);
//   - images, only from the files of [tela.Assets]: a destination such as
//     "img/logo.png" is loaded from there, and Tela fetches nothing over
//     the network, so any other destination (a URL with a scheme, a
//     "data:" URL) shows the image's alt text instead;
//   - raw HTML, a block or inline, as the text it is. Entities and
//     backslash escapes are decoded.
//
// A document that comes from outside the app is safe to show: nothing in it
// runs, loads or opens until the user follows a link, and the app decides
// how with OnLink. What it costs is in proportion to its length, which is the
// app's to limit: lists and quotes that are too deep in each other, a table of
// more than 1000 columns and references that make the document much longer are
// shown as the text they are, and emphasis within a hundred others as its text.
type Markdown struct {
	// Source is the document, in Markdown.
	Source string
	// Doc is the document that [UseMarkdown] returned, in place of Source, for
	// an app that lists its headings or goes to one.
	Doc *MarkdownDoc
	// OnLink is called with the destination of a link when it is pressed
	// (the URL as an HTML renderer would write it: percent-encoded). Nil
	// opens it with [tela.OpenURL]; a destination that has no scheme (a
	// relative link, a "#..." that names no heading) then does nothing. Use it
	// to route the links your app understands (a [router]'s paths) and to ask
	// before leaving for a web page.
	OnLink func(href string)
	// OnToggleTask is called when the user checks or unchecks a task-list
	// item: index counts the tasks of the document from 0, in document
	// order, and checked is the state the user asks for. The document does
	// not change by itself: edit Source and the box follows it. Nil makes
	// the tasks read-only.
	OnToggleTask func(index int, checked bool)
	// Class is added after the recipe's Root classes.
	Class string
	// Props are more props for the root element.
	Props tela.Child
}

// MarkdownDoc is a document that [UseMarkdown] parsed, for the Doc of one
// [Markdown].
type MarkdownDoc struct {
	src      []byte   // what the nodes point into
	root     ast.Node // only read once built
	headings []MarkdownHeading
	// tasks numbers the task-list items in the order of the source: that of
	// the tree is another, since the footnotes are moved to its end.
	tasks map[ast.Node]int
	// anchors are the headings that a link of the document goes to, or all in
	// that of UseMarkdown, with their anchors.
	anchors map[ast.Node]string
	// refs are the elements that links within the document go to, by
	// mdHeadingKey, mdNoteKey and mdRefKey.
	refs map[string]tela.ElementRef
}

// MarkdownHeading is a heading of a [MarkdownDoc].
type MarkdownHeading struct {
	Level int // 1 to 6
	Text  string
	// Anchor is what a link of the document to the heading has after its "#"
	// (see [Markdown]).
	Anchor string
}

// UseMarkdown parses a document, again only when source changes, for an app that
// does more than show it, such as a table of contents:
//
//	doc := kit.UseMarkdown(guide)
//	return Div(Class("flex"),
//		Div(Role("navigation"), AriaLabel("Contents"), MapKeyed(doc.Headings(),
//			func(h kit.MarkdownHeading) string { return h.Anchor },
//			func(h kit.MarkdownHeading) tela.Node {
//				return kit.Button{Variant: kit.Link, OnClick: func() { doc.ScrollTo(h.Anchor) }, Text: h.Text}
//			})),
//		kit.Markdown{Doc: doc},
//	)
func UseMarkdown(source string) *MarkdownDoc {
	return tela.UseMemo(func() *MarkdownDoc { return parseMarkdown(source, true) }, source)
}

// Headings returns the headings in the order of the document.
func (d *MarkdownDoc) Headings() []MarkdownHeading { return slices.Clone(d.headings) }

// ScrollTo scrolls the heading with this anchor to the top and gives it the
// focus, as a link of the document does; the anchor may have its "#". It returns
// false when there is no such heading, or no [Markdown] shows the document yet.
//
// An effect may call it, such as for a link that opens the app at a heading:
//
//	tela.UseEffectDo(func() { doc.ScrollTo(loc.Hash) }, loc.Hash)
func (d *MarkdownDoc) ScrollTo(anchor string) bool {
	a, ok := mdFragment("#" + strings.TrimPrefix(anchor, "#"))
	return ok && d.goTo(mdHeadingKey(a))
}

// parseMarkdown parses a document. all is whether every heading is a target, and
// not only those of the links in it.
func parseMarkdown(source string, all bool) *MarkdownDoc {
	src := []byte(source)
	d := &MarkdownDoc{src: src, root: gfm.Parser().Parse(text.NewReader(src))}
	d.index(all)
	return d
}

// index numbers the tasks and finds what the links of the document go to.
func (d *MarkdownDoc) index(all bool) {
	type task struct {
		item ast.Node
		at   int
	}
	var tasks []task
	var headings []*ast.Heading
	var targets map[string]bool // the fragments of the links
	add := func(key string) {
		if d.refs == nil {
			d.refs = map[string]tela.ElementRef{}
		}
		d.refs[key] = core.NewElementRef()
	}
	gfm.Each(d.root, func(n ast.Node) {
		switch n := n.(type) {
		case *ast.ListItem:
			if is, _ := mdTask(n); is {
				tasks = append(tasks, task{n, n.FirstChild().Lines().At(0).Start})
			}
		case *ast.Heading:
			headings = append(headings, n)
		case *ast.Link:
			if f, ok := mdFragment(mdURL(n.Destination)); ok {
				if targets == nil {
					targets = map[string]bool{}
				}
				targets[f] = true
			}
		case *east.FootnoteLink:
			add(mdRefKey(n.Index, n.RefIndex))
		case *east.Footnote:
			add(mdNoteKey(n.Index))
		}
	})
	slices.SortFunc(tasks, func(a, b task) int { return cmp.Compare(a.at, b.at) })
	for i, t := range tasks {
		if d.tasks == nil {
			d.tasks = map[ast.Node]int{}
		}
		d.tasks[t.item] = i
	}
	if targets == nil && !all {
		return
	}
	r := &mdRender{src: d.src}
	r.out = bufio.NewWriter(&r.buf)
	seen := map[string]int{} // how many times each slug was repeated
	for _, h := range headings {
		name := r.headingText(h)
		first := mdSlug(name)
		slug := first
		for _, used := seen[slug]; used; _, used = seen[slug] {
			seen[first]++
			slug = first + "-" + strconv.Itoa(seen[first])
		}
		seen[slug] = 0
		if all {
			d.headings = append(d.headings, MarkdownHeading{h.Level, cmp.Or(name, strings.TrimSpace(r.plain(h))), slug})
		}
		if all && slug != "" || targets[slug] {
			if d.anchors == nil {
				d.anchors = map[ast.Node]string{}
			}
			d.anchors[h] = slug
			add(mdHeadingKey(slug))
		}
	}
}

// goTo moves the focus to the element of key and scrolls it to the top, and
// reports whether there is one.
func (d *MarkdownDoc) goTo(key string) bool {
	ref := d.refs[key]
	ref.Focus()
	return core.ScrollIntoViewStart(ref)
}

func mdHeadingKey(slug string) string { return "h:" + slug }

func mdNoteKey(index int) string { return "fn:" + strconv.Itoa(index) }

func mdRefKey(index, ref int) string {
	return "ref:" + strconv.Itoa(index) + ":" + strconv.Itoa(ref)
}

// mdFragment returns what the destination "#..." names.
func mdFragment(href string) (string, bool) {
	f, ok := strings.CutPrefix(href, "#")
	if !ok || f == "" {
		return "", false
	}
	if u, err := url.PathUnescape(f); err == nil {
		f = u
	}
	return f, true
}

// mdSlug is the anchor GitHub gives a heading with this text, as
// github-slugger makes it: in lower case, without what is not a letter, a
// mark, a digit, a connector, "-" or a space, and "-" for each space.
func mdSlug(s string) string {
	return strings.Map(func(c rune) rune {
		switch {
		case c == ' ':
			return '-'
		case c == '-', unicode.IsLetter(c), unicode.IsMark(c), unicode.In(c, unicode.Nd, unicode.Nl, unicode.Pc, unicode.Other_Alphabetic):
			return c
		}
		return -1
	}, strings.ToLower(s))
}

// Build returns the document's element.
func (m Markdown) Build() tela.Node {
	s := &UseStyle().Markdown
	f := i18n.UseFormatter() // the labels follow the locale (ADR-251)
	doc := tela.UseMemo(func() *MarkdownDoc {
		if m.Doc != nil {
			return nil
		}
		return parseMarkdown(m.Source, false)
	}, m.Source, m.Doc != nil)
	if m.Doc != nil {
		if m.Source != "" {
			panic("kit: Markdown has a Doc and a Source: give it one of them")
		}
		doc = m.Doc
	}
	r := &mdRender{src: doc.src, s: s, m: &m, doc: doc, f: f}
	r.out = bufio.NewWriter(&r.buf)
	var kids []tela.Child
	if doc.root != nil {
		kids = r.blocks(doc.root, mdCtx{})
	}
	return h.Div(cls(s.Root, m.Class), m.Props, h.Fragment(kids...))
}

// mdCtx is what a block needs to know about where it is: the classes that
// set its spacing when it is in a list item, and how deep the lists are.
type mdCtx struct {
	// space is added to the classes of a block after its own margin.
	space string
	depth int
}

// mdRender builds the elements of one document.
type mdRender struct {
	src []byte
	s   *MarkdownStyle
	m   *Markdown
	doc *MarkdownDoc
	// f says the built-in labels.
	f i18n.Formatter
	// deep is how many inlines there are around the one that is rendered.
	deep int
	// buf and out decode the escapes and entities of text.
	buf bytes.Buffer
	out *bufio.Writer
}

// blocks renders the block children of n.
func (r *mdRender) blocks(n ast.Node, ctx mdCtx) []tela.Child {
	var kids []tela.Child
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		if b := r.block(c, ctx); b != nil {
			kids = append(kids, b)
		}
	}
	return kids
}

func (r *mdRender) block(n ast.Node, ctx mdCtx) tela.Child {
	s := r.s
	switch n := n.(type) {
	case *ast.Heading:
		props := []tela.Child{cls(s.heading(n.Level), ctx.space)}
		if slug := r.doc.anchors[n]; slug != "" {
			props = []tela.Child{cls(s.heading(n.Level), ctx.space, mdTargetClass),
				h.Ref(r.doc.refs[mdHeadingKey(slug)]), h.TabIndex(-1)}
		}
		return mdHeading(n.Level)(append(props, h.Fragment(r.inlines(n)...))...)
	case *ast.Paragraph, *ast.TextBlock:
		kids := r.inlines(n)
		if len(kids) == 0 {
			return nil // an image that is not shown, an empty item
		}
		return h.P(cls(s.Paragraph, ctx.space), h.Fragment(kids...))
	case *ast.Blockquote:
		return h.Div(h.Role("blockquote"), cls(s.Blockquote, ctx.space), h.Fragment(r.blocks(n, mdCtx{depth: ctx.depth})...))
	case *ast.FencedCodeBlock:
		return r.codeBlock(n, ctx)
	case *ast.CodeBlock:
		return r.codeBlock(n, ctx)
	case *ast.ThematicBreak:
		return h.Div(h.Role("separator"), cls(s.Rule))
	case *ast.List:
		return r.list(n, ctx)
	case *ast.HTMLBlock:
		var sb strings.Builder
		lines := n.Lines()
		for i := range lines.Len() {
			seg := lines.At(i)
			sb.Write(seg.Value(r.src))
		}
		if n.HasClosure() {
			sb.Write(n.ClosureLine.Value(r.src))
		}
		return h.P(h.Dir("ltr"), cls(s.HTML, ctx.space), h.Text(strings.TrimRight(sb.String(), "\r\n")))
	case *east.Table:
		return r.table(n, ctx)
	case *east.FootnoteList:
		return r.footnotes(n)
	}
	if n.Type() == ast.TypeBlock && n.HasChildren() {
		// A block this renderer does not know (an extension's): its blocks.
		return h.Fragment(r.blocks(n, ctx)...)
	}
	return nil
}

func (s *MarkdownStyle) heading(level int) string {
	switch level {
	case 1:
		return s.H1
	case 2:
		return s.H2
	case 3:
		return s.H3
	case 4:
		return s.H4
	case 5:
		return s.H5
	}
	return s.H6
}

func mdHeading(level int) func(...tela.Child) tela.Node {
	switch level {
	case 1:
		return h.H1
	case 2:
		return h.H2
	case 3:
		return h.H3
	case 4:
		return h.H4
	case 5:
		return h.H5
	}
	return h.H6
}

// codeBlock renders a fenced or an indented code block: the lines as they
// are, in a box that scrolls sideways. Code is left to right whatever the
// direction of the document.
func (r *mdRender) codeBlock(n ast.Node, ctx mdCtx) tela.Child {
	var sb strings.Builder
	lines := n.Lines()
	for i := range lines.Len() {
		seg := lines.At(i)
		sb.Write(seg.Value(r.src))
	}
	code := strings.TrimSuffix(strings.ReplaceAll(sb.String(), "\r\n", "\n"), "\n")
	return h.Div(h.Dir("ltr"), cls(r.s.CodeBlock, ctx.space),
		h.Code(cls(r.s.CodeBlockCode), h.Text(code)))
}

// list renders an ordered or an unordered list. A task item replaces its
// marker with a checkbox.
func (r *mdRender) list(l *ast.List, ctx mdCtx) tela.Child {
	s := r.s
	space := s.Loose
	if l.IsTight {
		space = s.Tight
	}
	inner := mdCtx{space: space, depth: ctx.depth + 1}
	number := l.Start
	// The numbers are as wide as the widest one: right-aligned, so the
	// bodies line up.
	widest := 0
	if l.IsOrdered() {
		widest = number
		for c := l.FirstChild(); c != nil; c = c.NextSibling() {
			widest++
		}
	}
	var items []tela.Child
	for c := l.FirstChild(); c != nil; c = c.NextSibling() {
		var marker tela.Child
		task, checked := mdTask(c)
		switch {
		case task:
			marker = r.taskCheckbox(c, checked)
		case l.IsOrdered():
			marker = h.Span(cls(s.Marker, s.Number, mdNumberWidth(widest)), h.AriaHidden(true),
				h.Text(strconv.Itoa(number)+"."))
		default:
			shape := s.BulletDisc
			switch ctx.depth {
			case 0:
			case 1:
				shape = s.BulletCircle
			default:
				shape = s.BulletSquare
			}
			marker = h.Span(cls(s.Marker, shape), h.AriaHidden(true))
		}
		number++
		items = append(items, h.Div(h.Role("listitem"), cls(s.Item),
			marker,
			h.Div(cls(s.ItemBody), h.Fragment(r.blocks(c, inner)...))))
	}
	return h.Div(h.Role("list"), cls(s.List, ctx.space), h.Fragment(items...))
}

// mdTask reports whether a list item is a task and whether it is checked: its
// first text starts with a task checkbox.
func mdTask(item ast.Node) (task, checked bool) {
	first := item.FirstChild()
	if first == nil {
		return false, false
	}
	if tb, ok := first.FirstChild().(*east.TaskCheckBox); ok {
		return true, tb.IsChecked
	}
	return false, false
}

// taskCheckbox draws the checkbox of the next task: read-only without
// OnToggleTask, else a controlled checkbox that asks for the change.
func (r *mdRender) taskCheckbox(item ast.Node, checked bool) tela.Child {
	i := r.doc.tasks[item]
	label := strings.TrimSpace(r.plain(item.FirstChild()))
	if on := r.m.OnToggleTask; on != nil {
		return Checkbox{Checked: &checked, OnCheckedChange: func(v bool) { on(i, v) }, AriaLabel: label, Class: r.s.Task}
	}
	return Checkbox{Checked: &checked, Disabled: true, AriaLabel: label, Class: joinClass(r.s.Task, r.s.TaskReadOnly)}
}

// mdTargetClass is the look of what a link within the document goes to: a
// ring when the keyboard has the focus on it, and nothing else, since the line
// under a heading would show the round corners.
const mdTargetClass = "outline-none focus-visible:rounded-sm focus-visible:ring-[3px] focus-visible:ring-ring/50"

// footnotes renders the notes at the end of the document, numbered.
func (r *mdRender) footnotes(list *east.FootnoteList) tela.Child {
	s := r.s
	var items []tela.Child
	for c := list.FirstChild(); c != nil; c = c.NextSibling() {
		note, ok := c.(*east.Footnote)
		if !ok {
			continue
		}
		body := r.blocks(note, mdCtx{space: s.Tight, depth: 1})
		// The links back are in the last paragraph, or alone after a block
		// that is not one.
		var back []tela.Child
		for b := note.FirstChild(); b != nil; b = b.NextSibling() {
			if l, ok := b.(*east.FootnoteBacklink); ok {
				back = append(back, h.Text("\u00a0"), r.footnoteBack(l))
			}
		}
		if len(back) > 0 {
			body = append(body, h.P(cls(s.Paragraph, s.Tight), h.Fragment(back...)))
		}
		items = append(items, h.Div(h.Role("listitem"), h.Ref(r.doc.refs[mdNoteKey(note.Index)]), h.TabIndex(-1), cls(s.Item, mdTargetClass),
			h.Span(cls(s.Marker, s.Number, mdNumberWidth(list.Count)), h.AriaHidden(true), h.Text(strconv.Itoa(note.Index)+".")),
			h.Div(cls(s.ItemBody), h.Fragment(body...))))
	}
	return h.Div(h.Role("region"), h.AriaLabel(r.f.Label("tela.markdown.footnotes")), cls(s.Footnotes),
		h.Div(h.Role("separator"), cls(s.Rule)),
		h.Div(h.Role("list"), cls(s.List), h.Fragment(items...)))
}

// footnoteLink is the number in the text that goes to the note.
func (r *mdRender) footnoteLink(l *east.FootnoteLink) tela.Child {
	doc, note := r.doc, mdNoteKey(l.Index)
	num := strconv.Itoa(l.Index)
	return mdLink{Href: "#fn-" + num, Ref: doc.refs[mdRefKey(l.Index, l.RefIndex)],
		Label: r.f.Label("tela.markdown.footnote", "n", l.Index),
		Go:    func() { doc.goTo(note) },
		Class: joinClass(r.s.Link, r.s.FootnoteRef), Kids: []tela.Child{h.Text(num)}}
}

// footnoteBack is the arrow in a note that goes back to one reference.
func (r *mdRender) footnoteBack(l *east.FootnoteBacklink) tela.Child {
	doc, ref := r.doc, mdRefKey(l.Index, l.RefIndex)
	href, n, kids := "#fnref-"+strconv.Itoa(l.Index), strconv.Itoa(l.Index), []tela.Child{h.Text("↩\ufe0e")}
	if l.RefIndex > 0 {
		i := strconv.Itoa(l.RefIndex + 1)
		href, n = href+"-"+i, n+"-"+i
		kids = append(kids, h.Span(h.Class("inline-block align-top text-[0.75em] leading-none"), h.Text(i)))
	}
	return mdLink{Href: href, Label: r.f.Label("tela.markdown.footnoteBack", "n", n),
		Go: func() { doc.goTo(ref) }, Class: joinClass(r.s.Link, "no-underline hover:underline"), Kids: kids}
}

// table renders a GFM table as a grid with one auto track per column; its
// rows are display: contents boxes, as in [Table].
func (r *mdRender) table(t *east.Table, ctx mdCtx) tela.Child {
	s := r.s
	cols := len(t.Alignments)
	if cols == 0 {
		return nil
	}
	tracks := strings.TrimSuffix(strings.Repeat("auto_", cols), "_")
	var rows []ast.Node
	for c := t.FirstChild(); c != nil; c = c.NextSibling() {
		rows = append(rows, c)
	}
	var out []tela.Child
	for i, row := range rows {
		_, head := row.(*east.TableHeader)
		last := i == len(rows)-1
		var cells []tela.Child
		n := 0
		for c := row.FirstChild(); c != nil && n < cols; c = c.NextSibling() {
			cells = append(cells, r.tableCell(c, t.Alignments[n], head, last))
			n++
		}
		if n < cols { // one empty cell for those that package gfm does not add
			class := s.Cell
			if last {
				class = joinClass(class, s.LastRow)
			}
			cells = append(cells, h.Div(h.Role("cell"), core.AriaColSpan(cols-n), cls(class, "col-span-"+strconv.Itoa(cols-n))))
		}
		out = append(out, h.Div(h.Role("row"), h.Class("contents"), h.Fragment(cells...)))
	}
	grid := h.Div(h.Role("table"), cls(s.Grid, "grid-cols-["+tracks+"]"), h.Fragment(out...))
	return h.Div(cls(s.Table, ctx.space), grid)
}

func (r *mdRender) tableCell(c ast.Node, align east.Alignment, head, last bool) tela.Child {
	s := r.s
	role, class := "cell", s.Cell
	if head {
		role, class = "columnheader", s.Head
	}
	if last && !head {
		class = joinClass(class, s.LastRow)
	}
	var kids []tela.Child
	if c != nil {
		kids = r.inlines(c)
	}
	return h.Div(h.Role(role), cls(class, mdAlign(align)), h.Fragment(kids...))
}

func mdAlign(a east.Alignment) string {
	switch a {
	case east.AlignRight:
		return "text-right"
	case east.AlignCenter:
		return "text-center"
	}
	return "text-left"
}

// inlines renders the inline children of n.
func (r *mdRender) inlines(n ast.Node) []tela.Child {
	var kids []tela.Child
	var run strings.Builder
	flush := func() {
		if run.Len() > 0 {
			kids = append(kids, h.Text(run.String()))
			run.Reset()
		}
	}
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		switch c := c.(type) {
		case *ast.Text:
			v := c.Segment.Value(r.src)
			if c.IsRaw() {
				run.Write(v)
			} else {
				run.WriteString(r.decode(v))
			}
			switch {
			case c.HardLineBreak():
				run.WriteByte('\n')
			case c.SoftLineBreak():
				run.WriteByte(' ')
			}
		case *ast.String:
			run.Write(c.Value)
		case *ast.RawHTML:
			segs := c.Segments
			for i := range segs.Len() {
				seg := segs.At(i)
				run.Write(seg.Value(r.src))
			}
		case *east.TaskCheckBox:
			// The marker of the item has it.
		case *east.FootnoteBacklink:
			// A space that does not break keeps the arrow with the text.
			run.WriteString("\u00a0")
			flush()
			kids = append(kids, r.footnoteBack(c))
		default:
			flush()
			if k := r.inline(c); k != nil {
				kids = append(kids, k)
			}
		}
	}
	flush()
	return kids
}

// mdMaxDeep is how many emphases there are in each other. Inside them, there is
// only the text: a document can have as many as it wants, and every pass over
// the tree of elements is a recursive function.
const mdMaxDeep = 100

func (r *mdRender) inline(n ast.Node) tela.Child {
	if r.deep == mdMaxDeep && n.HasChildren() {
		return h.Text(r.plain(n))
	}
	r.deep++
	defer func() { r.deep-- }()
	s := r.s
	switch n := n.(type) {
	case *ast.CodeSpan:
		var sb strings.Builder
		for c := n.FirstChild(); c != nil; c = c.NextSibling() {
			t, ok := c.(*ast.Text)
			if !ok {
				continue
			}
			v := t.Segment.Value(r.src)
			if bytes.HasSuffix(v, []byte("\n")) {
				sb.Write(v[:len(v)-1])
				sb.WriteByte(' ')
			} else {
				sb.Write(v)
			}
		}
		return h.Code(cls(s.Code), h.Text(sb.String()))
	case *ast.Emphasis:
		if n.Level >= 2 {
			return h.Strong(h.Fragment(r.inlines(n)...))
		}
		return h.Em(h.Fragment(r.inlines(n)...))
	case *east.Strikethrough:
		return h.Span(h.Role("deletion"), cls(s.Strikethrough), h.Fragment(r.inlines(n)...))
	case *ast.Link:
		l := mdLink{Href: mdURL(n.Destination), Title: r.decode(n.Title), OnLink: r.m.OnLink, Class: s.Link, Kids: r.inlines(n)}
		if f, ok := mdFragment(l.Href); ok {
			if _, ok := r.doc.refs[mdHeadingKey(f)]; ok {
				doc := r.doc
				l.Go = func() { doc.goTo(mdHeadingKey(f)) }
			}
		}
		return l
	case *ast.AutoLink:
		href := string(n.URL(r.src))
		if n.AutoLinkType == ast.AutoLinkEmail && !strings.HasPrefix(strings.ToLower(href), "mailto:") {
			href = "mailto:" + href
		}
		return mdLink{Href: mdURL([]byte(href)), OnLink: r.m.OnLink, Class: s.Link, Kids: []tela.Child{h.Text(string(n.Label(r.src)))}}
	case *ast.Image:
		return r.image(n)
	case *east.FootnoteLink:
		return r.footnoteLink(n)
	}
	// An inline this renderer does not know (an extension's): its content.
	return h.Fragment(r.inlines(n)...)
}

// image draws an image of the app's assets, or its alt text for any other.
func (r *mdRender) image(n *ast.Image) tela.Child {
	s := r.s
	alt := strings.TrimSpace(r.plain(n))
	if p, ok := mdAssetPath(n.Destination); ok {
		props := []tela.Child{h.SrcPath(p), h.Alt(alt), cls(s.Image)}
		if t := r.decode(n.Title); t != "" {
			props = append(props, h.AriaDescription(t))
		}
		return h.Img(props...)
	}
	if alt == "" {
		return nil
	}
	return h.Span(cls(s.ImageAlt), h.Text(alt))
}

// plain returns the text of the inline content of n, without markup.
func (r *mdRender) plain(n ast.Node) string {
	var sb strings.Builder
	gfm.Each(n, func(c ast.Node) {
		switch c := c.(type) {
		case *ast.Text:
			v := c.Segment.Value(r.src)
			if c.IsRaw() {
				sb.Write(v)
			} else {
				sb.WriteString(r.decode(v))
			}
			if c.SoftLineBreak() || c.HardLineBreak() {
				sb.WriteByte(' ')
			}
		case *ast.String:
			sb.Write(c.Value)
		case *ast.AutoLink:
			sb.Write(c.Label(r.src))
		}
	})
	return sb.String()
}

// headingText is the text of a heading that its anchor is made of: that of
// its content without images and footnotes.
func (r *mdRender) headingText(n ast.Node) string {
	all := r.plain(n)
	var alt []string
	gfm.Each(n, func(c ast.Node) {
		if img, ok := c.(*ast.Image); ok {
			alt = append(alt, r.plain(img))
		}
	})
	for _, a := range alt {
		all = strings.Replace(all, a, "", 1)
	}
	return strings.TrimSpace(all)
}

// decode resolves the backslash escapes and the entities of a text, as
// goldmark's HTML writer does: it writes the text escaped, and the escaping
// is undone.
func (r *mdRender) decode(v []byte) string {
	if !bytes.ContainsAny(v, "\\&\x00") {
		return string(v)
	}
	r.buf.Reset()
	r.out.Reset(&r.buf)
	html.DefaultWriter.Write(r.out, v)
	_ = r.out.Flush()
	return mdUnescapeHTML(r.buf.String())
}

// mdUnescapeHTML undoes the escaping of the five characters goldmark's
// writer escapes in text.
var mdUnescapeHTML = strings.NewReplacer("&lt;", "<", "&gt;", ">", "&quot;", `"`, "&amp;", "&").Replace

// mdURL returns a link destination as an HTML renderer writes it: entities
// and escapes resolved, unsafe bytes percent-encoded.
func mdURL(dest []byte) string {
	return string(util.URLEscape(dest, true))
}

// mdAssetPath returns the path of an image destination in the app's assets,
// and whether it is one. A destination is a path of the assets when it has
// no scheme and no host (it is not a URL, nor a "//host/path") and does not
// leave the root with "..".
func mdAssetPath(dest []byte) (string, bool) {
	d := mdURL(dest)
	if d == "" {
		return "", false
	}
	u, err := url.Parse(d)
	if err != nil || u.Scheme != "" || u.Host != "" || u.Opaque != "" || strings.HasPrefix(d, "//") || u.Path == "" {
		return "", false
	}
	p := path.Clean(strings.TrimPrefix(u.Path, "/"))
	if p == "." || p == ".." || strings.HasPrefix(p, "../") {
		return "", false
	}
	return p, true
}

// mdNumberWidth is the class that makes the numbers up to n as wide as each
// other.
func mdNumberWidth(n int) string {
	return "min-w-[" + strconv.FormatFloat(0.6*float64(len(strconv.Itoa(max(n, 0))))+0.15, 'f', -1, 64) + "em]"
}

// mdLink is a link: an A that a press or Enter activates.
type mdLink struct {
	Href, Title string
	OnLink      func(string)
	Class       string
	Kids        []tela.Child
	// Go is what a link within the document does, in place of OnLink.
	Go func()
	// Label is the link's name, when its text does not say it.
	Label string
	// Ref is the link's ref, when another link goes to it.
	Ref tela.ElementRef
}

// Build returns the link element.
func (l mdLink) Build() tela.Node {
	open := func(aria.PressEvent) {
		if l.Go != nil {
			l.Go()
			return
		}
		if l.OnLink != nil {
			l.OnLink(l.Href)
			return
		}
		// A destination the desktop cannot open (no scheme, a "#heading")
		// does nothing: the app that wants it handled gives OnLink.
		_ = tela.OpenURL(l.Href)
	}
	press := aria.UsePress(aria.PressOptions{OnPress: open, Ref: l.Ref})
	props := []tela.Child{h.Href(l.Href), press.Props, h.TabIndex(0), cls(l.Class)}
	if l.Title != "" {
		props = append(props, h.AriaDescription(l.Title))
	}
	if l.Label != "" {
		props = append(props, h.AriaLabel(l.Label))
	}
	return h.A(append(props, l.Kids...)...)
}
