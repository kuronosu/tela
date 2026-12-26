// Package webhtml renders a Tela screen as real HTML and CSS (ADR-352):
// what a server sends for a page of content that needs no program, and what
// a browser shows, and a search engine reads, before the program of an app
// has started. Nothing of it is linked into a program for the browser.
//
// The elements come from core.BuildMarkup, the same components and hooks as
// in a window with their first values; the stylesheet from the classes, one
// rule for each different class string of the page (compile.go).
package webhtml

import (
	"cmp"
	stdcontext "context"
	_ "embed"
	"fmt"
	"io/fs"
	"os"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kuronosu/tela/internal/core"
	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/style"
	"github.com/kuronosu/tela/internal/text"
	"github.com/kuronosu/tela/internal/webshell"
)

//go:embed base.css
var baseCSS string

//go:embed choice.css
var choiceCSS string // of a page with fields of choice.go

//go:embed select.css
var selectCSS string // of a page with a select whose options have icons

// Options say how the pages of a Renderer are.
type Options struct {
	// Config has the theme, the root's classes, the aliases and the color
	// scheme of the app: one that follows the system follows the
	// browser's.
	Config core.Config
	// Fonts are the fonts of the app. A page loads those it names.
	Fonts []core.Font
	// Defaults are fonts that come after those, in place of the system's,
	// with Still: what the program that takes the page over draws with
	// (ADR-353).
	Defaults []*text.FontSource
	// Files is where the files that Fonts name by URL are (tela.FontURL):
	// those of a built site. Nil is the folder of the program, the package's
	// in a build.
	Files fs.FS
	// PageFonts are Defaults for a server: those of the built app (PageFonts).
	PageFonts *webshell.Fonts
	// Size is the window that UseWindowSize and the canvases see; the zero
	// value is 1280x800. Classes follow the browser's.
	Size gfx.Size
	// Items is how many items of a VirtualList a page has; 0 is 100.
	Items int
	// Wait is how long a page waits for its UseAsync loads; with 0 it shows
	// them loading.
	Wait time.Duration
	// Base is the URL of the folder of the site, which ends in a slash, for
	// links and assets. "" is for a site of files, each page the index.html
	// of a folder, which works in any folder of a host: the URLs are
	// relative to that of the site, and the pages have a base element.
	Base string
	// Still leaves out what moves an element in when it appears (starting:),
	// for a page that a program takes over: it would move twice.
	Still bool
	// Served is for the pages of a server, which does not know before it
	// made one whether a program takes it over: Still if so.
	Served bool
	// FormToken, with Served, is the end of the field that says what a form is
	// (core.FormKey), without anything to escape: where the server puts the token
	// of each visitor.
	FormToken string
	// Probe numbers the elements in a data-n attribute and lays the page
	// out as a window does, for Page.Probes (tests).
	Probe bool
}

// Renderer renders the pages of one app. It keeps what it compiles, and its
// methods may be called from any goroutine.
type Renderer struct {
	opt      Options
	parser   *style.Parser
	fonts    *fontSet
	fontErrs []error
	state    atomic.Pointer[state]
	moving   *Renderer // of the pages without a program, with Options.Served
}

// state is what a Renderer keeps between pages.
type state struct {
	c        *compiler
	pictures sync.Map // imageKey: *picture
	icons    sync.Map // text: *iconDoc
	files    sync.Map // name: *Asset, of the rules
	held     atomic.Int64
	bytes    atomic.Int64 // of the pictures
}

// maxHeld is how many rules and pictures are kept, and maxBytes how large the
// pictures are together: a server whose class strings or images never end
// starts again there.
const (
	maxHeld  = 10000
	maxBytes = 64 << 20
)

