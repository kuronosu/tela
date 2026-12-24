package i18n

import (
	"os"
	"strings"

	"golang.org/x/text/language"

	"github.com/kuronosu/tela/internal/core"
)

// The system's locale is the operating system's own (core.PlatformLanguage,
// the source of Tela's default text language too): the user's default locale
// name on Windows, the first of the preferred languages on macOS and in a
// browser. Elsewhere, and when that is empty, it is the POSIX environment:
// LC_ALL, then LC_MESSAGES, then LANG. On macOS PlatformLanguage is empty
// when LC_ALL or LC_MESSAGES is set, so those two override the system, and
// LANG does not.

// osLocale returns the operating system's own locale name, or "".
var osLocale = core.PlatformLanguage

// otherLocales are all of the user's languages (a browser's, macOS's),
// replaceable by tests.
var otherLocales = core.PlatformLanguages

// getenv is os.Getenv, replaceable by tests.
var getenv = os.Getenv

// systemLocale returns the system's locale and whether there is one.
func systemLocale() (language.Tag, bool) {
	if s := osLocale(); s != "" {
		if t, ok := parsePOSIXLocale(s); ok {
			return t, true
		}
	}
	// POSIX: the first of these that is set decides, even if it is "C".
	for _, k := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if v := getenv(k); v != "" {
			return parsePOSIXLocale(v)
		}
	}
	return language.Und, false
}

// parsePOSIXLocale turns "es_MX.UTF-8@euro" (or a BCP 47 tag) into a tag.
// "C" and "POSIX" are not locales.
func parsePOSIXLocale(s string) (language.Tag, bool) {
	if i := strings.IndexAny(s, ".@"); i >= 0 {
		s = s[:i]
	}
	s = strings.ReplaceAll(s, "_", "-")
	if s == "" || s == "C" || s == "POSIX" {
		return language.Und, false
	}
	t, err := language.Parse(s)
	if err != nil || t == language.Und {
		return language.Und, false
	}
	return t, true
}
