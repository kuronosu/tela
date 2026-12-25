package main

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strings"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/desktop"
	"github.com/kuronosu/tela/examples/notes/icons"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
)

// The keys of the settings (desktop.UseSetting): the store settings.json
// in desktop.ConfigDir holds them.
const (
	keyTheme        = "theme"
	keyAccent       = "accent"
	keyShowPreviews = "showPreviews"
	keyFontSize     = "fontSize"
	keyLineSpacing  = "lineSpacing"
	keyWordWrap     = "wordWrap"
	keyKeepInTray   = "keepInTray"
	keyNotifyOnSave = "notifyOnSave"
	keyQuickNote    = "quickNote"
	// keyRegisterLinks is whether Notes registers the tela-notes: scheme when it
	// starts; Unregister in Preferences turns it off.
	keyRegisterLinks = "registerLinks"
	// keyEditorView is how the editor shows a note: edit, split or preview.
	keyEditorView = "editorView"
)

// Prefs are the settings, as the main window reads them.
type Prefs struct {
	// Theme is "light", "dark" or "system".
	Theme string
	// Accent is the name of one of accents.
	Accent string
	// ShowPreviews shows the first lines of a note in the list.
	ShowPreviews bool
	// FontSize is "small", "medium" or "large".
	FontSize string
	// LineSpacing is "tight", "relaxed" or "loose".
	LineSpacing string
	// WordWrap wraps long lines in the editor.
	WordWrap bool
	// KeepInTray makes closing the window hide it: Notes keeps running in
	// the tray until Quit.
	KeepInTray bool
	// NotifyOnSave shows a desktop notification after a file is saved.
	NotifyOnSave bool
	// QuickNote registers the global shortcut that makes a note from any
	// application.
	QuickNote bool
	// RegisterLinks registers the tela-notes: scheme at every start.
	RegisterLinks bool
}

// usePrefs reads the settings. Each desktop.UseSetting is a state that the
// store keeps in sync: when the Preferences window (another window, with
// its own UseSetting calls on the same keys) changes one, this component
// builds again with the new value.
func usePrefs() Prefs {
	theme, _ := desktop.UseSetting(keyTheme, "system")
	accent, _ := desktop.UseSetting(keyAccent, accents[0].Name)
	previews, _ := desktop.UseSetting(keyShowPreviews, true)
	size, _ := desktop.UseSetting(keyFontSize, "medium")
	spacing, _ := desktop.UseSetting(keyLineSpacing, "relaxed")
	wrap, _ := desktop.UseSetting(keyWordWrap, true)
	tray, _ := desktop.UseSetting(keyKeepInTray, false)
	notify, _ := desktop.UseSetting(keyNotifyOnSave, true)
	quick, _ := desktop.UseSetting(keyQuickNote, true)
	links, _ := desktop.UseSetting(keyRegisterLinks, true)
	return Prefs{Theme: theme, Accent: accent, ShowPreviews: previews, FontSize: size, LineSpacing: spacing,
		WordWrap: wrap, KeepInTray: tray, NotifyOnSave: notify, QuickNote: quick, RegisterLinks: links}
}

// fontClass is the Tailwind class of a font size of the editor.
func fontClass(size string) string {
	switch size {
	case "small":
		return "text-[0.8125rem]"
	case "large":
		return "text-[1.125rem]"
	}
	return "text-[0.9375rem]"
}

// spacingClass is the Tailwind class of a line spacing of the editor.
func spacingClass(spacing string) string {
	switch spacing {
	case "tight":
		return "leading-normal"
	case "loose":
		return "leading-loose"
	}
	return "leading-[1.7]"
}

// platform returns the platform look whose conventions the app follows:
// look itself, or for kit.Default (and kit.Plain, which names no platform)
// the one of the OS the app runs on, as kit resolves it: Windows, macOS,
// GNOME everywhere else. Only main leaves it to the OS; the tests name one,
// so the goldens are the same on every OS and a Linux run can draw the
// Windows path.
func platform(look kit.Variant) kit.Variant {
	if look != kit.Default && look != kit.Plain {
		return look
	}
	switch runtime.GOOS {
	case "windows":
		return kit.Windows
	case "darwin":
		return kit.MacOS
	}
	return kit.GNOME
}

// glass is the class of a surface of the Preferences window: the opaque one,
// and on Windows the translucent one that lets the Mica backdrop of the
// window show through (everywhere else the backdrop is ignored, and a
// translucent surface would only be mixed with the window's clear color).
func glass(look kit.Variant, opaque, translucent string) string {
	if platform(look) == kit.Windows {
		return translucent
	}
	return opaque
}

