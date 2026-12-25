package svg

import (
	"slices"
	"strings"
)

// Style sheets: a minimal subset of CSS for the <style> elements of a
// document (ADR-098).
//
// Supported selectors (those of usvg's simplecss): compounds of a type
// selector or *, .class, #id, attribute selectors ([a], [a=v], [a~=v],
// [a|=v], [a^=v], [a$=v], [a*=v]) and :first-child, joined by the
// descendant, child (>), next-sibling (+) and subsequent-sibling (~)
// combinators, in selector lists separated by commas. Selectors with
// other pseudo-classes or pseudo-elements are skipped (they match nothing
// here, while a browser would match some elements); a rule whose
// selector list has no supported selector is dropped, and so is one with
// a syntax error. At rules (@media, @import, @font-face...) are skipped
// with their blocks. Declarations are limited to the properties of
// props.go.
//
// The cascade of one element: its presentation attributes, then the
// declarations of the rules that match it by specificity (ids, classes,
// types) and source order, then its style attribute; important
// declarations of the rules, then of the style attribute, come last
// (CSS Cascade 4 for author origins; presentation attributes count as
// author rules of specificity 0 before every sheet).

// maxRules bounds the rules of a document's style sheets; the rest are
// ignored.
const maxRules = 4096

// cssRule is one rule of a style sheet, for one selector of its list.
type cssRule struct {
	sel   selector
	order int // source order of the rule
	decls []cssDecl
}

type cssDecl struct {
	name, value string
	important   bool
}

// selector is a complex selector: compounds joined by combinators.
type selector struct {
	parts []compound // left to right
	combs []byte     // combs[i] joins parts[i] and parts[i+1]: ' ', '>', '+' or '~'
}

// compound is a compound selector: an optional type (or *), classes, ids,
// attribute selectors and :first-child.
type compound struct {
	tag        string // "" for * or no type selector
	classes    []string
	ids        []string
	attrs      []attrSel
	firstChild bool
}

// attrSel is an attribute selector: [name], or [name op value].
type attrSel struct {
	name, value string
	op          byte // 0 (exists), '=', '~', '|', '^', '$' or '*'
}

// specificity returns the selector's specificity as one comparable
// number (ids, then classes, attributes and pseudo-classes, then types;
// each count is small).
func (s *selector) specificity() int {
	var ids, cls, types int
	for _, p := range s.parts {
		ids += len(p.ids)
		cls += len(p.classes) + len(p.attrs)
		if p.firstChild {
			cls++
		}
		if p.tag != "" {
			types++
		}
	}
	return ids<<20 | cls<<10 | types
}

// last is the rightmost compound, the one that matches the element.
func (s *selector) last() *compound { return &s.parts[len(s.parts)-1] }

// matches reports whether the selector matches e. Each element visited
// costs one of the index's tests.
func (s *selector) matches(e *element, ix *sheetIndex) bool {
	return s.matchFrom(len(s.parts)-1, e, ix)
}

// matchFrom reports whether parts[:i+1] match with parts[i] at e.
func (s *selector) matchFrom(i int, e *element, ix *sheetIndex) bool {
	if ix.tests--; ix.tests < 0 || !s.parts[i].matches(e) {
		return false
	}
	if i == 0 {
		return true
	}
	switch s.combs[i-1] {
	case '>':
		return e.parent != nil && s.matchFrom(i-1, e.parent, ix)
	case ' ':
		for a := e.parent; a != nil; a = a.parent {
			if s.matchFrom(i-1, a, ix) {
				return true
			}
			if ix.tests < 0 {
				return false
			}
		}
		return false
	case '+':
		return e.index > 0 && s.matchFrom(i-1, e.parent.children[e.index-1], ix)
	case '~':
		return e.index > 0 && s.firstMatch(i-1, e.parent, e.index, ix) < e.index
	}
	return false
}

// siblingKey is a selector up to one of its compounds, and the parent of
// the elements it is tested on.
type siblingKey struct {
	sel    *selector
	i      int
	parent *element
}

// siblingScan is how far the children of a parent were tested, and the
// first that matches (the number tested when none does yet).
type siblingScan struct{ tested, first int }

