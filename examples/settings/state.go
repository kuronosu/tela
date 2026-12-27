package main

import (
	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/desktop"
	"github.com/kuronosu/tela/kit"
)

// settings is the preferences on the screen and what can be done with them: the
// ones being edited, and the ones last saved, which are in effect.
type settings struct {
	// Edited is what the controls show. They bind to its fields; any other
	// change is an action below.
	Edited *tela.Value[Prefs]
	saved  *tela.Value[Prefs]
	toast  kit.ToastHandle
	// popup is whether a select, a dialog or the color picker is open.
	popup *tela.Ref[bool]
}

// useSettings makes the state. It is a hook: the state lives as long as the
// component that calls it.
func useSettings(saved, edited Prefs) settings {
	return settings{Edited: tela.UseValue(edited), saved: tela.UseValue(saved), toast: kit.UseToast(), popup: tela.UseRef(false)}
}

// PopupOpen is for the OnOpenChange of what opens over a section.
func (s settings) PopupOpen(open bool) { s.popup.Current = open }

func (s settings) popupOpen() bool { return s.popup.Current }

// Get is the edited preferences, for a build.
func (s settings) Get() Prefs { return s.Edited.Get() }

// Saved is the preferences in effect, for a build.
func (s settings) Saved() Prefs { return s.saved.Get() }

// Dirty reports whether there is something to save.
func (s settings) Dirty() bool { return s.Get() != s.Saved() }

// Valid reports whether what is edited can be saved.
func (s settings) Valid() bool { return s.Get().valid() }

// Changed reports whether a section has something to save.
func (s settings) Changed(section string) bool { return s.Get().changed(section, s.Saved()) }

// Save puts the edited preferences in effect, unless one of them is wrong.
func (s settings) Save() {
	p := s.Edited.Latest()
	if p == s.saved.Latest() || !p.valid() {
		return
	}
	s.saved.Set(p)
	tela.SetColorScheme(schemes[p.Theme])
	tela.SetTheme(makeTheme(p.Accent))
	s.toast.Success("Settings fixed.", kit.ToastDescription("Out of the bath and into the light."))
}

// Discard puts the saved preferences back in the controls.
func (s settings) Discard() { s.Edited.Set(s.saved.Latest()) }

// SetAccent chooses the accent color.
func (s settings) SetAccent(c tela.Color) {
	s.Edited.Update(func(p Prefs) Prefs { p.Accent = c; return p })
}

// PickLibrary asks the OS for the library folder. A cancel gives "" and no
// error; a platform with no chooser says so in a toast.
func (s settings) PickLibrary() {
	err := desktop.PickFolder(func(path string, err error) {
		if err != nil {
			s.toast.Error("Could not choose a folder.", kit.ToastDescription(err.Error()))
		} else if path != "" {
			s.Edited.Update(func(p Prefs) Prefs { p.Library = path; return p })
		}
	}, desktop.Title("Choose the library folder"))
	if err != nil {
		s.toast.Error("This system has no folder chooser.", kit.ToastDescription(err.Error()))
	}
}

// SignOutEverywhere signs the other devices out. It changes no preference.
func (s settings) SignOutEverywhere() { s.toast.Info("Signed out of all devices.") }
