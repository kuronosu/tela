package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kuronosu/tela/internal/gfx/pdf/pdftest"
)

func TestParseSnapshotPDF(t *testing.T) {
	got, err := parseSnapshotArgs([]string{"--pdf", "out.pdf", "--dark", "pkg"})
	if err != nil || got.PDF != "out.pdf" || !got.Dark || got.Pkg != "pkg" {
		t.Errorf("got %+v, %v", got, err)
	}
	for _, args := range [][]string{
		{"--pdf", "out.pdf", "-o", "a.png", "pkg"},
		{"--pdf", "out.pdf", "--film", "100ms", "pkg"},
	} {
		if _, err := parseSnapshotArgs(args); err == nil || !strings.Contains(err.Error(), "--pdf alone") {
			t.Errorf("%v: error = %v, want one about --pdf alone", args, err)
		}
	}
	// The flags of the window's image do nothing on paper, also with their
	// default values.
	for _, args := range [][]string{
		{"--pdf", "out.pdf", "--size", "400x300", "pkg"},
		{"--pdf", "out.pdf", "--scale", "2", "pkg"},
		{"pkg", "--scale=1", "--pdf=out.pdf"},
	} {
		if _, err := parseSnapshotArgs(args); err == nil || !strings.Contains(err.Error(), "without --size or --scale") {
			t.Errorf("%v: error = %v, want one about --size and --scale", args, err)
		}
	}
	for _, args := range [][]string{{"--pdf=", "pkg"}, {"--pdf", "", "-o", "a.png", "pkg"}} {
		if _, err := parseSnapshotArgs(args); err == nil || !strings.Contains(err.Error(), "empty --pdf") {
			t.Errorf("%v: error = %v, want one about the empty --pdf", args, err)
		}
	}
}

// tela snapshot --pdf writes the screen as a PDF document: its text is
// text, light unless --dark.
func TestSnapshotPDF(t *testing.T) {
	skipShort(t)
	t.Parallel()
	for _, dark := range []bool{false, true} {
		out := filepath.Join(t.TempDir(), "screen.pdf")
		args := []string{"snapshot", "--pdf", out, "./testdata/preview"}
		if dark {
			args = append(args[:1], append([]string{"--dark"}, args[1:]...)...)
		}
		var stdout, stderr bytes.Buffer
		if code := run(args, &stdout, &stderr); code != 0 {
			t.Fatalf("tela %v: exit code %d\n%s%s", args, code, stdout.String(), stderr.String())
		}
		doc, err := os.ReadFile(out)
		if err != nil || !bytes.HasPrefix(doc, []byte("%PDF-")) {
			t.Fatalf("no PDF at %s: %v", out, err)
		}
		if !strings.HasPrefix(stdout.String(), "wrote "+out) {
			t.Errorf("stdout %q", stdout.String())
		}
		if text := pdftest.Text(t, doc); !strings.Contains(text, "Hello & welcome") {
			t.Errorf("pdftotext: no title in %q", text)
		}
		poppler, _ := pdftest.Viewers()
		if !poppler {
			continue
		}
		// slate-100 in light, slate-900 in dark, as the PNG.
		img := pdftest.Poppler(t, doc, 1, 96)
		want := [3]uint8{0xf1, 0xf5, 0xf9}
		if dark {
			want = [3]uint8{0x0f, 0x17, 0x2b}
		}
		if c := img.RGBAAt(2, 2); [3]uint8{c.R, c.G, c.B} != want {
			t.Errorf("dark=%v: background %v, want %v", dark, c, want)
		}
	}
}