// firstMatch returns the index of the first of parent's children before end
// that parts[:i+1] match, or end. What matches an element does not depend on
// the ones after it, so each child is tested once: a document may have
// thousands of siblings and as many tests of the ones before.
func (s *selector) firstMatch(i int, parent *element, end int, ix *sheetIndex) int {
	k := siblingKey{s, i, parent}
	st := ix.siblings[k]
	for st.first == st.tested && st.tested < end && ix.tests >= 0 {
		if !s.matchFrom(i, parent.children[st.tested], ix) {
			st.first++
		}
		st.tested++
	}
	if ix.siblings == nil {
		ix.siblings = map[siblingKey]siblingScan{}
	}
	ix.siblings[k] = st
	return min(st.first, end)
}

// matches reports whether the compound matches e.
func (s *compound) matches(e *element) bool {
	if s.tag != "" && s.tag != e.tag {
		return false
	}
	if len(s.ids) > 0 {
		id, ok := e.attr("id")
		if !ok {
			return false
		}
		for _, x := range s.ids {
			if x != id {
				return false
			}
		}
	}
	if len(s.classes) > 0 {
		cls, ok := e.attr("class")
		if !ok {
			return false
		}
		have := strings.Fields(cls)
		for _, c := range s.classes {
			if !slices.Contains(have, c) {
				return false
			}
		}
	}
	for _, a := range s.attrs {
		if !a.matches(e) {
			return false
		}
	}
	if s.firstChild && e.parent != nil && e.parent.children[0] != e {
		return false
	}
	return true
}

// matches reports whether the attribute selector matches e.
func (a *attrSel) matches(e *element) bool {
	v, ok := e.attr(a.name)
	if !ok {
		return false
	}
	switch a.op {
	case 0:
		return true
	case '=':
		return v == a.value
	case '~':
		return slices.Contains(strings.Fields(v), a.value)
	case '|':
		return v == a.value || strings.HasPrefix(v, a.value+"-")
	case '^':
		return a.value != "" && strings.HasPrefix(v, a.value)
	case '$':
		return a.value != "" && strings.HasSuffix(v, a.value)
	case '*':
		return a.value != "" && strings.Contains(v, a.value)
	}
	return false
}

// parseSheet appends the rules of the CSS text s to rules.
func parseSheet(s string, rules []cssRule) []cssRule {
	s = stripComments(s)
	order := len(rules)
	for len(s) > 0 && len(rules) < maxRules {
		s = strings.TrimLeft(s, " \t\r\n\f")
		if s == "" {
			break
		}
		if s[0] == '@' {
			s = skipAtRule(s)
			continue
		}
		open := strings.IndexByte(s, '{')
		if open < 0 {
			break
		}
		end := blockEnd(s, open)
		prelude, body := s[:open], s[open+1:end]
		if end < len(s) {
			s = s[end+1:]
		} else {
			s = ""
		}
		sels, ok := parseSelectorList(prelude)
		if !ok || len(sels) == 0 {
			continue
		}
		var decls []cssDecl
		forEachDeclaration(body, func(name, value string, important bool) {
			if isProp(strings.ToLower(name)) {
				decls = append(decls, cssDecl{strings.ToLower(name), value, important})
			}
		})
		if len(decls) == 0 {
			continue
		}
		for _, sel := range sels {
			rules = append(rules, cssRule{sel: sel, order: order, decls: decls})
		}
		order++
	}
	return rules
}

// stripComments removes /* */ comments; an unclosed one runs to the end.
func stripComments(s string) string {
	i := strings.Index(s, "/*")
	if i < 0 {
		return s
	}
	var b strings.Builder
	for ; i >= 0; i = strings.Index(s, "/*") {
		b.WriteString(s[:i])
		j := strings.Index(s[i+2:], "*/")
		if j < 0 {
			return b.String()
		}
		b.WriteByte(' ')
		s = s[i+2+j+2:]
	}
	b.WriteString(s)
	return b.String()
}

// blockEnd returns the index of the brace that closes the block opened at
// s[open], or len(s) when it is not closed (CSS closes it at the end).
func blockEnd(s string, open int) int {
	depth := 0
	var quote byte
	for i := open; i < len(s); i++ {
		c := s[i]
		switch {
		case quote != 0:
			if c == '\\' {
				i++
			} else if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '{':
			depth++
		case c == '}':
			if depth--; depth == 0 {
				return i
			}
		}
	}
	return len(s)
}

