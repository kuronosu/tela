package kit_test

import (
	"encoding/json"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/i18n"
	"github.com/kuronosu/tela/kit"
	"github.com/kuronosu/tela/telatest"
)

// Every text kit says by itself is a built-in label (ADR-251, ADR-368), so a
// catalog translates it. The catalog here is a pseudo-translation: each
// label's English between « and », in a made-up locale.

// pseudo mounts node under the pseudo-translation.
func pseudo(t *testing.T, node tela.Component) *telatest.App {
	t.Helper()
	msgs := map[string]string{}
	for id, en := range tela.Labels() {
		msgs[id] = "«" + en + "»"
	}
	data, err := json.Marshal(msgs)
	if err != nil {
		t.Fatal(err)
	}
	if err := i18n.Load(fstest.MapFS{"l/tok.json": {Data: data}}, "l/*.json"); err != nil {
		t.Fatal(err)
	}
	return telatest.Mount(t, i18n.Provider("tok", node), telatest.Size(640, 560), telatest.Theme(kit.Theme()))
}

// expectAll fails for a name the aria snapshot lacks.
func expectAll(t *testing.T, app *telatest.App, names ...string) {
	t.Helper()
	snap := app.AriaSnapshot()
	for _, n := range names {
		if !strings.Contains(snap, n) {
			t.Errorf("no %q in:\n%s", n, snap)
		}
	}
}

func TestWindowControlsLabelsFromTheCatalogs(t *testing.T) {
	t.Parallel()
	app := pseudo(t, kit.TitleBar{Variant: kit.Windows, State: &tela.WindowState{Focused: true}})
	expectAll(t, app, "«Window controls»", "«Minimize»", "«Maximize»", "«Close»")
	app = pseudo(t, kit.TitleBar{Variant: kit.Windows, State: &tela.WindowState{Maximized: true}})
	expectAll(t, app, "«Restore»")
}
