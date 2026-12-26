package kit_test

import (
	"testing"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
	"github.com/kuronosu/tela/telatest"
)

// The room kept for the action follows its width when it is wider than
// shadcn's pe-18 holds (ADR-263).
func TestAlertActionRoomFollowsTheAction(t *testing.T) {
	t.Parallel()
	two := tela.C(func() tela.Node {
		return h.Div(h.Class("flex gap-2"),
			kit.Button{Size: kit.Xs, Variant: kit.Outline, Text: "Discard", Props: h.TestID("discard")},
			kit.Button{Size: kit.Xs, Text: "Save", Props: h.TestID("save")})
	})
	const text = "You have edits that were not saved to the server yet, and a long text."
	app := telatest.Mount(t, h.Div(h.Class("w-96"), kit.Alert{Title: "Unsaved changes",
		Description: text, Props: h.TestID("alert"), Action: two}), telatest.Size(400, 200))
	root := app.Bounds(telatest.ByTestID("alert"))
	save, discard := app.Bounds(telatest.ByTestID("save")), app.Bounds(telatest.ByTestID("discard"))
	if got := root.X + root.Width - (save.X + save.Width); got != 13 {
		t.Errorf("the action is %v px from the end, want 13", got)
	}
	if w := save.X + save.Width - discard.X; w <= 60 {
		t.Fatalf("the action is %v px wide, the test needs more than 60", w)
	}
	// The description wraps before the action, with a gap.
	desc := app.Bounds(telatest.ByText(text))
	if right := desc.X + desc.Width; discard.X-right < 8 {
		t.Errorf("the description ends %v px before the action, want at least 8", discard.X-right)
	}

	// An action that fits leaves shadcn's 72 px, with and without an icon.
	for _, icon := range []tela.Icon{{}, iconInfo} {
		small := telatest.Mount(t, h.Div(h.Class("w-96"), kit.Alert{Icon: icon, TitleContent: h.Div(h.TestID("title"), h.Text("x")), Props: h.TestID("alert"),
			Action: kit.Button{Size: kit.IconXs, Variant: kit.Outline, Icon: iconX, AriaLabel: "Dismiss"}}))
		root, title := small.Bounds(telatest.ByTestID("alert")), small.Bounds(telatest.ByTestID("title"))
		if got := root.X + root.Width - (title.X + title.Width); got != 73 {
			t.Errorf("the title ends %v px before the edge, want 72 and the 1 px border", got)
		}
		if root.Height != 46 {
			t.Errorf("the alert is %v px tall, want 46: the action adds nothing", root.Height)
		}
	}
}

// A word that does not fit, or a narrow alert, leaves the action at its corner.
func TestAlertActionStaysInside(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ width, text string }{
		{"w-96", "https://example.com/a/very/long/address/without/a/place/to/break/it/in/two/lines"},
		{"w-40", "Restart the program to install it."},
	} {
		app := telatest.Mount(t, h.Div(h.Class(tc.width), kit.Alert{Icon: iconInfo, Title: "Update", Description: tc.text, Props: h.TestID("alert"),
			Action: kit.Button{Size: kit.Xs, Text: "Undo", Props: h.TestID("undo")}}), telatest.Size(400, 200))
		root, undo := app.Bounds(telatest.ByTestID("alert")), app.Bounds(telatest.ByTestID("undo"))
		if got := root.X + root.Width - (undo.X + undo.Width); got != 13 {
			t.Errorf("%s: the action is %v px from the end, want 13", tc.width, got)
		}
	}
}
