package webhtml

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/kuronosu/tela/internal/core"
	"github.com/kuronosu/tela/internal/style"
)

// emitter writes the HTML of one page.
type emitter struct {
	r    *Renderer
	st   *state
	html buffer
	// inline are the style attributes, for what they name.
	inline strings.Builder
	// canvas says that the page has no background of its own, and definite
	// that something in it is as high as the window.
	canvas, definite bool
	// The rules of the page: the name of each body, and the bodies in order.
	names  map[string]string
	bodies []string
	anims  []string
	ids    map[*core.MarkupNode]string
	used   map[string]bool // the ids of the page

	icons   map[string]*iconUse
	defs    []*iconUse
	portals []portal
	// dark are the pictures of the canvases in the dark scheme, in order,
	// when they are not the same.
	dark     []*core.MarkupNode
	canvases int
	// sent is the form that the page answers, and forms how many there are of
	// each FormAction.Key so far.
	sent  *core.SentForm
	forms map[string]int
	picks bool // the page has fields of choice.go
	rich  bool // and a select whose options have icons

	page *Page
}

// again makes the emitter ready for another body of the same page, which
// shares its stylesheet.
func (e *emitter) again() {
	e.html = buffer{}
	e.ids, e.used, e.icons = map[*core.MarkupNode]string{}, map[string]bool{}, map[string]*iconUse{}
	e.defs, e.portals, e.dark, e.canvases, e.forms = nil, nil, nil, 0, map[string]int{}
}

// buffer is a strings.Builder that something can be put into later.
type buffer struct{ b []byte }

func (b *buffer) Write(p []byte) (int, error) { b.b = append(b.b, p...); return len(p), nil }
func (b *buffer) WriteString(s string)        { b.b = append(b.b, s...) }
func (b *buffer) WriteByte(c byte) error      { b.b = append(b.b, c); return nil }

// portal is a layer over the page, with the elements it inherits from.
type portal struct {
	node *core.MarkupNode
	from []ancestor
}

type ancestor struct {
	node *core.MarkupNode
	cx   context
}

// place is where an element is written.
type place struct {
	cx context
	// phrasing says that only the elements of a text may be here: inside a
	// paragraph, a heading, a button.
	phrasing                         bool
	inLink, inButton, inForm, inList bool
	inLabel                          bool
	inBlock                          bool // the parent lays out its children as blocks
	form                             *sentTo
	inPick                           bool // in an element with a field over it (choice.go)
	value                            bool // directly in one with a select, which has the text
	inOption                         bool // the place of an icon (core.OptionIcon)
	ancestors                        []ancestor
}

// sentTo is a form that the browser sends by itself (core.FormAction).
type sentTo struct {
	*core.FormAction
	// was is what was sent, when the page is the answer to this form.
	was      []core.FormField
	answered bool
}

func (e *emitter) warn(n *core.MarkupNode, format string, args ...any) {
	e.page.Warnings = append(e.page.Warnings, fmt.Sprintf(format, args...)+" ("+where(n)+")")
}

func (e *emitter) needs(n *core.MarkupNode, what string) {
	e.page.Needs = append(e.page.Needs, what+" ("+where(n)+")")
}

// where names an element for a message: its tag, its text and its component.
func where(n *core.MarkupNode) string {
	s := "<" + n.Kind.String() + ">"
	if t := textOf(n, 30); t != "" {
		s += " " + strconv.Quote(t)
	}
	if n.Component != "" {
		s += " in " + shortName(n.Component)
	}
	return s
}

// shortName is a component's name without the path of its package.
func shortName(name string) string { return name[strings.LastIndexByte(name, '/')+1:] }

// textOf returns the start of the text in n.
func textOf(n *core.MarkupNode, size int) string {
	var b strings.Builder
	var walk func(n *core.MarkupNode)
	walk = func(n *core.MarkupNode) {
		if n.IsText {
			b.WriteString(n.Text)
			return
		}
		for _, c := range n.Children {
			if b.Len() <= size {
				walk(c)
			}
		}
	}
	walk(n)
	s := strings.Join(strings.Fields(b.String()), " ")
	if len(s) > size {
		for size > 0 && !utf8.RuneStart(s[size]) {
			size--
		}
		s = s[:size] + "..."
	}
	return s
}

