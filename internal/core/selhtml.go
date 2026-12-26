package core

import (
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/style"
	"github.com/kuronosu/tela/internal/text"
)

// The static selection as HTML (ADR-433), which a copy and a drag carry
// besides its plain text (selectedText): what Chromium's CreateMarkup writes,
// with less. The elements that a role says keep their tag (headings,
// paragraphs, lists, tables, quotes, code, links); the containers that only lay
// out leave none, and a paragraph without a role is a div. An element that
// holds the whole selection is written only when its text means it (a heading,
// a link, the list of the items selected), as Chromium does: a word of a
// paragraph is not a paragraph.
//
// Weight, italics, underline and strike are written where the tags do not say
// them. A color is, unless it is the text color of the theme or the app; one
// that a white page would not show goes with the background behind it, or not
// at all. Left out, unlike in Chromium: sizes and families, which are those of
// a UI and not of the document that takes the text, and pictures.

// selData returns the selection as a copy or a drag carries it, nil when it has
// no text: the plain text first.
func (t *Tree) selData() platform.Data {
	txt := t.selectedText()
	if txt == "" {
		return nil
	}
	d := platform.TextData(txt)
	if h := t.selectedHTML(); h != "" {
		if t.flavor != platform.FlavorWindows {
			// Programs of Linux and macOS read text/html as Latin-1 without it;
			// Windows' format is UTF-8 by definition. Chromium does the same.
			h = `<meta http-equiv="content-type" content="text/html; charset=utf-8">` + h
		}
		d = append(d, platform.DataEntry{Type: platform.MIMEHTML, Bytes: []byte(h)})
	}
	return d
}

// selHTML writes the HTML of the selection: the elements that are open, and the
// text as the walk of the range gives it.
type selHTML struct {
	t     *Tree
	sb    strings.Builder
	stack []selOpen
	nl    bool // a block ended since the last text
	// whole are the elements and the paragraph boxes that hold the whole
	// selection, true for those that are written all the same.
	whole map[any]bool
	tags  map[*Element]string
	plain [3]string // the colors that are not written
}

// selKey is an element around a text or, with bx, a paragraph box: of el or an
// anonymous one in it. in says that it is inside a paragraph.
type selKey struct {
	el *Element
	bx *Box
	in bool
}

// anon reports whether k is an anonymous paragraph box of its element.
func (k selKey) anon() bool { return k.bx != nil && k.bx != k.el.box }

// selOpen is an open element: its tag, "" for one that is not written.
type selOpen struct {
	key        selKey
	tag, close string
	// line says that only the elements of a line of text may be in it, and
	// filled that something was put in it.
	line, filled bool
	st           selStyle
}

// selStyle is how a text looks where it is pasted; a color is "" for that of
// the document.
type selStyle struct {
	weight                      float32
	italic, under, strike, keep bool // keep: white space
	color                       string
}

// selectedHTML returns the HTML of the selection, "" when it is empty.
func (t *Tree) selectedHTML() string {
	s := &t.tsel
	if !s.active() || s.anchor == s.focus || !t.posValid(s.anchor, s.root) || !t.posValid(s.focus, s.root) {
		return ""
	}
	start, end := t.selOrdered()
	w := selHTML{t: t, whole: map[any]bool{}, tags: map[*Element]string{}}
	if th := t.parserBase.Theme(); th != nil {
		light, _ := th.TokenColor("foreground", false)
		dark, _ := th.TokenColor("foreground", true)
		w.plain = [3]string{light.String(), dark.String()}
	}
	if t.rootBox.cs != nil {
		w.plain[2] = t.rootBox.cs.Text.Color.String()
	}
	w.findWhole(start, end)
	t.walkRange(start, end, func(bx *Box, a, b text.Cursor, nl int) bool {
		if !selectableBox(bx) {
			return false
		}
		w.nl = w.nl || nl > 0
		w.para(bx, text.NewSelection(a, b))
		return true
	}, nil)
	w.pop(0)
	return w.sb.String()
}

