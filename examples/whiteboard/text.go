package main

import (
	"fmt"
	"math"
	"strings"

	"github.com/go-text/typesetting/segmenter"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
)

// The text of the items: how it is set, where its lines end on a canvas, and
// the field over the canvas in which it is written.

// letters is how the text of an item is set, in units.
type letters struct{ Size, Weight, Line, Spacing float64 }

// setting returns the item's.
func (it *Item) setting() letters {
	size := it.Font
	switch it.Kind {
	case KindNote:
		if size == 0 {
			size = 13
		}
		return letters{size, 500, math.Round(size * 18 / 13), 0}
	case KindRect, KindEllipse:
		if size == 0 {
			size = 14
		}
		return letters{size, 600, math.Round(size * 1.3), 0}
	}
	if size == 0 {
		size = 20
	}
	l := letters{size, 500, math.Round(size * 1.3), 0}
	if size >= 24 { // a title
		l.Weight, l.Spacing = 700, -size/75
	}
	return l
}

// textArea is where the text of an item goes, from its corner, and whether it
// is centered there. A text without a width does not wrap.
func (it *Item) textArea() (area Box, centered bool) {
	switch it.Kind {
	case KindNote:
		return Box{14, 17, max(it.W-24, 1), max(it.H-17, 1)}, false
	case KindRect, KindEllipse:
		return Box{8, 4, max(it.W-16, 1), max(it.H-8, 1)}, true
	}
	return Box{}, false
}

// hasText reports whether an item may have a text.
func (it *Item) hasText() bool { return it.Kind != KindPen && it.Kind != KindArrow }

// wrap breaks a text in the lines that a Textarea of that width shows, so that
// nothing moves when someone begins to write. A width of 0 is no limit.
func wrap(text string, width float64, measure func(string) float64) []string {
	var lines []string
	for paragraph := range strings.SplitSeq(text, "\n") {
		if width <= 0 {
			lines = append(lines, paragraph)
			continue
		}
		line, x := "", 0.
		add := func(s string) {
			line += s
			x += measure(s)
		}
		// next goes to another line when what is not blank of s does not fit.
		next := func(s string) {
			if line != "" && x+measure(strings.TrimRight(s, " ")) > width+1./1024 {
				lines = append(lines, line)
				line, x = "", 0
			}
		}
		for _, word := range words(paragraph) {
			next(word)
			if measure(strings.TrimRight(word, " ")) <= width {
				add(word)
				continue
			}
			for _, letter := range graphemes(word) { // it fits in no line
				next(letter)
				add(letter)
			}
		}
		lines = append(lines, line)
	}
	return lines
}

// baseline is how far under the top of a line its letters stand, in whole units
// as in a text field.
func (l letters) baseline(m tela.TextMetrics) float64 {
	up, down := math.Round(m.FontBoundingBoxAscent), math.Round(m.FontBoundingBoxDescent)
	return math.Floor((l.Line-up-down)/2 + up)
}

// words cuts a line in the pieces between which it may break, the spaces after a
// word with it.
func words(s string) []string {
	runes := []rune(s)
	breaks := make([]bool, len(runes)+1)
	var seg segmenter.Segmenter
	seg.Init(runes)
	for it := seg.LineIterator(); it.Next(); {
		breaks[it.Line().Offset] = true
	}
	var out []string
	start := 0
	for i := 1; i < len(runes); i++ {
		if mayBreak(runes, i, breaks[i]) {
			out = append(out, string(runes[start:i]))
			start = i
		}
	}
	if start < len(runes) {
		out = append(out, string(runes[start:]))
	}
	return out
}