// attr escapes a value for a quoted attribute; text for the text of an
// element.
var (
	attrEscaper = strings.NewReplacer("&", "&amp;", `"`, "&quot;", "<", "&lt;", ">", "&gt;", "\r", "&#13;", "\n", "&#10;", "\x00", "\uFFFD")
	textEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "\r", "&#13;", "\x00", "\uFFFD")
)

func (e *emitter) attr(name, value string) {
	e.html.WriteString(" " + name + `="`)
	attrEscaper.WriteString(&e.html, strings.ToValidUTF8(value, "\uFFFD"))
	e.html.WriteByte('"')
}

func (e *emitter) text(s string) {
	textEscaper.WriteString(&e.html, strings.ToValidUTF8(s, "\uFFFD"))
}

// class names the rule r in the page, "" for a rule without declarations.
func (e *emitter) class(r *rule) string {
	for _, a := range r.anims {
		if !slices.Contains(e.anims, a) {
			e.anims = append(e.anims, a)
		}
	}
	if r.body == "" {
		return ""
	}
	name, ok := e.names[r.body]
	if !ok {
		name = className(len(e.bodies))
		e.names[r.body] = name
		e.bodies = append(e.bodies, e.files(r.body))
	}
	return name
}

// files writes the URLs of the assets that css refers to (assetMark), and
// adds them to the page.
func (e *emitter) files(css string) string {
	if !strings.Contains(css, assetMark) {
		return css
	}
	parts := strings.Split(css, assetMark)
	for i, p := range parts[1:] {
		name, rest, _ := strings.Cut(p, `"`)
		if a, ok := e.st.files.Load(name); ok {
			e.page.asset(a.(*Asset))
		}
		parts[i+1] = e.r.assetURL(name) + `"` + rest
	}
	return strings.Join(parts, "")
}

// id returns the id of an element that another names.
func (e *emitter) id(n *core.MarkupNode) string {
	if id, ok := e.ids[n]; ok {
		return id
	}
	id := n.ID
	for i := len(e.ids) + 1; id == "" || n.ID == "" && e.used[id]; i++ {
		id = "ref-" + strconv.Itoa(i)
	}
	e.used[id] = true
	e.ids[n] = id
	return id
}

// refer gives an id to the elements that others name.
func (e *emitter) refer(n *core.MarkupNode) {
	for _, ref := range n.Refs {
		for _, to := range ref.To {
			e.id(to)
		}
	}
	for _, c := range n.Children {
		e.refer(c)
	}
}

// collect notes the ids that the elements have.
func (e *emitter) collect(n *core.MarkupNode) {
	if n.ID != "" {
		if e.used[n.ID] {
			e.warn(n, "the ID %q is on two elements", n.ID)
		}
		e.used[n.ID] = true
		e.ids[n] = n.ID
	}
	for _, c := range n.Children {
		e.collect(c)
	}
}

// roleTags are the elements that say a role by themselves, for a Div or a
// Span with it.
var roleTags = map[string]string{
	"navigation": "nav", "main": "main", "complementary": "aside", "article": "article",
	"paragraph": "p", "blockquote": "blockquote", "deletion": "del", "code": "code",
	"strong": "strong", "emphasis": "em", "form": "form",
}

// flowTags are the elements that cannot be in a text.
var flowTags = map[string]bool{
	"div": true, "p": true, "h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true,
	"nav": true, "main": true, "aside": true, "article": true, "section": true, "blockquote": true,
	"ul": true, "li": true, "form": true,
}

