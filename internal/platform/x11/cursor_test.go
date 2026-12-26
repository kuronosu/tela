//go:build linux

package x11

import (
	"bytes"
	"encoding/binary"
	"image"
	"slices"
	"strings"
	"testing"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/internal/xcursor/xcursortest"
	"github.com/kuronosu/tela/internal/platform/x11/internal/xgb/xproto"
)

// xsetting is a setting of settingsProperty: an int32, a string, or a [4]uint16.
type xsetting struct {
	name  string
	value any
}

func settingsProperty(order binary.AppendByteOrder, settings ...xsetting) []byte {
	pad := func(b []byte) []byte { return append(b, make([]byte, -len(b)&3)...) }
	b := []byte{0, 0, 0, 0}
	if order == binary.AppendByteOrder(binary.BigEndian) {
		b[0] = 1
	}
	b = order.AppendUint32(b, 7) // serial
	b = order.AppendUint32(b, uint32(len(settings)))
	for _, s := range settings {
		head := func(kind byte) {
			b = order.AppendUint16(append(b, kind, 0), uint16(len(s.name)))
			b = order.AppendUint32(pad(append(b, s.name...)), 3)
		}
		switch v := s.value.(type) {
		case int32:
			head(xsettingInteger)
			b = order.AppendUint32(b, uint32(v))
		case string:
			head(xsettingString)
			b = pad(append(order.AppendUint32(b, uint32(len(v))), v...))
		case [4]uint16:
			head(xsettingColor)
			for _, c := range v {
				b = order.AppendUint16(b, c)
			}
		}
	}
	return b
}

func TestCursorFromXSettings(t *testing.T) {
	settings := []xsetting{{"Net/ThemeName", "Yaru"}, {"a/Color", [4]uint16{1, 2, 3, 4}},
		{"Gtk/CursorThemeSize", int32(48)}, {"Net/DoubleClickTime", int32(400)}, {"Gtk/CursorThemeName", "Breeze"}}
	want := cursorChoice{"Breeze", 48}
	for _, order := range []binary.AppendByteOrder{binary.LittleEndian, binary.BigEndian} {
		data := settingsProperty(order, settings...)
		if got := cursorFromXSettings(data); got != want {
			t.Errorf("%v: %+v, want %+v", order, got, want)
		}
		for n := range data { // no panic, and no part of the last text
			if got := cursorFromXSettings(data[:n]); got.theme != "" {
				t.Errorf("%v: the first %d bytes: %+v", order, n, got)
			}
		}
	}
	huge := settingsProperty(binary.LittleEndian, xsetting{"Gtk/CursorThemeName", "x"})
	le.PutUint32(huge[len(huge)-8:], 0xffffffff)
	if got := cursorFromXSettings(huge); got != (cursorChoice{}) {
		t.Errorf("a text of 4 GB: %+v", got)
	}
}

func TestCursorFromResources(t *testing.T) {
	for db, want := range map[string]cursorChoice{
		"":                          {},
		"Xft.dpi:\t96\n":            {},
		"Xcursor.theme:\tAdwaita\n": {"Adwaita", 0},
		"Xcursor.size:\t48\nXcursor.theme: Yaru\n": {"Yaru", 48},
		"Xcursor*size:\tbig\n":                     {},
		"*size: 12\nXcursor.size: 32\n":            {"", 32},
	} {
		if got := cursorFromResources(db); got != want {
			t.Errorf("%q: %+v, want %+v", db, got, want)
		}
	}
}

