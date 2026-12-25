//go:build darwin && !ios

package text

import "testing"

// With the real CoreFoundation: an app with no environment, as one opened
// from the Finder, has the user's language.
func TestSystemLanguageDarwin(t *testing.T) {
	t.Setenv("LC_ALL", "")
	t.Setenv("LC_MESSAGES", "")
	t.Setenv("LANG", "")
	system := SystemLanguage()
	if system == "" {
		t.Fatal(`SystemLanguage() = "" without an environment`)
	}
	t.Logf("system language: %q, all: %q", system, PlatformLanguages())
	if l := PlatformLanguages(); len(l) == 0 || l[0] != system {
		t.Errorf("PlatformLanguages() = %q, want %q first", l, system)
	}
	// LANG does not override macOS; LC_ALL does.
	t.Setenv("LANG", "xx_XX.UTF-8")
	if got := SystemLanguage(); got != system {
		t.Errorf("with LANG: %q, want %q", got, system)
	}
	t.Setenv("LC_ALL", "fr_FR.UTF-8")
	if got := SystemLanguage(); got != "fr-FR" {
		t.Errorf("with LC_ALL: %q, want fr-FR", got)
	}
}