// The sections of Preferences.
type section struct {
	ID, Label string
	Icon      tela.Icon
}

var sections = []section{
	{"appearance", "Appearance", icons.Palette},
	{"editor", "Editor", icons.Type},
	{"general", "General", icons.SlidersHorizontal},
	{"shortcuts", "Shortcuts", icons.Keyboard},
}

// Preferences is the content of the Preferences window: a column of
// sections and the rows of the chosen one, each row a desktop.UseSetting.
// Changing one stores it (settings.json) and the main window, which reads
// the same key, follows. Tab is the section the window starts on ("" is
// Appearance). Look is the platform whose conventions the window follows,
// as in [Notes].
type Preferences struct {
	Tab  string
	Look kit.Variant
}

func (p Preferences) Build() tela.Node {
	tab, setTab := tela.UseState(p.Tab)
	if tab == "" {
		tab = "appearance"
	}
	// GNOME on Wayland draws no title bars: without one the window could
	// not be moved or closed, so draw the kit's there.
	win := tela.UseWindow()
	csd := win.State().ClientSideDecorations

	return Div(Class("flex h-screen flex-col"),
		// Ctrl+W closes the window, as it does the main one. On macOS the menu
		// bar's Close Window takes Cmd+W first (appmenu.go).
		OnKeyDown(func(e tela.KeyboardEvent) {
			if e.CmdOrCtrl() && !e.Alt && !e.Shift && strings.EqualFold(string(e.Key), "w") {
				e.PreventDefault()
				win.Close()
			}
		}),
		If(csd, kit.TitleBar{Variant: platform(p.Look), Title: "Preferences", HideMinimize: true, HideMaximize: true}),
		// Narrower than 28 rem (under the window's smallest width: a small
		// window, or large text) the sections are over their rows.
		Div(Class("flex min-h-0 flex-1 max-[28rem]:flex-col max-[28rem]:overflow-y-auto"),
			Div(Class("flex w-40 shrink-0 flex-col gap-0.5 p-2 pt-4 max-[28rem]:w-full max-[28rem]:flex-row max-[28rem]:flex-wrap max-[28rem]:pt-2", glass(p.Look, "bg-sidebar", "bg-sidebar/60")), Role("navigation"), AriaLabel("Sections"),
				Span(Class("px-2.5 pb-3 text-base font-semibold tracking-tight max-[28rem]:w-full max-[28rem]:pb-1"), Text("Preferences")),
				Map(sections, func(s section) tela.Node {
					current := ""
					if s.ID == tab {
						current = "page"
					}
					return Button(Key(s.ID), AriaCurrent(current), OnClick(func() { setTab.Set(s.ID) }),
						Class("flex h-8 w-full items-center gap-2.5 rounded-md px-2.5 text-start text-[0.8125rem] text-foreground/70 outline-none transition-colors max-[28rem]:w-auto max-[28rem]:flex-auto",
							"hover:bg-accent/60 hover:text-foreground focus-visible:ring-[3px] focus-visible:ring-ring/40",
							"aria-[current=page]:bg-accent aria-[current=page]:font-medium aria-[current=page]:text-foreground"),
						Icon(s.Icon, Class("size-4 text-muted-foreground")), Text(s.Label))
				}),
			),
			Div(Class("flex min-w-0 flex-1 flex-col gap-5 overflow-y-auto border-s border-border px-6 py-5 max-[28rem]:flex-none max-[28rem]:overflow-visible max-[28rem]:border-s-0 max-[28rem]:border-t max-[28rem]:px-4"),
				tela.WithKey(sectionPane{Tab: tab, Look: p.Look}, tab),
			),
		),
	)
}

// sectionPane is the content of the chosen section.
type sectionPane struct {
	Tab  string
	Look kit.Variant
}

func (s sectionPane) Build() tela.Node {
	switch s.Tab {
	case "editor":
		return editorSection{}
	case "general":
		return generalSection{}
	case "shortcuts":
		return shortcutsSection{Look: s.Look}
	}
	return appearanceSection{}
}

// appearanceSection is the theme as three small previews of the window, the
// accent as swatches, and the list previews.
type appearanceSection struct{}

