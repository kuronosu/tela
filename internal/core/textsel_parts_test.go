package core

import (
	"image"
	"image/color"
	"image/draw"
	"testing"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/platform"
)

// Tests of what a selection does with the inline elements and the images it
// covers, and of the clicks of the other buttons. The expected values are
// headless Chromium 159's.

func fillImage(c color.RGBA, w, h int) *image.RGBA {
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(m, m.Rect, image.NewUniform(c), image.Point{}, draw.Src)
	return m
}

func nearlyRGBA(a, b color.RGBA) bool {
	near := func(a, b uint8) bool { return max(a, b)-min(a, b) <= 1 }
	return near(a.R, b.R) && near(a.G, b.G) && near(a.B, b.B) && a.A == b.A
}

// A span with select-none is neither highlighted nor copied, one with
// select-text in a select-none paragraph is, and each has its own selection:
// colors.
func TestTextSelInlineStyles(t *testing.T) {
	root := div(Class("p-4 w-96 bg-white leading-6"),
		p(Key("a"), Text("aa "), span(Key("none"), Class("select-none"), Text("none")), Text(" ccc")),
		p(Key("b"), Class("select-none"), Text("no "), span(Key("text"), Class("select-text"), Text("text")), Text(" no")),
		p(Key("c"), Text("dd "), span(Key("col"), Class("selection:bg-red-500 selection:text-white"), Text("red ii"))),
		p(Key("d"), Text("end")))
	x := newKeys(t, root, 400, 200)
	tr := x.tree()
	x.ctrl("a", 0)
	x.settle()
	if got, want := tr.SelectedText(), "aa  ccc\ntext\ndd red ii\nend"; got != want {
		t.Errorf("selected %q, want %q", got, want)
	}
	img := x.w.Frame()
	blue, red, white := color.RGBA{51, 103, 209, 255}, color.RGBA{251, 44, 54, 255}, color.RGBA{255, 255, 255, 255} // red-500
	at := func(k string, off int, dx float32) color.RGBA {
		pt := textAt(t, tr, k, off, dx)
		return img.RGBAAt(int(pt.X), int(pt.Y)+9) // under the letters
	}
	for _, c := range []struct {
		k    string
		off  int
		dx   float32
		want color.RGBA
	}{
		{"a", 1, 0, blue}, {"a", 5, 0, white}, {"a", 9, 0, blue}, {"a", 11, 2, blue},
		{"b", 1, 0, white}, {"b", 5, 0, blue}, {"b", 9, 0, white}, {"b", 10, 2, white},
		{"c", 1, 0, blue}, {"c", 5, 0, red}, {"c", 9, 2, red},
	} {
		if got := at(c.k, c.off, c.dx); !nearlyRGBA(got, c.want) {
			t.Errorf("%s at %d+%g: %v, want %v", c.k, c.off, c.dx, got, c.want)
		}
	}

	// A press on the select-none span starts nothing; one on the
	// select-text span does.
	x.drag(textAt(t, tr, "a", 5, 0), textAt(t, tr, "a", 10, 0))
	if got := tr.SelectedText(); got != "aa  ccc\ntext\ndd red ii\nend" {
		t.Errorf("a press on select-none changed the selection to %q", got)
	}
	x.clickAt(textAt(t, tr, "d", 1, 0))
	x.drag(textAt(t, tr, "b", 3, 1), textAt(t, tr, "b", 5, 0))
	if got := tr.SelectedText(); got != "te" {
		t.Errorf("a drag in select-text selected %q", got)
	}
}

