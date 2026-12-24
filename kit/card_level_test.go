package kit_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/kuronosu/tela/kit"
	"github.com/kuronosu/tela/telatest"
)

// TitleLevel makes the title a heading of that level, with the classes of
// the div it is by default; a level outside 0 to 6 panics in dev mode and
// is clamped otherwise (ADR-154, D7).
func TestCardTitleLevel(t *testing.T) {
	t.Parallel()
	for level := 1; level <= 6; level++ {
		app := telatest.Mount(t, kit.Card{TitleLevel: level, Title: "Notifications", Description: "Choose."})
		app.ExpectAria(fmt.Sprintf(`
            - heading "Notifications" [level=%d]
            - text: Choose.`, level))
	}
	app := telatest.Mount(t, kit.Card{Title: "Plain", Description: "Choose."})
	app.ExpectCount(telatest.ByRole("heading", ""), 0)

	// The same classes, on the heading.
	app = telatest.Mount(t, kit.Card{TitleLevel: 2, Title: "Styled", TitleClass: "text-sm", Description: "x"})
	app.ExpectCount(telatest.ByRole("heading", "Styled"), 1)

	_, err := telatest.Render(kit.Card{TitleLevel: 7, Title: "x"})
	if err == nil || !strings.Contains(err.Error(), "TitleLevel is 7") {
		t.Errorf("TitleLevel 7: error %v, want it reported in dev mode", err)
	}
	app = telatest.Mount(t, kit.Card{TitleLevel: 7, Title: "Clamped"}, telatest.NoDev())
	app.ExpectAria(`- heading "Clamped" [level=6]`)
	app = telatest.Mount(t, kit.Card{TitleLevel: -1, Title: "Clamped"}, telatest.NoDev())
	app.ExpectCount(telatest.ByRole("heading", ""), 0)
}
