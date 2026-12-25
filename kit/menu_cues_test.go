package kit_test

import (
	"testing"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/internal/core"
	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/testutil/rawwin"
	"github.com/kuronosu/tela/kit"
)

// cues counts the labels whose access key is underlined, a span in the text
// of the label.
func (a *menuRaw) cues() (n int) {
	var walk func(core.InspectNode)
	walk = func(in core.InspectNode) {
		if len(in.Inline) == 1 {
			n++
		}
		for _, c := range in.Children {
			walk(c)
		}
	}
	walk(a.tree.Inspect())
	return n
}

// mountCues is mountMenuRaw with Windows' key conventions, whatever the OS
// the test runs on: the Mac's have no access keys.
func mountCues(t *testing.T, page func() tela.Node) *menuRaw {
	t.Helper()
	theme := kit.Theme()
	b, host, win := rawwin.Mount(t, tela.C(page), 480, 360, 1, core.Config{Theme: (*core.Theme)(&theme), Flavor: platform.FlavorWindows})
	return &menuRaw{t: t, b: b, host: host, win: win, tree: host.Tree()}
}

func cuesItems() []kit.MenuItem[string] {
	return []kit.MenuItem[string]{
		{Key: "copy", Label: "Copy", AccessKey: 'C'},
		{Key: "more", Label: "More", AccessKey: 'M', Items: []kit.MenuItem[string]{{Key: "find", Label: "Find", AccessKey: 'F'}}},
	}
}

// A long press focuses the menu's first item as the keyboard does, but shows
// no access keys; the keys do, with the focus where the press left it.
func TestContextMenuLongPressShowsNoAccessKeys(t *testing.T) {
	t.Parallel()
	for _, kind := range rawwin.TouchAndPen {
		app := mountCues(t, contextPage(kit.ContextMenu[string]{Items: cuesItems()}))
		app.press(kind, 40, 150)
		app.hold(600 * time.Millisecond)
		app.release(kind, 40, 150)
		if app.menuNode() == nil {
			t.Fatalf("%s: no menu:\n%s", rawwin.KindName(kind), app.snapshot())
		}
		if n := app.cues(); n != 0 {
			t.Errorf("%s: a long press shows %d access keys", rawwin.KindName(kind), n)
		}
	}
	app := mountCues(t, contextPage(kit.ContextMenu[string]{Items: cuesItems()}))
	app.key(platform.KeyTab, 0)
	app.key(platform.KeyF10, platform.ModShift)
	if n := app.cues(); n != 2 {
		t.Errorf("Shift+F10 shows %d access keys, want 2:\n%s", n, app.snapshot())
	}
}

func (a *menuRaw) key(k platform.Key, mods platform.Modifiers) {
	a.t.Helper()
	for _, act := range []platform.KeyAction{platform.KeyPress, platform.KeyRelease} {
		a.win.Inject(platform.KeyEvent{Action: act, Key: k, Mods: mods})
		a.settle()
	}
}

// With the system's setting for it (Windows' "Underline access keys when
// available") every menu shows its access keys, as native menus do: the bar
// at rest and a menu opened with the mouse, open or not when it changes.
func TestMenusFollowTheAccessKeySetting(t *testing.T) {
	t.Parallel()
	app := mountCues(t, contextPage(kit.ContextMenu[string]{Items: cuesItems()}))
	set := func(on bool) {
		s := app.b.Settings()
		s.AccessKeyCues = on
		app.b.SetSettings(s)
		app.settle()
	}
	app.rightClick(100, 80)
	if n := app.cues(); n != 0 {
		t.Errorf("%d access keys shown by the mouse", n)
	}
	set(true)
	if n := app.cues(); n != 2 {
		t.Errorf("%d access keys shown with the setting on, want 2", n)
	}
	set(false)
	if n := app.cues(); n != 0 {
		t.Errorf("%d access keys shown with the setting off again", n)
	}

	var log []string
	app = mountCues(t, editBarPage(&log, true))
	if n := app.cues(); n != 0 {
		t.Errorf("%d access keys shown by a bar at rest", n)
	}
	set(true)
	if n := app.cues(); n != 2 {
		t.Errorf("%d access keys shown by a bar with the setting on, want 2", n)
	}
}