// tag chooses the element of n: its name, and the role that the name does
// not say.
func (e *emitter) tag(n *core.MarkupNode, p *place) (tag, role string, block bool) {
	role = n.Role
	level := ""
	for _, a := range n.Attrs {
		if a.Name == "aria-level" {
			level = a.Value
		}
	}
	implicit := ""
	switch n.Kind {
	case style.KindSpan, style.KindText:
		tag = "span"
	case style.KindH1, style.KindH2, style.KindH3, style.KindH4, style.KindH5, style.KindH6:
		tag, implicit = "h"+strconv.Itoa(int(n.Kind-style.KindH1)+1), "heading"
	case style.KindP:
		tag, implicit = "p", "paragraph"
	case style.KindStrong:
		tag, implicit = "strong", "strong"
	case style.KindEm:
		tag, implicit = "em", "emphasis"
	case style.KindCode:
		tag, implicit = "code", "code"
	case style.KindA:
		tag, implicit = "a", "link"
	case style.KindButton:
		tag, implicit = "button", "button"
	case style.KindInput:
		tag, implicit = "input", "textbox"
	case style.KindTextarea:
		tag, implicit = "textarea", "textbox"
	case style.KindForm:
		tag = "form"
	case style.KindLabel:
		tag = "label"
	default:
		tag, block = "div", true
	}
	if role == implicit {
		role = ""
	}
	switch {
	case tag == "a" && p.inLink, tag == "button" && (p.inLink || p.inButton):
		// The parser of a browser ends the outer one there.
		e.warn(n, "an interactive element inside another is written without its behavior")
		if role == "" {
			role = implicit
		}
		tag = "span"
	case tag == "form" && p.inForm:
		tag, block = "div", true
	case tag == "div" || tag == "span":
		kids := n.Children
		items := len(kids) > 0
		for _, k := range kids {
			items = items && !k.IsText && (k.Role == "listitem" || k.ListItem && k.Role == "")
		}
		if n.ListItem && role == "" {
			role = "listitem"
		}
		switch {
		case role == "list" && items && tag == "div" && !p.phrasing:
			return "ul", role, block // Safari forgets a list without bullets, unless its role is written
		case role == "listitem" && p.inList:
			return "li", "", block
		case role == "heading" && len(level) == 1 && level >= "1" && level <= "6":
			tag, role = "h"+level, ""
		case roleTags[role] != "":
			tag, role = roleTags[role], ""
		}
	}
	if p.phrasing && flowTags[tag] {
		if role == "" {
			for r, t := range roleTags {
				if t == tag {
					role = r
				}
			}
			if tag[0] == 'h' {
				role = "heading"
			}
		}
		tag, block = "span", true
	}
	return tag, role, block
}

// phrasingTags are the elements that hold only a text.
var phrasingTags = map[string]bool{
	"p": true, "h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true, "span": true, "strong": true,
	"em": true, "code": true, "button": true, "label": true, "del": true,
}

// inlineDisplay reports whether a box of the display d goes in a line.
func inlineDisplay(d string) bool { return strings.HasPrefix(d, "inline") }

