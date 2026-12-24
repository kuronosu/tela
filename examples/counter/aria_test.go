package main

import (
	"testing"

	"github.com/kuronosu/tela/telatest"
)

// TestAriaSnapshot pins what `tela inspect --aria ./examples/counter`
// prints (testdata/counter.aria.yml).
func TestAriaSnapshot(t *testing.T) {
	app := telatest.Mount(t, Counter{}, telatest.Size(800, 600))
	app.AriaGolden("counter.aria.yml")
}

// TestFocusShows: the button shows the keyboard focus.
func TestFocusShows(t *testing.T) {
	app := telatest.Mount(t, Counter{}, telatest.Size(800, 600))
	app.ExpectAccessible(telatest.WithRules("focus-visible"))
}

// TestClickByRole finds the Increment button through the semantics tree,
// as an assistive technology or tela mcp does, and clicks it.
func TestClickByRole(t *testing.T) {
	app := telatest.Mount(t, Counter{}, telatest.Size(800, 600))
	app.Click(telatest.ByRole("button", "Increment"))
	app.ExpectAria(`
		- text: COUNT
		- heading "1" [level=1]
		- button "Increment"
	`)
}
