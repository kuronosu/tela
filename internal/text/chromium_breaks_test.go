package text

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kuronosu/tela/internal/testutil/chromium"
)

// The break comparison: the soft wrap opportunities of every pair of
// printable ASCII characters and of a list of strings, here and in Chromium
// (each string in a box of width 0, where a line starts at every
// opportunity). Letter-spacing turns off the ligatures of Inter, such as the
// arrow of "->", which Tela never breaks. To regenerate testdata/chromium/breaks.{html,json}:
//
//	TELA_CHROMIUM=1 go test -run TestChromiumBreaks ./internal/text/

// breakStrings are the strings beyond ASCII pairs: URLs, a minus sign or a
// hyphen before digits, spaces next to punctuation (where Blink breaks and
// UAX #14 does not), and pairs with one character outside of ASCII, which
// follow UAX #14.
var breakStrings = []string{
	"https://example.com/a/very-long/path?query=1&b=2#c", "C:\\Users\\a", "user@example.com", "~/x",
	"and/or", "1/2", "A/B/C 1/2", "2026-12-23", "(555) 123-4567", "1,000.00", "50%-60%", "U+2010",
	"-1", "a-1", "Z-1", "1-1", "_-1", ".-1", "--1", " -1", "(-1", "é-1", "日-1", "🙂-1", "$-5", "a -5",
	"a--b", "-- a", "x->y", "foo(bar)", "a[0]", "f<T>", "{a}", "key=value",
	"a !", "a ?", "a )", "( a", "[ a ]", "a /b", "a ;b", "a :", "a %", "$ 5", "5 %", "é )", "a -b",
	"« a", "a »", "“ a", "a ”", "a ’b", "日 。", "a \u00a0b", "a — b",
	"é/é", "a/é", "é/a", "é-a", "-é", "?é", "é?", "é!a", "é)a", "é}a", "é%a", "a日b", "日/本", "日(本)", "1日", "日1",
	"a’b", "a…b", "é…b", "—a", "a—b", "a\u2010b", "a\u20101", "🙂/a", "a/🙂", "a(🙂",
}

func chromiumBreaksHTML(t *testing.T) string {
	js, err := json.Marshal(breakStrings)
	if err != nil {
		t.Fatal(err)
	}
	return `<!doctype html>
<html><head><meta charset="utf-8"><style>
` + chromiumFonts + `
.c { position: absolute; left: 0; top: 0; width: 0; letter-spacing: 1px; font: 16px/24px "` + strings.Join(allFamilies, `", "`) + `"; }
</style></head><body>
<pre id="out"></pre>
<script>
// The string with a | at every line start.
function lines(s) {
  const d = document.createElement("div");
  d.className = "c";
  d.textContent = s;
  document.body.appendChild(d);
  const t = d.firstChild, r = document.createRange();
  let out = "", last = null, off = 0;
  for (const ch of s) {
    r.setStart(t, off);
    r.setEnd(t, off += ch.length);
    if (ch != " ") {
      const top = r.getBoundingClientRect().top;
      if (last !== null && top > last + 8) out += "|";
      last = top;
    }
    out += ch;
  }
  d.remove();
  return out;
}
document.fonts.ready.then(() => Promise.all([...document.fonts].map(f => f.load()))).then(() => {
  const pairs = {};
  for (let a = 0x21; a < 0x7f; a++) {
    let after = "";
    for (let b = 0x21; b < 0x7f; b++) {
      if (lines(String.fromCharCode(a, b)).length > 2) after += String.fromCharCode(b);
    }
    pairs[String.fromCharCode(a)] = after;
  }
  document.getElementById("out").textContent = "BEGIN" + JSON.stringify({pairs, strings: ` + string(js) + `.map(lines)}) + "END";
});
</script></body></html>
`
}

func TestChromiumBreaks(t *testing.T) {
	dir := filepath.Join("testdata", "chromium")
	page := filepath.Join(dir, "breaks.html")
	var want struct {
		Pairs   map[string]string `json:"pairs"` // the characters that may start a line after the key
		Strings []string          `json:"strings"`
	}
	if os.Getenv("TELA_CHROMIUM") == "1" {
		if err := os.WriteFile(page, []byte(chromiumBreaksHTML(t)), 0o644); err != nil {
			t.Fatal(err)
		}
		abs, _ := filepath.Abs(page)
		chromium.DumpJSON(t, "file://"+abs, 800, 600, 1, &want)
		var b strings.Builder
		enc := json.NewEncoder(&b)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", " ")
		if err := enc.Encode(want); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "breaks.json"), []byte(b.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if h, err := os.ReadFile(page); err != nil || string(h) != chromiumBreaksHTML(t) {
		t.Fatalf("%s is out of date; regenerate with TELA_CHROMIUM=1", page)
	}
	js, err := os.ReadFile(filepath.Join(dir, "breaks.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(js, &want); err != nil {
		t.Fatal(err)
	}
	if len(want.Pairs) != 0x7f-0x21 || len(want.Strings) != len(breakStrings) {
		t.Fatalf("%d characters and %d strings from Chromium", len(want.Pairs), len(want.Strings))
	}
	lines := func(s string) string {
		l := NewLayout(layoutCollection(t), &Paragraph{Text: s, Default: ts(16, lh24, func(s *TextStyle) { s.LetterSpacing = 1 })})
		l.BreakLines(0)
		var b strings.Builder
		for i := range l.NumLines() {
			c := l.Cluster(l.Line(i).ClusterStart)
			if i > 0 {
				b.WriteByte('|')
			}
			end := len(s)
			if i+1 < l.NumLines() {
				end = l.Cluster(l.Line(i + 1).ClusterStart).TextStart
			}
			b.WriteString(s[c.TextStart:end])
		}
		return b.String()
	}
	for a := byte(0x21); a < 0x7f; a++ {
		var after []byte
		for b := byte(0x21); b < 0x7f; b++ {
			if len(lines(string([]byte{a, b}))) > 2 {
				after = append(after, b)
			}
		}
		if got := string(after); got != want.Pairs[string(rune(a))] {
			t.Errorf("a line can start after %c with %s, in Chromium with %s", a, got, want.Pairs[string(rune(a))])
		}
	}
	for i, s := range breakStrings {
		w := want.Strings[i]
		if got := lines(s); got != w {
			t.Errorf("lines of %q: %s, in Chromium %s", s, got, w)
		}
	}
}
