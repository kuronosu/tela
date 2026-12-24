package platform

import (
	"strings"
	"testing"
)

func TestAccessWords(t *testing.T) {
	for in, want := range map[string]string{
		"":                       "",
		"   ":                    "",
		"one two":                "one|two",
		" can't pay 3.14, ok? ":  "can't|pay|3.14|(,)|ok|(?)",
		"a_b _x -- end.":         "a_b|_x|(--)|end|(.)",
		"日本語 text":               "日|本|語|text",
		"día 😀👍 fin":             "día|(😀👍)|fin",
		"שלום עולם":              "שלום|עולם",
		"line\nbreak\t\u00a0tab": "line|break|tab",
	} {
		r := []rune(in)
		var out []string
		at := 0
		for _, w := range AccessWords(r) {
			if w.Start < at || w.End <= w.Start || w.End > len(r) {
				t.Fatalf("%q: [%d, %d) after %d", in, w.Start, w.End, at)
			}
			if s := strings.TrimSpace(string(r[at:w.Start])); s != "" {
				t.Errorf("%q: %q left out", in, s)
			}
			at = w.End
			s := string(r[w.Start:w.End])
			if !w.Word {
				s = "(" + s + ")"
			}
			out = append(out, s)
		}
		if got := strings.Join(out, "|"); got != want {
			t.Errorf("%q: %s, want %s", in, got, want)
		}
	}
}
