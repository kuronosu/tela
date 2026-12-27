package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"math"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/desktop"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/internal/core"
	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/semantics"
	"github.com/kuronosu/tela/kit"
)

// A check gives the window a phone's insets, on a desktop too, whose apps do not
// carry what paints them. Phones and browsers have it without a call.
func init() {
	if !phone() && runtime.GOOS != "js" {
		core.UsePhone()
	}
}

// systemChecks are of the window and what the system says of itself.
var systemChecks = []check{
	{name: "the size and the scale make sense", run: func(t *T) {
		m := t.metrics()
		if w, h := m.Size.W, m.Size.H; w < 200 || h < 200 || w > 20000 || h > 20000 {
			t.errorf("the window is %.0fx%.0f", w, h)
		}
		if m.Scale < 0.5 || m.Scale > 8 {
			t.errorf("the scale is %v", m.Scale)
		}
		t.notef("%.0fx%.0f at %.4g, insets %v, keyboard %.0f", m.Size.W, m.Size.H, m.Scale, m.Safe, m.Keyboard)
	}},
	{name: "the frame has the window's pixels, and is not blank", run: func(t *T) {
		colors := []uint32{0xff0000, 0x00ff00, 0x0000ff, 0xff00ff}
		t.show(Div(Class("p-4 flex flex-col gap-2 bg-white"), Text("Not blank"), Map(colors, func(c uint32) tela.Node {
			id := fmt.Sprintf("c%06x", c)
			return Div(Key(id), TestID(id), Class("w-20 h-8"), tela.Bg(tela.Hex(fmt.Sprintf("#%06x", c))))
		})))
		for _, c := range colors {
			t.painted(fmt.Sprintf("#c%06x", c), 0.5, 0.5, rgb(c))
		}
		m := t.metrics()
		var size image.Point
		seen := map[color.RGBA]bool{}
		t.ui(func(h *core.Host) {
			if img := h.FramePixels(h.Window()); img != nil {
				size = img.Rect.Size()
				for y := range size.Y {
					for x := range size.X {
						seen[img.RGBAAt(x, y)] = true
					}
				}
			}
		})
		equal(t, "the frame", size, m.Physical())
		if len(seen) < 10 {
			t.errorf("the frame has %d colors", len(seen))
		}
	}},
	{name: "the renderer", run: func(t *T) {
		var by string
		t.ui(func(h *core.Host) { by = renderer(h) })
		t.notef("drawn by the %s", by)
	}},
	{name: "the system's fonts are found", run: func(t *T) {
		// Of a phone, the start of the name of the font that its own apps use.
		// San Francisco calls itself "System Font" on iOS 27.
		own := map[string]string{"ios": "System Font", "android": "Roboto"}[runtime.GOOS]
		for _, family := range []string{"system-ui", "serif", "monospace", "emoji"} {
			var font string
			t.ui(func(h *core.Host) { font = core.FontOf(h, family) })
			t.notef("%s is %q", family, font)
			if font == "" {
				t.errorf("no font for %s", family)
			}
			if family == "system-ui" && !strings.HasPrefix(font, own) {
				t.errorf("the interface is not written with the system's font, %q", own)
			}
		}
	}},
	{name: "the content is inside the insets, a background under them", run: func(t *T) {
		m := t.stillInsets() // the system tells them too while its keyboard goes away
		inside := func(spec string, in platform.Insets, keyboard float32) {
			b := t.box(spec)
			bottom := m.Size.H - max(in.Bottom, keyboard)
			if b.X < in.Left-1 || b.Y < in.Top-1 || b.X+b.W > m.Size.W-in.Right+1 || b.Y+b.H > bottom+1 {
				t.errorf("%s at %.0f,%.0f %.0fx%.0f is not inside the insets %v", spec, b.X, b.Y, b.W, b.H, in)
			}
		}
		inside("region Stage", m.Safe, m.Keyboard)
		// The insets of a phone, as a backend tells them.
		fake := platform.Insets{Top: 50, Right: 20, Bottom: 40, Left: 10}
		t.send(platform.InsetsEvent{Safe: fake})
		defer t.send(platform.InsetsEvent{Safe: m.Safe, Keyboard: m.Keyboard})
		t.show(Div(TestID("page"), Class("fixed inset-0 bg-[#ff0000]"), Div(TestID("in"), Class("h-full"))))
		inside("#in", fake, 0)
		about(t, "the width of the page", t.box("#in").W, m.Size.W-30)
		w, h := m.Size.W, m.Size.H
		for _, p := range []struct {
			side string
			x, y float32
		}{{"top", w / 2, 25}, {"bottom", w / 2, h - 20}, {"left", 5, h / 2}, {"right", w - 10, h / 2}} {
			if c := t.pixel(p.x, p.y); !near(c, rgb(0xff0000), 3) {
				t.errorf("under the inset at the %s is %s, want the page's background", p.side, hex(c))
			}
		}
		t.send(platform.InsetsEvent{Safe: m.Safe, Keyboard: m.Keyboard})
		t.frame()
		inside("region Stage", m.Safe, m.Keyboard)
	}},
	{name: "dark mode reaches hooks and classes", run: preference("dark", useDark,
		func(s *platform.SystemSettings, on bool) { s.DarkMode, s.LightMode = on, !on })},
	{name: "reduced motion reaches hooks and classes", run: preference("motion-reduce", tela.UseReducedMotion,
		func(s *platform.SystemSettings, on bool) { s.ReducedMotion = on })},
	{name: "high contrast reaches hooks and classes", run: preference("contrast-more", tela.UseHighContrast,
		func(s *platform.SystemSettings, on bool) { s.HighContrast = on })},
	{name: "the text scale reaches hooks and sizes", run: func(t *T) {
		t.show(tela.C(func() tela.Node {
			return Div(TestID("box"), Class("p-4 text-base"), Text(fmt.Sprint(tela.UseTextScale())))
		}))
		was := t.text("#box")
		before := t.box("#box").H
		scale := 1.5
		if was == "1.5" {
			scale = 1.25
		}
		back := t.changed(func(s *platform.SystemSettings) { s.TextScale = scale })
		defer back()
		t.expect("#box", fmt.Sprint(scale))
		var old float64
		fmt.Sscan(was, &old)
		if got, want := t.box("#box").H, before*float32(scale/old); math.Abs(float64(got-want)) > 2 {
			t.errorf("the box is %.1f high at %v, want %.1f", got, scale, want)
		}
		back()
		t.expect("#box", was)
		about(t, "the height again", t.box("#box").H, before)
	}},
	{name: "text twice as large stays inside its buttons", run: func(t *T) {
		back := t.changed(func(s *platform.SystemSettings) { s.TextScale = 2 })
		defer back()
		t.show(Div(Class("p-4 flex flex-col items-start gap-4"),
			kit.Button{Text: "Save changes"},
			kit.Button{Size: kit.Sm, Variant: kit.Outline, Text: "Cancel the order"},
			Button(Class("px-4 py-2 rounded-md border"), Text("Send the report to everyone")),
		))
		stage := t.box("region Stage")
		for _, name := range []string{"Save changes", "Cancel the order", "Send the report to everyone"} {
			b := t.el("button " + name)
			out := b.Bounds
			if out.X1 > stage.X+stage.W+1 {
				t.errorf("%q goes beyond the window, to %.0f", name, out.X1)
			}
			texts := 0
			b.Walk(func(n *semantics.Node) bool {
				if r := n.Bounds; n.Kind == semantics.KindText {
					texts++
					if r.X0 < out.X0-1 || r.Y0 < out.Y0-1 || r.X1 > out.X1+1 || r.Y1 > out.Y1+1 {
						t.errorf("the text of %q is %v in a button of %v", name, r, out)
					}
				}
				return true
			})
			if texts == 0 {
				t.errorf("%q has no text", name)
			}
		}
	}},
	{name: "the screen reader's tree", run: func(t *T) {
		t.show(accessible())
		var got []string
		t.el("region Stage").Walk(func(n *semantics.Node) bool {
			if n.Kind == semantics.KindElement && n.Role != "generic" && n.Role != "region" {
				got = append(got, strings.TrimSpace(n.Role+" "+n.Name))
			}
			return true
		})
		want := []string{"heading Orders", "button Save", "checkbox Paid", "textbox Customer", "link Help", "list Items", "listitem"}
		if len(got) < len(want) || !slices.Equal(got[:len(want)], want) {
			t.errorf("the tree has %q, want %q first", got, want)
		}
	}},
	{name: "a screen reader clicks and scrolls", run: func(t *T) {
		t.show(accessible())
		// act does what an accessibility bridge asks of the tree.
		act := func(spec string, do func(*core.Tree, semantics.NodeID) error) {
			id := t.el(spec).ID
			var err error
			t.ui(func(h *core.Host) { err = do(h.Tree(), id) })
			t.must(spec, err)
			t.frame()
		}
		click := func(tree *core.Tree, id semantics.NodeID) error { return tree.ClickNode(id) }
		act("button Save", click)
		t.expect("#said", "saved")
		act("checkbox Paid", click)
		equal(t, "the checkbox", t.el("checkbox Paid").Checked, semantics.ToggleTrue)
		first := t.box("#first").Y
		act("list Items", func(tree *core.Tree, id semantics.NodeID) error { return tree.ScrollNodeBy(id, 0, 60) })
		about(t, "a scroll of 60", first-t.box("#first").Y, 60)
		act("#last", func(tree *core.Tree, id semantics.NodeID) error { return tree.ScrollNodeIntoView(id) })
		list, last := t.box("#list"), t.box("#last")
		if last.Y < list.Y-1 || last.Y+last.H > list.Y+list.H+1 {
			t.errorf("the last item is at %.0f after a scroll into view, the list from %.0f to %.0f", last.Y, list.Y, list.Y+list.H)
		}
	}},
	{name: "a turn of the screen lays the page out again", run: func(t *T) {
		t.show(Div(TestID("wide"), Class("w-full h-4")))
		m := t.metrics()
		wide, stage := t.box("#wide").W, t.box("region Stage")
		turned := m
		turned.Size = platform.Size{W: m.Size.H, H: m.Size.W}
		t.send(platform.ConfigureEvent{Metrics: turned})
		defer t.send(platform.ConfigureEvent{Metrics: m})
		t.frame()
		about(t, "the width, turned", t.box("#wide").W, wide+m.Size.H-m.Size.W)
		about(t, "the stage's height, turned", t.box("region Stage").H, stage.H+m.Size.W-m.Size.H)
		t.send(platform.ConfigureEvent{Metrics: m})
		t.frame()
		about(t, "the width, back", t.box("#wide").W, wide)
		about(t, "the stage's height, back", t.box("region Stage").H, stage.H)
	}},
	{name: "a second window opens and closes", run: func(t *T) {
		t.show(tela.C(func() tela.Node {
			open, set := tela.UseStateSet(true)
			return Div(If(open, tela.Component(tela.Window{Title: "Second", Width: 300, Height: 200,
				OnClose: func() { set(false) }, Root: Div(Class("p-4"), Text("In the second window"))})))
		}))
		windows := func() (all []platform.Window) {
			t.ui(func(h *core.Host) { all = h.Windows() })
			return all
		}
		if phone() && len(windows()) == 1 {
			t.skipf("an app has one window here")
		}
		t.wait("there are two windows", func() bool { return len(windows()) == 2 })
		second := windows()[1]
		t.wait("the second window shows its text", func() (ok bool) {
			t.ui(func(h *core.Host) {
				if h.FramePixels(second) != nil {
					h.TreeOf(second).Semantics().Walk(func(n *semantics.Node) bool {
						ok = ok || n.Text == "In the second window"
						return true
					})
				}
			})
			return ok
		})
		t.ui(func(h *core.Host) { h.Handle(second).Close() })
		t.wait("the second window is closed", func() bool { return len(windows()) == 1 })
	}},
	{name: "the app's menu bar", run: func(t *T) {
		var failed error
		t.show(Div(desktop.AppMenuBar{
			Menus:   []desktop.MenuItem{{Label: "Selftest", Submenu: []desktop.MenuItem{{Label: "Nothing"}}}},
			OnError: func(err error) { failed = err },
		}))
		var err error
		t.ui(func(*core.Host) { err = failed })
		t.must("the menu bar", err)
	}},
	{name: "a popup menu of the system", hand: true, run: func(t *T) {
		chosen := make(chan bool, 1)
		t.byTouch("Show a menu", func() error {
			return desktop.PopupMenu(tela.WindowHandle{}, tela.Point{X: 40, Y: 120}, []desktop.MenuItem{{Label: "Choose me"}},
				func(yes bool, _ error) { offer(chosen, yes) })
		})
		if !<-chosen {
			t.errorf("the menu went away without a choice")
		}
	}},
	{name: "gamepads are listed", run: func(t *T) {
		if phone() {
			t.skipf("Tela reads no gamepads on a phone")
		}
		ref := core.NewElementRef()
		var in *tela.GameInput
		t.show(tela.C(func() tela.Node {
			in = tela.UseGameInput(ref)
			return Div(Ref(ref), TabIndex(0), Class("w-20 h-20"))
		}))
		// The first call for a gamepad opens them; the frames after it have them.
		var names []string
		read := func() {
			t.ui(func(*core.Host) {
				names = nil
				f := in.Read()
				for i := range 8 {
					if pad := f.Pad(i); pad.Connected {
						names = append(names, pad.Name)
					}
				}
			})
		}
		read()
		t.frame()
		read()
		t.notef("connected: %q", names)
	}},
	{name: "a component becomes a PDF", run: func(t *T) {
		doc := Div(Class("p-6"), H1(Class("text-2xl font-bold"), Text("Receipt ñ")),
			Range(80, func(i int) tela.Node {
				return Div(Key(i), Class("flex justify-between border-b py-1"), Span(Text("An item")), Span(Text("$ 12.50")))
			}))
		var pdf bytes.Buffer
		var pages int
		var err error
		t.ui(func(*core.Host) {
			var d *tela.Document
			if d, err = tela.Paginate(doc, tela.PDFOptions{Format: "A4", Title: "Selftest"}); err == nil {
				pages = d.Pages()
				err = d.WritePDF(&pdf)
			}
		})
		t.must("exporting", err)
		if b := pdf.Bytes(); !bytes.HasPrefix(b, []byte("%PDF-")) || !bytes.Contains(b, []byte("%%EOF")) {
			t.errorf("%d bytes that are no PDF", len(b))
		}
		if pages < 2 {
			t.errorf("80 rows are on %d pages", pages)
		}
		t.notef("%d pages, %d KB", pages, pdf.Len()/1024)
	}},
	{name: "a page is printed", hand: true, run: func(t *T) {
		ended := make(chan error, 1)
		t.byTouch("Print a page", func() error {
			doc, err := tela.Paginate(Div(Class("p-6 text-2xl"), Text("Tela selftest")), tela.PDFOptions{})
			if err != nil {
				return err
			}
			return desktop.Print(doc, func(_ desktop.PrintResult, err error) { offer(ended, err) })
		})
		t.must("printing", <-ended)
		if !t.ask("Did the print dialog show the page?") {
			t.errorf("no page to print")
		}
	}},
	{name: "pages that go leave no memory", limit: 90 * time.Second, run: func(t *T) {
		page := func(n int) tela.Node {
			return Div(Class("grid grid-cols-3 gap-1 p-2"), Range(60, func(i int) tela.Node {
				return Div(Key(i), Class("rounded-lg border shadow-md p-1 text-xs bg-linear-to-b from-white to-stone-200"),
					Div(Class("font-bold"), Textf("Page %d", n)), Button(OnClick(func() {}), Text("Open")))
			}))
		}
		heap := func() float64 {
			t.show(Div())
			runtime.GC()
			runtime.GC()
			var m runtime.MemStats
			runtime.ReadMemStats(&m)
			return float64(m.HeapAlloc) / (1 << 20)
		}
		// The first ones fill the caches.
		for i := range 10 {
			t.show(page(i))
		}
		before := heap()
		for i := range 200 {
			t.show(page(10 + i))
		}
		after := heap()
		t.notef("the heap is %.1f MB before and %.1f MB after", before, after)
		// A page on the stage weighs about 1.6 MB: eight of the 200 that
		// stay are a leak.
		if after > before+12 {
			t.errorf("the heap grew %.1f MB", after-before)
		}
	}},
	{name: "a window at rest draws no frames", run: func(t *T) {
		t.show(Div(Class("p-4"), Text("Nothing to do")))
		presents := func() (n int) {
			t.ui(func(h *core.Host) { n = h.Presents() })
			return n
		}
		before := presents()
		time.Sleep(time.Second)
		equal(t, "frames in a second", presents()-before, 0)
	}},
}