// element writes n and what is in it. It returns the rule of n, nil for a
// node that is not in the flow of its parent.
func (e *emitter) element(n *core.MarkupNode, p place) *rule {
	if n.IsText {
		e.text(n.Text)
		return nil
	}
	if n.Portal {
		e.portals = append(e.portals, portal{n, slices.Clone(p.ancestors)})
		return nil
	}
	if n.Floating {
		e.warn(n, "an element that the program places next to another is left out")
		return nil
	}
	if n.Mark == core.MarkOff && !p.inPick || n.Option > 0 && !p.inOption {
		return nil
	}
	pick := isPick(n, &p)
	cx := p.cx
	cx.picks.own = pick
	switch n.Dir {
	case style.DirLTR:
		cx.rtl = false
	case style.DirRTL:
		cx.rtl = true
	}
	if n.Scheme != style.SchemeInherit {
		cx.scheme = n.Scheme
	}
	link := n.Kind == style.KindA && n.Href != ""
	r := e.st.c.rule(n.Kind, link, n.Classes, n.States, cx)
	for _, err := range r.errs {
		e.warn(n, "%v", err)
	}
	classes := make([]string, 0, 4)
	if c := e.class(r); c != "" {
		classes = append(classes, c)
	}
	if r.group {
		classes = append(classes, "group")
	}
	if r.peer {
		classes = append(classes, "peer")
	}
	if n.Mark != core.NoMark && p.inPick {
		classes = append(classes, "tela-mark")
	}
	if p.value && textOf(n, 1) != "" {
		classes = append(classes, "tela-value")
	}
	inline := ""
	if len(n.Props) > 0 {
		inline = e.st.c.inline(r, n.Kind, link, n.Classes, n.States, cx, n.Props)
		inline = e.files(inline)
		e.inline.WriteString(inline)
	}
	if n.Choice != nil {
		e.pickNeeds(n, &p, pick)
	}
	if pick {
		e.handlers(n, n.Choice.Events)
	} else if n.Choice == nil || n.Choice.Name != "" || p.form == nil {
		e.handlers(n, n.Events)
	}

	switch n.Kind {
	case style.KindImg, style.KindSVG, style.KindCanvas, style.KindTexture:
		e.media(n, classes, inline, cx)
		return r
	}

	tag, role, block := e.tag(n, &p)
	value := "" // of a field
	seen := n
	if pick {
		tag, classes = e.pickTag(n, &p, r, classes)
		role, block = "", false
		seen = &core.MarkupNode{Kind: n.Kind, Classes: n.Classes, Dir: n.Dir, Lang: n.Lang, Scheme: n.Scheme, Inert: n.Inert, Bounds: n.Bounds, Component: n.Component}
		if n.Choice.Kind == core.ChoiceSelect {
			inline = strings.TrimPrefix(inline+";"+pickWidth(n), ";")
		}
	}
	if block && !flowTags[tag] {
		classes = append(classes, "tela-block")
	}
	e.html.WriteString("<" + tag)
	e.common(seen, classes, inline, role, p.cx.scheme)
	switch tag {
	case "a":
		if n.Href != "" {
			if u, ok := e.r.href(n.Href, e.page.Path); ok {
				e.attr("href", u)
			} else {
				e.warn(n, "the link to %q is left out: its scheme can run code or opens no page", n.Href)
			}
		}
	case "button":
		// A submit without a program would load the page again.
		t := "button"
		if n.Button == "reset" || n.Button == "submit" && p.form != nil {
			t = n.Button
		}
		e.attr("type", t)
	case "form":
		method := "dialog" // outside a dialog it does nothing, as a Form
		if n.Action != nil && e.r.opt.Served {
			method = "post" // to the address of the page
		}
		e.attr("method", method)
		if method == "post" && n.Action.Files {
			e.attr("enctype", "multipart/form-data")
		}
		e.html.WriteString(" novalidate")
	case "label":
		if n.For != "" {
			e.attr("for", n.For)
		}
	case "input", "textarea":
		value = e.field(n, tag, r, p.form)
	}
	if n.Disabled && !pick {
		switch tag {
		case "button", "input", "textarea":
			e.html.WriteString(" disabled")
		default:
			e.attr("aria-disabled", "true")
		}
	}
	e.html.WriteByte('>')
	if pick {
		in := p
		in.cx, in.phrasing, in.inButton = cx, true, true
		in.cx.divided, in.cx.picks.own = false, false
		e.pick(n, r, in)
	}
	switch tag {
	case "input":
		return r
	case "textarea":
		if strings.HasPrefix(value, "\n") {
			e.html.WriteByte('\n') // the parser takes the first one away
		}
		e.text(value)
		e.html.WriteString("</textarea>")
		return r
	}
	in := p
	in.cx = cx
	in.cx.divided = r.divides
	in.cx.picks.own = false
	if r.group {
		in.cx.group |= n.States
		in.cx.picks.group = in.cx.picks.group || pick
	}
	in.phrasing = p.phrasing || phrasingTags[tag]
	in.inLink = p.inLink || tag == "a"
	in.inButton = p.inButton || tag == "button" || pick
	in.inLabel = p.inLabel || tag == "label"
	in.inForm = p.inForm || tag == "form"
	in.inList = tag == "ul"
	if n.Action != nil {
		in.form = e.action(n, tag)
	}
	in.ancestors = append(p.ancestors[:len(p.ancestors):len(p.ancestors)], ancestor{n, p.cx})
	in.value = false
	if pick {
		in.inPick = true
		if n.Choice.Kind == core.ChoiceSelect {
			in.value = true
			kids := *n
			kids.Children = overText(n.Children)
			n = &kids
		}
	}
	e.children(n, r, in)
	if n.Rest > 0 {
		e.html.WriteString(`<div style="height:` + num(n.Rest) + `px"></div>`)
		e.warn(n, "a VirtualList has %d items more than the page", n.Items)
	}
	e.html.WriteString("</" + tag + ">")
	return r
}

