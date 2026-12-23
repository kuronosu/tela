package gfm

import (
	"bytes"
	"fmt"
	"testing"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	east "github.com/yuin/goldmark/extension/ast"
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
