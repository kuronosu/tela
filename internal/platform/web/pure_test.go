package web

import (
	"fmt"
	"image"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/platform"
)

func TestKeyEvent(t *testing.T) {
	for _, tt := range []struct {
		name string
		k    domKey
		want string
	}{
		{"letter", domKey{Code: "KeyA", Key: "a"}, `KeyA "a" "a" 0`},
		{"shift", domKey{Code: "KeyA", Key: "A", Shift: true}, fmt.Sprintf(`KeyA "A" "A" %d`, platform.ModShift)},
		{"ctrl keeps the text", domKey{Code: "KeyC", Key: "c", Ctrl: true}, fmt.Sprintf(`KeyC "c" "c" %d`, platform.ModCtrl)},
		{"AltGr on Windows", domKey{Code: "KeyQ", Key: "@", Ctrl: true, Alt: true, AltGraph: true}, `KeyQ "@" "@" 0`},
		{"named", domKey{Code: "Enter", Key: "Enter"}, `Enter "Enter" "" 0`},
		{"dead", domKey{Code: "BracketLeft", Key: "Dead"}, `BracketLeft "Dead" "" 0`},
		{"space", domKey{Code: "Space", Key: " "}, `Space " " " " 0`},
		{"command", domKey{Code: "MetaLeft", Key: "Meta", Meta: true}, fmt.Sprintf(`MetaLeft "Meta" "" %d`, platform.ModSuper)},
		{"old Firefox", domKey{Code: "OSLeft", Key: "OS", Meta: true, KeyCode: 91}, ``},
		{"unknown name", domKey{Code: "F1", Key: "SomeNewKey"}, `F1 "SomeNewKey" "" 0`},
		{"accent", domKey{Code: "KeyE", Key: "é"}, `KeyE "é" "é" 0`},
	} {
		e := tt.k.event(platform.KeyPress, false)
		if tt.want == "" {
			if e.Key != platform.KeyMeta || e.Code.Identified() {
				t.Errorf("%s: %v %v", tt.name, e.Key, e.Code)
			}
			continue
		}
		if got := fmt.Sprintf("%v %q %q %d", e.Code, string(e.Key), e.Text, e.Mods); got != tt.want {
			t.Errorf("%s: %s, want %s", tt.name, got, tt.want)
		}
		if up := tt.k.event(platform.KeyRelease, true); up.Text != "" || up.Repeat {
			t.Errorf("%s: a release with text %q, repeat %v", tt.name, up.Text, up.Repeat)
		}
	}
	if !(domKey{Key: "Unidentified", KeyCode: 229}).ime() || !(domKey{Key: "a", Composing: true}).ime() || (domKey{Key: "a", KeyCode: 65}).ime() {
		t.Error("ime")
	}
}

func TestPointersOf(t *testing.T) {
	for _, tt := range []struct {
		name                       string
		coarse, anyCoarse, anyFine bool
		want                       platform.PointerDevices
	}{
		{"desktop", false, false, true, platform.PointersFine},
		{"laptop with a touch screen", false, true, true, platform.PointersFineAndCoarse},
		{"phone", true, true, false, platform.PointersCoarse},
		{"phone with a mouse", true, true, true, platform.PointersCoarseAndFine},
		{"nothing", false, false, false, platform.PointersFine},
	} {
		if got := pointersOf(tt.coarse, tt.anyCoarse, tt.anyFine); got != tt.want {
			t.Errorf("%s: %d, want %d", tt.name, got, tt.want)
		}
	}
}

func TestKeyRules(t *testing.T) {
	press := func(code, key string, m platform.Modifiers) platform.KeyEvent {
		c, _ := platform.ParseKeyCode(code)
		return platform.KeyEvent{Code: c, Key: platform.Key(key), Mods: m}
	}
	for _, tt := range []struct {
		e    platform.KeyEvent
		want bool
	}{
		{press("KeyA", "a", 0), true}, {press("Slash", "/", 0), true}, {press("ArrowDown", "ArrowDown", 0), true},
		{press("KeyF", "F", platform.ModShift), true}, {press("Tab", "Tab", 0), false}, {press("F5", "F5", 0), false},
		{press("KeyT", "t", platform.ModCtrl), false}, {press("ShiftLeft", "Shift", platform.ModShift), false},
	} {
		if got := keepsWithoutReporter(tt.e); got != tt.want {
			t.Errorf("keepsWithoutReporter(%v %v) = %v", tt.e.Key, tt.e.Mods, got)
		}
	}
	for _, tt := range []struct {
		e    platform.KeyEvent
		fl   platform.Flavor
		want bool
	}{
		{press("KeyV", "v", platform.ModCtrl), platform.FlavorLinux, true},
		{press("KeyV", "v", platform.ModCtrl), platform.FlavorMac, false},
		{press("KeyV", "v", platform.ModSuper), platform.FlavorMac, true},
		{press("KeyV", "V", platform.ModCtrl|platform.ModShift), platform.FlavorWindows, true},
		{press("KeyV", "м", platform.ModCtrl), platform.FlavorLinux, true}, // a Cyrillic layout
		{press("Insert", "Insert", platform.ModShift), platform.FlavorLinux, true},
		{press("KeyV", "v", 0), platform.FlavorLinux, false},
	} {
		if got := pasteKey(tt.e, tt.fl); got != tt.want {
			t.Errorf("pasteKey(%v %v, %v) = %v", tt.e.Key, tt.e.Mods, tt.fl, got)
		}
	}
}

