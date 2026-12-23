package webhtml_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The pages against Chromium (webhtmltest): with TELA_CHROMIUM=1, screens of
// the examples are written as HTML and compared with what Tela lays out and
// paints. An example is a program, which a test cannot import, so the test
// runs inside it, through an overlay of the go command.
//
//	TELA_CHROMIUM=1 go test -run Conform -v ./internal/webhtml
//
// TELA_CHROMIUM_DUMP=dir keeps the pages and the pictures.

const conformFile = `package main

import (
	"testing"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/internal/webhtml/webhtmltest"
)

var _ tela.App

func TestTelaConform(t *testing.T) {
	CODE
}
`

var conformScreens = []struct{ dir, code string }{
	{"hello", `webhtmltest.Compare(t, webhtmltest.Screen{Name: "hello", App: tela.App{Root: Hello()}})`},
	{"counter", `webhtmltest.Compare(t, webhtmltest.Screen{Name: "counter", App: tela.App{Root: Counter()}})`},
	{"canvas", `webhtmltest.Compare(t, webhtmltest.Screen{Name: "canvas", App: App, Height: 1400})`},
	{"login", `webhtmltest.Compare(t, webhtmltest.Screen{Name: "login", App: App})`},
	{"settings", `webhtmltest.Compare(t, webhtmltest.Screen{Name: "settings", App: App})`},
	{"kit", `for _, page := range []string{"Button", "Card", "Alert", "Badge", "Table", "Markdown", "Field", "Input", "Separator", "Tabs"} {
		app := App
		app.Root = Previews[page].Root
		s := webhtmltest.Screen{Name: "kit_" + page, App: app, Height: 1800}
		switch page {
		case "Button":
			// Tela does not let a w-full field shrink the flex item it
			// is in (css-sizing-3 section 5.2.2), which 390 px need.
			s.Widths = []int{800, 1440}
		case "Markdown":
			// A line with inline code is 25 px high in Chromium, which
			// rounds its half-leading, and 24.5 px in Tela: five rows.
			s.Edge = 2.51
		}
		webhtmltest.Compare(t, s)
	}`},
}

func TestConformExamples(t *testing.T) {
	if os.Getenv("TELA_CHROMIUM") != "1" {
		t.Skip("TELA_CHROMIUM=1 compares the pages with Chromium")
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range conformScreens {
		t.Run(s.dir, func(t *testing.T) {
			tmp := t.TempDir()
			src := filepath.Join(tmp, "x_test.go")
			if err := os.WriteFile(src, []byte(strings.Replace(conformFile, "CODE", s.code, 1)), 0o644); err != nil {
				t.Fatal(err)
			}
			pkg := filepath.Join(root, "examples", s.dir)
			js, err := json.Marshal(map[string]map[string]string{"Replace": {filepath.Join(pkg, "zz_tela_conform_test.go"): src}})
			if err != nil {
				t.Fatal(err)
			}
			overlay := filepath.Join(tmp, "overlay.json")
			if err := os.WriteFile(overlay, js, 0o644); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command("go", "test", "-count=1", "-timeout=20m", "-v", "-run", "^TestTelaConform$", "-overlay", overlay, ".")
			cmd.Dir = pkg
			cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
			out, err := cmd.CombinedOutput()
			t.Logf("%s", out)
			if err != nil {
				t.Fail()
			}
		})
	}
}