// The style of a span changes under a selection.
func TestTextSelInlineStyleChanges(t *testing.T) {
	var set Setter[string]
	app := Component(func() Node {
		c, sc := UseState("")
		set = sc
		return div(Class("p-4 w-96 bg-white leading-6"), p(Key("a"), Text("aa "), span(Class(c), Text("bbbb")), Text(" ccc")))
	})
	x := newKeys(t, app, 400, 100)
	tr := x.tree()
	x.ctrl("a", 0)
	x.settle()
	at := func() color.RGBA {
		pt := textAt(t, tr, "a", 5, 0)
		return x.w.Frame().RGBAAt(int(pt.X), int(pt.Y)+9)
	}
	for _, c := range []struct {
		class string
		want  color.RGBA
	}{
		{"", color.RGBA{51, 103, 209, 255}},
		{"select-none", color.RGBA{255, 255, 255, 255}},
		{"selection:bg-red-500", color.RGBA{251, 44, 54, 255}},
		{"", color.RGBA{51, 103, 209, 255}},
	} {
		set.Set(c.class)
		x.settle()
		if got := at(); !nearlyRGBA(got, c.want) {
			t.Errorf("%q: %v, want %v", c.class, got, c.want)
		}
	}
}

// An image in the selection is covered with its color, translucent: over its
// border box and as high as its line.
func TestTextSelImages(t *testing.T) {
	pic := func(k string, c color.RGBA, cl string) Node {
		return img(Key(k), Class(cl), Src(fillImage(c, 20, 10)))
	}
	red := color.RGBA{255, 0, 0, 255}
	root := div(Class("p-4 w-96 bg-white leading-6"),
		p(Key("a"), Text("aa "), pic("in", red, "inline-block w-5 h-2.5"), Text(" bb")),
		pic("block", red, "block w-5 h-2.5 selection:bg-[#ffcc00]"),
		pic("none", red, "block w-5 h-2.5 select-none"),
		p(Key("b"), Text("cc")),
		pic("out", red, "block w-5 h-2.5"))
	x := newKeys(t, root, 400, 200)
	tr := x.tree()
	at := func(k string, dy float32) color.RGBA {
		r := windowRect(keyed(tr, k).box)
		return x.w.Frame().RGBAAt(int(r.Center().X), int(r.Center().Y+dy))
	}
	check := func(what string, in, block, none, out color.RGBA) {
		t.Helper()
		for k, want := range map[string]color.RGBA{"in": in, "block": block, "none": none, "out": out} {
			if got := at(k, 0); !nearlyRGBA(got, want) {
				t.Errorf("%s: %s is %v, want %v", what, k, got, want)
			}
		}
	}
	blue, amber := color.RGBA{0x33, 0x34, 0x9e, 255}, color.RGBA{0xff, 0x99, 0x00, 255}
	check("nothing selected", red, red, red, red)
	x.drag(textAt(t, tr, "a", 1, 0), textAt(t, tr, "b", 1, 0))
	x.settle()
	check("a drag past the images", blue, amber, red, red)
	// Above the image, in its line.
	if got, want := at("in", -8), (color.RGBA{51, 103, 209, 255}); !nearlyRGBA(got, want) {
		t.Errorf("above the inline image: %v, want the line's highlight %v", got, want)
	}
	// Within the first paragraph, after the image; then back before it.
	x.clickAt(textAt(t, tr, "b", 2, 9))
	a, in, back := textAt(t, tr, "a", 1, 0), textAt(t, tr, "a", 6, 0), textAt(t, tr, "a", 2, 0)
	x.send(move(a.X, a.Y), down(a.X, a.Y), moveHeld(in.X, in.Y))
	x.settle()
	check("a drag past the inline image", blue, red, red, red)
	x.send(moveHeld(back.X, back.Y))
	x.settle()
	check("back before it", red, red, red, red)
	x.send(moveHeld(in.X, in.Y), up(in.X, in.Y))
	x.w.SetFocused(false)
	x.b.Drain(x.h)
	x.settle()
	if got := at("in", 0); nearlyRGBA(got, blue) || nearlyRGBA(got, red) {
		t.Errorf("in a window without the focus: %v, want the gray tint", got)
	}
}

func (x *inputHarness) buttonAt(p gfx.Point, b platform.PointerButton) {
	x.send(move(p.X, p.Y), ptr(platform.PointerDown, p.X, p.Y, b, b.Mask()), ptr(platform.PointerUp, p.X, p.Y, b, 0))
}

