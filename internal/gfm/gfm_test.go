package gfm

import (
	"bytes"
	"fmt"
	"math/rand/v2"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	east "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/text"
)

// dump writes the tree of a document with what its nodes hold.
func dump(src []byte, n ast.Node) string {
	var b bytes.Buffer
	depth := 0
	_ = ast.Walk(n, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			depth--
			return ast.WalkContinue, nil
		}
		fmt.Fprintf(&b, "%*s%s", 2*depth, "", n.Kind())
		switch n := n.(type) {
		case *ast.Text:
			fmt.Fprintf(&b, " %q %v", n.Segment.Value(src), n.SoftLineBreak())
		case *ast.AutoLink:
			fmt.Fprintf(&b, " %s", n.URL(src))
		case *east.TableCell:
			fmt.Fprintf(&b, " %v", n.Alignment)
		case *east.TaskCheckBox:
			fmt.Fprintf(&b, " %v", n.IsChecked)
		}
		b.WriteByte('\n')
		depth++
		return ast.WalkContinue, nil
	})
	return b.String()
}

// The ported extensions give the trees of goldmark's.
func TestSameAsGoldmark(t *testing.T) {
	theirs := goldmark.New(goldmark.WithExtensions(extension.GFM)).Parser()
	for _, src := range []string{
		"# Title\n\nSome *text* with `code` and ~~gone~~, ~one~ and ~~~not~~~.\n",
		"| a | b | c | d |\n|:--|--:|:-:|---|\n| 1 | `x\\|y` | **3** |\n| 1 | 2 | 3 | 4 | 5 |\nafter\n",
		"text before\na | b\n--|--\n1 | 2\n\n| not | a table |\n| :- | - | - |\n",
		"- [ ] todo\n- [x] done\n- [X] done too\n- [y] no\n  - [ ] inner\n1. [ ] one\n",
		"see https://telaui.dev/a_(b)?q=1&amp;r=2, (www.example.com), ftp://x.org. and http://nope\n",
		"*https://a.com/x* _www.b.com_ ~http://c.dev/#f~ write to a.b+c@example.org. or a@b, a@b.c_\n",
		"[https://in.label.com](https://x.com) <https://auto.link> `https://code.com`\n",
	} {
		b := []byte(src)
		got, want := dump(b, Parser().Parse(text.NewReader(b))), dump(b, theirs.Parse(text.NewReader(b)))
		if got != want {
			t.Errorf("%q\n--- got\n%s--- want\n%s", src, got, want)
		}
	}
}

// So do documents made of the pieces of links, emphasis and definitions, in any
// order, as HTML: there a text is one, whatever its nodes.
func TestSameAsGoldmarkAtRandom(t *testing.T) {
	md := goldmark.New(goldmark.WithExtensions(extension.GFM), goldmark.WithRendererOptions(html.WithUnsafe()))
	pieces := []string{"*", "*", "**", "***", "_", "__", "~", "~~", "[", "[", "]", "]", "![", "(", ")", "](", "](u)", "](<u v>)", "](u 't')",
		"][a]", "][]", "[a]", "[b c]", "<", ">", "\\", "`", "a", "b", "c", " ", " ", "\n", "\n", "\n\n", "\n> ", "\n- ", "1. ", "# ",
		"|", "\n|-|-|\n", "`\\|`", "www.a.b", "http://x.y/", "<b>", "\u00e9", "\t", "\"", "'", "&amp;", "!", ":", "\n[a]: /u 't'\n", "\n[b\nc]: /v\n"}
	// In "<a<b>", goldmark takes the "<" that CommonMark does not.
	angles := regexp.MustCompile(`[(:]\s*<[^>]*<`)
	n := 20_000
	if testing.Short() {
		n = 2000
	}
	rnd := rand.New(rand.NewPCG(1, 2))
	for range n {
		var src []byte
		for range 1 + rnd.IntN(24) {
			src = append(src, pieces[rnd.IntN(len(pieces))]...)
		}
		if src = append(src, "\n\n[a]: /url 'title'\n[b c]: /bc\n"...); angles.Match(src) {
			continue
		}
		var got, want bytes.Buffer
		if err := md.Renderer().Render(&got, src, Parser().Parse(text.NewReader(src))); err != nil {
			t.Fatal(err)
		}
		if err := md.Convert(src, &want); err != nil {
			t.Fatal(err)
		}
		if got.String() != want.String() {
			t.Fatalf("%q\n--- got\n%s--- want\n%s", src, got.String(), want.String())
		}
	}
}