// mayBreak reports whether a line may end before the rune i. Unicode says it,
// but between two ASCII characters, where text fields do as browsers: after a
// space, a hyphen or a question mark, and before a bracket that opens.
func mayBreak(s []rune, i int, unicode bool) bool {
	is := strings.ContainsRune
	word := func(r rune) bool { return r >= '0' && r <= '9' || r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' }
	last, r := s[i-1], s[i]
	switch {
	case r == ' ':
		return false
	case last == ' ':
		return true
	case last > '~' || r > '~':
		return unicode
	case is("!),./:;?]}", r):
		return false
	case last == '-' && r >= '0' && r <= '9': // it may be a minus
		return i > 1 && word(s[i-2])
	case last == '-':
		return r != '$'
	case last == '?':
		return !is(`"'`, r)
	}
	return is("(<[{", r) && !word(last) && !is("$'(/<@[^_`{", last)
}

// graphemes cuts a text in what a person takes for a letter.
func graphemes(s string) []string {
	var out []string
	var seg segmenter.Segmenter
	seg.Init([]rune(s))
	for it := seg.GraphemeIterator(); it.Next(); {
		out = append(out, string(it.Grapheme().Text))
	}
	return out
}

// textEditor is the field in which the text of an item is written, over the
// place where the canvas draws it. It is as large as at 100 % and scaled by the
// zoom, so its lines end where the canvas's do.
type textEditor struct{ Stage *stage }

func (t textEditor) Build() tela.Node {
	s := t.Stage
	id := s.editing.Get()
	field := tela.UseElementRef()
	size := tela.UseSize(field).Get()
	// Only while someone writes does a component follow the view, and what
	// others do to the item.
	v := s.view.Get()
	s.views.Items.Get()
	it := s.c.Item(id)
	tela.UseLayoutEffect(func() func() {
		field.SetSelectionRange(maxText, maxText) // to go on at the end
		return nil
	}, id)
	tela.UseEffectDo(func() {
		if size.Width > 0 {
			s.fitText(id, float64(size.Width), float64(size.Height))
		}
	}, id, size)
	tela.UseEffectDo(func() {
		if it == nil { // someone deleted it
			s.endEdit()
		}
	}, it == nil)
	if it == nil {
		return nil
	}

	l := it.setting()
	area, _ := it.textArea()
	corner := v.screen(pt{it.X + area.X, it.Y + area.Y})
	class, placeholder := it.fieldLook()
	return Div(Class("pointer-events-none absolute top-0 left-0 flex origin-top-left items-start"),
		tela.Translate(float32(corner.X), float32(corner.Y)), tela.Scale(float32(v.Zoom), float32(v.Zoom)),
		If(area.W > 0, tela.WH(float32(area.W), float32(area.H))),
		Textarea(Key(id), Ref(field), AriaLabel("Text of the "+kindName(it.Kind)), Rows(1), AutoFocus(true),
			MaxLength(maxText), Placeholder(placeholder),
			Class("pointer-events-auto block shrink-0 resize-none field-sizing-content overflow-hidden",
				"bg-transparent p-0 outline-none placeholder:text-current placeholder:opacity-60", class,
				fmt.Sprintf("leading-[%.3fpx] tracking-[%.3fpx]", l.Line, l.Spacing)),
			tela.FontSize(float32(l.Size)), tela.FontWeight(float32(l.Weight)),
			If(area.W > 0, tela.Width(float32(area.W))),
			Bind(it.Text, func(text string) { s.write(id, text) }),
			OnKeyDown(func(e tela.KeyboardEvent) {
				e.StopPropagation() // letters are no shortcuts here
				if e.Key == tela.KeyEscape || e.CmdOrCtrl() && e.Key == tela.KeyEnter {
					e.PreventDefault()
					s.endEdit()
				}
			}),
		),
	)
}

// fieldLook returns the classes of the field in which the item is written, which
// set its text as the canvas draws it, and what the field says while empty.
func (it *Item) fieldLook() (class, placeholder string) {
	class = lineClass[it.Tone]
	switch {
	case it.Kind == KindNote:
		class, placeholder = "text-note-ink", "Write a note"
	case it.Kind == KindText:
		class += " text-nowrap min-w-4 pe-0.5" // room for the caret after the last letter
	case it.Fill:
		class = "text-background"
	}
	if _, centered := it.textArea(); centered {
		// Centered by its margins, which are none for a text higher than the
		// place: it goes down from the top, where it stays once the item has
		// grown for it, a frame later (fitText).
		class += " text-center my-auto"
	}
	return class, placeholder
}
