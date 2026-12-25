//go:build linux

package freedesktop

import (
	"image/color"
	"math"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/kuronosu/tela/internal/platform"
)

func TestSettingsFrom(t *testing.T) {
	type kv = map[settingKey]any
	for _, c := range []struct {
		name string
		raw  kv
		want platform.SystemSettings
	}{
		{"empty", kv{}, platform.SystemSettings{}},
		{"portal appearance", kv{
			{nsAppearance, "color-scheme"}: uint32(1),
			{nsAppearance, "accent-color"}: []any{0.2, 0.4, 1.0},
			{nsAppearance, "contrast"}:     uint32(1),
		}, platform.SystemSettings{DarkMode: true, AccentColor: color.NRGBA{51, 102, 255, 255}, HasAccentColor: true, HighContrast: true}},
		{"prefer light", kv{{nsAppearance, "color-scheme"}: uint32(2)}, platform.SystemSettings{LightMode: true}},
		{"no preference", kv{{nsAppearance, "color-scheme"}: uint32(0)}, platform.SystemSettings{}},
		{"GNOME prefer light", kv{{nsGnomeInterface, "color-scheme"}: "prefer-light"}, platform.SystemSettings{LightMode: true}},
		{"GNOME default", kv{{nsGnomeInterface, "color-scheme"}: "default"}, platform.SystemSettings{}},
		{"accent out of range is unset", kv{{nsAppearance, "accent-color"}: []any{-1.0, -1.0, -1.0}}, platform.SystemSettings{}},
		{"accent NaN is unset", kv{{nsAppearance, "accent-color"}: []any{math.NaN(), 0.5, 0.5}}, platform.SystemSettings{}},
		{"accent of another type", kv{{nsAppearance, "accent-color"}: "blue"}, platform.SystemSettings{}},
		{"appearance wins over GNOME", kv{
			{nsAppearance, "color-scheme"}:     uint32(0),
			{nsGnomeInterface, "color-scheme"}: "prefer-dark",
			{nsAppearance, "accent-color"}:     []any{-1.0, 0.0, 0.0},
			{nsGnomeInterface, "accent-color"}: "blue",
			{nsAppearance, "contrast"}:         uint32(0),
			{nsGnomeA11y, "high-contrast"}:     true,
		}, platform.SystemSettings{}},
		{"GNOME without the appearance namespace", kv{
			{nsGnomeInterface, "color-scheme"}:        "prefer-dark",
			{nsGnomeInterface, "accent-color"}:        "teal",
			{nsGnomeA11y, "high-contrast"}:            true,
			{nsGnomeInterface, "enable-animations"}:   false,
			{nsGnomeInterface, "text-scaling-factor"}: 1.25,
			{nsGnomeMouse, "double-click"}:            int32(400),
		}, platform.SystemSettings{DarkMode: true, AccentColor: color.NRGBA{0x21, 0x90, 0xa4, 0xff}, HasAccentColor: true,
			HighContrast: true, ReducedMotion: true, TextScale: 1.25, DoubleClickInterval: 400 * time.Millisecond}},
		{"GNOME 49 reduced-motion", kv{
			{nsGnomeInterface, "enable-animations"}: true,
			{nsGnomeA11y, "reduced-motion"}:         "reduce",
		}, platform.SystemSettings{ReducedMotion: true}},
		{"animations on", kv{{nsGnomeInterface, "enable-animations"}: true, {nsGnomeA11y, "reduced-motion"}: "no-preference"}, platform.SystemSettings{}},
		{"KDE strings", kv{
			{nsKDE, "AnimationDurationFactor"}: "0",
			{nsKDE, "DoubleClickInterval"}:     "550",
		}, platform.SystemSettings{ReducedMotion: true, DoubleClickInterval: 550 * time.Millisecond}},
		{"GNOME button layout", kv{{nsGnomeWM, "button-layout"}: "close,minimize:"}, platform.SystemSettings{TitleBarButtons: "close,minimize:"}},
		{"button layout of another type", kv{{nsGnomeWM, "button-layout"}: uint32(1)}, platform.SystemSettings{}},
		{"KDE slower animations", kv{{nsKDE, "AnimationDurationFactor"}: "0.5"}, platform.SystemSettings{}},
		{"text scale clamped", kv{{nsGnomeInterface, "text-scaling-factor"}: 9.0}, platform.SystemSettings{TextScale: platform.MaxTextScale}},
		{"text scale invalid", kv{{nsGnomeInterface, "text-scaling-factor"}: -1.0}, platform.SystemSettings{}},
		{"text scale NaN", kv{{nsGnomeInterface, "text-scaling-factor"}: math.NaN()}, platform.SystemSettings{}},
		{"double click zero falls back to KDE", kv{
			{nsGnomeMouse, "double-click"}: int32(0),
			{nsKDE, "DoubleClickInterval"}: "300",
		}, platform.SystemSettings{DoubleClickInterval: 300 * time.Millisecond}},
		{"double click negative", kv{{nsGnomeMouse, "double-click"}: int32(-5)}, platform.SystemSettings{}},
		{"GNOME fonts", kv{
			{nsGnomeInterface, "font-name"}:           "Adwaita Sans 11",
			{nsGnomeInterface, "monospace-font-name"}: "Adwaita Mono 11",
			{nsGnomeInterface, "document-font-name"}:  "Adwaita Sans 12",
		}, platform.SystemSettings{UIFontFamily: "Adwaita Sans", MonoFontFamily: "Adwaita Mono"}},
		{"KDE fonts", kv{
			{nsKDEGeneral, "font"}:  "Noto Sans,10,-1,5,50,0,0,0,0,0",
			{nsKDEGeneral, "fixed"}: "Hack,10,-1,5,400,0,0,0,0,0,0,0,0,0,0,1",
		}, platform.SystemSettings{UIFontFamily: "Noto Sans", MonoFontFamily: "Hack"}},
		{"GNOME fonts win over KDE", kv{
			{nsGnomeInterface, "font-name"}: "Cantarell 11",
			{nsKDEGeneral, "font"}:          "Noto Sans,10,-1,5,50,0,0,0,0,0",
			{nsKDEGeneral, "fixed"}:         "Hack,10,-1,5,50,0,0,0,0,0",
		}, platform.SystemSettings{UIFontFamily: "Cantarell", MonoFontFamily: "Hack"}},
		{"a GNOME font without a family falls back to KDE", kv{
			{nsGnomeInterface, "font-name"}: "Bold 11",
			{nsKDEGeneral, "font"}:          "Noto Sans,10,-1,5,50,0,0,0,0,0",
		}, platform.SystemSettings{UIFontFamily: "Noto Sans"}},
		{"fonts of another type", kv{
			{nsGnomeInterface, "font-name"}:           uint32(11),
			{nsKDEGeneral, "fixed"}:                   true,
			{nsGnomeInterface, "monospace-font-name"}: "",
		}, platform.SystemSettings{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := settingsFrom(c.raw, false)
			if got != c.want {
				t.Errorf("settingsFrom = %+v\nwant %+v", got, c.want)
			}
			platform.CheckSystemSettings(got)
		})
	}
}