// A double click takes the spaces after the word on Windows, in fields too.
func TestTextSelWindowsDoubleClick(t *testing.T) {
	root := div(Class("p-4 w-96"), p(Key("a"), Text("Hello brave world")), input(Key("f"), Class("w-64"), DefaultValue("Hello brave world")))
	for _, c := range []struct {
		fl   platform.Flavor
		want string
		end  int
	}{{platform.FlavorWindows, "brave ", 12}, {platform.FlavorLinux, "brave", 11}} {
		x := newFlavorKeys(t, root, c.fl)
		tr := x.tree()
		pt := textAt(t, tr, "a", 8, 0)
		x.click(pt.X, pt.Y)
		x.clickAt(pt)
		if got := tr.SelectedText(); got != c.want {
			t.Errorf("flavor %v: a double click selected %q, want %q", c.fl, got, c.want)
		}
		f := windowRect(keyed(tr, "f").box)
		fx := f.X0 + fieldOf(t, tr, "f").layout().Caret(textCursor(8)).X
		x.click(fx, f.Center().Y)
		x.click(fx, f.Center().Y)
		if s, e := x.selection("f"); s != 6 || e != c.end {
			t.Errorf("flavor %v: a double click in a field selected [%d, %d), want [6, %d)", c.fl, s, e, c.end)
		}
	}
}

// A context click on the Mac selects the word under it before its event, or
// the text of the link.
func TestTextSelMacContextClick(t *testing.T) {
	var at string
	var tr *Tree
	root := div(Class("p-4 w-96"), On("contextmenu", func(MouseEvent) { at = tr.SelectedText() }),
		p(Key("a"), Text("Hello brave world")),
		p(Key("l"), Text("See "), anchor(Href("https://example.com"), Text("the whole link")), Text(".")),
		p(Key("n"), Class("select-none"), Text("Not selectable")),
		input(Key("f"), Class("w-64"), DefaultValue("Hello brave world")))
	x := newFlavorKeys(t, root, platform.FlavorMac)
	tr = x.tree()
	x.buttonAt(textAt(t, tr, "a", 8, 0), platform.ButtonSecondary)
	if at != "brave" {
		t.Errorf("the contextmenu event saw %q selected, want the word", at)
	}
	x.drag(textAt(t, tr, "a", 2, 0), textAt(t, tr, "a", 13, 0))
	x.buttonAt(textAt(t, tr, "a", 8, 0), platform.ButtonSecondary)
	if at != "llo brave w" {
		t.Errorf("a click on the selection made it %q", at)
	}
	x.buttonAt(textAt(t, tr, "l", 7, 0), platform.ButtonSecondary)
	if at != "the whole link" {
		t.Errorf("a click on a link selected %q", at)
	}
	w := textAt(t, tr, "a", 14, 0)
	x.send(withMods(down(w.X, w.Y), platform.ModCtrl), withMods(up(w.X, w.Y), platform.ModCtrl))
	if at != "world" {
		t.Errorf("a Control click selected %q", at)
	}
	x.buttonAt(textAt(t, tr, "l", 7, 0), platform.ButtonSecondary)
	x.buttonAt(textAt(t, tr, "n", 7, 0), platform.ButtonSecondary)
	if at != "the whole link" {
		t.Errorf("a click on select-none text selected %q", at)
	}
	f := windowRect(keyed(tr, "f").box)
	fp := gfx.Point{X: f.X0 + fieldOf(t, tr, "f").layout().Caret(textCursor(8)).X, Y: f.Center().Y}
	x.buttonAt(fp, platform.ButtonSecondary)
	if s, e := x.selection("f"); s != 6 || e != 11 || at != "" {
		t.Errorf("a click in a field selected [%d, %d) and left %q", s, e, at)
	}
	// On the caret: it stays for a paste.
	x.clickAt(fp)
	x.buttonAt(fp, platform.ButtonSecondary)
	if s, e := x.selection("f"); s != 8 || e != 8 {
		t.Errorf("a click on the caret selected [%d, %d)", s, e)
	}
}