// skipAtRule skips an at-rule: up to its semicolon, or its block.
func skipAtRule(s string) string {
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case ';':
			return s[i+1:]
		case '{':
			end := blockEnd(s, i)
			if end < len(s) {
				return s[end+1:]
			}
			return ""
		}
	}
	return ""
}

// parseSelectorList parses a selector list. ok is false for a syntax
// error, which drops the rule; supported selectors are returned, the
// others skipped.
func parseSelectorList(s string) ([]selector, bool) {
	var out []selector
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			return nil, false
		}
		sel, supported, ok := parseSelector(part)
		if !ok {
			return nil, false
		}
		if supported {
			out = append(out, sel)
		}
	}
	return out, true
}

// maxCompounds bounds the compounds of one selector.
const maxCompounds = 32

// parseSelector parses a complex selector. supported is false for valid
// selectors outside the subset (other pseudo-classes, pseudo-elements).
func parseSelector(s string) (sel selector, supported, ok bool) {
	i := 0
	for {
		var c compound
		var sup bool
		c, i, sup, ok = parseCompound(s, i)
		if !ok {
			return selector{}, false, false
		}
		if !sup {
			return selector{}, false, true
		}
		sel.parts = append(sel.parts, c)
		if len(sel.parts) > maxCompounds {
			return selector{}, false, true
		}
		// A combinator: white space, or >, + or ~ with optional white
		// space around it.
		j := skipSpace(s, i)
		if j == len(s) {
			return sel, true, true
		}
		comb := byte(' ')
		if s[j] == '>' || s[j] == '+' || s[j] == '~' {
			comb = s[j]
			j = skipSpace(s, j+1)
		} else if j == i {
			return selector{}, false, false
		}
		if j == len(s) {
			return selector{}, false, false
		}
		sel.combs = append(sel.combs, comb)
		i = j
	}
}

// parseCompound parses the compound selector at s[i:]. supported is false
// for valid selectors outside the subset.
func parseCompound(s string, i int) (sel compound, end int, supported, ok bool) {
	start := i
	if i < len(s) && s[i] == '*' {
		i++
	} else if i < len(s) && isIdentStart(s[i]) {
		j := identEnd(s, i)
		sel.tag, i = s[i:j], j
	}
	for i < len(s) {
		c := s[i]
		switch c {
		case '.', '#':
			j := identEnd(s, i+1)
			if j == i+1 {
				return compound{}, i, false, false
			}
			if c == '.' {
				sel.classes = append(sel.classes, s[i+1:j])
			} else {
				sel.ids = append(sel.ids, s[i+1:j])
			}
			i = j
		case '[':
			a, j, ok := parseAttrSel(s, i+1)
			if !ok {
				return compound{}, i, false, false
			}
			sel.attrs = append(sel.attrs, a)
			i = j
		case ':':
			if strings.HasPrefix(s[i:], "::") {
				return compound{}, i, false, true
			}
			j := identEnd(s, i+1)
			if j == i+1 {
				return compound{}, i, false, false
			}
			if !strings.EqualFold(s[i+1:j], "first-child") {
				// Other pseudo-classes match nothing here.
				return compound{}, i, false, true
			}
			sel.firstChild = true
			i = j
		case ' ', '\t', '\n', '\r', '\f', '>', '+', '~':
			if i == start {
				return compound{}, i, false, false
			}
			return sel, i, true, true
		default:
			return compound{}, i, false, false
		}
	}
	if i == start {
		return compound{}, i, false, false
	}
	return sel, i, true, true
}

