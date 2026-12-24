package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/i18n"
)

// trCall finds the calls tr("id", "English text", ...) of the gallery's
// sources: the stages' texts, which the catalogs translate.
var trCall = regexp.MustCompile(`\b(?:tr|name)\("([^"]+)",\s*"((?:[^"\\]|\\.)*)"`)

// icuArgument is the start of an ICU argument: "{name}" or "{name, ...".
var icuArgument = regexp.MustCompile(`\{(\w+)(\}|,\s*(\w+)(?:,\s*)?)`)

// placeholders lists the names of a message's arguments, sorted, each once:
// {name}, and {name, plural, ...} with the arguments inside its branches. The
// text of a branch, {like this}, is not an argument.
func placeholders(s string) string {
	found := map[string]bool{}
	var message func(s string)
	message = func(s string) {
		for i := 0; i < len(s); i++ {
			if s[i] != '{' {
				continue
			}
			end, depth := i, 0
			for ; end < len(s); end++ {
				if s[end] == '{' {
					depth++
				} else if s[end] == '}' {
					if depth--; depth == 0 {
						break
					}
				}
			}
			arg := s[i:min(end+1, len(s))]
			if m := icuArgument.FindStringSubmatch(arg); m != nil && strings.HasPrefix(arg, m[0]) {
				found[m[1]] = true
				if kind := m[3]; kind == "plural" || kind == "select" || kind == "selectordinal" {
					// The branches: each {...} after a selector is a message.
					rest, d, from := arg[len(m[0]):], 0, 0
					for j := 0; j < len(rest); j++ {
						switch rest[j] {
						case '{':
							if d == 0 {
								from = j + 1
							}
							d++
						case '}':
							if d--; d == 0 {
								message(rest[from:j])
							}
						}
					}
				}
			}
			i = end
		}
	}
	message(s)
	names := make([]string, 0, len(found))
	for n := range found {
		names = append(names, n)
	}
	sort.Strings(names)
	return strings.Join(names, ",")
}

// TestPlaceholders checks the reading of the arguments of a message.
func TestPlaceholders(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ message, want string }{
		{"no arguments", ""},
		{"{b} and {a}, then {a} again", "a,b"},
		{"{n, plural, one {# file} other {# files of {total}}}", "n,total"},
		{"{n, plural, =0 {none} one {one} other {{name} has #}}", "n,name"},
		{"{n, number} of {total}", "n,total"},
	} {
		if got := placeholders(c.message); got != c.want {
			t.Errorf("placeholders(%q) = %q, want %q", c.message, got, c.want)
		}
	}
}

// TestCatalogsHaveEveryText reads the sources of the gallery and its table
// of pages: every text written with tr, and every page's title and summary,
// has a Spanish and an Arabic message under "gallery.<id>" with the same
// arguments, no catalog has a message that no code uses, and one id never has
// two English texts.
func TestCatalogsHaveEveryText(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	english := map[string]string{}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range trCall.FindAllStringSubmatch(string(src), -1) {
			id, en := m[1], strings.ReplaceAll(m[2], `\"`, `"`)
			if prev, ok := english[id]; ok && prev != en {
				t.Errorf("%s: the id %q has two English texts: %q and %q", f, id, prev, en)
			}
			english[id] = en
		}
	}
	// The titles and summaries are data: tr gets them from the page, with an
	// id made of its Name, not from a literal in the sources.
	record := func(id, en string, _ ...any) string {
		if prev, ok := english[id]; ok && prev != en {
			t.Errorf("pages.go: the id %q has two English texts: %q and %q", id, prev, en)
		}
		english[id] = en
		return en
	}
	for _, p := range sidebar() {
		p.title(record)
		p.summary(record)
	}
	if len(english) < 200 {
		t.Fatalf("found only %d texts written with tr", len(english))
	}
	for _, tag := range []string{"es", "ar"} {
		data, err := locales.ReadFile("locales/" + tag + ".json")
		if err != nil {
			t.Fatal(err)
		}
		var cat struct {
			Gallery map[string]string `json:"gallery"`
		}
		if err := json.Unmarshal(data, &cat); err != nil {
			t.Fatal(err)
		}
		for id, en := range english {
			msg, ok := cat.Gallery[id]
			switch {
			case !ok || msg == "":
				t.Errorf("%s.json has no \"gallery\" message %q (English: %q)", tag, id, en)
			case placeholders(msg) != placeholders(en):
				t.Errorf("%s.json %q has the placeholders {%s}, the English text has {%s}", tag, id, placeholders(msg), placeholders(en))
			}
		}
		for id := range cat.Gallery {
			if _, ok := english[id]; !ok {
				t.Errorf("%s.json has the \"gallery\" message %q, which no tr call uses", tag, id)
			}
		}
	}
}

// TestBuiltinTextsAreTranslated: the catalogs answer every label Tela
// shows itself (tela.Labels) in Spanish and Arabic, with the same
// {placeholders}; English is Tela's own default.
func TestBuiltinTextsAreTranslated(t *testing.T) {
	t.Parallel()
	// The ones that Spanish spells as English does.
	same := map[string]bool{"tela.menu.zoom": true, "tela.messagebox.error": true, "tela.messagebox.no": true,
		"tela.color.valuePair": true, "tela.video.title": true}
	for _, tag := range []string{"es", "ar"} {
		f := i18n.For(tag)
		for id, en := range tela.Labels() {
			got := f.Label(id, "name", "Notes", "n", 2)
			if got == strings.NewReplacer("{name}", "Notes", "{n}", "2").Replace(en) && !same[id] {
				t.Errorf("%s: the label %q is still the English %q: add it to the catalog's \"tela\" messages", tag, id, en)
			}
		}
	}
}