func parse(src string) ast.Node { return Parser().Parse(text.NewReader([]byte(src))) }

// count returns the nodes under root of a kind, and how many of them are in each
// other at most.
func count(root ast.Node, kind ast.NodeKind) (n, deepest int) {
	Each(root, func(c ast.Node) {
		if c.Kind() != kind {
			return
		}
		n++
		if n > 1000 && deepest > 1000 {
			return
		}
		deep := 0
		for ; c != nil; c = c.Parent() {
			if c.Kind() == kind {
				deep++
			}
		}
		deepest = max(deepest, deep)
	})
	return n, deepest
}

// Any document takes a time and a memory in proportion to its length. The first
// of these are the inputs of cmark's own test, pathological_tests.py. The limits
// are far from what each takes, 10 to 100 ms: some took minutes.
//
// The race detector is not for this test: sync.Pool then drops some of what it
// gets, on purpose, and package regexp makes its machines again for many of the
// addresses, 370 MB in place of 10.
func TestProportional(t *testing.T) {
	const size = 200_000
	rep := func(s string, n int) string { return strings.Repeat(s, n/len(s)) }
	columns := strings.Repeat("|a", 900) + "|\n" + strings.Repeat("|-", 900) + "|\n"
	stairs := func() string {
		var b strings.Builder
		for i := 0; b.Len() < size; i++ {
			b.WriteString(strings.Repeat("  ", i) + "* a\n")
		}
		return b.String()
	}
	ticks := func() string {
		var b strings.Builder
		for i := 1; b.Len() < size; i++ {
			b.WriteString("e" + strings.Repeat("`", i))
		}
		return b.String()
	}
	refs := func(n int) string {
		var b strings.Builder
		for i := 0; b.Len() < n; i++ {
			fmt.Fprintf(&b, "[^%d]", i)
		}
		b.WriteString("\n\n")
		for i := 0; b.Len() < 3*n; i++ {
			fmt.Fprintf(&b, "[^%d]: a\n", i)
		}
		return b.String()[:n]
	}
	backwards := func(n int) string {
		var defs, uses strings.Builder
		for i := 0; defs.Len()+uses.Len() < n; i++ {
			fmt.Fprintf(&defs, "[^%d]: a\n", i)
			uses.WriteString("")
		}
		for i := strings.Count(defs.String(), "\n") - 1; i >= 0 && uses.Len() < n/2; i-- {
			fmt.Fprintf(&uses, "[^%d]", i)
		}
		return defs.String() + "\n" + uses.String()
	}
	for name, src := range map[string]string{
		"footnotes":                 refs(size),
		"footnotes backwards":       backwards(size),
		"one footnote":              "[^a]: b\n\n" + rep("[^a]", size),
		"footnote openers":          "[^a]: b\n\n" + rep("[^", size),
		"footnotes in footnotes":    rep("[^a]: ", size),
		"footnotes in lists":        rep("- [^a]: ", size),
		"strong in emphasis":        rep("*a **a ", size/2) + "b" + rep(" a** a*", size/2),
		"closers":                   rep("a_ ", size),
		"openers":                   rep("_a ", size),
		"link closers":              rep("a]", size),
		"link openers":              rep("[a", size),
		"mismatched":                rep("*a_ ", size),
		"multiple of 3":             "a**b" + rep("c* ", size),
		"links and emphasis":        rep("[ a_", size),
		"[ (](":                     rep("[ (](", size),
		"![[]()":                    rep("![[]()", size),
		"brackets":                  rep("[", size/2) + "a" + rep("]", size/2),
		"quotes":                    rep("> ", size) + "a",
		"quotes without spaces":     rep(">", size) + "a",
		"stairs":                    stairs(),
		"backticks":                 ticks(),
		"destination in <":          rep("[a](<b", size),
		"destination":               rep("[a](b", size),
		"comments":                  "</" + rep("<!--", size),
		"lists and blank lines":     rep("- ", size/3) + "x" + rep("\n", size/3),
		"the same in a quote":       "> " + rep("- ", size/3) + "x\n" + rep(">\n", size/2),
		"emphasis in quotes":        rep(">", size/2) + rep("a*", size/2),
		"lists":                     rep("- ", size) + "a",
		"numbered lists":            rep("1. ", size) + "a",
		"tabs in lists":             rep("-\t", size) + "a",
		"code in lists":             strings.Repeat("- ", 20) + "```\n" + rep("\n", size) + "```",
		"many lists":                rep(strings.Repeat("- ", 40)+"a\n\nb\n\n", size),
		"images":                    rep("![", size/3) + "a" + rep("](a)", size/3),
		"one < for all":             rep("[a](<b", size) + ">)",
		"links after emphasis":      "*" + rep("[*a](b)", size),
		"emphasis in a link":        "[" + rep("*a_ ", size) + "](b)",
		"references by line":        rep("[a]\n", size),
		"labels by line":            "[" + rep("a\n", size) + "]: u",
		"definitions":               rep("[a]: u\n", size),
		"definitions of 3 lines":    rep("[a]:\nu\n'x'\n", size),
		"definitions without end":   rep("[a]: u \"\n", size),
		"definition with much text": "[a]: u '" + rep("x\n", size),
		"HTML":                      rep("x <a b='\n", size),
		"addresses":                 rep("(http://a.a", size),
		"escaped pipes":             "|a|\n|-|\n" + rep("|`\\|`|\n", size),
		"escaped pipes in a cell":   "|a|\n|-|\n|" + rep("`\\|` ", size) + "|\n",
		"a table with short rows":   columns + rep("a\n", size),
		"a table with empty rows":   columns + rep("|\n", size),
		"tables":                    rep(strings.Repeat("|a", 30)+"|\n"+strings.Repeat("|-", 30)+"|\na\n\n", size),
		"a wide table":              rep("|a", size/3) + "|\n" + rep("|-", size/3) + "|\n" + rep("a\n", size/3),
	} {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		start := time.Now()
		doc := parse(src)
		took := time.Since(start)
		runtime.ReadMemStats(&after)
		nodes := 0
		Each(doc, func(ast.Node) { nodes++ })
		if made := after.TotalAlloc - before.TotalAlloc; took > 5*time.Second || made > 1000*size || nodes > 2*size {
			t.Errorf("%s: %v, %d MB, %d nodes for %d bytes", name, took, made>>20, nodes, len(src))
		}
		for _, kind := range []ast.NodeKind{ast.KindList, ast.KindBlockquote} {
			if _, deep := count(doc, kind); deep > maxBlocks {
				t.Errorf("%s: %d of %v in each other", name, deep, kind)
			}
		}
	}
}