// TestCursorThemeChanges: the theme and the size come from the environment, the
// settings daemon and the resources, in this order, and the windows get their
// cursors again when a daemon changes them, starts or quits.
func TestCursorThemeChanges(t *testing.T) {
	t.Setenv("XCURSOR_THEME", "")
	t.Setenv("XCURSOR_SIZE", "")
	g := newRig(t)
	x := newFakeX(g.b)
	b := g.b
	b.scale = 1.5
	if got, want := b.cursorChoice(), (cursorChoice{"default", 36}); got != want {
		t.Errorf("without a choice: %+v, want %+v", got, want)
	}
	b.theme.resources = cursorChoice{"Resource", 40}
	if got := b.cursorChoice(); got != b.theme.resources {
		t.Errorf("%+v, want the resources'", got)
	}

	w := fakeWindow(b, 7, image.Pt(300, 200), platform.WindowOptions{})
	w.SetCursor(platform.CursorText)
	g.feed()
	const daemon = 55
	sel, prop := x.id("_XSETTINGS_S0"), x.id("_XSETTINGS_SETTINGS")
	set := func(theme string) xproto.PropertyNotifyEvent {
		x.setProp(daemon, prop, prop, 8, settingsProperty(binary.LittleEndian,
			xsetting{"Gtk/CursorThemeName", theme}, xsetting{"Gtk/CursorThemeSize", int32(24)}))
		return xproto.PropertyNotifyEvent{Window: daemon, Atom: prop, State: xproto.PropertyNewValue}
	}
	owner := func(win xproto.Window) selectionNotify {
		x.owners[sel] = win
		return selectionNotify{window: b.root, owner: win, selection: sel}
	}
	expect := func(what string, cursors bool, want cursorChoice) {
		t.Helper()
		sent := ""
		if cursors {
			sent = "cursor win=7 text"
		}
		g.sent(what, sent)
		if got := b.cursorChoice(); got != want {
			t.Errorf("%s: %+v, want %+v", what, got, want)
		}
	}
	changed := set("One")
	b.xsettingsOwnerChanged(owner(daemon))
	expect("no cursor made yet", false, cursorChoice{"One", 24})
	if got := x.take(); !strings.Contains(got, "select win=55 mask=0x400000") {
		t.Errorf("requests %q: want PropertyNotify of the daemon's window", got)
	}

	b.theme.used, b.cursors = b.cursorChoice(), map[platform.Cursor]xproto.Cursor{platform.CursorNone: 9}
	b.translate(xevent{ev: changed})
	expect("the same settings", false, cursorChoice{"One", 24})
	b.translate(xevent{ev: set("Two")})
	expect("another theme", true, cursorChoice{"Two", 24})
	if b.cursors[platform.CursorNone] != 9 {
		t.Error("the invisible cursor was made again")
	}
	b.xsettingsOwnerChanged(owner(0))
	expect("the daemon quit", true, cursorChoice{"Resource", 40})
	b.xsettingsOwnerChanged(selectionNotify{selection: sel + 1})

	t.Setenv("XCURSOR_THEME", "Mine")
	t.Setenv("XCURSOR_SIZE", "20")
	if got, want := b.cursorChoice(), (cursorChoice{"Mine", 20}); got != want {
		t.Errorf("%+v, want the environment's", got)
	}
}

func TestRenderRequests(t *testing.T) {
	for name, tc := range map[string]struct{ got, want []byte }{
		"CreatePicture":    {createPictureRequest(130, 1, 2, 3), []byte{130, 4, 5, 0, 1, 0, 0, 0, 2, 0, 0, 0, 3, 0, 0, 0, 0, 0, 0, 0}},
		"FreePicture":      {freePictureRequest(130, 1), []byte{130, 7, 2, 0, 1, 0, 0, 0}},
		"CreateCursor":     {createCursorRequest(130, 1, 2, 3, 4), []byte{130, 27, 4, 0, 1, 0, 0, 0, 2, 0, 0, 0, 3, 0, 4, 0}},
		"CreateAnimCursor": {createAnimCursorRequest(130, 1, []animFrame{{2, 50}}), []byte{130, 31, 4, 0, 1, 0, 0, 0, 2, 0, 0, 0, 50, 0, 0, 0}},
	} {
		if !bytes.Equal(tc.got, tc.want) {
			t.Errorf("%s: % x, want % x", name, tc.got, tc.want)
		}
	}
}