// parseAttrSel parses an attribute selector after its '[' at s[i:]; end
// is after its ']'.
func parseAttrSel(s string, i int) (a attrSel, end int, ok bool) {
	i = skipSpace(s, i)
	j := identEnd(s, i)
	if j == i {
		return attrSel{}, i, false
	}
	a.name = s[i:j]
	i = skipSpace(s, j)
	if i < len(s) && s[i] == ']' {
		return a, i + 1, true
	}
	if i < len(s) && s[i] == '=' {
		a.op, i = '=', i+1
	} else if i+1 < len(s) && s[i+1] == '=' && strings.IndexByte("~|^$*", s[i]) >= 0 {
		a.op, i = s[i], i+2
	} else {
		return attrSel{}, i, false
	}
	i = skipSpace(s, i)
	if i < len(s) && (s[i] == '"' || s[i] == '\'') {
		k := strings.IndexByte(s[i+1:], s[i])
		if k < 0 {
			return attrSel{}, i, false
		}
		a.value, i = s[i+1:i+1+k], i+2+k
	} else {
		k := identEnd(s, i)
		if k == i {
			return attrSel{}, i, false
		}
		a.value, i = s[i:k], k
	}
	i = skipSpace(s, i)
	if i >= len(s) || s[i] != ']' {
		return attrSel{}, i, false
	}
	return a, i + 1, true
}

func isIdentStart(c byte) bool {
	return c == '_' || c == '-' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}

// identEnd returns the end of the identifier starting at s[i].
func identEnd(s string, i int) int {
	for i < len(s) {
		c := s[i]
		if isIdentStart(c) || c >= '0' && c <= '9' {
			i++
			continue
		}
		if c == '\\' && i+1 < len(s) {
			i += 2
			continue
		}
		break
	}
	return i
}

// sheetIndex buckets rules by the most selective part of their selector,
// so that matching an element only tests the rules that can match it.
type sheetIndex struct {
	byID, byClass, byTag map[string][]*cssRule
	universal            []*cssRule
	tests                int // selector tests left (maxSelectorTests)
	siblings             map[siblingKey]siblingScan
}

// maxSelectorTests bounds the selector tests of one document (elements ×
// candidate rules); beyond it Parse returns ErrTooComplex.
const maxSelectorTests = 4 << 20

func indexRules(rules []cssRule) *sheetIndex {
	ix := &sheetIndex{byID: map[string][]*cssRule{}, byClass: map[string][]*cssRule{}, byTag: map[string][]*cssRule{},
		tests: maxSelectorTests}
	for i := range rules {
		r := &rules[i]
		k := r.sel.last()
		switch {
		case len(k.ids) > 0:
			ix.byID[k.ids[0]] = append(ix.byID[k.ids[0]], r)
		case len(k.classes) > 0:
			ix.byClass[k.classes[0]] = append(ix.byClass[k.classes[0]], r)
		case k.tag != "":
			ix.byTag[k.tag] = append(ix.byTag[k.tag], r)
		default:
			ix.universal = append(ix.universal, r)
		}
	}
	return ix
}

// match returns the declarations of the rules matching e, in cascade
// order: by specificity, then source order.
func (ix *sheetIndex) match(e *element) []cssDecl {
	var hits []*cssRule
	try := func(rs []*cssRule) {
		ix.tests -= len(rs)
		if ix.tests < 0 {
			return
		}
		for _, r := range rs {
			if r.sel.matches(e, ix) && !slices.Contains(hits, r) {
				hits = append(hits, r)
			}
		}
	}
	try(ix.universal)
	try(ix.byTag[e.tag])
	if id, ok := e.attr("id"); ok {
		try(ix.byID[id])
	}
	if cls, ok := e.attr("class"); ok {
		for _, c := range strings.Fields(cls) {
			try(ix.byClass[c])
		}
	}
	if len(hits) == 0 {
		return nil
	}
	slices.SortStableFunc(hits, func(a, b *cssRule) int {
		if sa, sb := a.sel.specificity(), b.sel.specificity(); sa != sb {
			return sa - sb
		}
		return a.order - b.order
	})
	var out []cssDecl
	for _, h := range hits {
		// Each element parses the values of its rules again.
		ix.tests -= len(h.decls)
		for _, d := range h.decls {
			ix.tests -= len(d.value) / 64
		}
		if ix.tests < 0 {
			return nil
		}
		out = append(out, h.decls...)
	}
	return out
}

// applySheet stores in every element of the tree rooted at e the
// declarations of the rules that match it. It returns ErrTooComplex when
// the document needs more than maxSelectorTests tests.
func applySheet(ix *sheetIndex, e *element) error {
	e.sheet = ix.match(e)
	if ix.tests < 0 {
		return ErrTooComplex
	}
	for _, ch := range e.children {
		if err := applySheet(ix, ch); err != nil {
			return err
		}
	}
	return nil
}