// New returns a Renderer.
func New(opt Options) *Renderer {
	r := &Renderer{opt: opt, parser: opt.Config.Parser}
	if r.parser == nil {
		r.parser = core.NewParser(opt.Config.Theme, opt.Config.ClassAliases)
		r.opt.Config.Parser = r.parser
	}
	if r.opt.Size == (gfx.Size{}) {
		r.opt.Size = gfx.Size{W: 1280, H: 800}
	}
	if r.opt.Items <= 0 {
		r.opt.Items = 100
	}
	r.opt.Config.Dark = false
	if !opt.Still {
		opt.Defaults = nil
	}
	files := opt.Files
	if files == nil {
		files = os.DirFS(".")
	}
	r.fonts, r.fontErrs = readFonts(opt.Fonts, opt.Defaults, opt.Still || opt.PageFonts != nil, files)
	r.fonts.add(opt.PageFonts)
	if opt.Served {
		r.opt.Still = true
		r.moving = &Renderer{opt: opt, parser: r.parser, fonts: r.fonts, fontErrs: r.fontErrs}
		r.moving.opt = r.opt
		r.moving.opt.Still = false
		r.moving.reset()
	}
	r.reset()
	return r
}

// Fonts returns the files of the app's fonts, which a page may refer to.
func (r *Renderer) Fonts() []*Asset {
	var out []*Asset
	for i := range r.fonts.faces {
		if f := r.fonts.faces[i].file; !slices.Contains(out, f) {
			out = append(out, f)
		}
	}
	return out
}

func (r *Renderer) reset() *state {
	s := &state{}
	s.c = newCompiler(r.parser, r.fonts, r.opt.Still, s.layerImage)
	s.c.held = &s.held
	r.state.Store(s)
	return s
}

// Page is a rendered screen.
type Page struct {
	Path string
	// Lang and Dir are the language and the direction of its text, "" for
	// unknown and left to right.
	Lang, Dir string
	// Root are the attributes of the element around Body, with a space
	// before each: the body element of a document.
	Root string
	Body string
	CSS  string
	// DarkRoot and DarkBody are Root and Body in a dark window, for a
	// screen of Options.Still whose components render something else there;
	// "" for the same.
	DarkRoot, DarkBody string
	// Assets are the files that it refers to.
	Assets []*Asset
	// Needs says what in it only works with a program, one line each;
	// Warnings what it shows otherwise than the app.
	Needs, Warnings []string
	// Heading and Summary are the texts of its first heading of level 1 and
	// of its first paragraph of a sentence, for a title and a description.
	Heading, Summary string
	// Paths are the pages of the app (router.StaticPaths), those of its
	// router.Routes, and "*" for the one it shows for any other address.
	// Patterns are all the addresses of the table: "/notes/:id".
	Paths, Patterns []string
	// Redirect is the location that the screen sends to, "" for none: then
	// there is nothing else in the page.
	Redirect string
	// Missing reports that the app has no screen for the path: it shows what
	// it has for all of those, or nothing.
	Missing bool
	// About is what the web.Head components of the screen say.
	About core.PageHead
	// Late reports that it shows something as loading that Options.Wait was
	// not enough for (Markup.Late).
	Late bool

	schemes bool
	base    string // the base element
	preload []string
	// Probes are the elements of data-n, with Options.Probe.
	Probes []*core.MarkupNode `json:"-"`
}

// Static reports that the page is complete without a program.
func (p *Page) Static() bool { return len(p.Needs) == 0 }

func (p *Page) asset(a *Asset) {
	if !slices.ContainsFunc(p.Assets, func(b *Asset) bool { return b.Name == a.Name }) {
		p.Assets = append(p.Assets, a)
	}
}

// Render renders node as the page of path, where its router starts; "" is
// the app's own start.
func (r *Renderer) Render(node core.Node, path string) (page *Page, err error) {
	return r.render(node, path, core.MarkupOptions{})
}

// RenderFor is Render for a request, whose context it gives to the queries of
// package web: it waits for them for up to Options.Wait, and UseAsync does not
// run (core.MarkupOptions.Context). sent is the form that the page is the
// answer to, nil for none.
func (r *Renderer) RenderFor(ctx stdcontext.Context, node core.Node, path string, sent *core.SentForm) (page *Page, err error) {
	return r.render(node, path, core.MarkupOptions{Context: ctx, Sent: sent})
}