// TestSettingsFromDesktopFonts checks which namespace's fonts win, on KDE
// and elsewhere.
func TestSettingsFromDesktopFonts(t *testing.T) {
	type kv = map[settingKey]any
	for _, c := range []struct {
		name string
		kde  bool // XDG_CURRENT_DESKTOP names KDE
		raw  kv
		want platform.SystemSettings
	}{
		{"GNOME fonts win over KDE off KDE", false, kv{
			{nsGnomeInterface, "font-name"}:           "Cantarell 11",
			{nsGnomeInterface, "monospace-font-name"}: "Source Code Pro 10",
			{nsKDEGeneral, "font"}:                    "Noto Sans,10,-1,5,50,0,0,0,0,0",
			{nsKDEGeneral, "fixed"}:                   "Hack,10,-1,5,50,0,0,0,0,0",
		}, platform.SystemSettings{UIFontFamily: "Cantarell", MonoFontFamily: "Source Code Pro"}},
		{"KDE fonts win over GNOME on KDE", true, kv{
			// Plasma with xdg-desktop-portal-gtk: gsettings' defaults.
			{nsGnomeInterface, "font-name"}:           "Cantarell 11",
			{nsGnomeInterface, "monospace-font-name"}: "Source Code Pro 10",
			{nsKDEGeneral, "font"}:                    "Noto Sans,10,-1,5,50,0,0,0,0,0",
			{nsKDEGeneral, "fixed"}:                   "Hack,10,-1,5,50,0,0,0,0,0",
		}, platform.SystemSettings{UIFontFamily: "Noto Sans", MonoFontFamily: "Hack"}},
		{"only KDE answers off KDE", false, kv{
			{nsKDEGeneral, "font"}:  "Noto Sans,10,-1,5,50,0,0,0,0,0",
			{nsKDEGeneral, "fixed"}: "Hack,10,-1,5,50,0,0,0,0,0",
		}, platform.SystemSettings{UIFontFamily: "Noto Sans", MonoFontFamily: "Hack"}},
		{"only GNOME answers on KDE", true, kv{
			{nsGnomeInterface, "font-name"}:           "Adwaita Sans 11",
			{nsGnomeInterface, "monospace-font-name"}: "Adwaita Mono 11",
		}, platform.SystemSettings{UIFontFamily: "Adwaita Sans", MonoFontFamily: "Adwaita Mono"}},
		{"a KDE font without a family falls back to GNOME on KDE", true, kv{
			{nsGnomeInterface, "font-name"}:           "Cantarell 11",
			{nsGnomeInterface, "monospace-font-name"}: "Source Code Pro 10",
			{nsKDEGeneral, "font"}:                    ",10,-1,5,50,0,0,0,0,0",
			{nsKDEGeneral, "fixed"}:                   true,
		}, platform.SystemSettings{UIFontFamily: "Cantarell", MonoFontFamily: "Source Code Pro"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := settingsFrom(c.raw, c.kde); got != c.want {
				t.Errorf("settingsFrom = %+v\nwant %+v", got, c.want)
			}
		})
	}
}