// para writes the part sel of the text of paragraph box bx.
func (w *selHTML) para(bx *Box, sel text.Selection) {
	part, _ := w.t.selParts(bx)
	tg := bx.para.targets
	var run strings.Builder
	at := -1 // the target of run
	flush := func() {
		if run.Len() > 0 {
			el := bx.owner
			if at < len(tg) {
				el = tg[at].el
			}
			w.text(bx, el, run.String())
			run.Reset()
		}
	}
	bx.para.lay.RenderedRunes(sel, func(off int, r rune) {
		if part != nil && part(off) < 0 {
			return
		}
		if i := at; i < 0 || i < len(tg) && off >= tg[i].end || i > 0 && off < tg[i-1].end {
			i, _ = slices.BinarySearchFunc(tg, off+1, func(p paraTarget, off int) int { return p.end - off })
			if i != at {
				flush()
				at = i
			}
		}
		run.WriteRune(r)
	})
	flush()
}

// chain returns the elements and paragraph boxes around the text of el in
// paragraph box bx, the outermost first, up to the root of the selection.
func (w *selHTML) chain(bx *Box, el *Element) []selKey {
	if el == nil || !el.mounted {
		el = bx.owner
	}
	var ks []selKey
	for p, e := bx, el; e != nil; e = e.styleParent() {
		if p != nil && e == p.owner {
			q := p.parent
			for q != nil && !paraBox(q) {
				q = q.parent
			}
			k := selKey{el: e, bx: p, in: q != nil}
			ks = append(ks, k)
			if k.anon() {
				ks = append(ks, selKey{el: e, in: q != nil})
			}
			p = q
		} else {
			ks = append(ks, selKey{el: e, in: p != nil})
		}
		if e.box == w.t.tsel.root {
			break
		}
	}
	slices.Reverse(ks)
	return ks
}

// findWhole finds the elements around the whole selection, and which of them
// are written (Chromium's HighestAncestorToWrapMarkup).
func (w *selHTML) findWhole(start, end selPos) {
	a := w.chain(start.bx, selPosElement(start))
	b := w.chain(end.bx, selPosElement(end))
	n := 0
	for n < len(a) && n < len(b) && a[n] == b[n] {
		n++
	}
	cut := false // in an item or a cell, of which there is only this one
	for i := n - 1; i >= 0; i-- {
		k := a[i]
		if k.bx != nil {
			w.whole[k.bx] = false
		}
		if k.anon() {
			continue
		}
		keep := false
		switch tag := w.tag(k.el); tag {
		case "li", "td", "th":
			cut = true
		case "ul", "table":
			keep, cut = !cut, true
		case "tr":
			keep = !cut
		case "", "p", "blockquote", "caption":
		default:
			keep = true
		}
		w.whole[k.el] = keep
	}
}

// selRoleTags are the tags of the roles, but for headings, code and links.
var selRoleTags = map[string]string{
	"paragraph": "p", "blockquote": "blockquote", "strong": "strong", "emphasis": "em", "deletion": "del", "insertion": "ins",
	"subscript": "sub", "superscript": "sup", "list": "ul", "listitem": "li", "table": "table", "grid": "table", "treegrid": "table",
	"row": "tr", "cell": "td", "gridcell": "td", "columnheader": "th", "rowheader": "th", "caption": "caption",
}

// selBlocks are the tags that a line of text cannot hold.
var selBlocks = []string{"p", "blockquote", "ul", "li", "table", "tr", "td", "th", "caption", "pre", "h1", "h2", "h3", "h4", "h5", "h6"}

// tag returns the tag that the role of el asks for, or "".
func (w *selHTML) tag(el *Element) string {
	tag, ok := w.tags[el]
	if ok {
		return tag
	}
	switch role, _ := w.t.semRole(el); role {
	case "heading":
		n := 2
		if k := el.box.kind; k >= style.KindH1 && k <= style.KindH6 {
			n = int(k-style.KindH1) + 1
		} else if a := el.node.d.aria; a != nil && a.level > 0 {
			n = min(int(a.level), 6)
		}
		tag = "h" + strconv.Itoa(n)
	case "code":
		tag = "code"
		if el.box.inPara == nil && el.box.cs != nil && keepsSpaces(el.box.cs) {
			tag = "pre"
		}
	case "link":
		if selHref(el.node.d.href) {
			tag = "a"
		}
	default:
		tag = selRoleTags[role]
	}
	w.tags[el] = tag
	return tag
}