func (r *Renderer) render(node core.Node, path string, mo core.MarkupOptions) (page *Page, err error) {
	defer func() {
		if v := recover(); v != nil {
			page, err = nil, fmt.Errorf("rendering the page %q: %v\n%s", path, v, debug.Stack())
		}
	}()
	cfg := r.opt.Config
	cfg.StartPath = path
	mo.Size, mo.Items, mo.Scale, mo.Wait, mo.Layout = r.opt.Size, r.opt.Items, canvasScale, r.opt.Wait, r.opt.Probe
	m := core.BuildMarkup(node, cfg, mo)
	if page = r.write(m, node, cfg, mo, path); r.moving != nil && page.Redirect == "" && page.Static() && enters(m.Root) {
		page = r.moving.write(m, node, cfg, mo, path)
	}
	return page, nil
}

// enters reports whether an element of n moves in when it appears.
func enters(n *core.MarkupNode) bool {
	return slices.ContainsFunc(n.Classes, func(c *style.Classes) bool { return strings.Contains(c.Source, "starting:") }) ||
		slices.ContainsFunc(n.Children, enters)
}

// write writes the page of m, the markup of node.
func (r *Renderer) write(m *core.Markup, node core.Node, cfg core.Config, mo core.MarkupOptions, path string) *Page {
	page := &Page{Path: path, Lang: m.Lang, Late: m.Late}
	if page.Lang == "" && m.Root != nil && len(m.Root.Children) == 1 {
		page.Lang = m.Root.Children[0].Lang // an i18n.Provider around the app
	}
	if page.notes(m.Components); page.Redirect != "" {
		return page
	}
	st := r.state.Load()
	if st.held.Load() > maxHeld || st.bytes.Load() > maxBytes {
		st = r.reset()
	}
	e := &emitter{r: r, st: st, page: page, names: map[string]string{}, ids: map[*core.MarkupNode]string{},
		used: map[string]bool{}, icons: map[string]*iconUse{}, sent: mo.Sent, forms: map[string]int{}}
	var dark *core.Markup // what a dark window shows, when it is something else
	if cfg.ColorScheme == core.ColorSchemeSystem {
		dark = r.inDark(e, node, cfg, mo, m)
	}
	e.uses(m.Uses)
	for _, err := range r.fontErrs {
		page.Warnings = append(page.Warnings, err.Error())
	}
	if b := baseOf(path); b != "" && r.opt.Base == "" {
		page.base = `<base href="` + b + `">`
	}
	page.outline(m.Root)
	e.page.Root, e.page.Body = e.root(m.Root)
	if dark != nil {
		page.Needs = append(page.Needs, "a component shows something else in a dark window (UseColorScheme)")
		if r.opt.Still {
			needs, warnings := page.Needs, page.Warnings
			e.again()
			page.DarkRoot, page.DarkBody = e.root(dark.Root)
			page.Needs, page.Warnings = needs, warnings
		}
	}
	page.CSS = e.stylesheet()
	return page
}

// notes takes what the components say of the page: the table of routes, and
// the notes (core.PageNote).
func (p *Page) notes(components []any) {
	table, found, open, missing, inside := false, false, false, false, false
	for _, c := range components {
		if t, ok := c.(interface {
			StaticPaths() []string
			RoutePatterns() []string
		}); ok && !table {
			p.Paths, p.Patterns, table = t.StaticPaths(), t.RoutePatterns(), true
		}
		n, ok := c.(core.PageNote)
		if !ok {
			continue
		}
		p.Redirect = cmp.Or(p.Redirect, n.Redirect)
		// Tables beside or inside each other: one that has the address is
		// enough. A route that takes what is below it ("files/*") is enough
		// too, unless a table inside a screen has nothing there.
		found = found || n.Route == core.RouteFound
		open = open || n.Route == core.RouteOpen
		missing = missing || n.Route == core.RouteMissing && !n.Nested
		inside = inside || n.Route == core.RouteMissing && n.Nested
		if n.Has {
			// The last one says it: that of a screen, inside those of what is
			// around it.
			h, a := n.Head, &p.About
			a.Title, a.Description = cmp.Or(h.Title, a.Title), cmp.Or(h.Description, a.Description)
			a.Image, a.Canonical = cmp.Or(h.Image, a.Image), cmp.Or(h.Canonical, a.Canonical)
			a.Status, a.MaxAge = cmp.Or(h.Status, a.Status), cmp.Or(h.MaxAge, a.MaxAge)
			a.NoIndex = a.NoIndex || h.NoIndex
		}
	}
	p.Missing = !found && (inside || missing && !open)
}