func TestIsKDE(t *testing.T) {
	for _, c := range []struct {
		desktop string
		want    bool
	}{
		{"", false},
		{"KDE", true},
		{"kde", true},
		{"GNOME", false},
		{"ubuntu:GNOME", false},
		{"X-Cinnamon", false},
		{"GNOME:KDE", true},
		{"KDE:", true},
		{"KDEX", false},
		{"Hyprland", false},
	} {
		if got := isKDE(c.desktop); got != c.want {
			t.Errorf("isKDE(%q) = %v, want %v", c.desktop, got, c.want)
		}
	}
}

// TestSettingsPortalOnKDE checks that the Desktop reads
// XDG_CURRENT_DESKTOP through Options.Getenv: on KDE, KDE's fonts win over
// the GNOME defaults xdg-desktop-portal-gtk answers, as their changes do.
func TestSettingsPortalOnKDE(t *testing.T) {
	addr := privateBus(t)
	values := appearanceSettings()
	values[nsGnomeInterface]["font-name"] = dbus.MakeVariant("Cantarell 11")
	values[nsGnomeInterface]["monospace-font-name"] = dbus.MakeVariant("Source Code Pro 10")
	p := startPortal13(t, addr, portal13Options{settings: values})
	h := newDesktopHarness(t, addr, "KDE")
	got := h.d.SystemSettings()
	if got.UIFontFamily != "Noto Sans" || got.MonoFontFamily != "Source Code Pro" {
		t.Fatalf("fonts on KDE = %q, %q; want Noto Sans (KDE's) and Source Code Pro (GNOME's: KDE has no fixed)", got.UIFontFamily, got.MonoFontFamily)
	}
	p.setSetting(nsKDEGeneral, "fixed", "Hack,10,-1,5,50,0,0,0,0,0")
	if se := h.event("KDE's monospace font").(platform.SettingsEvent); se.Settings.MonoFontFamily != "Hack" {
		t.Fatalf("event = %+v, want MonoFontFamily Hack", se.Settings)
	}
	// A GNOME change does not override KDE's font.
	p.setSetting(nsGnomeInterface, "font-name", "Inter 11")
	p.setSetting(nsAppearance, "contrast", uint32(1))
	if se := h.event("contrast after a GNOME font change").(platform.SettingsEvent); se.Settings.UIFontFamily != "Noto Sans" || !se.Settings.HighContrast {
		t.Fatalf("event = %+v, want UIFontFamily Noto Sans and high contrast", se.Settings)
	}

	// Off KDE the same values give GNOME's.
	h2 := newDesktopHarness(t, addr, "ubuntu:GNOME")
	if got := h2.d.SystemSettings(); got.UIFontFamily != "Inter" || got.MonoFontFamily != "Source Code Pro" {
		t.Errorf("fonts on GNOME = %q, %q; want Inter and Source Code Pro", got.UIFontFamily, got.MonoFontFamily)
	}
}

func TestUnwrapVariant(t *testing.T) {
	v := dbus.MakeVariant(dbus.MakeVariant(uint32(1)))
	if got := unwrapVariant(v); got != uint32(1) {
		t.Errorf("unwrapVariant = %#v, want uint32(1)", got)
	}
}