func TestWheel(t *testing.T) {
	nan := math.NaN()
	for _, tt := range []struct {
		name         string
		w            domWheel
		steps, delta platform.Point
	}{
		{"Chromium's notch", domWheel{DY: 100, LegacyY: -120}, platform.Point{Y: 1}, platform.Point{}},
		{"two notches of 53 px up", domWheel{DY: -106, LegacyY: 240}, platform.Point{Y: -2}, platform.Point{}},
		{"sideways", domWheel{DX: 100, LegacyX: -120}, platform.Point{X: 1}, platform.Point{}},
		{"a touchpad", domWheel{DX: 1, DY: 4.5, LegacyX: -3, LegacyY: -13.5}, platform.Point{}, platform.Point{X: 1, Y: 4.5}},
		{"a touchpad's 40 px", domWheel{DY: 40, LegacyY: -120}, platform.Point{}, platform.Point{Y: 40}},
		{"no legacy delta", domWheel{DY: 100, LegacyY: nan}, platform.Point{}, platform.Point{Y: 100}},
		{"Firefox's lines", domWheel{DY: 3, Mode: 1, LegacyY: nan}, platform.Point{Y: 1}, platform.Point{}},
		{"a pinch", domWheel{DY: -3.5, LegacyY: 120, Ctrl: true}, platform.Point{}, platform.Point{Y: -3.5}},
		{"Ctrl and a notch", domWheel{DY: 53, LegacyY: -120, Ctrl: true}, platform.Point{Y: 1}, platform.Point{}},
		{"pages", domWheel{DY: 1, Mode: 2, PageH: 600, LegacyY: nan}, platform.Point{}, platform.Point{Y: 600}},
	} {
		if s, d := tt.w.split(); s != tt.steps || d != tt.delta {
			t.Errorf("%s: steps %v, delta %v; want %v, %v", tt.name, s, d, tt.steps, tt.delta)
		}
	}
}

func TestRefreshMeter(t *testing.T) {
	for _, tt := range []struct {
		name  string
		step  func(i int) float64
		inRow bool
		want  float64
	}{
		{"60 Hz", func(i int) float64 { return 16.7 }, true, 60},
		{"rounded to ms", func(i int) float64 { return []float64{16, 17, 17}[i%3] }, true, 60},
		{"120 Hz with slow frames", func(i int) float64 { return []float64{8.3, 8.4, 25, 8.3}[i%4] }, true, 120},
		{"not in a row", func(i int) float64 { return 16.7 }, false, 0},
	} {
		var m refreshMeter
		ms := 100.0
		for i := range 40 {
			m.frame(ms, tt.inRow && i > 0)
			ms += tt.step(i)
		}
		if want := platform.RefreshInterval(tt.want); m.value != want {
			t.Errorf("%s: %v, want %v", tt.name, m.value, want)
		}
	}
	_ = time.Second
}

func TestMergeDamage(t *testing.T) {
	r := image.Rect
	for _, tt := range []struct {
		name     string
		in, want []image.Rectangle
	}{
		{"one", []image.Rectangle{r(0, 0, 10, 10)}, []image.Rectangle{r(0, 0, 10, 10)}},
		{"near", []image.Rectangle{r(0, 0, 100, 20), r(0, 30, 100, 50)}, []image.Rectangle{r(0, 0, 100, 50)}},
		{"far corners", []image.Rectangle{r(0, 0, 100, 100), r(900, 900, 1000, 1000)}, []image.Rectangle{r(0, 0, 100, 100), r(900, 900, 1000, 1000)}},
		{"overlapping", []image.Rectangle{r(0, 0, 500, 500), r(900, 900, 910, 910), r(250, 0, 700, 500)}, []image.Rectangle{r(0, 0, 700, 500), r(900, 900, 910, 910)}},
	} {
		if got := mergeDamage(slices.Clone(tt.in)); !slices.Equal(got, tt.want) {
			t.Errorf("%s: %v, want %v", tt.name, got, tt.want)
		}
	}
	var many []image.Rectangle
	for i := range 40 {
		many = append(many, r(i*100, i*100, i*100+10, i*100+10))
	}
	if got := mergeDamage(many); len(got) != 1 || got[0] != r(0, 0, 3910, 3910) {
		t.Errorf("many: %v", got)
	}
}

