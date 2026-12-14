package pdf

import (
	"bytes"
	"compress/zlib"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/gfx/gfxtest"
)

// scenePage returns the page of a scene: its logical size at 96 dpi.
func scenePage(s gfxtest.Scene) Page {
	return Page{Size: gfx.Size{W: float32(s.W) * 0.75, H: float32(s.H) * 0.75}, List: gfxtest.Build(s.Draw)}
}

// writeDoc writes pages into a document and returns its bytes.
func writeDoc(t testing.TB, opts Options, pages ...Page) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := New(&buf, opts)
	for _, p := range pages {
		if err := w.AddPage(p); err != nil {
			t.Fatalf("AddPage: %v", err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	return buf.Bytes()
}

var streamRe = regexp.MustCompile(`(?s)<<([^\n]*?)/Length (\d+)>>\nstream\n`)

// streams returns the decompressed data of every stream of a document
// written by the Writer, with its dictionary.
func streams(t testing.TB, doc []byte) (dicts []string, data [][]byte) {
	t.Helper()
	for _, m := range streamRe.FindAllSubmatchIndex(doc, -1) {
		dict := string(doc[m[2]:m[3]])
		n := 0
		for _, c := range doc[m[4]:m[5]] {
			n = n*10 + int(c-'0')
		}
		raw := doc[m[1] : m[1]+n]
		if strings.Contains(dict, "/FlateDecode") {
			r, err := zlib.NewReader(bytes.NewReader(raw))
			if err != nil {
				t.Fatalf("stream %q: %v", dict, err)
			}
			b, err := io.ReadAll(r)
			if err != nil {
				t.Fatalf("stream %q: %v", dict, err)
			}
			raw = b
		}
		dicts = append(dicts, dict)
		data = append(data, raw)
	}
	return dicts, data
}

// content returns the decompressed page content streams and forms,
// concatenated: the operators a document draws with.
func content(t testing.TB, doc []byte) string {
	dicts, data := streams(t, doc)
	var sb strings.Builder
	for i, d := range dicts {
		if strings.Contains(d, "/Subtype/Image") || strings.Contains(d, "/FunctionType") ||
			strings.Contains(d, "/ShadingType") || strings.Contains(d, "/Length1") {
			continue
		}
		sb.Write(data[i])
		sb.WriteByte('\n')
	}
	return sb.String()
}

// qpdfCheck runs qpdf --check on a document when qpdf is installed.
func qpdfCheck(t testing.TB, doc []byte) {
	t.Helper()
	if _, err := exec.LookPath("qpdf"); err != nil {
		return
	}
	name := filepath.Join(t.TempDir(), "doc.pdf")
	if err := os.WriteFile(name, doc, 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("qpdf", "--check", name).CombinedOutput()
	if err != nil || strings.Contains(string(out), "WARNING") {
		t.Errorf("qpdf --check: %v\n%s", err, out)
	}
}