// accessible is a page with something of each for a screen reader.
func accessible() tela.Node {
	return said(func(say func(string)) tela.Node {
		items := make([]int, 20)
		return Div(Class("flex flex-col items-start gap-2"),
			H1(Text("Orders")),
			Button(OnClick(func() { say("saved") }), Text("Save")),
			kit.Checkbox{AriaLabel: "Paid"},
			Input(AriaLabel("Customer"), Class("border")),
			A(Href("https://telaui.dev"), Text("Help")),
			Div(TestID("list"), Role("list"), AriaLabel("Items"), Class("w-full h-[100px] overflow-y-auto"),
				Range(len(items), func(i int) tela.Node {
					id := "item"
					switch i {
					case 0:
						id = "first"
					case len(items) - 1:
						id = "last"
					}
					return Div(Key(i), Role("listitem"), TestID(id), Class("h-8"), Textf("Item %d", i+1))
				})))
	})
}

// changed gives the window the system's settings with a change, as a backend
// does when the user makes one, and returns what gives it the real ones again.
func (t *T) changed(change func(*platform.SystemSettings)) (back func()) {
	var real platform.SystemSettings
	t.ui(func(h *core.Host) { real = core.SettingsOf(h) })
	s := real
	change(&s)
	t.send(platform.SettingsEvent{Settings: s})
	t.frame()
	return func() {
		t.send(platform.SettingsEvent{Settings: real})
		t.frame()
	}
}

func useDark() bool { return tela.UseColorScheme() == tela.Dark }

// preference checks a setting that is on or off: the hook says it and the class
// variant applies, after a change and after the change back.
func preference(variant string, hook func() bool, set func(*platform.SystemSettings, bool)) func(*T) {
	return func(t *T) {
		t.show(tela.C(func() tela.Node {
			return Div(TestID("box"), Class("w-[80px] h-10", variant+":w-[40px]"), Text(fmt.Sprint(hook())))
		}))
		is := func(on bool) {
			t.expect("#box", fmt.Sprint(on))
			width := float32(80)
			if on {
				width = 40
			}
			about(t, "the box with "+variant+":", t.box("#box").W, width)
		}
		was := t.text("#box") == "true"
		is(was)
		back := t.changed(func(s *platform.SystemSettings) { set(s, !was) })
		defer back()
		is(!was)
		back()
		is(was)
	}
}
