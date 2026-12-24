//go:build !js

package main

import (
	"image"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/telatest"
)

// Lines end on the canvas where they do in a text field of that width: its
// height says how many it has.
func TestWrapAsATextField(t *testing.T) {
	texts := []string{
		"Ask the building: how much weight can the roof take?",
		"one-two three-four five-6 -7 x-1 (a) b(c) d[e] $-5 well-known",
		"why?because what?(yes) \"quoted\" it's a/b/c path/to/a/long/file.txt",
		"averyveryverylongwordthatfitsnowhere and then some",
		"a   lot    of      spaces     here   ",
		"日本語の文章はどこでも折り返す。「はい」と言った。",
		"Ça c'est très bien – n'est-ce pas ? Größe",
		"one\n\nthree\n",
		"emoji 👩‍👩‍👧‍👦👩‍👩‍👧‍👦👩‍👩‍👧‍👦👩‍👩‍👧‍👦 and 🇪🇸🇫🇷",
		"a,b;c:d!e?f.g%h&i*j+k=l~m@n#o",
	}
	for _, text := range texts {
		for width := 40.; width <= 220; width += 9 {
			var lines []string
			ref := tela.ElementRef{}
			app := telatest.Mount(t, tela.C(func() tela.Node {
				ref = tela.UseElementRef()
				return Div(Class("flex flex-col items-start"),
					Canvas(func(c *tela.Canvas) {
						c.Font = tela.CanvasFont{Size: 13, Weight: 500}
						lines = wrap(text, width, func(s string) float64 { return c.MeasureText(s).Width })
					}, Class("size-10")),
					Textarea(Ref(ref), Rows(1), Class("block resize-none field-sizing-content p-0 text-[13px] leading-[20px] font-medium"),
						tela.Width(float32(width)), Value(text)))
			}), telatest.FromApp(App))
			if want := int(ref.Bounds().Height/20 + .5); len(lines) != want {
				t.Errorf("%q at %v: %d lines, a text field has %d: %q", text, width, len(lines), want, lines)
			}
			app.Close()
		}
	}
}

func TestWords(t *testing.T) {
	for text, want := range map[string]string{
		"a bc  d":            "a |bc  |d",
		"well-known x-1 $-5": "well-|known |x-|1 |$-5",
		"why?no (yes)f(x)":   "why?|no |(yes)f(x)",
		"a/b don't.":         "a/b |don't.",
	} {
		if got := strings.Join(words(text), "|"); got != want {
			t.Errorf("%q is %q, want %q", text, got, want)
		}
	}
	if got := wrap("", 100, nil); !slices.Equal(got, []string{""}) {
		t.Errorf("no text is %q", got)
	}
}

func TestWritingANote(t *testing.T) {
	d := openDesk(t)
	d.Press("n")
	d.ClickAt(500, 300)
	field := telatest.ByRole("textbox", "Text of the note")
	d.ExpectFocused(field)
	d.Type("Buy soil, van needed")
	d.Press("Enter")
	d.Type("and spades")
	it := d.only()
	if it.Text != "Buy soil, van needed\nand spades" || it.H != noteH {
		t.Errorf("%+v", it)
	}
	waitFor(t, "Ben reads it", func() bool { return len(d.ben.Items()) == 1 && d.ben.Items()[0].Text == it.Text })
	for range 9 {
		d.Press("Enter")
		d.Type("one more")
	}
	if it := d.only(); it.H <= noteH {
		t.Errorf("the note did not grow: %+v", it)
	}
	d.Press("Escape")
	d.ExpectCount(field, 0)
	if !d.s.pad.Focused() {
		t.Error("the board has not the focus back")
	}
	d.Press("ControlOrMeta+z") // the note and its text are one change
	if len(d.s.c.Items()) != 0 {
		t.Errorf("undo left %+v", d.s.c.Items()[0])
	}
	d.Press("ControlOrMeta+Shift+z")
	if got := d.only().Text; !strings.HasPrefix(got, "Buy soil") {
		t.Errorf("redo wrote %q", got)
	}
	agree(t, d.hub, d.id, d.s.c, d.ben)
}

// The field is over the item, and as large, at every zoom.
func TestWritingInPlace(t *testing.T) {
	d := openDesk(t, Item{ID: "n", Kind: KindNote, X: 100, Y: 100, W: 164, H: 148, Text: "Sun from 10 to 17, wind"})
	field := telatest.ByRole("textbox", "Text of the note")
	for _, v := range []View{{0, 0, 1}, {40, 60, 2}, {200, 100, .5}} {
		d.s.look(v)
		on := v.box(Box{114, 117, 140, 36}) // two lines of 18
		d.MouseMove(float32(on.X)+4, float32(on.Y)+4)
		for range 2 { // a double click: each ClickAt is a first one
			d.MouseDown()
			d.MouseUp()
		}
		b := d.Bounds(field)
		if got := (Box{float64(b.X), float64(b.Y), float64(b.Width), float64(b.Height)}); !on.grow(.6).holds(got) || !got.grow(.6).holds(on) {
			t.Errorf("with %v the field is at %v, want %v", v, got, on)
		}
		d.Press("Escape")
	}
	if !d.only().same(Item{Kind: KindNote, X: 100, Y: 100, W: 164, H: 148, Text: "Sun from 10 to 17, wind"}) {
		t.Errorf("to look at a text changed it: %+v", d.only())
	}
	d.Press("Enter") // it is still selected
	d.Press("ControlOrMeta+a")
	d.Type("Rain")
	d.Press("ControlOrMeta+Enter")
	if d.only().Text != "Rain" {
		t.Errorf("%+v", d.only())
	}
}