// children writes the children of n, whose rule is r. The vertical margins
// of the blocks of Tela add up, where those of a page collapse: an empty
// element between two of them keeps them apart.
func (e *emitter) children(n *core.MarkupNode, r *rule, p place) {
	blockFlow := r.display == "flow-root" || r.display == "inline-block" || r.display == "-webkit-box"
	divided := p.cx.divided
	p.inBlock = blockFlow
	last := -1
	for i, c := range n.Children {
		if !c.IsText && !c.Portal {
			last = i
		}
	}
	var prev *rule // the block before, with a margin below
	for i, c := range n.Children {
		p.cx.divided = divided && i < last
		if c.IsText {
			if c.Text != "" {
				prev = nil
			}
			e.text(c.Text)
			continue
		}
		at := len(e.html.b)
		cr := e.element(c, p)
		if cr == nil {
			continue
		}
		if cr.peer {
			p.cx.peer |= c.States
			p.cx.picks.peer = p.cx.picks.peer || isPick(c, &p)
		}
		if n.Kind == style.KindRoot && (cr.fixedHeight || cr.scrolls) {
			e.definite = true
		}
		if !blockFlow || cr.outOfFlow || cr.display == "none" {
			continue
		}
		if inlineDisplay(cr.display) || cr.display == "contents" {
			prev = nil
			continue
		}
		if prev != nil && cr.marginTop {
			gap := `<div class="tela-gap"></div>`
			if p.phrasing {
				gap = `<span class="tela-gap"></span>`
			} else if p.inList {
				gap = `<li class="tela-gap" role="none"></li>`
			}
			e.html.b = slices.Insert(e.html.b, at, []byte(gap)...)
		}
		prev = nil
		if cr.marginBottom || r.kidsSpace && i < last {
			prev = cr
		}
	}
}

// common writes the attributes that every element takes.
func (e *emitter) common(n *core.MarkupNode, classes []string, inline, role string, scheme style.Scheme) {
	if len(classes) > 0 {
		e.attr("class", strings.Join(classes, " "))
	}
	if n.Scheme != style.SchemeInherit && n.Scheme != scheme {
		e.attr("data-scheme", n.Scheme.String())
		e.page.schemes = true
	}
	if inline != "" {
		e.attr("style", inline)
	}
	if id, ok := e.ids[n]; ok {
		e.attr("id", id)
	}
	switch n.Dir {
	case style.DirLTR:
		e.attr("dir", "ltr")
	case style.DirRTL:
		e.attr("dir", "rtl")
	}
	if n.Lang != "" {
		e.attr("lang", n.Lang)
	}
	e.says(role, n.Attrs, n.Refs)
	native := n.Kind == style.KindA && n.Href != "" || n.Kind == style.KindButton || n.Kind.IsTextField()
	if n.HasTab && !(native && n.Tab == 0) {
		e.attr("tabindex", strconv.Itoa(n.Tab))
	}
	if n.AutoFocus {
		e.html.WriteString(" autofocus")
	}
	if n.Inert {
		e.html.WriteString(" inert")
	}
	if e.r.opt.Probe {
		e.attr("data-n", strconv.Itoa(len(e.page.Probes)))
		e.page.Probes = append(e.page.Probes, n)
	}
}

// says writes the role and the aria-* attributes of an element.
func (e *emitter) says(role string, attrs []core.MarkupAttr, refs []core.MarkupRef) {
	if role != "" {
		e.attr("role", role)
	}
	for _, a := range attrs {
		if a.Name == "aria-level" && role != "heading" && role != "treeitem" && role != "row" || a.Name == "alt" {
			continue
		}
		e.attr(a.Name, a.Value)
	}
	for _, ref := range refs {
		ids := make([]string, len(ref.To))
		for i, to := range ref.To {
			ids[i] = e.id(to)
		}
		if len(ids) > 0 {
			e.attr(ref.Name, strings.Join(ids, " "))
		}
	}
}