func appearanceSettings() map[string]map[string]dbus.Variant {
	return map[string]map[string]dbus.Variant{
		nsAppearance: {
			"color-scheme": dbus.MakeVariant(uint32(1)),
			"accent-color": dbus.MakeVariant(rgb{0.2, 0.4, 0.6}),
			"contrast":     dbus.MakeVariant(uint32(0)),
		},
		nsGnomeInterface: {
			"enable-animations":   dbus.MakeVariant(true),
			"text-scaling-factor": dbus.MakeVariant(1.5),
			"icon-theme":          dbus.MakeVariant("Adwaita"),
		},
		nsGnomeMouse: {
			"double-click": dbus.MakeVariant(int32(400)),
		},
		nsGnomeWM: {
			"button-layout": dbus.MakeVariant("appmenu:close"),
		},
		nsKDEGeneral: {
			"font": dbus.MakeVariant("Noto Sans,10,-1,5,50,0,0,0,0,0"),
		},
		"org.example.other": {"x": dbus.MakeVariant(true)},
	}
}

func TestSettingsPortal(t *testing.T) {
	addr := privateBus(t)
	p := startPortal13(t, addr, portal13Options{settings: appearanceSettings()})
	h := newHarness(t, addr)

	want := platform.SystemSettings{
		DarkMode: true, AccentColor: color.NRGBA{51, 102, 153, 255}, HasAccentColor: true,
		TextScale: 1.5, DoubleClickInterval: 400 * time.Millisecond, TitleBarButtons: "appmenu:close",
		UIFontFamily: "Noto Sans",
	}
	if got := h.d.SystemSettings(); got != want {
		t.Fatalf("SystemSettings = %+v\nwant %+v", got, want)
	}
	if got := h.d.SystemSettings(); got != want {
		t.Fatalf("SystemSettings again = %+v", got)
	}
	p.mu.Lock()
	if p.readAlls != 1 {
		t.Errorf("ReadAll called %d times, want once", p.readAlls)
	}
	p.mu.Unlock()

	// A change that leaves the settings equal is not reported; the next
	// event is the one of the real change after it.
	p.setSetting(nsGnomeInterface, "icon-theme", "Yaru")
	p.setSetting(nsAppearance, "color-scheme", uint32(2))
	e := h.event("the color scheme change")
	se, ok := e.(platform.SettingsEvent)
	want.DarkMode, want.LightMode = false, true
	if !ok || se.Settings != want {
		t.Fatalf("event = %#v, want SettingsEvent %+v", e, want)
	}
	if got := h.d.SystemSettings(); got != want {
		t.Errorf("SystemSettings after the event = %+v, want %+v", got, want)
	}

	// Values nested in variants, as some backends send them, and an
	// accent color out of range.
	p.setSetting(nsGnomeInterface, "enable-animations", dbus.MakeVariant(false))
	p.setSetting(nsAppearance, "accent-color", rgb{-1, -1, -1})
	want.ReducedMotion = true
	if se := h.event("reduced motion").(platform.SettingsEvent); se.Settings != want {
		t.Fatalf("event = %+v, want %+v", se.Settings, want)
	}
	want.AccentColor, want.HasAccentColor = color.NRGBA{}, false
	if se := h.event("no accent").(platform.SettingsEvent); se.Settings != want {
		t.Fatalf("event = %+v, want %+v", se.Settings, want)
	}
	if got := h.d.SystemSettings(); got != want {
		t.Errorf("SystemSettings = %+v, want %+v", got, want)
	}

	// GNOME Tweaks moving the window buttons (ADR-238).
	p.setSetting(nsGnomeWM, "button-layout", "close,minimize,maximize:")
	want.TitleBarButtons = "close,minimize,maximize:"
	if se := h.event("button layout").(platform.SettingsEvent); se.Settings != want {
		t.Fatalf("event = %+v, want %+v", se.Settings, want)
	}

	// The desktop's fonts (ADR-244): GNOME's keys win over KDE's.
	p.setSetting(nsGnomeInterface, "font-name", "Inter Display Semi-Bold 10.5")
	want.UIFontFamily = "Inter Display"
	if se := h.event("interface font").(platform.SettingsEvent); se.Settings != want {
		t.Fatalf("event = %+v, want %+v", se.Settings, want)
	}
	p.setSetting(nsGnomeInterface, "monospace-font-name", "JetBrains Mono 11")
	want.MonoFontFamily = "JetBrains Mono"
	if se := h.event("monospace font").(platform.SettingsEvent); se.Settings != want {
		t.Fatalf("event = %+v, want %+v", se.Settings, want)
	}
	// Another size of the same family is no change: the next event is
	// the contrast's.
	p.setSetting(nsGnomeInterface, "monospace-font-name", "JetBrains Mono 13")
	p.setSetting(nsAppearance, "contrast", uint32(1))
	want.HighContrast = true
	if se := h.event("contrast after a font size").(platform.SettingsEvent); se.Settings != want {
		t.Fatalf("event = %+v, want %+v", se.Settings, want)
	}

	// After Close nothing more is delivered.
	h.d.Close()
	p.setSetting(nsAppearance, "contrast", uint32(0))
	time.Sleep(50 * time.Millisecond)
	h.d.Dispatch()
	if len(h.events) != 0 {
		t.Errorf("events after Close: %+v", h.events)
	}
}

