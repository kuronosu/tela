package core

import (
	"strings"
	"testing"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/style"
	"github.com/kuronosu/tela/internal/text"
)

// Tests of the static selection as HTML (selhtml.go, ADR-433).

func TestSelectedHTML(t *testing.T) {
	h3 := func(kids ...Child) Node { return Primitive(style.KindH3, kids...) }
	role := func(r string, kids ...Child) Node { return div(append([]Child{Role(r)}, kids...)...) }
	for _, c := range []struct {
		name string
		in   Node
		want string
	}{
		{"paragraphs", div(p(Text("One")), div(Text("Two"))), `<p>One</p><div>Two</div>`},
		{"one paragraph is its text", div(p(Text("One"))), `One`},
		{"escaped", div(p(Text(`<b a="1">&`))), `&lt;b a=&quot;1&quot;&gt;&amp;`},
		{"headings", div(h1(Class("font-bold"), Text("A")), h3(Text("B")), div(Role("heading"), AriaLevel(4), Class("font-semibold"), Text("C"))),
			`<h1>A</h1><h3 style="font-weight:400">B</h3><h4 style="font-weight:600">C</h4>`},
		{"a heading alone", div(h1(Class("font-bold"), Text("A"))), `<h1>A</h1>`},
		{"text styles", div(p(Text("a "), strong(Class("font-bold"), Text("b")), Text(" "), em(Class("italic"), Text("c")), Text(" "),
			span(Class("font-semibold"), Text("d")), span(Class("italic"), Text("e")), span(Class("underline"), Text("f")),
			span(Class("line-through"), Text("g")), span(Class("font-medium"), Text("h")))),
			`a <strong>b</strong> <em>c</em> <b style="font-weight:600">d</b><i>e</i><u>f</u><s>g</s><span style="font-weight:500">h</span>`},
		{"colors", div(p(Class("text-foreground"), Text("a"), span(Class("text-[#dc2626]"), Text("b"), span(Class("text-foreground"), Text("c")))), p(Class("text-[#123456]/50"), Text("d"))),
			`<p>a<span style="color:#dc2626">b<span style="color:#0a0a0a">c</span></span></p><p style="color:rgba(18,52,86,0.50)">d</p>`},
		{"light text", div(p(Class("text-white"), Text("a")), p(Class("bg-[#112233] text-white"), Text("b"))),
			`<p>a</p><p style="color:#ffffff;background-color:#112233">b</p>`},
		{"links", div(p(anchor(Href("https://x.example/?a=1&b"), Class("text-[#0000ff] underline"), Text("x")), anchor(Href("/page"), Text("y")), anchor(Href("javascript:z()"), Text("z")))),
			`<a href="https://x.example/?a=1&amp;b">x</a>yz`},
		{"code", div(p(Text("run "), code(Text("go"))), code(Class("block whitespace-pre"), Text("a  b\n\tc"))),
			"<p>run <code>go</code></p><pre><code>a  b\n\tc</code></pre>"},
		{"kept white space", div(p(Class("whitespace-pre-line"), Text("a\nb")), p(Class("whitespace-pre-wrap"), Text("a  b"))),
			`<p>a<br>b</p><p style="white-space:pre-wrap">a  b</p>`},
		{"lists", role("list", role("listitem", span(Class("select-none"), Text("*")), Text("One")), role("listitem", div(Text("Two")), role("list", role("listitem", Text("Three"))))),
			`<ul><li>One</li><li>Two<ul><li>Three</li></ul></li></ul>`},
		{"an item alone", div(role("list", role("listitem", Text("One")))), `One`},
		{"an item without its list", div(role("listitem", Text("One")), p(Text("Two"))), `<div>One</div><p>Two</p>`},
		{"tables", role("table", role("rowgroup", role("row", role("columnheader", Class("font-bold"), Text("H")), role("columnheader", Class("font-medium"), Text("I")))),
			role("rowgroup", role("row", div(Role("cell"), AriaColSpan(2), div(Text("1")), div(Text("2"))))), Text("after")),
			`<table><tr><th>H</th><th style="font-weight:500">I</th></tr><tr><td colspan="2">1<div>2</div></td></tr><tr><td>after</td></tr></table>`},
		{"a block in a line", div(p(Text("a"), span(Class("inline-block"), div(Text("b")), div(Text("c"))), Text("d")), p(Text("e"))),
			`<p>a<br>b<br>c<br>d</p><p>e</p>`},
		{"quote, deleted", div(role("blockquote", p(Text("a")), p(Text("b"))), p(span(Role("deletion"), Class("line-through"), Text("c")))),
			`<blockquote><p>a</p><p>b</p></blockquote><p><del>c</del></p>`},
		{"right to left", div(Dir("rtl"), p(Text("a")), p(Text("b"))), `<p dir="rtl">a</p><p dir="rtl">b</p>`},
		{"hidden and not selectable", div(p(Text("a"), span(Class("select-none"), Text("b")), span(Class("invisible"), Text("c"))), p(Class("hidden"), Text("d")), p(Text("e"))),
			`<p>a</p><p>e</p>`},
	} {
		tr := newTestTree(t, 600, 600, c.in, nil)
		tr.Frame()
		tr.selectAll()
		if got := tr.selectedHTML(); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.name, got, c.want)
		}
	}
}

