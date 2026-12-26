package kit_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/kit"
)

// mdLong is a document of n blocks at its top: headings, paragraphs with
// emphasis, code and links, lists, code blocks, quotes and tables.
func mdLong(n int) string {
	var b strings.Builder
	for i := range n {
		switch i % 10 {
		case 0:
			fmt.Fprintf(&b, "## Section %d\n\n", i/10)
		case 4:
			fmt.Fprintf(&b, "- First item of %d\n- Second item with `code`\n- Third item\n\n", i)
		case 6:
			fmt.Fprintf(&b, "```go\nfunc f%d() int {\n\treturn %d\n}\n```\n\n", i, i)
		case 8:
			fmt.Fprintf(&b, "| Name | Value |\n|---|--:|\n| a%d | 1 |\n| b | 2 |\n\n", i)
		case 9:
			b.WriteString("> A quote of one line.\n\n")
		default:
			fmt.Fprintf(&b, "Paragraph %d has some *emphasis*, a bit of `code`, a [link](https://example.com/%d) and enough words to go on to a second line in a column of a common width, as the text of a manual does.\n\n", i, i)
		}
	}
	return b.String()
}

// mdPage is a document in a page that scrolls.
type mdPage struct{ source string }

func (p mdPage) Build() tela.Node {
	return h.Div(h.Class("h-[700px] w-[1000px] overflow-y-auto"), perfHeader{},
		h.Div(h.Class("mx-auto max-w-2xl p-6"), kit.Markdown{Source: p.source}))
}

// BenchmarkMarkdownLong measures the first frame of a document (mount-ms,
// with its raster) and what the next ones cost.
func BenchmarkMarkdownLong(b *testing.B) {
	for _, n := range []int{100, 500, 1000, 5000} {
		page := mdPage{mdLong(n)}
		b.Run(fmt.Sprintf("blocks=%d/mount", n), func(b *testing.B) {
			var total float64
			for range b.N {
				_, mount := newPerfRig(b, page)
				total += float64(mount.Microseconds()) / 1000
			}
			b.ReportMetric(total/float64(b.N), "mount-ms")
		})
	}
	page := mdPage{mdLong(5000)}
	for _, op := range []string{"bump", "scroll"} {
		b.Run("blocks=5000/"+op, func(b *testing.B) {
			r, _ := newPerfRig(b, page)
			var pipe, ras float64
			b.ResetTimer()
			for i := range b.N {
				switch op {
				case "bump":
					perfBump(i + 1)
				case "scroll":
					r.tree.HandleScroll(platform.ScrollEvent{Pos: platform.Point{X: 500, Y: 300}, Delta: platform.Point{Y: 40}, Phase: platform.ScrollPhaseUpdate, Time: r.now})
				}
				p, s := r.frame()
				pipe, ras = pipe+float64(p.Microseconds())/1000, ras+float64(s.Microseconds())/1000
			}
			b.ReportMetric(pipe/float64(b.N), "pipeline-ms")
			b.ReportMetric(ras/float64(b.N), "raster-ms")
		})
	}
}
