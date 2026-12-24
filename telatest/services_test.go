package telatest_test

import (
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/desktop"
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

// shareApp shares a link, and copies it where nothing shares.
func shareApp(files ...string) func() tela.Node {
	return func() tela.Node {
		status, setStatus := tela.UseState("")
		share := func() {
			err := desktop.Share(desktop.ShareData{Title: "Trip", URL: "https://example.com/trip", Files: files}, func(shared bool, err error) {
				setStatus.Set(fmt.Sprint("shared ", shared, " ", err))
			})
			switch {
			case errors.Is(err, desktop.ErrUnsupported):
				setStatus.Set("copied")
			case err != nil:
				setStatus.Set("failed")
			}
		}
		return Div(Button(OnClick(share), Text("Share")), P(Text(status)))
	}
}

func TestShare(t *testing.T) {
	app := telatest.Mount(t, tela.C(shareApp("notes/trip.txt")))
	share := func() { app.Click(telatest.ByRole("button", "Share")) }
	share()
	got := app.ShareSheets()
	abs, _ := filepath.Abs("notes/trip.txt")
	if want := []desktop.ShareData{{Title: "Trip", URL: "https://example.com/trip", Files: []string{abs}}}; !reflect.DeepEqual(got, want) {
		t.Errorf("shares %+v, want %+v", got, want)
	}
	if n := len(app.FileDialogs()); n != 0 {
		t.Errorf("%d file dialogs", n)
	}
	app.AnswerShare(true)
	app.ExpectText("shared true <nil>")
	share()
	app.AnswerShare(false)
	app.ExpectText("shared false <nil>")
	app.Unsupported(telatest.Sharing)
	share()
	app.ExpectText("copied")
}

// awakeSwitch is a component that keeps the screen on while its switch is on.
type awakeSwitch struct{ name string }

func (s awakeSwitch) Build() tela.Node {
	on, set := tela.UseState(false)
	err := desktop.UseKeepAwake(on)
	return Button(OnClick(func() { set.Set(!on) }), Text(s.name),
		If(errors.Is(err, desktop.ErrUnsupported), Text(" cannot")))
}

func TestKeepAwake(t *testing.T) {
	drop := tela.Setter[bool]{}
	screen := func() tela.Node {
		gone, set := tela.UseState(false)
		drop = set
		return Div(awakeSwitch{"One"}, If(!gone, awakeSwitch{"Two"}))
	}
	app := telatest.Mount(t, tela.C(screen))
	is := func(when string, want bool) {
		t.Helper()
		if got := app.KeepsAwake(); got != want {
			t.Errorf("%s: KeepsAwake() = %v", when, got)
		}
	}
	click := func(name string) { app.Click(telatest.ByText(name)) }
	is("at first", false)
	click("One")
	click("Two")
	click("One")
	is("one of two", true)
	drop.Set(true)
	is("the other unmounted", false)
	app.Unsupported(telatest.WakeLocks)
	click("One")
	app.ExpectText("One cannot")
	is("unsupported", false)
}

func TestOnline(t *testing.T) {
	builds := 0
	status := func() tela.Node {
		builds++
		return P(Text(map[bool]string{true: "online", false: "offline"}[desktop.UseOnline()]))
	}
	late := tela.Setter[bool]{}
	app := telatest.Mount(t, tela.C(func() tela.Node {
		both, set := tela.UseState(false)
		late = set
		return Div(tela.C(status), If(both, P(Text("and"), tela.C(status))))
	}))
	app.ExpectText("online")
	app.SetOnline(false)
	app.ExpectText("offline")
	before := builds
	app.SetOnline(false)
	if builds != before {
		t.Error("the same again builds the component")
	}
	late.Set(true)
	if n := app.Count(telatest.ByText("offline")); n != 2 {
		t.Errorf("%d say offline, one of which mounted offline", n)
	}
	app.SetOnline(true)
	late.Set(false)
	app.ExpectNoText("offline")
}

func TestBadge(t *testing.T) {
	var err error
	app := telatest.Mount(t, tela.C(func() tela.Node {
		unread, set := tela.UseState(3)
		tela.UseEffectDo(func() { err = desktop.SetBadge(unread) }, unread)
		return Div(Button(OnClick(func() { set.Set(0) }), Text("Read all")), Button(OnClick(func() { set.Set(1) }), Text("Receive")))
	}))
	if got := app.Badge(); got != 3 || err != nil {
		t.Errorf("Badge() = %d, %v", got, err)
	}
	app.Click(telatest.ByRole("button", "Read all"))
	if got := app.Badge(); got != 0 || err != nil {
		t.Errorf("read, Badge() = %d, %v", got, err)
	}
	app.Unsupported(telatest.Badges)
	app.Click(telatest.ByRole("button", "Receive"))
	if got := app.Badge(); got != 0 || !errors.Is(err, desktop.ErrUnsupported) {
		t.Errorf("unsupported, Badge() = %d, %v", got, err)
	}
}
