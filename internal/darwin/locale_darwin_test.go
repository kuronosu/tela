//go:build darwin

package darwin

import (
	"regexp"
	"testing"
)

// Every Mac has a preferred language and a current locale.
func TestPreferredLanguages(t *testing.T) {
	got := PreferredLanguages()
	if len(got) == 0 {
		t.Fatalf("PreferredLanguages() is empty (load: %v)", loadLocale())
	}
	t.Logf("preferred languages: %q; current locale: %q", got, currentLocale())
	// A language code, then its script, region or keywords.
	id := regexp.MustCompile(`^[a-z]{2,3}([-_@][-_@=A-Za-z0-9;]*)?$`)
	for _, s := range got {
		if !id.MatchString(s) {
			t.Errorf("%q is not a language identifier", s)
		}
	}
	if currentLocale() == "" {
		t.Error("currentLocale() is empty")
	}
}
