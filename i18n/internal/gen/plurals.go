package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/format"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// The plural rules (ADR-429). golang.org/x/text has CLDR 32's, without the
// compact exponent. The generator reads cldr-core's supplemental plurals.json
// (cardinal) and ordinals.json and emits plurals_gen.go: the rules of each
// locale as Go conditions, locales with the same rules sharing a case.

const (
	rawPlurals = "https://raw.githubusercontent.com/unicode-org/cldr-json/%s/cldr-json/cldr-core/supplemental/%s"
	// The files are vendored whole, under their original paths: their
	// samples are what the runtime is tested with.
	cardinalFile = "supplemental/plurals.json"
	ordinalFile  = "supplemental/ordinals.json"
)

func fetchPlurals(dir, version string) error {
	for _, file := range []string{cardinalFile, ordinalFile} {
		b, err := get(fmt.Sprintf(rawPlurals, version, filepath.Base(file)))
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, file), b, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// pluralRules reads a rules file: locale -> category -> rule, without its
// samples.
func pluralRules(dir, file, typ string) (map[string]map[string]string, error) {
	raw, err := os.ReadFile(filepath.Join(dir, file))
	if err != nil {
		return nil, err
	}
	var doc struct {
		Supplemental map[string]json.RawMessage `json:"supplemental"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("%s: %v", file, err)
	}
	var locs map[string]map[string]string
	if err := json.Unmarshal(doc.Supplemental[typ], &locs); err != nil {
		return nil, fmt.Errorf("%s: %s: %v", file, typ, err)
	}
	out := map[string]map[string]string{}
	for loc, rules := range locs {
		out[loc] = map[string]string{}
		for key, rule := range rules {
			category, ok := strings.CutPrefix(key, "pluralRule-count-")
			if !ok || !slices.Contains(pluralCategories, category) {
				return nil, fmt.Errorf("%s: %s: unknown key %q", file, loc, key)
			}
			rule, _, _ = strings.Cut(rule, "@")
			if category != "other" {
				out[loc][category] = strings.TrimSpace(rule)
			}
		}
	}
	return out, nil
}

// condition translates a rule of UTS #35 ("v = 0 and i % 10 = 2..4 and i %
// 100 != 12..14 or ...") into a Go condition on the operands p. n is the
// number itself: it equals no integer when it has a fraction (t != 0).
func condition(rule string) (string, error) {
	var ors []string
	for _, or := range strings.Split(rule, " or ") {
		rels := strings.Split(or, " and ")
		// An "n = ..." needs an integer, so the group's other relations
		// about n are about one too.
		integer := slices.ContainsFunc(rels, func(rel string) bool {
			f := strings.Fields(rel)
			return f[0] == "n" && f[len(f)-2] == "="
		})
		var ands []string
		if integer {
			ands = append(ands, "p.t == 0")
		}
		for _, rel := range rels {
			c, err := relation(rel, integer)
			if err != nil {
				return "", fmt.Errorf("rule %q: %v", rule, err)
			}
			ands = append(ands, c)
		}
		for i, c := range ands {
			if len(ands) > 1 && strings.Contains(c, " || ") && !strings.HasPrefix(c, "(") {
				ands[i] = "(" + c + ")"
			}
		}
		ors = append(ors, strings.Join(ands, " && "))
	}
	return strings.Join(ors, " || "), nil
}

// relation translates "expr = list" or "expr != list"; integer says that the
// number is already known to have no fraction.
func relation(rel string, integer bool) (string, error) {
	f := strings.Fields(rel)
	if len(f) != 3 && (len(f) != 5 || f[1] != "%") {
		return "", fmt.Errorf("relation %q", rel)
	}
	operand, op, list := f[0], f[len(f)-2], f[len(f)-1]
	if op != "=" && op != "!=" {
		return "", fmt.Errorf("relation %q: operator %q", rel, op)
	}
	var x string
	switch operand {
	case "n", "i":
		x = "p.i"
	case "v", "w", "f", "t":
		x = "p." + operand
	case "c", "e":
		x = "p.e"
	default:
		return "", fmt.Errorf("relation %q: operand %q", rel, operand)
	}
	if len(f) == 5 {
		if _, err := strconv.ParseUint(f[2], 10, 32); err != nil {
			return "", fmt.Errorf("relation %q: modulus %q", rel, f[2])
		}
		x += "%" + f[2]
	}
	var in, out []string // x is in the list; x is not
	for _, r := range strings.Split(list, ",") {
		lo, hi, isRange := strings.Cut(r, "..")
		if !isRange {
			hi = lo
		}
		a, errA := strconv.ParseUint(lo, 10, 32)
		b, errB := strconv.ParseUint(hi, 10, 32)
		if errA != nil || errB != nil || a > b {
			return "", fmt.Errorf("relation %q: value %q", rel, r)
		}
		switch {
		case a == b:
			in = append(in, fmt.Sprintf("%s == %d", x, a))
			out = append(out, fmt.Sprintf("%s != %d", x, a))
		case a == 0:
			in = append(in, fmt.Sprintf("%s <= %d", x, b))
			out = append(out, fmt.Sprintf("%s > %d", x, b))
		default:
			in = append(in, fmt.Sprintf("between(%s, %d, %d)", x, a, b))
			out = append(out, fmt.Sprintf("!between(%s, %d, %d)", x, a, b))
		}
	}
	if op == "=" {
		return strings.Join(in, " || "), nil
	}
	c := strings.Join(out, " && ")
	if operand == "n" && !integer {
		if len(out) > 1 {
			c = "(" + c + ")"
		}
		c = "(p.t != 0 || " + c + ")"
	}
	return c, nil
}

// generatePlurals returns plurals_gen.go.
func generatePlurals(dir string) ([]byte, error) {
	var b bytes.Buffer
	writeHeader(&b)
	for _, k := range []struct{ name, file, typ string }{
		{"cardinal", cardinalFile, "plurals-type-cardinal"},
		{"ordinal", ordinalFile, "plurals-type-ordinal"},
	} {
		locs, err := pluralRules(dir, k.file, k.typ)
		if err != nil {
			return nil, err
		}
		// body -> locales with it.
		bodies := map[string][]string{}
		for loc, rules := range locs {
			var body strings.Builder
			// In CLDR's order, which the rules do not depend on: they
			// exclude each other.
			for _, category := range pluralCategories {
				rule, ok := rules[category]
				if !ok {
					continue
				}
				c, err := condition(rule)
				if err != nil {
					return nil, fmt.Errorf("%s: %s: %v", k.file, loc, err)
				}
				fmt.Fprintf(&body, "case %s:\nreturn %q\n", c, category)
			}
			s := "return \"other\""
			if body.Len() > 0 {
				s = "switch {\n" + body.String() + "}\nreturn \"other\""
			}
			bodies[s] = append(bodies[s], loc)
		}
		cases := make([]string, 0, len(bodies))
		for body, list := range bodies {
			sort.Strings(list)
			cases = append(cases, body)
		}
		sort.Slice(cases, func(i, j int) bool { return bodies[cases[i]][0] < bodies[cases[j]][0] })

		fmt.Fprintf(&b, "// %sRules returns the %s plural category of the operands in a locale's\n", k.name, k.name)
		fmt.Fprintf(&b, "// rules (CLDR's %s), \"\" for a locale without rules of its own.\n", filepath.Base(k.file))
		fmt.Fprintf(&b, "func %sRules(locale string, p pluralOperands) string {\nswitch locale {\n", k.name)
		for _, body := range cases {
			quoted := make([]string, len(bodies[body]))
			for i, loc := range bodies[body] {
				quoted[i] = strconv.Quote(loc)
			}
			fmt.Fprintf(&b, "case %s:\n%s\n", strings.Join(quoted, ", "), body)
		}
		b.WriteString("}\nreturn \"\"\n}\n\n")
	}
	return format.Source(b.Bytes())
}