// action writes what the form n says to the server about itself, and returns
// nil when the browser cannot send it.
func (e *emitter) action(n *core.MarkupNode, tag string) *sentTo {
	a := n.Action
	switch {
	case !e.r.opt.Served:
		e.needs(n, "a form of web.SubmitTo, which only the server of the app takes without it")
		return nil
	case tag != "form":
		e.needs(n, "a form of web.SubmitTo inside another form or a text")
		return nil
	}
	at := e.forms[a.Key]
	e.forms[a.Key]++
	e.html.WriteString("<input type=\"hidden\"")
	e.attr("name", core.FormKey) // the first one of its form
	value := a.Key + ":" + strconv.Itoa(at)
	if t := e.r.opt.FormToken; t != "" {
		value += ":" + t
	}
	e.attr("value", value)
	e.html.WriteByte('>')
	to := &sentTo{FormAction: a}
	if s := e.sent; s != nil && s.Key == a.Key && s.At == at {
		to.was, to.answered = s.Fields, true
	}
	return to
}

// field writes the attributes of a field in form, nil for none that is sent,
// and returns its text.
func (e *emitter) field(n *core.MarkupNode, tag string, r *rule, form *sentTo) (value string) {
	f := n.Field
	if f == nil {
		return ""
	}
	value = f.Value
	typ := f.Type
	if form != nil {
		switch {
		case f.Name == "":
			e.warn(n, "a field without a Name is not sent with its form")
		case !form.Takes(f.Name):
			e.warn(n, "the request of the form has no field %q", f.Name)
		default:
			e.attr("name", f.Name)
			if f.Own {
				// The browser sends the field as it is, so it holds the number of
				// kit.NumberInput and not its text, and shows it in its own way.
				value, typ = f.Sent, "number"
				e.attr("step", "any")
			}
			// What the visitor typed, and only that: a page is not the place of
			// a secret, and what is read-only or not shown is the app's.
			if i := slices.IndexFunc(form.was, func(was core.FormField) bool { return was.Name == f.Name }); i >= 0 &&
				f.Type != "password" && !f.ReadOnly && !n.Disabled && r.display != "none" {
				value = form.was[i].Value
			}
		}
	}
	if tag == "input" {
		if _, err := strconv.ParseFloat(value, 64); typ == "number" && value != "" && err != nil {
			// A browser empties a number field with a text that is not its own
			// way to write one, such as the 1,250 of kit.NumberInput.
			e.attr("inputmode", "decimal")
		} else if typ != "" && typ != "text" {
			e.attr("type", typ)
		}
		if value != "" {
			e.attr("value", value)
		}
	} else if f.Rows > 0 {
		e.attr("rows", strconv.Itoa(f.Rows))
	}
	if f.Placeholder != "" {
		e.attr("placeholder", f.Placeholder)
	}
	if f.ReadOnly {
		e.html.WriteString(" readonly")
	}
	if f.MaxLength > 0 {
		e.attr("maxlength", strconv.Itoa(f.MaxLength))
	}
	return value
}

// activation are the events that make an element do something; the others
// of Tela's own components only refine it (a tooltip, a focus ring).
var activation = []string{"click", "dblclick", "contextmenu", "change", "beforeinput", "submit", "drop", "drag", "dragstart", "longpress"}

// handlers notes the events of n, among those given, that only a program answers.
// A link needs none: the browser follows it.
func (e *emitter) handlers(n *core.MarkupNode, events []string) {
	own := ownComponent(n.Component)
	if n.Kind == style.KindA && n.Href != "" && own || n.Disabled {
		return
	}
	var names []string
	for _, ev := range events {
		if (!own || slices.Contains(activation, ev)) && !slices.Contains(names, ev) {
			names = append(names, ev)
		}
	}
	if len(names) > 0 {
		e.needs(n, "a handler of "+strings.Join(names, ", "))
	}
}

// ownComponent reports whether a component is one of Tela's packages, whose
// effects and handlers have no purpose of their own.
func ownComponent(name string) bool {
	rest, ok := strings.CutPrefix(name, "github.com/kuronosu/tela")
	if !ok || rest == "" {
		return false
	}
	if rest[0] == '.' {
		return true
	}
	pkg, _, _ := strings.Cut(rest[1:], ".")
	switch pkg {
	case "aria", "h", "kit", "router", "internal/core":
		return true
	}
	return false
}