// outline finds the heading and the summary of the page.
func (p *Page) outline(n *core.MarkupNode) {
	switch {
	case p.Heading == "" && n.Kind == style.KindH1:
		p.Heading = shorten(words(n), 70)
	case p.Summary == "" && n.Kind == style.KindP:
		if s := words(n); len(s) >= 40 {
			p.Summary = shorten(s, 160)
		}
	}
	for _, c := range n.Children {
		if p.Heading == "" || p.Summary == "" {
			p.outline(c)
		}
	}
}

// words is the text of n, with one space between its words.
func words(n *core.MarkupNode) string {
	var b strings.Builder
	var walk func(n *core.MarkupNode)
	walk = func(n *core.MarkupNode) {
		if n.IsText {
			b.WriteString(n.Text)
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(n)
	return strings.Join(strings.Fields(b.String()), " ")
}

// shorten cuts s to n characters, after a word.
func shorten(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	cut := string(r[:n])
	if i := strings.LastIndexByte(cut, ' '); i > 0 {
		cut = cut[:i]
	}
	return strings.TrimRight(cut, " ,;:.") + "…"
}

// inDark renders the screen again for a dark window when what it shows may
// depend on it. Canvases have a picture for each scheme; it returns the
// markup when something else differs, which CSS cannot say.
func (r *Renderer) inDark(e *emitter, node core.Node, cfg core.Config, mo core.MarkupOptions, light *core.Markup) *core.Markup {
	var canvases func(n *core.MarkupNode, out []*core.MarkupNode) []*core.MarkupNode
	canvases = func(n *core.MarkupNode, out []*core.MarkupNode) []*core.MarkupNode {
		if n.Kind == style.KindCanvas {
			out = append(out, n)
		}
		for _, c := range n.Children {
			out = canvases(c, out)
		}
		return out
	}
	if !light.ReadsScheme && len(canvases(light.Root, nil)) == 0 {
		return nil
	}
	cfg.Dark = true
	if light.Late {
		mo.Wait = 1 // the answers that came are there, and the others had their time
	}
	dark := core.BuildMarkup(node, cfg, mo)
	e.page.Late = e.page.Late || dark.Late
	if !sameMarkup(light.Root, dark.Root) {
		return dark
	}
	e.dark = canvases(dark.Root, nil)
	return nil
}

// sameMarkup reports whether a and b are the same but for their canvases.
func sameMarkup(a, b *core.MarkupNode) bool {
	if a.IsText != b.IsText || a.Text != b.Text || a.Kind != b.Kind || a.Icon != b.Icon || a.Href != b.Href ||
		len(a.Children) != len(b.Children) || len(a.Classes) != len(b.Classes) || len(a.Props) != len(b.Props) ||
		!slices.Equal(a.Attrs, b.Attrs) || (a.Image == nil) != (b.Image == nil) ||
		a.Image != nil && a.Image.Path != b.Image.Path {
		return false
	}
	for i := range a.Classes {
		if a.Classes[i].Source != b.Classes[i].Source {
			return false
		}
	}
	for i := range a.Children {
		if !sameMarkup(a.Children[i], b.Children[i]) {
			return false
		}
	}
	return true
}

// uses notes the hooks of the app's own components that need a program.
func (e *emitter) uses(uses []core.MarkupUse) {
	for _, u := range uses {
		switch {
		case u.Loading:
			e.page.Needs = append(e.page.Needs, "a load of "+u.Hook+" that has not finished (in "+shortName(u.Component)+")")
		case !ownComponent(u.Component) && u.Hook != "UseAsync":
			if s := u.Hook + " in " + shortName(u.Component); !slices.Contains(e.page.Needs, s) {
				e.page.Needs = append(e.page.Needs, s)
			}
		}
	}
}

// root writes the root element and returns its attributes and its content.
func (e *emitter) root(n *core.MarkupNode) (attrs, body string) {
	cx := context{scheme: style.SchemeInherit}
	switch e.r.opt.Config.ColorScheme {
	case core.ColorSchemeLight:
		cx.scheme = style.SchemeLight
	case core.ColorSchemeDark:
		cx.scheme = style.SchemeDark
	}
	if n.Dir == style.DirRTL {
		cx.rtl = true
		e.page.Dir = "rtl"
	}
	e.collect(n)
	e.refer(n)
	e.countIcons(n)

	r := e.st.c.rule(n.Kind, false, n.Classes, n.States, cx)
	for _, err := range r.errs {
		e.warn(n, "%v", err)
	}
	e.canvas = !r.background
	name := e.class(r)
	in := place{cx: cx, ancestors: []ancestor{{n, cx}}}
	in.cx.divided = r.divides
	if r.group {
		in.cx.group = n.States
	}
	e.children(n, r, in)
	content := e.html
	e.html = buffer{}
	for i := 0; i < len(e.portals); i++ { // a layer may have layers
		e.layer(e.portals[i])
	}
	layers := e.html
	e.html = buffer{}
	if len(e.defs) > 0 {
		e.html.WriteString(`<svg class="tela-defs" aria-hidden="true"><defs>`)
		for _, d := range e.defs {
			e.html.WriteString(`<g id="` + d.id + `">` + d.doc.body + `</g>`)
		}
		e.html.WriteString(`</defs></svg>`)
	}
	body = string(content.b) + string(e.html.b) + string(layers.b)

	e.html = buffer{}
	classes := []string{"tela-root"}
	if e.definite {
		classes = append(classes, "tela-full")
	}
	if name != "" {
		classes = append(classes, name)
	}
	if r.group {
		classes = append(classes, "group")
	}
	e.common(n, classes, "", "", cx.scheme)
	return string(e.html.b), body
}

// layer writes a Portal: over the page, with what it inherits from where it
// is in the tree.
func (e *emitter) layer(p portal) {
	cx := context{}
	for _, a := range p.from[1:] {
		link := a.node.Kind == style.KindA && a.node.Href != ""
		name := e.class(e.st.c.rule(a.node.Kind, link, a.node.Classes, a.node.States, a.cx))
		cx = a.cx
		e.html.WriteString(`<div style="display:contents"`)
		if name != "" {
			e.attr("class", name)
		}
		e.html.WriteByte('>')
	}
	n := p.node
	r := e.st.c.rule(n.Kind, false, n.Classes, n.States, cx)
	classes := []string{"tela-over"}
	if name := e.class(r); name != "" {
		classes = append(classes, name)
	}
	e.html.WriteString("<div")
	e.common(n, classes, "", n.Role, cx.scheme)
	e.html.WriteByte('>')
	in := place{cx: cx, ancestors: append(p.from[:len(p.from):len(p.from)], ancestor{n, cx})}
	in.cx.divided = r.divides
	e.children(n, r, in)
	e.html.WriteString("</div>" + strings.Repeat("</div>", len(p.from)-1))
}

// Head returns what the page needs in its head element, for its start: the
// base of its URLs, the fonts to load at once and the style element, whose
// ID is tela-css.
func (p *Page) Head() string {
	return p.base + strings.Join(p.preload, "") + `<style id="tela-css">` + p.CSS + "</style>"
}

// Document returns the page as an HTML document. head goes into its head
// element as it is: a title, an icon, a description.
func (p *Page) Document(head string) []byte {
	var b buffer
	b.WriteString("<!DOCTYPE html>\n<html")
	if p.Lang != "" {
		b.WriteString(` lang="` + attrEscaper.Replace(p.Lang) + `"`)
	}
	if p.Dir != "" {
		b.WriteString(` dir="` + p.Dir + `"`)
	}
	b.WriteString(">\n<head>\n<meta charset=\"utf-8\">\n<meta name=\"viewport\" content=\"width=device-width, initial-scale=1\">\n")
	b.WriteString(p.Head() + "\n" + strings.TrimSpace(head) + "\n</head>\n<body" + p.Root + ">" + p.Body + "</body>\n</html>\n")
	return b.b
}

// stylesheet writes the CSS of the page.
func (e *emitter) stylesheet() string {
	r := e.r
	th := r.parser.Theme()
	w := &writer{sym: &e.st.c.sym, tokens: e.st.c.tokens, fonts: r.fonts}
	var rules strings.Builder
	for i, body := range e.bodies {
		rules.WriteString("." + className(i) + "{" + body + "}\n")
	}
	family := w.family(th.Fonts[th.DefaultFont])
	var out strings.Builder

	// The fonts that the page names.
	text := rules.String() + family + e.inline.String()
	if e.rich {
		text += minSelect() // it has tokens
	}
	slants, chars := strings.Contains(text, "font-style:") || strings.Contains(e.page.Body, "<em"), others(e.page.Body, e.page.DarkBody, text)
	for i := range r.fonts.faces {
		f := &r.fonts.faces[i]
		name := cssString(f.family)
		if !f.loads(slants, chars) || !strings.Contains(text, name) {
			continue
		}
		if !f.absent {
			e.page.asset(f.file)
		}
		url := r.assetURL(f.file.Name)
		if f.first && strings.HasPrefix(family, name) && !f.slant {
			e.page.preload = append(e.page.preload, `<link rel="preload" href="`+attrEscaper.Replace(url)+`" as="font" type="`+f.file.Type+`" crossorigin>`)
		}
		out.WriteString("@font-face{font-family:" + name + ";src:url(" + cssString(url) + ") format(" +
			cssString(f.format) + ");" + f.desc + ";font-display:swap")
		if f.ranges != nil {
			out.WriteString(";unicode-range:" + rangeText(f.ranges))
		}
		out.WriteString("}\n")
	}

	// The tokens it uses, in each color scheme.
	var used []string
	for _, t := range e.st.c.tokens {
		if strings.Contains(text, "var(--"+t+")") {
			used = append(used, t)
		}
	}
	tokens := func(dark bool) string {
		s := "color-scheme:light"
		if dark {
			s = "color-scheme:dark"
		}
		for _, t := range used {
			c, _ := th.TokenColor(t, dark)
			s += ";--" + t + ":" + cssColor(c)
		}
		return s
	}
	root := "font-family:" + family + ";color:#000"
	if e.canvas {
		root += ";background:#fff" // the window of Tela without a background
	}
	if th.RootFontSize > 0 && th.RootFontSize != 16 {
		root += ";font-size:" + num(th.RootFontSize/16*100) + "%"
	}
	out.WriteString(minBase() + "\n")
	if e.picks {
		out.WriteString(minChoice() + "\n")
	}
	if e.rich {
		out.WriteString(minSelect() + "\n")
	}
	out.WriteString("html{" + root + ";")
	switch r.opt.Config.ColorScheme {
	case core.ColorSchemeLight:
		out.WriteString(tokens(false) + "}\n")
	case core.ColorSchemeDark:
		out.WriteString(tokens(true) + "}\n")
	default:
		out.WriteString(tokens(false) + "}\n@media (prefers-color-scheme:dark){html{" + tokens(true) + "}}\n")
	}
	if e.page.schemes {
		out.WriteString("[data-scheme=light]{" + tokens(false) + "}\n[data-scheme=dark]{" + tokens(true) + "}\n")
	}
	out.WriteString(rules.String())
	for _, name := range e.anims {
		out.WriteString("@keyframes " + name + "{" + keyframes[name] + "}\n")
	}
	return out.String()
}

// minBase, minChoice and minSelect are the CSS files without their comments and
// lines.
var (
	minBase   = sync.OnceValue(func() string { return minify(baseCSS) })
	minChoice = sync.OnceValue(func() string { return minify(choiceCSS) })
	minSelect = sync.OnceValue(func() string { return minify(selectCSS) })
)

func minify(s string) string {
	for {
		i := strings.Index(s, "/*")
		if i < 0 {
			break
		}
		j := strings.Index(s[i:], "*/")
		s = s[:i] + s[i+j+2:]
	}
	return strings.Join(strings.FieldsFunc(s, func(r rune) bool { return r == '\n' }), "")
}

// keyframes are the @keyframes that Tela has: Tailwind's.
var keyframes = map[string]string{
	"spin":   "to{transform:rotate(360deg)}",
	"ping":   "75%,100%{transform:scale(2);opacity:0}",
	"pulse":  "50%{opacity:.5}",
	"bounce": "0%,100%{transform:translateY(-25%);animation-timing-function:cubic-bezier(.8,0,1,1)}50%{transform:none;animation-timing-function:cubic-bezier(0,0,.2,1)}",
}