func TestSite(t *testing.T) {
	for _, tt := range []struct {
		base, path, search, hash string
		want                     string
		href                     string // of the location
	}{
		{"", "/", "", "", "/", "/"},
		{"", "/notes/3", "?q=1", "#x", "/notes/3?q=1#x", "/notes/3?q=1#x"},
		{"https://e.com/", "/notes/3", "", "", "/notes/3", "/notes/3"},
		{"https://e.com/app/", "/app/notes/3", "", "", "/notes/3", "/app/notes/3"},
		{"https://e.com/app/index.html", "/app", "", "", "/", "/app/"},
		{"https://e.com/app/", "/app/index.html", "", "#a", "/#a", "/app/#a"},
		{"https://e.com/app/", "/apple", "", "", "/apple", "/app/apple"},
		{"", "/demo/x.html", "?a", "", "/?a", "/demo/?a"},
		{"", "//evil.com/x", "", "", "/evil.com/x", "/evil.com/x"},
	} {
		s := newSite(tt.base, tt.path)
		got := s.location(tt.path, tt.search, tt.hash)
		if got != tt.want || s.href(got) != tt.href {
			t.Errorf("%q %q: location %q, address %q; want %q, %q", tt.base, tt.path, got, s.href(got), tt.want, tt.href)
		}
		platform.CheckLocation("Push", got)
	}
}

func TestEditDiff(t *testing.T) {
	m := func(text string, start, end int) mirrored { return mirrored{Text: text, Start: start, End: end} }
	for _, tt := range []struct {
		name   string
		m      mirrored
		next   string
		cursor int
		want   edit
	}{
		{"nothing", m("ab", 1, 1), "ab", 1, edit{}},
		{"typing", m("ab", 1, 1), "axb", 2, edit{Insert: "x", Cursor: 1}},
		{"the same letter", m("aaa", 1, 1), "aaaa", 2, edit{Insert: "a", Cursor: 1}},
		{"backspace", m("abc", 2, 2), "ac", 1, edit{Before: 1}},
		{"delete", m("abc", 1, 1), "ac", 1, edit{After: 1}},
		{"over a selection", m("abcd", 1, 3), "axd", 2, edit{Insert: "x", Cursor: 1}},
		{"over a selection with the same", m("abcd", 1, 3), "abcd", 3, edit{Insert: "bc", Cursor: 2}},
		{"a selection deleted", m("abcd", 1, 3), "ad", 1, edit{DeleteSelection: true}},
		{"autocorrection", m("teh ", 4, 4), "the ", 4, edit{Before: 3, Insert: "he ", Cursor: 3}},
		{"accent over a letter", m("cafe", 4, 4), "café", 5, edit{Before: 1, Insert: "é", Cursor: 2}},
		{"bytes shared by two letters", m("é", 2, 2), "è", 2, edit{Before: 2, Insert: "è", Cursor: 2}},
		{"emoji", m("a", 1, 1), "a😀", 5, edit{Insert: "😀", Cursor: 4}},
		{"cursor inside", m("", 0, 0), "かな", 3, edit{Insert: "かな", Cursor: 3}},
	} {
		got := tt.m.diff(tt.next, tt.cursor)
		if got != tt.want {
			t.Errorf("%s: %+v, want %+v", tt.name, got, tt.want)
			continue
		}
		if !got.empty() {
			if after := tt.m.apply(got, true); after.Text != tt.next {
				t.Errorf("%s: applied it is %q, want %q", tt.name, after.Text, tt.next)
			}
		}
	}
}

func TestMirror(t *testing.T) {
	long := ""
	for range 9000 {
		long += "é"
	}
	st := func(text string, cur, anc int) *platform.TextInputState {
		return &platform.TextInputState{Surrounding: &platform.SurroundingText{Text: text, Cursor: cur, Anchor: anc}}
	}
	if m := mirror(&platform.TextInputState{}); !m.Anchored || m.Text != anchor {
		t.Errorf("without text: %+v", m)
	}
	if m := mirror(st("abc", 1, 3)); m != (mirrored{Text: "abc", Start: 1, End: 3}) {
		t.Errorf("a selection backward: %+v", m)
	}
	if m := mirror(st(long, 9000, 9000)); m.Skipped != (9000-mirrorLimit)/2 {
		t.Errorf("it skips %d characters", m.Skipped)
	}
	for _, m := range []mirrored{mirror(st(long, 9000, 9000)), mirror(st(long, 0, len(long))), mirror(st(long, 0, 0))} {
		if len(m.Text) > 3*mirrorLimit+4 || m.Text[m.Start:] != long[len(long)-len(m.Text)+m.Start:] || m.End < m.Start {
			t.Errorf("a window of %d bytes at %d..%d", len(m.Text), m.Start, m.End)
		}
		if at := 2 * m.Skipped; !strings.HasPrefix(long[at:], m.Text) || m.Skipped != m.apply(m.diff(m.Text[:m.Start]+"x"+m.Text[m.End:], m.Start+1), true).Skipped {
			t.Errorf("the window begins after %d characters", m.Skipped)
		}
	}
}