// A part of the text: what is around both ends is not written, but for what the
// text means there.
func TestSelectedHTMLPart(t *testing.T) {
	tr := newTestTree(t, 600, 600, div(
		p(Key("p"), Class("text-[#dc2626]"), Text("Hello brave world")),
		p(Key("q"), anchor(Href("https://x.example"), Text("see "), strong(Class("font-bold"), Text("this page")))),
		div(Role("list"), div(Role("listitem"), Key("1"), Text("One")), div(Role("listitem"), Key("2"), Text("Two")))), nil)
	tr.Frame()
	for _, c := range []struct {
		from, to any
		a, b     int
		want     string
	}{
		{"p", "p", 6, 11, `<span style="color:#dc2626">brave</span>`},
		{"q", "q", 5, 8, `<a href="https://x.example"><strong>his</strong></a>`},
		{"1", "2", 1, 2, `<ul><li>ne</li><li>Tw</li></ul>`},
		{"2", "2", 1, 3, `wo`},
		{"q", "1", 9, 2, `<p><a href="https://x.example"><strong>page</strong></a></p><ul><li>On</li></ul>`},
	} {
		tr.setSel(tr.rootBox, selPos{paraOf(t, tr, c.from), text.Cursor{Offset: c.a}}, selPos{paraOf(t, tr, c.to), text.Cursor{Offset: c.b}})
		if got := tr.selectedHTML(); got != c.want {
			t.Errorf("%v %d to %v %d:\n got %s\nwant %s", c.from, c.a, c.to, c.b, got, c.want)
		}
	}
}

// A copy and a drag carry the plain text, first, and the HTML; a field takes
// the text.
func TestTextSelCopiesHTML(t *testing.T) {
	x := newKeys(t, div(twoParas(), Primitive(style.KindInput, Key("in"), Class("w-40"))), 400, 200)
	tr := x.tree()
	x.drag(textAt(t, tr, "a", 6, 0), textAt(t, tr, "b", 6, 0))
	x.ctrl("c", 0)
	d := x.b.ClipboardData()
	if got, _ := d.Text(); got != "brave world\nSecond" || len(d) != 2 || d[0].Type != platform.MIMEText {
		t.Fatalf("copied %q, types %v", got, d.Types())
	}
	const want = "<p>brave world</p><p>Second</p>"
	if got, _ := d.Get(platform.MIMEHTML); !strings.HasSuffix(string(got), ">"+want) || !strings.HasPrefix(string(got), "<meta ") {
		t.Errorf("copied the HTML %s", got)
	}
	at := textAt(t, tr, "a", 8, 0)
	x.send(move(at.X, at.Y), down(at.X, at.Y), moveHeld(at.X+20, at.Y+10))
	info, ok := x.b.Drag()
	if !ok || info.Data.Types()[0] != platform.MIMEText || !info.Data.Has(platform.MIMEHTML) {
		t.Errorf("dragged %v", info.Data.Types())
	}
}

// OnSelectionDragStart bubbles from the text pressed, changes what a drag of
// the selection carries, and cancels it.
func TestSelectionDragStart(t *testing.T) {
	var log []string
	cancel := true
	x := newKeys(t, div(
		On("selectiondragstart", func(e DragEvent) {
			log = append(log, e.DataTransfer.Text())
			if cancel {
				e.PreventDefault()
			} else {
				e.DataTransfer.ClearData("text/html")
				e.DataTransfer.SetText("mine")
			}
		}),
		div(twoParas())), 400, 200)
	tr := x.tree()
	from, to := textAt(t, tr, "a", 6, 0), textAt(t, tr, "b", 6, 0)
	press := func() {
		x.drag(from, to)
		at := textAt(t, tr, "a", 8, 0)
		x.send(move(at.X, at.Y), down(at.X, at.Y), moveHeld(at.X+3, at.Y), moveHeld(to.X, to.Y))
	}
	press()
	if _, ok := x.b.Drag(); ok || len(log) != 1 || log[0] != "brave world\nSecond" {
		t.Fatalf("the drag was not cancelled: %q", log)
	}
	if got, want := tr.SelectedText(), "ave world\nSecond"; got != want {
		t.Errorf("the press of a cancelled drag selected %q, want %q", got, want)
	}
	x.send(up(to.X, to.Y))
	cancel = false
	press()
	info, ok := x.b.Drag()
	if got, _ := info.Data.Text(); !ok || got != "mine" || len(info.Data) != 1 {
		t.Errorf("dragged %q, types %v", got, info.Data.Types())
	}
}