// The backend's devices, with a portal and without one.
func TestSettingsPointers(t *testing.T) {
	addr := privateBus(t)
	h := newHarness(t, addr)
	want := platform.SystemSettings{Pointers: platform.PointersCoarse}
	h.d.SetPointers(platform.PointersCoarse)
	if s := h.d.SystemSettings(); s != want {
		t.Errorf("SystemSettings without a portal = %+v, want %+v", s, want)
	}
	h.d.SetPointers(platform.PointersFineAndCoarse)
	h.d.SetPointers(platform.PointersFineAndCoarse)
	if s := h.d.SystemSettings(); s != want {
		t.Errorf("SystemSettings before the event = %+v, want %+v", s, want)
	}
	want.Pointers = platform.PointersFineAndCoarse
	if se := h.event("a mouse").(platform.SettingsEvent); se.Settings != want || h.d.SystemSettings() != want {
		t.Errorf("event %+v, then %+v, want %+v", se.Settings, h.d.SystemSettings(), want)
	}

	p := startPortal13(t, addr, portal13Options{settings: map[string]map[string]dbus.Variant{nsAppearance: {"contrast": dbus.MakeVariant(uint32(1))}}})
	h = newHarness(t, addr)
	want.HighContrast = true
	h.d.SetPointers(want.Pointers)
	if s := h.d.SystemSettings(); s != want {
		t.Errorf("SystemSettings = %+v, want %+v", s, want)
	}
	p.setSetting(nsAppearance, "contrast", uint32(0))
	want.HighContrast = false
	if se := h.event("contrast").(platform.SettingsEvent); se.Settings != want {
		t.Errorf("a change of the portal gave %+v, want %+v", se.Settings, want)
	}
	h.d.SetPointers(platform.PointersFine)
	want.Pointers = platform.PointersFine
	if se := h.event("no touch screen").(platform.SettingsEvent); se.Settings != want {
		t.Errorf("a change of the devices gave %+v, want %+v", se.Settings, want)
	}
}

func TestSettingsWithoutPortal(t *testing.T) {
	if s := newHarness(t, "unix:path=/nonexistent/tela-test-bus").d.SystemSettings(); s != (platform.SystemSettings{}) {
		t.Errorf("SystemSettings without a bus = %+v, want zero", s)
	}
	addr := privateBus(t)
	if s := newHarness(t, addr).d.SystemSettings(); s != (platform.SystemSettings{}) {
		t.Errorf("SystemSettings without a portal = %+v, want zero", s)
	}
	// A portal without the Settings interface (xdg-desktop-portal-hyprland
	// alone).
	startPortal13(t, addr, portal13Options{shortcuts: true})
	if s := newHarness(t, addr).d.SystemSettings(); s != (platform.SystemSettings{}) {
		t.Errorf("SystemSettings without the Settings interface = %+v, want zero", s)
	}
}

// rgb is the portal accent-color, a (ddd) struct.
type rgb struct{ R, G, B float64 }

func TestCursorTheme(t *testing.T) {
	d := &Desktop{}
	if theme, size := d.CursorTheme(); theme != "" || size != 0 {
		t.Errorf("before the settings are read: %q, %d", theme, size)
	}
	d.settingChanged(nsGnomeInterface, "cursor-theme", "Yaru")
	d.settingChanged(nsGnomeInterface, "cursor-size", int32(32))
	if theme, size := d.CursorTheme(); theme != "Yaru" || size != 32 {
		t.Errorf("%q, %d, want Yaru, 32", theme, size)
	}
	d.settingChanged(nsGnomeInterface, "cursor-size", int32(-1))
	if _, size := d.CursorTheme(); size != 0 {
		t.Errorf("a negative size gives %d", size)
	}
}
