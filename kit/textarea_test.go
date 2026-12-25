package kit_test

import (
	"fmt"
	"html"
	"testing"

	"github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
	"github.com/kuronosu/tela/telatest"
)

// shadcn/ui's Textarea (new-york-v4/ui/textarea.tsx at kit.ShadcnCommit),
// verbatim.
const shadcnTextarea = "flex field-sizing-content min-h-16 w-full rounded-md border border-input bg-transparent px-3 py-2 text-base shadow-xs transition-[color,box-shadow] outline-none placeholder:text-muted-foreground focus-visible:border-ring focus-visible:ring-[3px] focus-visible:ring-ring/50 disabled:cursor-not-allowed disabled:opacity-50 aria-invalid:border-destructive aria-invalid:ring-destructive/20 md:text-sm dark:bg-input/30 dark:aria-invalid:ring-destructive/40"

func textareaCell(name string, t kit.Textarea) cell {
	t.Props = h.TestID(name + "-textarea")
	attrs := ""
	if t.Placeholder != "" {
		attrs += fmt.Sprintf(` placeholder=%q`, html.EscapeString(t.Placeholder))
	}
	if t.Invalid {
		attrs += ` aria-invalid="true"`
	}
	if t.Disabled {
		attrs += " disabled"
	}
	return cell{
		name: name, width: 320, probes: []string{name + "-textarea"}, tela: t,
		html: fmt.Sprintf(`<textarea data-probe="%s-textarea"%s class="%s">%s</textarea>`, name, attrs, cn(shadcnTextarea, t.Class), html.EscapeString(t.DefaultValue)),
	}
}

func textareaSheet() *sheet {
	return &sheet{name: "textarea", cells: []cell{
		textareaCell("placeholder", kit.Textarea{Placeholder: "Type your message here."}),
		textareaCell("value", kit.Textarea{DefaultValue: "One line of text."}),
		textareaCell("lines", kit.Textarea{DefaultValue: "The first line.\nThe second line.\nThe third line, and the field grows."}),
		textareaCell("invalid", kit.Textarea{Invalid: true, DefaultValue: "Too short"}),
		textareaCell("disabled", kit.Textarea{Disabled: true, Placeholder: "Disabled"}),
		textareaCell("class", kit.Textarea{Placeholder: "A taller one", Class: "min-h-32"}),
	}}
}

func TestTextareaGolden(t *testing.T) {
	t.Parallel()
	textareaSheet().golden(t)
}

func TestChromiumTextarea(t *testing.T) {
	t.Parallel()
	textareaSheet().chromium(t)
}

// Rows is how tall the field is, whatever its text: the heights are those of
// Chromium for a textarea with rows and field-sizing: fixed.
func TestTextareaRows(t *testing.T) {
	t.Parallel()
	const long = "1\n2\n3\n4\n5\n6\n7\n8\n9\n10"
	for _, c := range []struct {
		name string
		area kit.Textarea
		want float32
	}{
		{"none", kit.Textarea{}, 64},
		{"none, long", kit.Textarea{DefaultValue: long}, 218},
		{"1", kit.Textarea{Rows: 1}, 38},
		{"3", kit.Textarea{Rows: 3}, 78},
		{"8", kit.Textarea{Rows: 8}, 178},
		{"3, long", kit.Textarea{Rows: 3, DefaultValue: long}, 78},
		{"3, a class", kit.Textarea{Rows: 3, Class: "field-sizing-content min-h-32"}, 128},
	} {
		c.area.AriaLabel = "Bio"
		app := telatest.Mount(t, h.Div(h.Class("p-4"), c.area), telatest.Size(800, 600))
		if got := app.Bounds(telatest.ByRole("textbox", "Bio")).Height; got != c.want {
			t.Errorf("Rows %s: %g px tall, want %g", c.name, got, c.want)
		}
	}
}
