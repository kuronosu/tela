package looks_test

import (
	"bytes"
	"image"
	"image/draw"
	"reflect"
	"testing"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
	"github.com/kuronosu/tela/looks"
	"github.com/kuronosu/tela/looks/adwaita"
	"github.com/kuronosu/tela/looks/aqua"
	"github.com/kuronosu/tela/looks/breeze"
	"github.com/kuronosu/tela/looks/win11"
	"github.com/kuronosu/tela/telatest"
)

var all = map[string]func() looks.Look{
	"win11": win11.Look, "adwaita": adwaita.Look, "breeze": breeze.Look,
	"tahoe":   func() looks.Look { return aqua.Look(aqua.Tahoe) },
	"sequoia": func() looks.Look { return aqua.Look(aqua.Sequoia) },
}

// tokens every look defines: kit's, and the ones of package looks.
var tokens = []string{
	"background", "foreground", "card", "card-foreground", "popover", "popover-foreground",
	"primary", "primary-foreground", "secondary", "secondary-foreground", "muted", "muted-foreground",
	"accent", "accent-foreground", "destructive", "border", "input", "ring",
	"toolbar", "sidebar", "field", "edge", "selection", "selection-foreground",
	"glass", "glass-strong", "glass-selected", "glass-edge", "glass-highlight", "glass-shadow", "primary-glow",
	"control-shadow", "segment",
}

func TestEveryLookDefinesTheTokens(t *testing.T) {
	for name, f := range all {
		l := f()
		for _, tok := range tokens {
			c, ok := l.Theme.Colors[tok]
			if !ok {
				t.Errorf("%s: token %q is not defined", name, tok)
				continue
			}
			if c.Light == (tela.Color{}) && c.Dark == (tela.Color{}) {
				t.Errorf("%s: token %q is transparent black in both schemes", name, tok)
			}
		}
		if l.Theme.FontSans == "" || l.Theme.Radius <= 0 {
			t.Errorf("%s: no font or radius in the theme", name)
		}
	}
}

func TestRegionsHaveWhatEveryLookNeeds(t *testing.T) {
	for name, f := range all {
		r := f().Regions
		for field, v := range map[string]string{
			"Window": r.Window, "Toolbar": r.Toolbar, "ToolbarGroup": r.ToolbarGroup, "Location": r.Location,
			"ToolbarSegments": r.ToolbarSegments, "Search": r.Search, "SearchIcon": r.SearchIcon, "Sidebar": r.Sidebar, "Content": r.Content,
			"Details": r.Details, "DetailsTitle": r.DetailsTitle, "DetailsLabel": r.DetailsLabel, "StatusBar": r.StatusBar,
		} {
			if v == "" {
				t.Errorf("%s: Regions.%s is empty", name, field)
			}
		}
	}
}

func TestEveryLookDefinesTheToggleVariants(t *testing.T) {
	for name, f := range all {
		g := f().Style.Toggle
		for _, v := range []kit.Variant{looks.Sidebar, looks.Toolbar} {
			if _, ok := g.Variants[v]; !ok {
				t.Errorf("%s: no Toggle variant %q", name, v)
			}
		}
		for _, s := range []kit.Size{looks.SidebarSize, looks.ToolbarSize} {
			if _, ok := g.Sizes[s]; !ok {
				t.Errorf("%s: no Toggle size %q", name, s)
			}
		}
	}
}

// TestLooksDiffer: the looks are different sets of tokens,
// recipes and regions.
func TestLooksDiffer(t *testing.T) {
	names := []string{"win11", "adwaita", "breeze", "tahoe", "sequoia"}
	for i, a := range names {
		for _, b := range names[i+1:] {
			la, lb := all[a](), all[b]()
			if la.Name == lb.Name {
				t.Errorf("%s and %s have the same Name %q", a, b, la.Name)
			}
			if reflect.DeepEqual(la.Theme, lb.Theme) {
				t.Errorf("%s and %s have the same theme", a, b)
			}
			if reflect.DeepEqual(*la.Style, *lb.Style) {
				t.Errorf("%s and %s have the same style", a, b)
			}
			if la.Regions == lb.Regions {
				t.Errorf("%s and %s have the same regions", a, b)
			}
		}
	}
}

// TestLookIsNew: each call returns a look that can be edited without touching
// the next one.
func TestLookIsNew(t *testing.T) {
	for name, f := range all {
		a, b := f(), f()
		a.Style.Button.Root = "edited"
		a.Theme.Colors["primary"] = tela.SchemeColor{}
		if b.Style.Button.Root == "edited" || b.Theme.Colors["primary"] == (tela.SchemeColor{}) {
			t.Errorf("%s: two calls share their style or theme", name)
		}
	}
}

// The scrollbar of a table is over its sticky header.
func TestTableScrollbarOverTheHeader(t *testing.T) {
	for name, f := range all {
		l := f()
		table := kit.Table[int]{Rows: make([]int, 60), Class: "h-40", Columns: []kit.Column[int]{
			{Header: "A", HeaderProps: h.TestID("head"), Cell: func(int) tela.Node { return h.Text("a") }}}}
		app := telatest.Mount(t, kit.StyleProvider{Style: l.Style, Children: h.Div(h.Class("w-60"), table)},
			telatest.Size(240, 200), telatest.Theme(l.Theme))
		b := app.Bounds(telatest.ByTestID("head"))
		if b.X+b.Width <= 240-8 {
			continue // the padding of the table has room for the bar (win11)
		}
		header := func() []byte {
			m := image.NewRGBA(image.Rect(int(b.X), int(b.Y), int(b.X+b.Width), int(b.Y+b.Height)))
			draw.Draw(m, m.Bounds(), app.Screenshot(), m.Bounds().Min, draw.Src)
			return m.Pix
		}
		rest := header()
		app.Scroll(telatest.ByTestID("head"), 0, 40)
		if bytes.Equal(rest, header()) {
			t.Errorf("%s: the header hides the scrollbar", name)
		}
	}
}