// What is within the limits is as it was, and what is beyond is text.
func TestLimits(t *testing.T) {
	quotes := func(n int) string { return strings.Repeat("> ", n) + "a" }
	if _, deep := count(parse(quotes(maxBlocks)), ast.KindBlockquote); deep != maxBlocks {
		t.Errorf("%d quotes, want %d", deep, maxBlocks)
	}
	doc := parse(quotes(maxBlocks+2) + "\n\nb\n\n- c")
	if _, deep := count(doc, ast.KindBlockquote); deep != maxBlocks || doc.ChildCount() != 3 {
		t.Errorf("%d quotes and %d blocks, want %d and 3", deep, doc.ChildCount(), maxBlocks)
	}
	if s := dump([]byte(quotes(maxBlocks+2)), parse(quotes(maxBlocks+2))); !strings.Contains(s, `"> >"`) {
		t.Errorf("no text in\n%s", s)
	}
	// A list that is at the limit still has its items, and ends as any other.
	src := strings.Repeat("- ", maxBlocks) + "a\n- b\n1. c\n"
	if n, deep := count(parse(src), ast.KindList); deep != maxBlocks/2 || n != maxBlocks/2+1 {
		t.Errorf("%d lists, %d in each other", n, deep)
	}
	// Twenty blank lines in a list are nothing.
	if n, _ := count(parse("- a\n"+strings.Repeat("\n", 5000)+"  b\n"), ast.KindParagraph); n != 2 {
		t.Errorf("%d paragraphs", n)
	}

	link := func(n int) string { return "[a](" + strings.Repeat("(", n) + "b" + strings.Repeat(")", n) + ")" }
	for n, want := range map[int]int{1: 1, maxParentheses: 1, maxParentheses + 1: 0} {
		if got, _ := count(parse(link(n)), ast.KindLink); got != want {
			t.Errorf("%d parentheses: %d links", n, got)
		}
	}
	if got, _ := count(parse("[a](<b<c>)"), ast.KindLink); got != 0 {
		t.Error(`"<" in a destination between "<" and ">"`)
	}

	// The references of a document add no more than its length, or 100 KB.
	target := strings.Repeat("u", 1000)
	for uses, want := range map[int]int{50: 50, minReferred / 1000: 100, 200: 100} {
		if got, _ := count(parse("[a]: "+target+"\n\n"+strings.Repeat("[a] ", uses)), ast.KindLink); got != want {
			t.Errorf("%d references of %d bytes: %d links, want %d", uses, len(target), got, want)
		}
	}

	table := func(cols, rows int) string {
		return strings.Repeat("|a", cols) + "|\n" + strings.Repeat("|-", cols) + "|\n" + strings.Repeat("|b|\n", rows)
	}
	for _, c := range []struct{ cols, rows, cells int }{
		{10, 100, 10 + 100*10}, // 900 empty cells
		{11, 100, 11 + 100*11},
		{101, 100, 101 + 10*101 + 90}, // the first 10 rows, and the cells that the others have
		{maxColumns, 1, 2 * maxColumns},
		{maxColumns + 1, 1, 0},
	} {
		if got, _ := count(parse(table(c.cols, c.rows)), east.KindTableCell); got != c.cells {
			t.Errorf("%d columns and %d rows: %d cells, want %d", c.cols, c.rows, got, c.cells)
		}
	}
}