// What the user selects goes to the primary selection of Linux, and a middle
// click pastes it in a text field.
func TestPrimarySelection(t *testing.T) {
	var fired []string
	root := div(Class("p-4 w-96"), p(Key("a"), Text("Hello brave world")),
		input(Key("f"), Class("w-64"), DefaultValue("0123456789"), On("change", func(e ChangeEvent) { fired = append(fired, e.InputType) })),
		input(Key("pw"), Class("w-64"), FieldType("password"), DefaultValue("secret")))
	run := func(fl platform.Flavor) *inputHarness {
		x := newFlavorKeys(t, root, fl)
		tr := x.tree()
		x.drag(textAt(t, tr, "a", 6, 0), textAt(t, tr, "a", 11, 0))
		return x
	}
	x := run(platform.FlavorMac)
	if got := x.b.PrimaryText(); got != "" {
		t.Errorf("a Mac has a primary selection: %q", got)
	}
	x = run(platform.FlavorLinux)
	tr := x.tree()
	if got := x.b.PrimaryText(); got != "brave" {
		t.Errorf("a drag put %q", got)
	}
	if got := x.readClip(); got != "" {
		t.Errorf("a drag put %q on the clipboard", got)
	}
	inField := func(k string, off int) gfx.Point {
		r := windowRect(keyed(tr, k).box)
		return gfx.Point{X: r.X0 + fieldOf(t, tr, k).layout().Caret(textCursor(off)).X, Y: r.Center().Y}
	}
	// The middle click takes the focus, puts the caret and pastes.
	x.buttonAt(inField("f", 4), platform.ButtonMiddle)
	x.b.Drain(x.h)
	if got := x.value("f"); got != "0123brave456789" {
		t.Errorf("a middle click made the value %q", got)
	}
	if len(fired) != 1 || fired[0] != "insertFromPaste" {
		t.Errorf("change events %v", fired)
	}
	if s, e := x.selection("f"); s != 9 || e != 9 {
		t.Errorf("the caret is at [%d, %d), want 9", s, e)
	}
	// One that the system took away pastes nothing when its button goes up.
	mid, p := platform.ButtonMiddle, inField("f", 9)
	x.send(ptr(platform.PointerDown, p.X, p.Y, mid, mid.Mask()), ptr(platform.PointerCancel, p.X, p.Y, platform.ButtonNone, 0),
		ptr(platform.PointerUp, p.X, p.Y, mid, 0))
	x.b.Drain(x.h)
	if got := x.value("f"); got != "0123brave456789" {
		t.Errorf("a cancelled middle press made the value %q", got)
	}
	// Selections in fields: by the keyboard and by the pointer.
	x.press(platform.KeyHome, platform.CodeHome, platform.ModShift)
	if got := x.b.PrimaryText(); got != "0123brave" {
		t.Errorf("Shift+Home put %q", got)
	}
	x.clickAt(inField("f", 12))
	a, b := inField("f", 0), inField("f", 2)
	x.send(move(a.X, a.Y), down(a.X, a.Y), moveHeld(b.X, b.Y))
	if got := x.b.PrimaryText(); got != "0123brave" {
		t.Errorf("a drag put %q before its release", got)
	}
	x.send(up(b.X, b.Y))
	if got := x.b.PrimaryText(); got != "01" {
		t.Errorf("a drag in a field put %q", got)
	}
	// A password stays.
	x.clickAt(inField("pw", 1))
	x.ctrl("a", 0)
	if s, e := x.selection("pw"); s != 0 || e != 6 {
		t.Fatalf("Ctrl+A selected [%d, %d)", s, e)
	}
	if got := x.b.PrimaryText(); got != "01" {
		t.Errorf("a password went to the primary selection: %q", got)
	}
}
