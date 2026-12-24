package text

import (
	"os"
	"strings"
)

// The user's language, for the text that has no language of its own
// (ADR-269): the default of an app's text when it does not use package
// i18n, and the order of the regional CJK families. Package i18n reads
// the same source for its system locale (core.PlatformLanguage).

// PlatformLanguage returns the operating system's own locale name, such
// as "es-MX": on Windows the user's default locale
// (GetUserDefaultLocaleName), on macOS the first of the user's preferred
// languages (see macLanguages for when the environment comes first), in a
// browser its language. It is "" elsewhere and when the system says
// nothing.
func PlatformLanguage() string { return platformLang() }

// PlatformLanguages returns the languages that the user prefers, the first
// first, for the one who needs more than PlatformLanguage: those of a
// browser or of macOS, PlatformLanguage among them. Elsewhere there are
// none.
func PlatformLanguages() []string { return platformLangs() }

var platformLangs = func() []string { return nil }

// platformLang is platformLanguage, replaceable by tests.
var platformLang = platformLanguage

// getenv is os.Getenv, replaceable by tests.
var getenv = os.Getenv

// SystemLanguage returns the user's language as a BCP 47 tag ("es-MX"),
// or "" when it is unknown: PlatformLanguage, else the POSIX environment,
// where the first of LC_ALL, LC_MESSAGES and LANG that is set decides
// (C and POSIX name no language). A POSIX locale name such as
// "es_MX.UTF-8@euro" is written as its tag, "es-MX".
func SystemLanguage() string {
	if s := posixToTag(PlatformLanguage()); s != "" {
		return s
	}
	for _, k := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if v := getenv(k); v != "" {
			return posixToTag(v)
		}
	}
	return ""
}

// posixToTag turns a POSIX locale name ("es_MX.UTF-8@euro") or a BCP 47
// tag into a tag ("es-MX"); "C", "POSIX" and "" give "".
func posixToTag(s string) string {
	if i := strings.IndexAny(s, ".@"); i >= 0 {
		s = s[:i]
	}
	s = strings.ReplaceAll(strings.TrimSpace(s), "_", "-")
	if s == "C" || s == "POSIX" {
		return ""
	}
	return s
}

// macLanguages returns the user's languages of a Mac as BCP 47 tags, the
// first first; system reads macOS's preferred ones. It is here, and not
// with the rest of darwin, to be tested on every system.
//
// The order is LC_ALL or LC_MESSAGES, then macOS, then LANG: with one of
// the first two set, it returns nothing and the environment decides.
//
//   - An app opened from the Finder has none of the three.
//   - Terminal.app exports LANG by default, made from the settings of the
//     system and not chosen by the user: the language of the macOS settings
//     is what the user picked, so it wins over LANG.
//   - Who wants another language from a terminal sets LC_ALL or
//     LC_MESSAGES, which Terminal.app does not set.
//
// When macOS says nothing (CoreFoundation does not open), LANG is read as
// on other systems.
func macLanguages(env func(string) string, system func() []string) []string {
	if env("LC_ALL") != "" || env("LC_MESSAGES") != "" {
		return nil
	}
	var out []string
	for _, s := range system() {
		if t := posixToTag(s); t != "" {
			out = append(out, t)
		}
	}
	return out
}