// Footnotes give the tree of goldmark's, and no definition is in another one:
// goldmark loses both.
func TestFootnotes(t *testing.T) {
	theirs := goldmark.New(goldmark.WithExtensions(extension.GFM, extension.Footnote)).Parser()
	for _, src := range []string{
		"a[^1] b[^x] a[^1] ![^x] [^none]\n\n[^x]: *two*\n    more\n[^1]: one\n\nafter\n",
		"a[^1]\n\n> [^1]: in a quote\n",
		"[^1]:\n    ```\n    code\n    ```\n[^2]: unused\n\nx[^1]\n",
		"- a[^1]\n\n  [^1]: in a list\n",
		"no notes [^1] here\n",
	} {
		b := []byte(src)
		got, want := dump(b, Parser().Parse(text.NewReader(b))), dump(b, theirs.Parse(text.NewReader(b)))
		if got != want {
			t.Errorf("%q\n--- got\n%s--- want\n%s", src, got, want)
		}
	}

	doc := parse("a[^a] b[^b]\n\n[^a]: [^b]: x y\n[^b]: z\n")
	if n, deep := count(doc, east.KindFootnote); n != 2 || deep != 1 {
		t.Errorf("%d footnotes, %d in each other", n, deep)
	}
	// A reference in a note that nothing refers to has no link back.
	doc = parse("a[^a]\n\n[^a]: one\n[^b]: two[^a]\n")
	if n, _ := count(doc, east.KindFootnoteBacklink); n != 1 {
		t.Errorf("%d links back, want 1", n)
	}
	// As in cmark-gfm, a label has no case, and its spaces are one.
	doc = parse("x[^Note] y[^NOTE  a] z[^stra\u00dfe]\n\n[^note]: one\n[^NOTE]: two\n[^note A]: three\n[^STRASSE]: four\n")
	if notes, _ := count(doc, east.KindFootnote); notes != 3 {
		t.Errorf("%d footnotes, want 3", notes)
	}
	if n, _ := count(doc, east.KindFootnoteLink); n != 3 {
		t.Errorf("%d references, want 3", n)
	}
}
