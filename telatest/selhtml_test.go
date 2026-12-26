package telatest_test

import (
	"strings"
	"testing"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/telatest"
)

// Selected text is copied as text and as HTML, and pasted in a field as text
// (ADR-433).
func TestCopySelectedHTML(t *testing.T) {
	app := telatest.MountFunc(t, func() tela.Node {
		return Div(Class("p-4"),
			Input(AriaLabel("Note"), Class("block w-60 border")),
			H2(Class("font-bold"), Text("Order")),
			P(Text("Ships "), Strong(Class("font-bold"), Text("today")), Text(".")))
	})
	app.Press("ControlOrMeta+a")
	app.Press("ControlOrMeta+c")
	if got, want := app.Clipboard().HTML(), "<h2>Order</h2><p>Ships <strong>today</strong>.</p>"; !strings.HasSuffix(got, want) {
		t.Errorf("copied the HTML %s, want %s", got, want)
	}
	app.Focus(telatest.ByRole("textbox", "Note"))
	app.Press("ControlOrMeta+v")
	app.ExpectValue(telatest.ByRole("textbox", "Note"), "Order Ships today.")
}