func (appearanceSection) Build() tela.Node {
	theme, setTheme := desktop.UseSetting(keyTheme, "system")
	current, setAccent := desktop.UseSetting(keyAccent, accents[0].Name)
	previews, setPreviews := desktop.UseSetting(keyShowPreviews, true)
	return Fragment(
		Div(Class("flex flex-col gap-3"),
			heading("Theme", "Follow the system, or choose one."),
			Div(Class("grid grid-cols-3 gap-3 max-[20rem]:grid-cols-1"),
				themeTile("light", "Light", theme, setTheme.Set),
				themeTile("dark", "Dark", theme, setTheme.Set),
				themeTile("system", "System", theme, setTheme.Set),
			),
		),
		Div(Class("flex flex-col gap-3"),
			heading("Accent", ""),
			Div(Class("flex flex-wrap gap-2.5"), Role("group"), AriaLabel("Accent"),
				Map(accents, func(a accent) tela.Node { return swatch(a, current, setAccent.Set) }),
			),
		),
		Div(Class("flex flex-col"),
			row("Show previews in the list", "The first lines of each note under its title.",
				kit.Switch{AriaLabel: "Show previews in the list", Checked: &previews, OnCheckedChange: setPreviews.Set}),
		),
	)
}

// editorSection has the font size, the line spacing and word wrap.
type editorSection struct{}

func (editorSection) Build() tela.Node {
	size, setSize := desktop.UseSetting(keyFontSize, "medium")
	spacing, setSpacing := desktop.UseSetting(keyLineSpacing, "relaxed")
	wrap, setWrap := desktop.UseSetting(keyWordWrap, true)
	return Div(Class("flex flex-col"),
		row("Font size", "", segmented("Font size", &size, setSize.Set, "small", "Small", "medium", "Medium", "large", "Large")),
		row("Line spacing", "", segmented("Line spacing", &spacing, setSpacing.Set, "tight", "Tight", "relaxed", "Relaxed", "loose", "Loose")),
		row("Word wrap", "Break long lines at the edge of the editor.",
			kit.Switch{AriaLabel: "Word wrap", Checked: &wrap, OnCheckedChange: setWrap.Set}),
	)
}

// generalSection is what closing the window and saving do.
type generalSection struct{}

func (generalSection) Build() tela.Node {
	tray, setTray := desktop.UseSetting(keyKeepInTray, false)
	notify, setNotify := desktop.UseSetting(keyNotifyOnSave, true)
	return Fragment(
		Div(Class("flex flex-col"),
			loginRow(),
			row("Keep running in the tray", "Closing the window hides it. Quit from the tray menu.",
				kit.Switch{AriaLabel: "Keep running in the tray", Checked: &tray, OnCheckedChange: setTray.Set}),
			row("Notify when a file is saved", "Show a desktop notification after Save.",
				kit.Switch{AriaLabel: "Notify when a file is saved", Checked: &notify, OnCheckedChange: setNotify.Set}),
		),
		linksSection{},
	)
}

// loginRow is "Open at login" (desktop.SetStartAtLogin). The switch shows
// what the desktop says (desktop.StartsAtLogin: the user may have turned it
// off in the system's settings), read when Preferences opens, and both calls
// run off the UI thread, since they write a file or the registry. A desktop
// that cannot, or a refusal, is said under the label.
func loginRow() tela.Node { return tela.C(loginControl) }

func loginControl() tela.Node {
	on, setOn := tela.UseState(false)
	problem, setProblem := tela.UseState("")
	asked := tela.UseAsync(func(ctx context.Context) (bool, error) { return desktop.StartsAtLogin() })
	// A read that ends after the user changed the switch is older than the
	// change: it must not undo it.
	changed := tela.UseRef(false)
	tela.UseEffectDo(func() {
		if changed.Current {
			return
		}
		if asked.Err == nil && !asked.Loading {
			setOn.Set(asked.Data)
		}
		if asked.Err != nil {
			setProblem.Set(loginProblem(asked.Err))
		}
	}, asked.Loading, asked.Data)
	unavailable := asked.Err != nil && errors.Is(asked.Err, desktop.ErrUnsupported)
	change := func(want bool) {
		changed.Current = true
		setOn.Set(want)
		setProblem.Set("")
		go func() {
			err := desktop.SetStartAtLogin(want)
			tela.Post(func() {
				if err != nil {
					setOn.Set(!want)
					setProblem.Set(loginProblem(err))
				}
			})
		}()
	}
	hint := "Start Notes when you log in."
	if problem != "" {
		hint = problem
	}
	return rowNotice("Open at login", hint, problem != "",
		kit.Switch{AriaLabel: "Open at login", Checked: &on, OnCheckedChange: change, Disabled: unavailable})
}

