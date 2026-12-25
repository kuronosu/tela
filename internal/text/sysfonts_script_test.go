package text

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/go-text/typesetting/language"
)

func runeRange(from, to rune) string {
	var b strings.Builder
	for r := from; r <= to; r++ {
		b.WriteRune(r)
	}
	return b.String()
}

// TestSystemOneFamilyPerScript is the regression test of a script drawn by
// two families in one word: a narrow font that covers a few characters of
// the script (a symbol or extras font) took the clusters it has, the real
// family of the script took the others. A script is drawn by the family
// that supports it, whatever the cluster.
func TestSystemOneFamilyPerScript(t *testing.T) {
	thai := runeRange(0x0E01, 0x0E3A) + runeRange(0x0E40, 0x0E5B)
	latin := "abcdefghijklmnopqrstuvwxyz"
	entries := []sysEntry{
		// A sans with 10 Thai characters and few characters overall: the
		// narrowest family that covers "ก".
		entry("notosansextras", StyleNormal, 400, runeRange(0x0E01, 0x0E0A)+latin[:10]),
		entry("notosansthai", StyleNormal, 400, thai+latin),
		// The looped design covers more characters: a wider family.
		entry("notosansthailooped", StyleNormal, 400, thai+latin+runeRange(0x0E81, 0x0E8A)+"0123456789ABCDEF"),
	}
	s := synthetic("", entries...)
	if got := s.scriptFamilies(language.Thai, defReq(s)); !equalStrings(got, []string{"notosansthai", "notosansthailooped"}) {
		t.Fatalf("Thai families %v, want the two that support the script, narrowest first", got)
	}
	for _, cluster := range []string{"ก", "ข", "ฯ", "กั", "๏"} {
		got := s.fallbackFamilies([]rune(cluster), language.Thai, defReq(s))
		if len(got) == 0 || got[0] != "notosansthai" {
			t.Errorf("cluster %q: %v, want notosansthai first", cluster, got)
		}
	}
	// A character only the wide family covers still gets it.
	if got := s.fallbackFamilies([]rune("ກ"), language.Thai, defReq(s)); len(got) != 1 || got[0] != "notosansthailooped" {
		t.Errorf("Lao-range character: %v", got)
	}

	// The order the clusters come in does not matter.
	order := func(clusters ...string) []string {
		s := synthetic("", entries...)
		var out []string
		for _, c := range clusters {
			out = append(out, s.fallbackFamilies([]rune(c), language.Thai, defReq(s))[0])
		}
		return out
	}
	a := order("ก", "ฯ", "ข")
	b := order("ฯ", "ข", "ก")
	want := []string{"notosansthai", "notosansthai", "notosansthai"}
	if !equalStrings(a, want) || !equalStrings(b, want) {
		t.Errorf("first family per cluster depends on the order: %v and %v, want %v", a, b, want)
	}
}

// TestSystemScriptOfRunDecidesCommon checks that a cluster with no script of
// its own (punctuation inside Thai text) follows the family of the run's
// script, as the layout passes it.
func TestSystemScriptOfRunDecidesCommon(t *testing.T) {
	thai := runeRange(0x0E01, 0x0E3A) + runeRange(0x0E40, 0x0E5B)
	s := synthetic("",
		// Both have the guillemet; the narrow one is no Thai font.
		entry("notosansquotes", StyleNormal, 400, "«»"),
		entry("notosansthai", StyleNormal, 400, thai+"«»"+runeRange('a', 'z')),
	)
	if got := s.fallbackFamilies([]rune("«"), language.Thai, defReq(s)); got[0] != "notosansthai" {
		t.Errorf("Common cluster in a Thai run: %v, want notosansthai first", got)
	}
	if got := s.fallbackFamilies([]rune("«"), language.Common, defReq(s)); got[0] != "notosansquotes" {
		t.Errorf("Common cluster in a Common run: %v, want the narrowest first", got)
	}
}

// TestSystemScriptSupport compares the families of a script, and their order,
// with those of counting a character at a time.
func TestSystemScriptSupport(t *testing.T) {
	scripts := []language.Script{language.Han, language.Hangul, language.Hiragana, language.Latin, language.Arabic, language.Thai}
	probes := map[language.Script][]rune{}
	for _, sc := range scripts {
		var all []rune
		for _, rg := range language.ScriptRanges {
			for r := rg.Start; r <= rg.End && rg.Script == sc && (sc != language.Hiragana || r <= 0xFFFF); r++ {
				all = append(all, r)
			}
		}
		for i := 0; i < len(all); i += (len(all) + maxScriptProbes - 1) / maxScriptProbes {
			probes[sc] = append(probes[sc], all[i])
		}
	}
	rnd := rand.New(rand.NewPCG(1, 2))
	for range 10 {
		var es []sysEntry
		for i := range 24 {
			e := entry(fmt.Sprintf("font%d%s", i/2, []string{"", "cjkjp", "cjksc", "cjkkr"}[i/2%4]), StyleNormal, float32(400+i%2*300), "")
			for _, sc := range scripts {
				from := rnd.IntN(len(probes[sc]))
				for _, r := range probes[sc][from:][:rnd.IntN(len(probes[sc])-from+1)] {
					for c := range rnd.Int32N(40) {
						e.runes.Add(r + c)
					}
				}
			}
			es = append(es, e)
		}
		s, slow := synthetic("", es...), synthetic("", es...)
		for _, sc := range scripts {
			score, best := map[string]int{}, 0
			for _, e := range es {
				n := 0
				for _, r := range probes[sc] {
					if e.runes.Contains(r) {
						n++
					}
				}
				score[e.family], best = max(score[e.family], n), max(best, n)
			}
			for name, n := range score {
				if n > 0 && (2*n >= best || regionSupports(regionOf(name), sc)) {
					slow.support[sc] = append(slow.support[sc], name)
				}
			}
			slices.Sort(slow.support[sc])
			if got, want := s.scriptFamilies(sc, defReq(s)), slow.scriptFamilies(sc, defReq(s)); !equalStrings(got, want) {
				t.Errorf("%v: %v, want %v", sc, got, want)
			}
		}
	}
}