// selHref reports whether another program can open the link s: not a page of
// this app, nor what runs code.
func selHref(s string) bool {
	u, err := url.Parse(s)
	return err == nil && slices.Contains([]string{"http", "https", "mailto", "tel", "sms"}, u.Scheme)
}

// keepsSpaces reports whether white space is not collapsed.
func keepsSpaces(cs *style.ComputedStyle) bool {
	ws := cs.Text.WhiteSpace
	return ws == text.WhiteSpacePre || ws == text.WhiteSpacePreWrap || ws == text.WhiteSpaceBreakSpaces
}

// pop closes the open elements but the first n.
func (w *selHTML) pop(n int) {
	for i := len(w.stack) - 1; i >= n; i-- {
		w.sb.WriteString(w.stack[i].close)
	}
	w.stack = w.stack[:n]
}

// text writes s, a text of el in paragraph box bx.
func (w *selHTML) text(bx *Box, el *Element, s string) {
	ks := w.chain(bx, el)
	n := 0
	for n < len(ks) && n < len(w.stack) && ks[n] == w.stack[n].key {
		n++
	}
	w.pop(n)
	if w.nl && n > 0 && w.stack[n-1].line {
		w.sb.WriteString("<br>")
	}
	w.nl = false
	for _, k := range ks[n:] {
		w.open(k)
	}
	pre := false
	for _, o := range w.stack {
		pre = pre || o.tag == "pre"
	}
	s = selEscaper.Replace(s)
	if !pre {
		s = strings.ReplaceAll(s, "\n", "<br>")
	}
	w.sb.WriteString(s)
}

var selEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "\r", "", "\x00", "\uFFFD")

// open opens k in what is open.
func (w *selHTML) open(k selKey) {
	o := selOpen{key: k, st: selStyle{weight: 400}}
	if n := len(w.stack); n > 0 {
		o.st, o.line = w.stack[n-1].st, w.stack[n-1].line
	}
	var in *selOpen // the innermost one with a tag
	for i := len(w.stack) - 1; i >= 0 && in == nil; i-- {
		if w.stack[i].tag != "" {
			in = &w.stack[i]
		}
	}
	parent := ""
	if in != nil {
		parent = in.tag
	}

	tag := ""
	if !k.anon() {
		tag = w.tag(k.el)
	}
	keep, whole := w.whole[k.el]
	if k.anon() {
		keep, whole = w.whole[k.bx]
	}
	switch {
	case whole && !keep,
		o.line && slices.Contains(selBlocks, tag),
		tag == "li" && parent != "ul",
		(tag == "tr" || tag == "caption") && parent != "table",
		(tag == "td" || tag == "th") && parent != "tr":
		tag = ""
	}
	if tag == "" && k.bx != nil && !whole && !o.line {
		if !slices.Contains([]string{"li", "td", "th"}, parent) || in.filled {
			tag = "div"
		}
	}
	begin, end := "", ""
	if tag != "" || k.bx != nil {
		// What a list, a table and a row hold.
		switch {
		case parent == "ul" && tag != "li":
			begin, end = "<li>", "</li>"
		case parent == "table" && tag != "tr" && tag != "caption":
			begin, end = "<tr><td>", "</td></tr>"
		case parent == "tr" && tag != "td" && tag != "th":
			begin, end = "<td>", "</td>"
		}
		if begin != "" && tag == "div" {
			tag = ""
		}
		if in != nil {
			in.filled = true
		}
	}

	switch tag {
	case "h1", "h2", "h3", "h4", "h5", "h6", "th", "strong":
		o.st.weight = 700
	case "em":
		o.st.italic = true
	case "del":
		o.st.strike = true
	case "ins":
		o.st.under = true
	case "pre":
		o.st.keep = true
	}
	var css, wrap []string
	attrs := ""
	cs := k.el.box.cs
	if (k.in || k.bx != nil) && cs != nil && tag != "a" {
		css, wrap = w.style(k.el, cs, &o.st)
		if k.bx != nil && tag != "" && cs.Text.Direction == text.DirectionRTL {
			attrs = ` dir="rtl"`
		}
	}
	if a := k.el.node.d.aria; a != nil && (tag == "td" || tag == "th") {
		if a.colSpan > 1 {
			attrs += ` colspan="` + strconv.Itoa(int(a.colSpan)) + `"`
		}
		if a.rowSpan > 1 {
			attrs += ` rowspan="` + strconv.Itoa(int(a.rowSpan)) + `"`
		}
	}
	if tag == "a" {
		// It looks as the links of the document that takes it.
		attrs = ` href="` + selEscaper.Replace(k.el.node.d.href) + `"`
		o.st.under = true
		if cs != nil {
			o.st.color = w.color(cs)
		}
	}
	names := wrap
	if tag != "" {
		names = append([]string{tag}, wrap...)
	} else if len(css) > 0 && len(wrap) == 0 {
		names = []string{"span"}
	}
	for i, n := range names {
		begin += "<" + n
		if i == 0 {
			begin += attrs
		}
		if i == 0 && len(css) > 0 {
			begin += ` style="` + strings.Join(css, ";") + `"`
		}
		begin += ">"
		if n == "pre" {
			begin += "<code>"
			end = "</code></pre>" + end
		} else {
			end = "</" + n + ">" + end
		}
	}
	w.sb.WriteString(begin)
	o.tag, o.close = tag, end
	o.line = o.line || k.bx != nil || tag != "" && tag[0] == 'h' || slices.Contains([]string{"p", "pre", "code", "strong", "em", "del", "ins", "sub", "sup"}, tag)
	w.stack = append(w.stack, o)
}