// loginProblem says why start at login could not be read or changed.
func loginProblem(err error) string {
	switch {
	case errors.Is(err, desktop.ErrUnsupported):
		return "This desktop cannot start Notes at login from here (on a Mac, run Notes from its app bundle)."
	case errors.Is(err, desktop.ErrDevExecutable):
		return "This is a development build, which must not start at login."
	}
	return "Could not change it: " + err.Error()
}

// useCmdName is the name of the primary modifier of the platform whose key
// conventions the window follows: "Cmd" on a Mac and "Ctrl" elsewhere. It is
// a hook (tela.UsePlatformKeys).
func useCmdName() string {
	if tela.UsePlatformKeys() == "darwin" {
		return "Cmd"
	}
	return "Ctrl"
}

// shortcutsSection lists the keys the app answers to, with the modifier
// of the platform (Cmd on macOS).
type shortcutsSection struct{ Look kit.Variant }

func (s shortcutsSection) Build() tela.Node {
	quick, setQuick := desktop.UseSetting(keyQuickNote, true)
	info := tela.UseContext(quickNoteCtx)
	status, notice := info.Describe(quick)
	mod := useCmdName()
	if platform(s.Look) == kit.MacOS {
		mod = "Cmd"
	}
	keys := [][2]string{
		{"New note", mod + " N"},
		{"Open a file", mod + " O"},
		{"Save", mod + " S"},
		{"Preferences", mod + " ,"},
		{"Print the open note", mod + " P"},
		{"Export it as a PDF", mod + " Shift E"},
		{"Delete the open note", mod + " Shift D"},
		{"Close the window", mod + " W"},
		{"All, pinned and unsaved notes", mod + " 1 / 2 / 3"},
		{"Back to all notes, from the list", "Esc"},
		{"Back and forward", backForwardKeys(mod)},
	}
	// Registered with no keys (Hyprland): the line that binds it.
	unassigned := quick && info.Unassigned()
	var below []tela.Child
	if unassigned {
		below = append(below, configLine{hyprlandBind(quickNoteKeys, desktop.AppID(), quickNoteID)})
	}
	return Fragment(
		Div(Class("flex flex-col gap-1"),
			heading("Anywhere", "Works while Notes is in the background."),
			rowNotice("Quick note", status, notice, quickNoteControl{
				Keys: info.Keys(), Requested: unassigned, Checked: &quick, OnChange: setQuick.Set,
			}, below...),
		),
		Div(Class("flex flex-col gap-1"),
			heading("In the window", ""),
			Div(Class("flex flex-col"), Role("list"), AriaLabel("Shortcuts"),
				Map(keys, func(k [2]string) tela.Node { return row(k[0], "", keyChip(k[1])) })),
		),
	)
}

// keyChip is a key combination, as the shortcuts list shows it.
func keyChip(keys string) tela.Component {
	return chip{keys}
}

type chip struct{ Keys string }

func (c chip) Build() tela.Node {
	return Span(Class("rounded-md border border-border px-2 py-0.5 font-mono text-xs text-muted-foreground"), Text(c.Keys))
}

// quickNoteControl is the end of the row of the global shortcut: the keys
// that are bound, and the switch that turns it on and off. Requested keys
// the desktop has not assigned get a dashed outline.
type quickNoteControl struct {
	Keys      string
	Requested bool
	Checked   *bool
	OnChange  func(bool)
}

func (q quickNoteControl) Build() tela.Node {
	keys := tela.Node(chip{q.Keys})
	if q.Requested {
		keys = Span(Class("rounded-md border border-dashed border-gold/60 px-2 py-0.5 font-mono text-xs text-muted-foreground"),
			Text(q.Keys))
	}
	return Div(Class("flex items-center gap-3"),
		keys,
		kit.Switch{AriaLabel: "Quick note from any application", Checked: q.Checked, OnCheckedChange: q.OnChange},
	)
}

// The global shortcut that makes a note (desktop.GlobalShortcut). The ID is
// what the OS remembers across runs, so it must not change; the keys are
// only the preference (the Wayland portal asks the user, and may bind
// others: quickNoteInfo.Trigger).
const (
	quickNoteID   = "quick-note"
	quickNoteKeys = "Ctrl+Alt+N"
)

