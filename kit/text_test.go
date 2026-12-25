package kit_test

import (
	"testing"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
	"github.com/kuronosu/tela/telatest"
)

// The text of a component is a string, and the field that takes a component
// is drawn in its place.
func TestTextAndContent(t *testing.T) {
	t.Parallel()
	open := true
	rich := func(s string) tela.Component { return h.Strong(h.Text(s)) }
	for name, c := range map[string]struct{ plain, both tela.Component }{
		"button": {kit.Button{Text: "plain"}, kit.Button{Text: "plain", Children: rich("rich")}},
		"loading button": {kit.Button{Text: "plain", Loading: true},
			kit.Button{Text: "plain", Children: rich("rich"), Loading: true}},
		"badge":  {kit.Badge{Text: "plain"}, kit.Badge{Text: "plain", Children: rich("rich")}},
		"toggle": {kit.Toggle{Text: "plain"}, kit.Toggle{Text: "plain", Children: rich("rich")}},
		"label":  {kit.Label{Text: "plain"}, kit.Label{Text: "plain", Children: rich("rich")}},
		"tooltip": {kit.Tooltip{Open: &open, Trigger: kit.Button{AriaLabel: "b"}, Text: "plain"},
			kit.Tooltip{Open: &open, Trigger: kit.Button{AriaLabel: "b"}, Text: "plain", Content: rich("rich")}},
		"card title":       {kit.Card{Title: "plain"}, kit.Card{Title: "plain", TitleContent: rich("rich")}},
		"card description": {kit.Card{Description: "plain"}, kit.Card{Description: "plain", DescriptionContent: rich("rich")}},
		"alert title":      {kit.Alert{Title: "plain"}, kit.Alert{Title: "plain", TitleContent: rich("rich")}},
		"alert description": {kit.Alert{Description: "plain"},
			kit.Alert{Description: "plain", DescriptionContent: rich("rich")}},
		"dialog title": {kit.Dialog{Open: &open, Title: "plain"}, kit.Dialog{Open: &open, Title: "plain", TitleContent: rich("rich")}},
		"dialog description": {kit.Dialog{Open: &open, Title: "t", Description: "plain"},
			kit.Dialog{Open: &open, Title: "t", Description: "plain", DescriptionContent: rich("rich")}},
		"alert dialog title": {kit.AlertDialog{Open: &open, Title: "plain"},
			kit.AlertDialog{Open: &open, Title: "plain", TitleContent: rich("rich")}},
		"alert dialog cancel": {kit.AlertDialog{Open: &open, Title: "t", Cancel: "plain"},
			kit.AlertDialog{Open: &open, Title: "t", Cancel: "plain", CancelContent: rich("rich")}},
		"alert dialog action": {kit.AlertDialog{Open: &open, Title: "t", Action: "plain"},
			kit.AlertDialog{Open: &open, Title: "t", Action: "plain", ActionContent: rich("rich")}},
		"separator": {kit.Separator{Caption: "plain"}, kit.Separator{Caption: "plain", CaptionContent: rich("rich")}},
		"title bar": {kit.TitleBar{Title: "plain"}, kit.TitleBar{Title: "plain", TitleContent: rich("rich")}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			app := telatest.Mount(t, h.Div(c.plain), telatest.Theme(kit.Theme()))
			app.ExpectCount(telatest.ByText("plain"), 1)
			app = telatest.Mount(t, h.Div(c.both), telatest.Theme(kit.Theme()))
			app.ExpectCount(telatest.ByText("rich"), 1)
			app.ExpectCount(telatest.ByText("plain"), 0)
		})
	}
}