func (it *Item) same(o Item) bool {
	return it.Kind == o.Kind && it.Box() == o.Box() && it.Text == o.Text
}

// Letters do not move when someone begins to write.
func TestLettersStayPut(t *testing.T) {
	// ink returns the box around the dark pixels of a part of the window.
	ink := func(m *image.RGBA, r image.Rectangle) (box image.Rectangle) {
		for y := r.Min.Y; y < r.Max.Y; y++ {
			for x := r.Min.X; x < r.Max.X; x++ {
				if c := m.RGBAAt(x, y); int(c.R)+int(c.G)+int(c.B) < 300 {
					box = box.Union(image.Rect(x, y, x+1, y+1))
				}
			}
		}
		return box
	}
	for _, it := range []Item{
		{Kind: KindNote, W: 120, H: 100, Text: "Hey\nyou"},
		{Kind: KindEllipse, W: 160, H: 100, Text: "Hey\nyou"},
		{Kind: KindText, W: 160, H: 100, Font: 13, Text: "Hey\nyou"},
		{Kind: KindText, W: 160, H: 100, Font: 16, Text: "Hey\nyou"},
		{Kind: KindText, W: 160, H: 100, Font: 45, Text: "Hey\nyou"},
	} {
		it.ID, it.X, it.Y = "it", 40, 50
		d := openDesk(t, it)
		for _, zoom := range []float64{4, 1, 1.5} {
			v := View{40, 60, zoom}
			d.s.look(v)
			area, _ := it.textArea()
			if area.W == 0 {
				area.W, area.H = it.W, it.H
			}
			b := v.box(Box{it.X + area.X, it.Y + area.Y, area.W, area.H - 40}).grow(-1)
			r := image.Rect(int(b.X), int(b.Y), int(b.X+b.W), int(b.Y+b.H))
			before := ink(d.Screenshot(), r)
			d.ClickAt(float32(b.X)+2, float32(b.Y+b.H))
			d.Press("Enter")
			d.s.look(v)
			after := ink(d.Screenshot(), r)
			for range 12 { // until the caret is off
				if after == before {
					break
				}
				d.Advance(100 * time.Millisecond)
				after = ink(d.Screenshot(), r)
			}
			if before.Empty() || after != before {
				t.Errorf("%s of size %v at %v: the letters are in %v, and in %v in the field", it.Kind, it.Font, zoom, before, after)
			}
			d.Press("Escape")
		}
	}
}

// A text is as large as what is written, and one with nothing in it is not
// left.
func TestTextTool(t *testing.T) {
	d := openDesk(t)
	d.Press("t")
	d.ClickAt(300, 300)
	d.Press("Escape")
	if len(d.s.c.Items()) != 0 {
		t.Error("an empty text")
	}
	d.Press("t")
	d.ClickAt(300, 300)
	d.Type("Tomatoes")
	d.Press("Enter")
	d.Type("and basil")
	it := d.only()
	if it.W < 100 || it.W > 120 || it.H != 52 {
		t.Errorf("%+v", it)
	}
	d.ClickAt(800, 600) // a press on the board ends it
	if d.s.editing.Latest() != "" {
		t.Error("the editor is still open")
	}
	d.Type("p") // and letters are for the tools again
	if d.s.tool.Latest() != Pen || d.only().Text != "Tomatoes\nand basil" {
		t.Error("a letter after the text")
	}
}

// Someone deletes what one is writing.
func TestWritingInWhatIsGone(t *testing.T) {
	d := openDesk(t, Item{ID: "n", Kind: KindNote, X: 100, Y: 100, W: 164, H: 148})
	d.ClickAt(150, 200)
	d.Press("Enter")
	d.Type("a")
	waitFor(t, "Ben has it", func() bool { return d.ben.Item("n").Text == "a" })
	must(t, d.ben.Do(set(SetTone, Item{ID: "n", Tone: Blue})))
	d.WaitFor("it is blue", func() bool { return d.s.c.Item("n").Tone == Blue })
	d.Type("b")
	if d.only().Text != "ab" {
		t.Errorf("%+v", d.only())
	}
	must(t, d.ben.Do(remove("n")))
	d.WaitFor("the editor is closed", func() bool { return d.s.editing.Latest() == "" })
	d.Press("p")
	if d.s.tool.Latest() != Pen {
		t.Error("the keys do nothing after it")
	}
}

// A text that needs a higher shape does not jump while the shape grows, which
// is after the frame that has the new line.
func TestTextStaysWhileShapeGrows(t *testing.T) {
	d := openDesk(t, Item{ID: "it", Kind: KindRect, X: 300, Y: 200, W: 160, H: 60, Text: "a\nb\nc\nd"})
	d.s.look(View{0, 0, 1})
	d.ClickAt(320, 230)
	d.Press("Enter")
	// Four lines of 18 have no room in 52: they start at the top, as they do
	// when the shape has grown.
	field := telatest.ByRole("textbox", "Text of the rectangle")
	if y := d.Bounds(field).Y; y != 204 {
		t.Errorf("the text is at %v before it is changed, want 204", y)
	}
	d.Press("Shift+Enter")
	if y, h := d.Bounds(field).Y, d.only().H; y != 204 || h != 98 {
		t.Errorf("the text is at %v in a shape of %v, want 204 and 98", y, h)
	}
}