// quickNoteInfo is what the OS said about the global shortcut, shown in
// Preferences (another window, which reads it through quickNoteCtx).
type quickNoteInfo struct {
	// Known is false until the OS has answered the registration.
	Known  bool
	Status desktop.ShortcutStatus
	// Trigger is what the user presses, as the desktop shows it.
	Trigger string
	// Unsupported: this desktop has no global shortcuts.
	Unsupported bool
	// NotRegistered: the desktop refused the app's ID, which has no
	// desktop entry (desktop.RegisterApp, called by main).
	NotRegistered bool
	// Err is the reason of a status other than bound, for the status line.
	Err string
}

// quickNoteCtx carries the status of the shortcut from the main window's
// screen to Preferences.
var quickNoteCtx = tela.CreateContext(quickNoteInfo{})

// infoOf converts the event OnStatus gets.
func infoOf(e desktop.ShortcutStatusEvent) quickNoteInfo {
	i := quickNoteInfo{Known: true, Status: e.Status, Trigger: e.Trigger}
	if e.Err != nil {
		i.Err = e.Err.Error()
		i.Unsupported = errors.Is(e.Err, desktop.ErrUnsupported)
		i.NotRegistered = errors.Is(e.Err, desktop.ErrAppNotRegistered)
	}
	return i
}

// Unassigned reports a shortcut the desktop registered without assigning
// keys: Hyprland ignores the keys asked for, and the user binds it in
// hyprland.conf (configLine).
func (i quickNoteInfo) Unassigned() bool {
	return i.Known && i.Status == desktop.ShortcutBound && i.Trigger == ""
}

// Keys are the keys to show for the shortcut: what the desktop bound, else
// the ones Notes asks for.
func (i quickNoteInfo) Keys() string {
	if i.Known && i.Status == desktop.ShortcutBound && i.Trigger != "" {
		return i.Trigger
	}
	return quickNoteKeys
}

// Describe says how the shortcut is doing, for the line under its name; notice
// is true when the user may want to do something about it.
func (i quickNoteInfo) Describe(on bool) (text string, notice bool) {
	switch {
	case !on:
		return "Off.", false
	case !i.Known:
		return "Waiting for the desktop to confirm it.", false
	case i.Unassigned():
		return "Registered, but the desktop has not assigned keys. On Hyprland, add to hyprland.conf:", true
	case i.Status == desktop.ShortcutBound:
		return "On. Press " + i.Keys() + " from any application to make a note.", false
	case i.Status == desktop.ShortcutTaken:
		return "Taken by another application. Turn it off and on to try again.", true
	case i.Status == desktop.ShortcutRefused:
		return "Refused: the desktop did not bind it.", true
	case i.Status == desktop.ShortcutRevoked:
		return "Removed in the desktop's shortcut settings.", true
	case i.Unsupported:
		return "Not available on this desktop.", true
	case i.NotRegistered:
		return "The desktop does not know Notes yet. Build it (go build -o notes . in examples/notes) and run that program once to register it.", true
	}
	return "Could not be registered: " + i.Err, true
}

// heading is the title of a group of controls, with an optional hint.
func heading(title, hint string) tela.Node {
	return Div(Class("flex flex-col"),
		Span(Class("text-sm font-semibold"), Text(title)),
		If(hint != "", Span(Class("text-[0.8125rem] text-muted-foreground"), Text(hint))),
	)
}

// row is a label and an optional hint with a control after them.
func row(label, hint string, control tela.Component) tela.Node {
	return rowNotice(label, hint, false, control)
}

// rowNotice is row for a hint that tells the state of something: with
// notice it is in the accent color, because the user may want to act on it.
// What is below spans the whole row, under the label and the control.
func rowNotice(label, hint string, notice bool, control tela.Component, below ...tela.Child) tela.Node {
	hintClass := "text-xs text-muted-foreground"
	if notice {
		hintClass = "text-xs text-gold"
	}
	head := Div(Class("flex min-w-0 flex-col max-[28rem]:flex-1 max-[28rem]:basis-40"),
		Span(Class("text-[0.8125rem] font-medium"), Text(label)),
		If(hint != "", Span(Class(hintClass), Text(hint))),
	)
	if len(below) == 0 {
		return Div(Key(label), Class("flex min-h-12 items-center justify-between gap-4 border-t border-border py-2 first:border-t-0 max-[28rem]:flex-wrap"),
			head, control)
	}
	return Div(Key(label), Class("flex flex-col gap-2 border-t border-border py-2 first:border-t-0"),
		Div(Class("flex min-h-8 items-center justify-between gap-4 max-[28rem]:flex-wrap"), head, control),
		Fragment(below...),
	)
}

// configLine is a line of a configuration file to copy, under a hint.
type configLine struct{ Line string }