func TestFindARGB32(t *testing.T) {
	format := func(id uint32, depth byte, shifts ...uint16) []byte {
		f := append(le.AppendUint32(nil, id), 1, depth, 0, 0)
		for _, s := range shifts {
			f = le.AppendUint16(le.AppendUint16(f, s), 0xff)
		}
		return append(f, 0, 0, 0, 0)
	}
	reply := slices.Concat(make([]byte, 32), format(1, 32, 0, 8, 16, 24), format(2, 24, 16, 8, 0, 24), format(3, 32, 16, 8, 0, 24))
	le.PutUint32(reply[8:], 3)
	if got := findARGB32(reply); got != 3 {
		t.Errorf("format %d, want 3", got)
	}
	if got := findARGB32(reply[:len(reply)-1]); got != 0 {
		t.Errorf("format %d in a short reply", got)
	}
	le.PutUint32(reply[8:], 2)
	if got := findARGB32(reply); got != 0 {
		t.Errorf("format %d after the last", got)
	}
}

// TestLiveThemeCursor reads the shown cursor back from the server: one of a
// theme, an animated one, another theme's, and the font's for one that the theme
// does not have.
func TestLiveThemeCursor(t *testing.T) {
	b := liveBackend(t)
	defer b.conn.Close()
	dir := t.TempDir()
	still := func(color uint32) []byte {
		return xcursortest.File(xcursortest.Image{Nominal: 24, Width: 25, Height: 23, HotX: 4, HotY: 6, Color: color})
	}
	xcursortest.Theme(t, dir, "one", "", map[string][]byte{"text": still(0x80402010),
		"wait": xcursortest.File(
			xcursortest.Image{Nominal: 24, Width: 8, Height: 8, Delay: 40, Color: 0xff000001},
			xcursortest.Image{Nominal: 24, Width: 8, Height: 8, Delay: 40, Color: 0xff000002})})
	xcursortest.Theme(t, dir, "two", "", map[string][]byte{"text": still(0xff0000ff)})
	t.Setenv("XCURSOR_PATH", dir)
	t.Setenv("XCURSOR_THEME", "one")
	t.Setenv("XCURSOR_SIZE", "24")

	if !b.ensureXFixes() || !b.ensureRender() || !b.theme.render.animated {
		t.Fatal("no XFIXES, or no RENDER with animated cursors")
	}
	type shown struct {
		size, hot image.Point
		pixel     uint32 // the first
	}
	// A grab of the root shows its cursor wherever the pointer is.
	show := func(c platform.Cursor) shown {
		t.Helper()
		if !b.xs.grabPointer(b.root, c) {
			t.Fatal("the pointer cannot be grabbed")
		}
		defer b.xs.ungrabPointerCore()
		const getCursorImage = 4 // XFIXES
		r, err := b.roundTrip(newRequest(b.xfixes.opcode, getCursorImage, 4), 36)
		if err != nil {
			t.Fatal(err)
		}
		at := func(i int) image.Point { return image.Pt(int(le.Uint16(r[i:])), int(le.Uint16(r[i+2:]))) }
		return shown{at(12), at(16), le.Uint32(r[32:])}
	}
	size, hot := image.Pt(25, 23), image.Pt(4, 6)
	if got, want := show(platform.CursorText), (shown{size, hot, 0x80402010}); got != want {
		t.Errorf("%+v, want %+v", got, want)
	}
	if got := show(platform.CursorCrosshair); got.size == size || got.size.X < 2 {
		t.Errorf("a cursor that the theme lacks: %+v, want the font's", got)
	}
	if got := show(platform.CursorNone); got.pixel != 0 {
		t.Errorf("no cursor: %+v", got)
	}
	wait := b.cursorFor(platform.CursorWait)
	if err := xproto.FreeCursorChecked(b.conn, wait).Check(); wait == 0 || err != nil {
		t.Errorf("the animated cursor %d: %v", wait, err)
	}
	t.Setenv("XCURSOR_THEME", "two")
	b.updateCursors()
	if got, want := show(platform.CursorText), (shown{size, hot, 0xff0000ff}); got != want {
		t.Errorf("another theme: %+v, want %+v", got, want)
	}
}
