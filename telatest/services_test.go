package telatest_test

import (
	"testing"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/telatest"
)

// unsavedApp is a window and a dialog window that each say whether they have
// changes.
type unsavedApp struct{ asked *int }

type unsavedNote struct{ name string }

func (n unsavedNote) Build() tela.Node {
	dirty, set := tela.UseState(false)
	tela.UseUnsavedChanges(dirty)
	return Button(OnClick(func() { set.Update(func(d bool) bool { return !d }) }), Text(n.name))
}

func (a unsavedApp) Build() tela.Node {
	open, setOpen := tela.UseState(true)
	tela.UseCloseRequest(func(tela.CloseRequestEvent) { *a.asked++ })
	return Div(unsavedNote{"One"}, If(open, unsavedNote{"Two"}),
		Button(OnClick(func() { setOpen.Set(false) }), Text("Drop")))
}

func TestUnsavedChanges(t *testing.T) {
	asked := 0
	app := telatest.Mount(t, unsavedApp{&asked})
	is := func(when string, want bool) {
		t.Helper()
		if got := app.UnsavedChanges(); got != want {
			t.Errorf("%s: UnsavedChanges() = %v", when, got)
		}
	}
	click := func(name string) { app.Click(telatest.ByRole("button", name)) }
	is("at first", false)
	click("One")
	is("one changed", true)
	click("Two")
	click("One")
	is("one saved, the other not", true)
	click("Drop")
	is("the other unmounted", false)
	if asked != 0 {
		t.Errorf("the close request handler ran %d times", asked)
	}
}
