package telatest_test

import (
	"strings"
	"testing"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/telatest"
)

// phone is a phone held upright, phoneKeyboard its keyboard and phoneSide
// its insets when it is held sideways.
var (
	phone     = telatest.Insets{Top: 47, Bottom: 34}
	phoneSide = telatest.Insets{Right: 47, Bottom: 21, Left: 47}
)

const phoneKeyboard = 300

// glowPage is a page with the background of examples/player.
func glowPage(children ...tela.Child) tela.Node {
	return Div(append([]tela.Child{Class("flex h-full flex-col gap-3 bg-black bg-radial-[at_25%_15%] from-violet-700 to-black to-70% p-4 text-white")}, children...)...)
}

func rows(n int) tela.Node {
	var items []tela.Child
	for i := range n {
		items = append(items, Div(Key(i), Class("rounded-lg bg-white/15 p-3"), Textf("Row %d", i+1)))
	}
	return Div(append([]tela.Child{Class("flex min-h-0 flex-1 flex-col gap-2 overflow-y-auto")}, items...)...)
}

// barsApp has a header under the status bar and tabs over the home
// indicator, with the safe area classes.
func barsApp() tela.Node {
	return Div(Class("flex h-full flex-col bg-white text-slate-900"),
		Div(Class("bg-indigo-600 px-safe-or-4 pt-safe-offset-3 pb-3 text-lg font-semibold text-white"), Text("Photos")),
		Div(Class("flex-1 overflow-y-auto px-safe-or-4 py-3"), Text(strings.Repeat("The quick brown fox jumps over the lazy dog. ", 8))),
		Div(Class("flex justify-around border-t border-slate-200 bg-slate-100 px-safe pt-3 pb-safe-or-3"),
			Button(Text("Library")), Button(Text("Albums")), Button(Text("Search"))),
	)
}

// tabsApp has a header and tabs with rounded top corners over a page with a
// gradient, and knows nothing of phones. bar are the classes of its bars.
func tabsApp(bar string) tela.Component {
	return Div(Class("relative flex h-full flex-col bg-linear-to-b from-sky-300 to-amber-200 text-slate-900"),
		Div(Class("border-b border-slate-900/20 px-4 py-3 text-lg font-semibold", bar), Text("Photos")),
		Div(Class("min-h-0 grow overflow-y-auto px-4"), Text(strings.Repeat("The quick brown fox jumps over the lazy dog. ", 40))),
		Div(Class("absolute inset-x-0 bottom-0 flex justify-around rounded-t-3xl border border-slate-900/20 px-4 py-3 shadow-[0_-4px_12px_rgb(0_0_0/0.25)]", bar),
			Button(Text("Library")), Button(Text("Albums")), Button(Text("Search"))),
	)
}

func TestInsetsGoldens(t *testing.T) {
	const w, h = 390, 560
	const solid, glass = "bg-white", "bg-white/50 backdrop-blur-md"
	page := glowPage(Div(Class("text-lg"), Text("Queue")), rows(4))
	for _, c := range []struct {
		name string
		root tela.Component
		w, h float32
		in   telatest.Insets
		opts []telatest.Option
	}{
		{"page", page, w, h, phone, nil},
		{"side", page, h, w, phoneSide, nil},
		{"keyboard", page, w, h, telatest.Insets{Top: 47, Bottom: 34, Keyboard: phoneKeyboard}, nil},
		{"scrim", Div(Class("h-full"), page, Div(Class("fixed inset-0 flex items-center justify-center bg-black/50 backdrop-blur-sm"),
			Div(Class("rounded-xl bg-white p-6 text-slate-900 shadow-xl"), Text("Delete the queue?")))), w, h, phone, nil},
		{"edge", tela.C(barsApp), w, h, phone, []telatest.Option{telatest.EdgeToEdge()}},
		{"edge_side", tela.C(barsApp), h, w, phoneSide, []telatest.Option{telatest.EdgeToEdge()}},
		{"edge_off", tela.C(barsApp), w, h, phone, nil},
		{"bars", tabsApp(solid), w, h, phone, nil},
		{"bars_side", tabsApp(solid), h, w, phoneSide, nil},
		{"bars_keyboard", tabsApp(solid), w, h, telatest.Insets{Top: 47, Bottom: 34, Keyboard: phoneKeyboard}, nil},
		{"bars_glass", tabsApp(glass), w, h, phone, nil},
		{"bars_glass_side", tabsApp(glass), h, w, phoneSide, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			opts := append([]telatest.Option{telatest.Size(c.w, c.h), telatest.WithInsets(c.in), telatest.CheckDamage()}, c.opts...)
			telatest.Mount(t, c.root, opts...).Golden("insets_" + c.name + ".png")
		})
	}
}

// TestSetInsets: the keyboard comes and goes over a page: what is at the
// bottom moves up with it, in either mode, and back.
func TestSetInsets(t *testing.T) {
	root := Div(Class("flex h-full flex-col justify-end pb-safe-or-2 bg-white"), Button(Class("h-10"), Text("Send")))
	send := telatest.ByRole("button", "Send")
	for _, c := range []struct {
		name         string
		opts         []telatest.Option
		rest, typing float32 // the bottom of the button
	}{
		{"safe area", nil, 800 - 34 - 8, 800 - phoneKeyboard - 8},
		{"edge to edge", []telatest.Option{telatest.EdgeToEdge()}, 800 - 34, 800 - phoneKeyboard - 8},
	} {
		app := telatest.Mount(t, root, append([]telatest.Option{telatest.Size(390, 800), telatest.WithInsets(phone), telatest.CheckDamage()}, c.opts...)...)
		bottom := func() float32 { r := app.Bounds(send); return r.Y + r.Height }
		if got := bottom(); got != c.rest {
			t.Errorf("%s: the button ends at %g, want %g", c.name, got, c.rest)
		}
		app.SetInsets(telatest.Insets{Top: 47, Bottom: 34, Keyboard: phoneKeyboard})
		if got := bottom(); got != c.typing {
			t.Errorf("%s, with the keyboard: the button ends at %g, want %g", c.name, got, c.typing)
		}
		app.Click(send)
		app.SetInsets(phone)
		if got := bottom(); got != c.rest {
			t.Errorf("%s, without the keyboard: the button ends at %g, want %g", c.name, got, c.rest)
		}
	}
}

// TestEdgeToEdgeFromApp: FromApp takes the field of the App, and a mounted
// app and Render draw the same.
func TestEdgeToEdgeFromApp(t *testing.T) {
	opts := []telatest.Option{telatest.FromApp(tela.App{EdgeToEdge: true, Width: 300, Height: 400}), telatest.WithInsets(phone)}
	root := Div(Class("size-full"))
	app := telatest.Mount(t, root, opts...)
	img, err := telatest.Render(root, opts...)
	if err != nil {
		t.Fatal(err)
	}
	if got := app.Screenshot(); got.Rect != img.Rect || string(got.Pix) != string(img.Pix) {
		t.Error("Render differs from Mount")
	}
	js, err := telatest.LayoutJSON(root, opts...)
	if err != nil {
		t.Fatal(err)
	}
	if string(js) != string(app.LayoutJSON()) {
		t.Errorf("LayoutJSON differs: %s\n%s", js, app.LayoutJSON())
	}
	if _, err := telatest.Render(root, telatest.WithInsets(telatest.Insets{Top: -1})); err == nil {
		t.Error("a negative inset is no error")
	}
}