func (c configLine) Build() tela.Node {
	return Div(Class("rounded-md border border-border bg-muted px-2.5 py-1.5 font-mono text-[0.6875rem] text-foreground select-text"),
		Text(c.Line))
}

// hyprlandBind is the hyprland.conf line that binds a global shortcut the
// portal registered, for keys written as desktop.ParseKeys writes them:
// "bind = CTRL ALT, N, global, dev.telaui.notes:quick-note".
func hyprlandBind(keys, appID, id string) string {
	parts := strings.Split(keys, "+")
	mods := make([]string, 0, len(parts)-1)
	for _, m := range parts[:len(parts)-1] {
		if m == "Super" {
			m = "SUPER"
		}
		mods = append(mods, strings.ToUpper(m))
	}
	return fmt.Sprintf("bind = %s, %s, global, %s:%s", strings.Join(mods, " "), parts[len(parts)-1], appID, id)
}

// segmented is a group of toggle buttons for a choice among a few strings
// (value, label pairs).
func segmented(label string, value *string, set func(string), pairs ...string) tela.Component {
	var items []kit.ToggleGroupItem[string]
	for i := 0; i < len(pairs); i += 2 {
		items = append(items, kit.ToggleGroupItem[string]{Value: pairs[i], Label: pairs[i+1]})
	}
	return kit.ToggleGroup[string]{AriaLabel: label, Variant: kit.Outline, Size: kit.Sm, DisallowEmptySelection: true,
		Value: value, OnValueChange: set, Items: items}
}

// themeTile is a miniature of the window in a scheme; the chosen one has the
// accent border and a check.
func themeTile(id, label, current string, set func(string)) tela.Node {
	line := func(class string) tela.Node { return Div(Class("rounded-full", class)) }
	half := func(s tela.ColorScheme) tela.Node {
		return Div(Scheme(s), Class("w-1/2 bg-background p-2"),
			line("h-1.5 w-8 bg-foreground/80"), Div(Class("mt-1"), line("h-1 w-full bg-muted-foreground/40")))
	}
	var mini tela.Node
	if id == "system" {
		mini = Div(Class("flex h-16 overflow-hidden rounded-md border border-border"), half(tela.Light), half(tela.Dark))
	} else {
		s := tela.Light
		if id == "dark" {
			s = tela.Dark
		}
		mini = Div(Scheme(s), Class("flex h-16 overflow-hidden rounded-md border border-border bg-background"),
			Div(Class("w-5 shrink-0 bg-sidebar")),
			Div(Class("flex w-9 shrink-0 flex-col gap-1 border-e border-border p-1.5"),
				Div(Class("h-2 rounded-sm bg-muted")), Div(Class("h-2 rounded-sm bg-muted"))),
			Div(Class("flex flex-1 flex-col gap-1 p-2"),
				line("h-1.5 w-8 bg-foreground/80"), line("h-1 w-full bg-muted-foreground/40"), line("h-1 w-3/4 bg-muted-foreground/40")),
		)
	}
	return Button(Key(id), AriaPressed(id == current), AriaLabel(label), OnClick(func() { set(id) }),
		Class("flex flex-col gap-2 rounded-xl border border-border p-2 text-start outline-none transition-colors",
			"hover:border-input aria-pressed:border-gold aria-pressed:ring-1 aria-pressed:ring-gold/40",
			"focus-visible:ring-[3px] focus-visible:ring-ring/40"), // the last ring wins: after the chosen one
		mini,
		Span(Class("flex items-center justify-between px-1 text-[0.8125rem] font-medium"), Text(label),
			If(id == current, Icon(icons.Check, Class("size-3.5 text-gold")))),
	)
}

// swatch is a color of the accent.
func swatch(a accent, current string, set func(string)) tela.Node {
	return Button(Key(a.Name), AriaPressed(a.Name == current), AriaLabel(a.Label), OnClick(func() { set(a.Name) }),
		Class("flex size-7 items-center justify-center rounded-full border border-transparent outline-none",
			"aria-pressed:border-foreground/70 focus-visible:ring-[3px] focus-visible:ring-ring/40"),
		Span(Class("size-5 rounded-full bg-["+a.Fill+"]")))
}

// backForwardKeys are the keys that go back and forward in the history of
// the screens, as the shortcuts list shows them: Alt and the arrows, and Cmd
// and the brackets on a Mac (the mouse's side buttons do it too).
func backForwardKeys(mod string) string {
	if mod == "Cmd" {
		return "Cmd [ / ]"
	}
	return "Alt ← / →"
}
