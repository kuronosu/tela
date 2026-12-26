package i18n

import (
	"sort"
	"strings"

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
	if strings.TrimSpace(header) == "" {
		return "", true
	}
	if len(header) > maxHeader {
		header = header[:maxHeader]
		header = header[:strings.LastIndexByte(header, ',')+1] // whole languages
	}
	type choice struct {
		tag language.Tag
		q   float32
	}
	var choices []choice
	// One by one: a language that x/text does not know is an error for all.
	for entry := range strings.SplitSeq(header, ",") {
		tags, q, err := language.ParseAcceptLanguage(entry)
		if err == nil && len(tags) == 1 {
			choices = append(choices, choice{tags[0], q[0]})
		}
	}
	sort.SliceStable(choices, func(i, j int) bool { return choices[i].q > choices[j].q }) // best first
	for _, c := range choices {
		if c.tag == language.Und {
			continue
		}
		if cat := s.match(c.tag); cat != nil {
			return s.short(c.tag, cat).String(), true
		}
	}
	return s.fallback, true
}

// short returns the language, the script and the region of a tag that chose
// cat, or the tag of cat if those alone would choose another (ca-valencia). The
// rest of a tag is any text (es-x-...), and what is made for a locale stays in
// the memory of the server.
func (s *state) short(t language.Tag, cat *catalog) language.Tag {
	base, script, region := t.Raw()
	if p, err := language.Compose(base, script, region); err == nil && s.match(p) == cat {
		return p
	}
	return cat.loc.tag
}
