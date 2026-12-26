package i18n

import (
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/text/language"
)

// Every sample CLDR gives for a rule (@integer, @decimal, with the compact
// exponent as in "1.1c6") has that rule's category, in every locale.
func TestPluralRulesMatchCLDRSamples(t *testing.T) {
	for _, k := range []struct {
		file, typ string
		ordinal   bool
	}{
		{"plurals.json", "plurals-type-cardinal", false},
		{"ordinals.json", "plurals-type-ordinal", true},
	} {
		raw, err := os.ReadFile("internal/gen/cldr/supplemental/" + k.file)
		if err != nil {
			t.Fatal(err)
		}
		var doc struct {
			Supplemental map[string]json.RawMessage `json:"supplemental"`
		}
		var locs map[string]map[string]string
		if err := json.Unmarshal(raw, &doc); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(doc.Supplemental[k.typ], &locs); err != nil {
			t.Fatal(err)
		}
		samples, failed := 0, 0
		for loc, rules := range locs {
			tag := language.Raw.Make(loc)
			for key, rule := range rules {
				want := strings.TrimPrefix(key, "pluralRule-count-")
				for _, sample := range pluralSamples(t, rule) {
					samples++
					mant, exp, _ := strings.Cut(sample, "c")
					e, _ := strconv.Atoi(exp)
					ip, fp, _ := strings.Cut(mant, ".")
					if got := pluralCategory(tag, k.ordinal, operandsOf(ip, fp, e)); got != want {
						if failed++; failed <= 20 {
							t.Errorf("%s: %s of %s is %q, want %q", k.file, loc, sample, got, want)
						}
					}
				}
			}
		}
		if samples < 1000 || failed > 20 {
			t.Errorf("%s: %d samples, %d with another category", k.file, samples, failed)
		}
	}
}

// pluralSamples expands the samples of a rule: "@integer 0, 2~16, 1c6, …
// @decimal 0.0~1.5". A range steps by the last digit of its ends.
func pluralSamples(t *testing.T, rule string) []string {
	var out []string
	_, samples, _ := strings.Cut(rule, "@")
	for _, list := range strings.Split(samples, "@") {
		_, list, _ = strings.Cut(list, " ")
		for _, s := range strings.Split(list, ",") {
			s = strings.TrimSpace(s)
			if s == "" || s == "…" || s == "..." {
				continue
			}
			lo, hi, ranged := strings.Cut(s, "~")
			if !ranged {
				out = append(out, s)
				continue
			}
			_, frac, _ := strings.Cut(lo, ".")
			a, errA := strconv.Atoi(strings.Replace(lo, ".", "", 1))
			b, errB := strconv.Atoi(strings.Replace(hi, ".", "", 1))
			if errA != nil || errB != nil {
				t.Fatalf("sample range %q", s)
			}
			for n := a; n <= b; n++ {
				d := strconv.Itoa(n)
				if len(frac) > 0 {
					d = strings.Repeat("0", max(len(frac)+1-len(d), 0)) + d
					d = d[:len(d)-len(frac)] + "." + d[len(d)-len(frac):]
				}
				out = append(out, d)
			}
		}
	}
	return out
}

// The texts are ICU 78.3's (CLDR 48), where CLDR 32's rules picked another
// form (Icelandic's and Macedonian's decimals) or had no compact exponent.
func TestPluralFormsMatchICU(t *testing.T) {
	compact := Notation(NotationCompact)
	long := CompactDisplay(CompactLong)
	name := CurrencyDisplay(CurrencyName)
	for _, c := range []struct {
		loc  string
		v    float64
		opts []NumberOption
		want string
	}{
		{"is", 1.1e6, []NumberOption{compact, long}, "1,1 milljón"},
		{"is", 21e6, []NumberOption{compact, long}, "21 milljón"},
		{"is", 1.1e3, []NumberOption{compact, long, Currency("EUR"), name}, "1,1 þúsund evrur"},
		{"is", 1.1, []NumberOption{Currency("EUR"), name}, "1,10 evra"},
		{"mk", 2.1e6, []NumberOption{compact, long}, "2,1 милион"},
		{"mk", 1.1e6, []NumberOption{compact, long, Currency("EUR"), name}, "1,1 милион евра"},
		{"es", 1000, []NumberOption{compact, Currency("EUR"), name}, "1\u00a0mil euros"},
		{"es", 1e6, []NumberOption{compact, Currency("USD"), name}, "1\u00a0M dólares estadounidenses"},
		{"es", 1e6, []NumberOption{compact, long, Currency("EUR"), name}, "1 millón euros"},
		{"es", 1e6, []NumberOption{compact, long}, "1 millón"},
	} {
		if got := For(c.loc).Number(c.v, c.opts...); got != c.want {
			t.Errorf("For(%q).Number(%v) = %q, want ICU's %q", c.loc, c.v, got, c.want)
		}
	}
	for _, c := range []struct {
		loc  string
		v    float64
		want string
	}{
		{"es", 1e6, "many"}, {"fr", 1e6, "many"}, {"it", 2e6, "many"}, {"pt", 1e6, "many"},
		{"pt-PT", 1e6, "many"}, {"ca", 1e6, "many"}, {"es", 1.5e6, "other"}, {"es", 1, "one"},
		{"pt-PT", 0, "other"}, {"pt-BR", 0, "one"}, {"en", 1e6, "other"},
	} {
		const m = "{n, plural, one {one} many {many} other {other}}"
		if got := msg(t, c.loc, m, "n", c.v); got != c.want {
			t.Errorf("%s: plural of %v is %q, want %q", c.loc, c.v, got, c.want)
		}
	}
}
