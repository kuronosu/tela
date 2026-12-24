package i18n

import (
	"golang.org/x/text/language"

	"github.com/kuronosu/tela/internal/core"
)

// A page that a server makes (web.Pages) is in the visitor's language: that
// of its Accept-Language that the app has, chosen as the system's locale is in
// an app (ADR-362). SetLocale and Provider win over it.

func init() { core.MatchLanguages = matchHeader }

// maxHeader is what is read of an Accept-Language: browsers send a fraction.
const maxHeader = 500

// matchHeader returns the locale for an Accept-Language header: the first of
// its languages that a catalog covers, else the fallback. It is "" without a
// header, with no catalog and after SetLocale; varies says that the app has
// more than one locale to choose from.
func matchHeader(header string) (locale string, varies bool) {
	s := current()
	if s.explicit != "" || len(s.cats) < 2 {
		return "", false
	}
	tags, q, err := language.ParseAcceptLanguage(header[:min(len(header), maxHeader)])
	if err != nil || len(tags) == 0 {
		return "", true
	}
	for i, t := range tags { // best first
		if q[i] > 0 && t != language.Und && s.match(t) != nil {
			return t.String(), true
		}
	}
	return s.fallback, true
}
