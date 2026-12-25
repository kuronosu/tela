//go:build darwin && !ios

package text

import "github.com/kuronosu/tela/internal/darwin"

// preferredLanguages is darwin.PreferredLanguages, replaceable by tests.
var preferredLanguages = darwin.PreferredLanguages

// platformLanguage is the first of the user's preferred languages, or ""
// when the environment comes first or macOS says nothing (macLanguages).
func platformLanguage() string {
	if l := macLanguages(getenv, preferredLanguages); len(l) > 0 {
		return l[0]
	}
	return ""
}

func init() {
	platformLangs = func() []string { return macLanguages(getenv, preferredLanguages) }
}