// style returns the declarations and the elements that make a text that looks
// as st look as cs says, for el, and updates st.
func (w *selHTML) style(el *Element, cs *style.ComputedStyle, st *selStyle) (css, wrap []string) {
	x := &cs.Text
	if x.FontWeight >= 600 && st.weight < 600 {
		wrap, st.weight = append(wrap, "b"), 700
	}
	if x.FontWeight != st.weight {
		css, st.weight = append(css, "font-weight:"+strconv.FormatFloat(float64(x.FontWeight), 'f', -1, 32)), x.FontWeight
	}
	if italic := x.FontStyle != text.StyleNormal; italic != st.italic {
		if italic {
			wrap = append(wrap, "i")
		} else {
			css = append(css, "font-style:normal")
		}
		st.italic = italic
	}
	if x.Decoration.Lines&text.DecorationUnderline != 0 && !st.under {
		wrap, st.under = append(wrap, "u"), true
	}
	if x.Decoration.Lines&text.DecorationLineThrough != 0 && !st.strike {
		wrap, st.strike = append(wrap, "s"), true
	}
	if c := w.color(cs); c != st.color {
		if l, _, _ := x.Color.ToOklab(); l < 0.8 {
			css, st.color = append(css, "color:"+cssColor(x.Color)), c
		} else if bg, ok := backgroundOf(el); ok {
			css, st.color = append(css, "color:"+cssColor(x.Color), "background-color:"+cssColor(bg)), c
		}
	}
	if keepsSpaces(cs) && !st.keep {
		css, st.keep = append(css, "white-space:pre-wrap"), true
	}
	return css, wrap
}

// color returns the color of the text of cs, "" for one that is not written.
func (w *selHTML) color(cs *style.ComputedStyle) string {
	c := cs.Text.Color
	if s := c.String(); c.A > 0 && !slices.Contains(w.plain[:], s) {
		return s
	}
	return ""
}

// cssColor writes c as every program reads it.
func cssColor(c gfx.Color) string {
	if c.NRGBA8().A == 255 {
		return c.String()
	}
	n := c.NRGBA8()
	return "rgba(" + strconv.Itoa(int(n.R)) + "," + strconv.Itoa(int(n.G)) + "," + strconv.Itoa(int(n.B)) + "," + strconv.FormatFloat(float64(c.A), 'f', 2, 32) + ")"
}

// backgroundOf returns the opaque color behind the text of el, and whether an
// element has one.
func backgroundOf(el *Element) (gfx.Color, bool) {
	for ; el != nil; el = el.styleParent() {
		if cs := el.box.cs; cs != nil && cs.BackgroundColor.IsOpaque() {
			return cs.BackgroundColor, true
		}
	}
	return gfx.Color{}, false
}
