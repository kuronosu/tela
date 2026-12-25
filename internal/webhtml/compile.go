package webhtml

import (
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/style"
)

// The classes of an element as one CSS rule.
//
// Tela applies the classes of an element in the order they are written, the
// last one wins, whatever its variant; CSS has the order of the stylesheet.
// So a class string is not translated class by class. Its style is computed
// as Tela computes it, without variants and under every combination of the
// conditions that its variants name, and the rule says what changes:
//
//	.t3 {
//	  background-color: var(--primary);
//	  @media (width >= 48rem) { padding-inline: 1.5rem }
//	  @media (hover: hover) { &:where(:hover) { ... } }
//	}
//
// Every selector has the weight of one class, so the blocks apply in their
// order. A block for two conditions at once is written only where the ones
// of each do not add up to what Tela shows.
//
// What cannot change in a page without a program is decided here and leaves
// no rule: first: and odd:, disabled:, aria-*:, rtl:, and dark: inside an
// element with a color scheme of its own.

// dynamicStates are the states that the browser keeps.
const dynamicStates = style.StateHover | style.StateActive | style.StateFocus | style.StateFocusVisible |
	style.StateFocusWithin | style.StatePlaceholderShown | style.StateInvalid

// checkedStates are those that the browser keeps too of a field in the place of a
// choice (choice.go), and pickStates all that such a field has for its element.
const (
	checkedStates = style.StateChecked | style.StateAriaChecked
	pickStates    = checkedStates | style.StateFocus | style.StateFocusVisible | style.StatePlaceholderShown
)

// picks says which of an element, its groups and its peers have such a field.
type picks struct{ own, group, peer bool }

// kept returns the states that the browser keeps of an element.
func kept(pick bool) style.StateFlags {
	if pick {
		return dynamicStates | checkedStates
	}
	return dynamicStates
}

// kept returns those of the element of k: no button shows a placeholder.
func (k *ruleKey) kept() style.StateFlags {
	if !k.picks.own && !k.kind.IsTextField() {
		return dynamicStates &^ style.StatePlaceholderShown
	}
	return kept(k.picks.own)
}

// The parts of a rule: the element, what it sets on its children
// (space-y-4, divide-y), its placeholder and its selected text.
const (
	partSelf = iota
	partKids
	partPlaceholder
	partSelection
)

// value is a declaration of a part.
type value struct {
	decl
	part uint8
}

// ruleKey is what the rule of an element depends on.
type ruleKey struct {
	kind    style.Kind
	link    bool
	rtl     bool
	divided bool // a child of an element with divide-*
	scheme  style.Scheme
	// The static states that the classes ask about.
	own, group, peer style.StateFlags
	picks            picks
	classes          string // the sources, joined
}

// rule is a compiled ruleKey.
type rule struct {
	body string // what goes between the braces, "" for none
	// anims are the names of the @keyframes it uses.
	anims []string
	// display is the display without conditions, and the others say what
	// it may have under any.
	display                 string
	marginTop, marginBottom bool // a vertical margin that is not zero
	outOfFlow               bool // absolute or fixed, always
	kidsSpace               bool // space-y-*
	divides                 bool
	background              bool // it always has a background
	fixedHeight             bool // a height, minimum or maximum in %, or it grows
	scrolls                 bool
	group, peer             bool
	errs                    []error
	// plain is the style of the rule without conditions in each color scheme,
	// for the elements with typed props (inline), computed when one has them.
	plain [4]atomic.Pointer[plainStyle]
}

type plainStyle struct {
	rules  []style.Rule
	values []value
}

// usage is what a class string asks about, once per string.
type usage struct {
	own, group, peer style.StateFlags
	dark             bool
}

// compiler compiles the rules of a theme. It is safe for concurrent use and
// keeps what it compiled: a server compiles a class string once.
type compiler struct {
	parser *style.Parser
	theme  *style.Theme // with symbolic tokens
	tokens []string
	sym    style.Symbols
	image  func(*style.BackgroundLayer) string
	fonts  *fontSet
	still  bool // no entry animations (Options.Still)
	held   *atomic.Int64

	mu    sync.RWMutex
	rules map[ruleKey]*rule
	uses  map[*style.Classes]usage

	defaults sync.Map // defaultKey: []value
}

type defaultKey struct {
	kind          style.Kind
	link, rtl, dv bool
}

func newCompiler(p *style.Parser, fonts *fontSet, still bool, image func(*style.BackgroundLayer) string) *compiler {
	c := &compiler{parser: p, fonts: fonts, still: still, image: image,
		rules: map[ruleKey]*rule{}, uses: map[*style.Classes]usage{}}
	c.theme = style.SymbolicTheme(p.Theme(), func(token string) gfx.Color {
		c.tokens = append(c.tokens, token)
		return symbolColor(len(c.tokens))
	})
	return c
}

func (c *compiler) usage(cl *style.Classes) usage {
	c.mu.RLock()
	u, ok := c.uses[cl]
	c.mu.RUnlock()
	if ok {
		return u
	}
	for i := range cl.Rules {
		cond := &cl.Rules[i].Cond
		u.own |= cond.State
		u.group |= cond.Group
		u.peer |= cond.Peer
		if cond.Enabled {
			u.own |= style.StateDisabled
		}
		u.dark = u.dark || cond.Dark
	}
	c.mu.Lock()
	c.uses[cl] = u
	c.mu.Unlock()
	return u
}

// context is what the rule of an element takes from the elements around it.
type context struct {
	rtl         bool
	divided     bool
	scheme      style.Scheme
	group, peer style.StateFlags // the static states of its groups and peers
	picks       picks
}

// rule returns the rule of an element.
func (c *compiler) rule(kind style.Kind, link bool, classes []*style.Classes, states style.StateFlags, cx context) *rule {
	k := ruleKey{kind: kind, link: link, rtl: cx.rtl, divided: cx.divided}
	dark := false
	src := make([]string, len(classes))
	for i, cl := range classes {
		u := c.usage(cl)
		k.own |= u.own
		k.group |= u.group
		k.peer |= u.peer
		dark = dark || u.dark || strings.Contains(cl.Source, "var(")
		src[i] = cl.Source
	}
	k.picks.own = cx.picks.own && k.own&pickStates != 0
	k.picks.group = cx.picks.group && k.group&pickStates != 0
	k.picks.peer = cx.picks.peer && k.peer&pickStates != 0
	k.own &= states &^ k.kept()
	k.group &= cx.group &^ kept(k.picks.group)
	k.peer &= cx.peer &^ kept(k.picks.peer)
	if dark {
		k.scheme = cx.scheme
	}
	k.classes = strings.Join(src, "\x00")
	c.mu.RLock()
	r := c.rules[k]
	c.mu.RUnlock()
	if r != nil {
		return r
	}
	r = c.compile(k, classes)
	c.mu.Lock()
	defer c.mu.Unlock()
	if old := c.rules[k]; old != nil {
		return old
	}
	c.rules[k] = r
	c.held.Add(1)
	return r
}

// inline returns the declarations of a style attribute: what the typed
// props of an element change of the style of its classes.
func (c *compiler) inline(r *rule, kind style.Kind, link bool, classes []*style.Classes, states style.StateFlags, cx context, props []style.Op) string {
	k := ruleKey{kind: kind, link: link, rtl: cx.rtl, divided: cx.divided, scheme: cx.scheme, picks: cx.picks}
	k.own, k.group, k.peer = states&^k.kept(), cx.group&^kept(cx.picks.group), cx.peer&^kept(cx.picks.peer)
	at := &r.plain[int(cx.scheme)&3]
	p := at.Load()
	if p == nil {
		p = &plainStyle{rules: live(k, classes)}
		p.values = c.style(k, p.rules, style.Condition{}, nil)
		at.Store(p)
	}
	var set []value
	for i, v := range c.style(k, p.rules, style.Condition{}, props) {
		if v.value != p.values[i].value {
			set = append(set, v)
		}
	}
	return declarations(set, partSelf)
}

// live returns the rules of classes that may apply, without what is decided
// already in their conditions.
func live(k ruleKey, classes []*style.Classes) []style.Rule {
	static := func(want, have, kept style.StateFlags) (left style.StateFlags, ok bool) {
		return want & kept, want&^kept&^have == 0
	}
	var out []style.Rule
	for _, cl := range classes {
		for _, r := range cl.Rules {
			cd := &r.Cond
			var ok [3]bool
			cd.State, ok[0] = static(cd.State, k.own, k.kept())
			cd.Group, ok[1] = static(cd.Group, k.group, kept(k.picks.group))
			cd.Peer, ok[2] = static(cd.Peer, k.peer, kept(k.picks.peer))
			switch {
			case !ok[0] || !ok[1] || !ok[2], cd.Enabled && k.own&style.StateDisabled != 0,
				cd.RTL && !k.rtl, cd.LTR && k.rtl, cd.Dark && k.scheme == style.SchemeLight:
				continue
			}
			cd.Enabled, cd.RTL, cd.LTR = false, false, false
			if k.scheme == style.SchemeDark {
				cd.Dark = false
			}
			out = append(out, r)
		}
	}
	return out
}

// holds reports whether the condition r holds in the environment that the
// condition env describes, and in no larger one.
func holds(r, env style.Condition) bool {
	return r.State&^env.State == 0 && r.Group&^env.Group == 0 && r.Peer&^env.Peer == 0 &&
		(!r.Dark || env.Dark) && (!r.MotionReduce || env.MotionReduce) && (!r.MotionSafe || env.MotionSafe) &&
		(!r.ContrastMore || env.ContrastMore) &&
		(!r.PointerCoarse || env.PointerCoarse) && (!r.PointerFine || env.PointerFine) &&
		(!r.AnyPointerCoarse || env.AnyPointerCoarse) && (!r.AnyPointerFine || env.AnyPointerFine) &&
		(!r.Print || env.Print) && (!r.Starting || env.Starting) &&
		r.MinWidth <= env.MinWidth && (!r.HasMaxWidth || env.HasMaxWidth && env.MaxWidth <= r.MaxWidth)
}

// both returns the environment of a and b together, and whether there is
// one.
func both(a, b style.Condition) (style.Condition, bool) {
	a.State |= b.State
	a.Group |= b.Group
	a.Peer |= b.Peer
	a.Dark = a.Dark || b.Dark
	a.MotionReduce = a.MotionReduce || b.MotionReduce
	a.MotionSafe = a.MotionSafe || b.MotionSafe
	a.ContrastMore = a.ContrastMore || b.ContrastMore
	a.PointerCoarse = a.PointerCoarse || b.PointerCoarse
	a.PointerFine = a.PointerFine || b.PointerFine
	a.AnyPointerCoarse = a.AnyPointerCoarse || b.AnyPointerCoarse
	a.AnyPointerFine = a.AnyPointerFine || b.AnyPointerFine
	a.Print = a.Print || b.Print
	a.Starting = a.Starting || b.Starting
	a.MinWidth = max(a.MinWidth, b.MinWidth)
	if b.HasMaxWidth && (!a.HasMaxWidth || b.MaxWidth < a.MaxWidth) {
		a.HasMaxWidth, a.MaxWidth = true, b.MaxWidth
	}
	return a, !(a.MotionReduce && a.MotionSafe) && !(a.PointerCoarse && a.PointerFine) && !(a.HasMaxWidth && a.MinWidth >= a.MaxWidth)
}

// block is what a condition changes.
type block struct {
	cond style.Condition
	set  []value // aligned with the style; prop "" is unchanged
}

// maxConditions is how many conditions of a class string are combined three
// by three; more are two by two.
const maxConditions = 10

func (c *compiler) compile(k ruleKey, classes []*style.Classes) *rule {
	rules := live(k, classes)
	if c.still {
		rules = slices.DeleteFunc(rules, func(r style.Rule) bool { return r.Cond.Starting })
	}
	var conds []style.Condition
	add := func(cd style.Condition) {
		cd.Pseudo = 0
		if !cd.IsZero() && !slices.Contains(conds, cd) {
			conds = append(conds, cd)
		}
	}
	for _, r := range rules {
		if style.UsesViewport(r.Class) {
			for _, bp := range c.theme.Breakpoints {
				add(style.Condition{MinWidth: bp.Resolve(c.theme.RootFontSize, c.theme.RootFontSize)})
			}
			slices.SortFunc(conds, func(a, b style.Condition) int { return int(a.MinWidth - b.MinWidth) })
		}
	}
	if k.scheme == style.SchemeInherit && strings.Contains(k.classes, "var(") {
		add(style.Condition{Dark: true}) // an arbitrary value with a token in it
	}
	for _, r := range rules {
		add(r.Cond)
	}

	out := &rule{}
	for _, cl := range classes {
		out.group = out.group || cl.Group
		out.peer = out.peer || cl.Peer
		if cl.Err != nil {
			out.errs = append(out.errs, cl.Err)
		}
	}
	zero := c.zero(k)
	base := c.style(k, rules, style.Condition{}, nil)
	first := block{set: diff(zero, base)}
	for _, cl := range classes {
		if cl.Styles("outline") {
			// The page keeps the browser's focus ring on what says
			// nothing about outlines.
			if first.set == nil {
				first.set = make([]value, len(base))
			}
			for i := range base {
				if base[i].prop == "outline-style" && base[i].part == partSelf {
					first.set[i] = base[i]
				}
			}
			break
		}
	}
	blocks := []block{first}
	seen := []style.Condition{{}}
	try := func(env style.Condition) {
		if slices.Contains(seen, env) {
			return
		}
		seen = append(seen, env)
		want := c.style(k, rules, env, nil)
		have := slices.Clone(zero)
		for _, b := range blocks {
			if !holds(b.cond, env) {
				continue
			}
			for i, v := range b.set {
				if v.prop != "" {
					have[i] = v
				}
			}
		}
		if d := diff(have, want); d != nil {
			blocks = append(blocks, block{env, d})
		}
	}
	for _, a := range conds {
		try(a)
	}
	var pairs []style.Condition
	for i, a := range conds {
		for _, b := range conds[i+1:] {
			if e, ok := both(a, b); ok {
				try(e)
				if len(conds) <= maxConditions {
					pairs = append(pairs, e)
				}
			}
		}
	}
	for _, p := range pairs {
		for _, a := range conds {
			if e, ok := both(p, a); ok {
				try(e)
			}
		}
	}
	c.describe(out, base, blocks)
	out.body = c.write(blocks, k)
	return out
}

// diff returns the values of b that a has otherwise, aligned with them, nil
// for none.
func diff(a, b []value) []value {
	var out []value
	for i := range b {
		if a[i].value != b[i].value {
			if out == nil {
				out = make([]value, len(b))
			}
			out[i] = b[i]
		}
	}
	return out
}

// zero returns the style without classes: what the base stylesheet gives.
func (c *compiler) zero(k ruleKey) []value {
	dk := defaultKey{k.kind, k.link, k.rtl, k.divided}
	if v, ok := c.defaults.Load(dk); ok {
		return v.([]value)
	}
	v := c.style(ruleKey{kind: k.kind, link: k.link, rtl: k.rtl, divided: k.divided}, nil, style.Condition{}, nil)
	c.defaults.Store(dk, v)
	return v
}

// style computes the style of the rules that hold in env, and of props.
func (c *compiler) style(k ruleKey, rules []style.Rule, env style.Condition, props []style.Op) []value {
	match := &style.Classes{}
	wrap := ""
	for _, r := range rules {
		cd := r.Cond
		cd.Pseudo = 0
		if !holds(cd, env) {
			continue
		}
		match.Rules = append(match.Rules, style.Rule{Class: r.Class, Cond: style.Condition{Pseudo: r.Cond.Pseudo}, Op: r.Op})
		if name := r.Class[strings.LastIndexByte(r.Class, ':')+1:]; r.Cond.Pseudo == 0 {
			switch name {
			case "text-wrap", "text-nowrap", "text-balance", "text-pretty":
				wrap = name
			}
		}
	}
	w := &writer{sym: &c.sym, tokens: c.tokens, fonts: c.fonts, still: c.still, image: c.image}
	w.parent = w.unsetParent(k.rtl)
	if k.divided {
		w.parent.Divide = style.UnsetDivide()
	}
	dir := style.DirLTR
	if k.rtl {
		dir = style.DirRTL
	}
	cx := &style.Context{Theme: c.theme, Viewport: gfx.Size{W: env.MinWidth, H: 800},
		Dark: env.Dark || k.scheme == style.SchemeDark}
	s := c.sym.Compute(cx, style.Input{Kind: k.kind, Link: k.link, Parent: w.parent, Dir: dir, Classes: []*style.Classes{match}, Props: props})
	s = s.Resolved(style.PhaseLayout).Resolved(style.PhasePaint)
	self := w.declare(s, wrap)
	out := make([]value, 0, len(self)+20)
	for _, d := range self {
		out = append(out, value{d, partSelf})
	}
	kid := func(prop, v string) { out = append(out, value{decl{prop, v}, partKids}) }
	gap := func(v style.LP) string {
		if v == (style.LP{}) {
			return ""
		}
		return w.lp(v)
	}
	kid("margin-block-end", gap(s.SpaceY))
	kid("margin-inline-end", gap(s.SpaceX))
	var lines, none *style.ComputedStyle
	if s.Divide != nil {
		lines, none = s.Divide.Lines(cx, dir), (&style.Divide{}).Lines(cx, dir)
	}
	line := func(side string, get func(*style.ComputedStyle) *style.Border) {
		width, st, color := "", "", ""
		if lines != nil {
			b, z := get(lines), get(none)
			if b.Width != z.Width {
				width = w.px(b.Width)
			}
			if b.Style != z.Style {
				st = pick(borderStyles[:], int(b.Style))
			}
			if b.Color != z.Color {
				color = w.color(b.Color)
			}
		}
		kid("border-"+side+"-width", width)
		kid("border-"+side+"-style", st)
		kid("border-"+side+"-color", color)
	}
	line("top", func(s *style.ComputedStyle) *style.Border { return &s.Border.Top })
	line("right", func(s *style.ComputedStyle) *style.Border { return &s.Border.Right })
	line("bottom", func(s *style.ComputedStyle) *style.Border { return &s.Border.Bottom })
	line("left", func(s *style.ComputedStyle) *style.Border { return &s.Border.Left })

	var ph, own []decl
	ph = make([]decl, 0, 24)
	w.text(orText(s.Placeholder, &s.Text), "", func(p, v string) { ph = append(ph, decl{p, v}) })
	w.text(&s.Text, "", func(p, v string) { own = append(own, decl{p, v}) })
	for i, d := range ph {
		if s.Placeholder == nil || d.value == own[i].value {
			d.value = ""
		}
		out = append(out, value{d, partPlaceholder})
	}
	bg, fg := "", ""
	if sel := s.Selection; sel != nil {
		if sel.HasBackground {
			bg = w.color(sel.Background)
		}
		if sel.HasColor {
			fg = w.color(sel.Color)
		}
	}
	out = append(out, value{decl{"background-color", bg}, partSelection}, value{decl{"color", fg}, partSelection})
	return out
}

func orText(a, b *style.TextProps) *style.TextProps {
	if a != nil {
		return a
	}
	return b
}

// describe sets what the elements around need to know of the rule.
func (c *compiler) describe(r *rule, base []value, blocks []block) {
	any := func(part uint8, prop string, f func(v string) bool) bool {
		for i := range base {
			if base[i].prop != prop || base[i].part != part {
				continue
			}
			if f(base[i].value) {
				return true
			}
			for _, b := range blocks {
				if b.set != nil && b.set[i].prop != "" && f(b.set[i].value) {
					return true
				}
			}
			return false
		}
		return false
	}
	set := func(v string) bool { return v != "0" && v != "" }
	pct := func(v string) bool { return strings.Contains(v, "%") }
	r.display = base[0].value
	r.marginTop, r.marginBottom = any(partSelf, "margin-top", set), any(partSelf, "margin-bottom", set)
	in := func(v string) bool { return v != "absolute" && v != "fixed" }
	r.outOfFlow = !any(partSelf, "position", in)
	r.kidsSpace = any(partKids, "margin-block-end", set)
	for _, side := range []string{"top", "right", "bottom", "left"} {
		for _, p := range []string{"width", "style", "color"} {
			r.divides = r.divides || any(partKids, "border-"+side+"-"+p, func(v string) bool { return v != "" })
		}
	}
	r.fixedHeight = any(partSelf, "height", pct) || any(partSelf, "min-height", pct) || any(partSelf, "max-height", pct) ||
		any(partSelf, "flex-grow", set)
	r.background = !any(partSelf, "background-color", func(v string) bool { return v == "transparent" })
	r.scrolls = any(partSelf, "overflow-y", func(v string) bool { return v != "visible" })
	any(partSelf, "animation", func(v string) bool {
		name, _, _ := strings.Cut(v, " ")
		if name != "none" && name != "" && !slices.Contains(r.anims, name) {
			r.anims = append(r.anims, name)
		}
		return false
	})
}

// write writes the blocks of a rule.
func (c *compiler) write(blocks []block, k ruleKey) string {
	var b strings.Builder
	for _, bl := range blocks {
		if bl.set == nil {
			continue
		}
		media, sel, close := conditionCSS(bl.cond, k.picks)
		for part := uint8(partSelf); part <= partSelection; part++ {
			ds := declarations(bl.set, part)
			if ds == "" {
				continue
			}
			s := ""
			switch part {
			case partSelf:
				s = sel
			case partKids:
				// No weight, as in Tailwind: the child's own classes win.
				s = ":where(&" + strings.TrimPrefix(sel, "&") + ">:not(:last-child))"
			case partPlaceholder:
				s = orAmp(sel) + "::placeholder"
			case partSelection:
				s = orAmp(sel) + "::selection," + orAmp(sel) + " *::selection"
			}
			b.WriteString(media)
			if s != "" {
				b.WriteString(s + "{" + ds + "}")
			} else {
				b.WriteString(ds)
				if media == "" {
					b.WriteByte(';')
				}
			}
			b.WriteString(close)
		}
	}
	return strings.TrimSuffix(b.String(), ";")
}

func orAmp(sel string) string {
	if sel == "" {
		return "&"
	}
	return sel
}

// conditionCSS returns the at-rules of a condition, its selector from the
// element ("" for the element itself), and what closes the at-rules.
func conditionCSS(cd style.Condition, p picks) (media, sel, close string) {
	open := func(s string) { media += s + "{"; close += "}" }
	var q []string
	if cd.Print {
		q = append(q, "print")
	}
	if cd.MinWidth > 0 {
		q = append(q, "(width>="+rems(cd.MinWidth)+")")
	}
	if cd.HasMaxWidth {
		q = append(q, "(width<"+rems(cd.MaxWidth)+")")
	}
	if cd.Dark {
		q = append(q, "(prefers-color-scheme:dark)")
	}
	if cd.MotionReduce {
		q = append(q, "(prefers-reduced-motion:reduce)")
	}
	if cd.MotionSafe {
		q = append(q, "(prefers-reduced-motion:no-preference)")
	}
	if cd.ContrastMore {
		q = append(q, "(prefers-contrast:more)")
	}
	if cd.PointerCoarse {
		q = append(q, "(pointer:coarse)")
	}
	if cd.PointerFine {
		q = append(q, "(pointer:fine)")
	}
	if cd.AnyPointerCoarse {
		q = append(q, "(any-pointer:coarse)")
	}
	if cd.AnyPointerFine {
		q = append(q, "(any-pointer:fine)")
	}
	if (cd.State|cd.Group|cd.Peer)&style.StateHover != 0 {
		q = append(q, "(hover:hover)") // as Tailwind: a tap leaves no hover behind
	}
	if len(q) > 0 {
		open("@media " + strings.Join(q, " and "))
	}
	if cd.Starting {
		open("@starting-style")
	}
	for _, s := range stateSelectors {
		if cd.State&s.flag != 0 {
			css := s.css
			if p.own && s.pick != "" {
				css = s.pick
			}
			sel += ":where(" + css + ")"
		}
	}
	// Of the groups and peers, one may have a field and another not.
	of := func(class string, css, field string, pick bool) string {
		switch {
		case !pick || field == "":
			return class + css
		case css == "":
			return class + ".tela-pick" + field
		}
		return class + ":is(" + css + ",.tela-pick" + field + ")"
	}
	for _, s := range stateSelectors {
		if cd.Group&s.flag != 0 {
			sel += ":where(" + of(".group", s.css, s.pick, p.group) + " *)"
		}
		if cd.Peer&s.flag != 0 {
			sel += ":where(" + of(".peer", s.css, s.pick, p.peer) + "~*)"
		}
	}
	if sel != "" {
		sel = "&" + sel
	}
	return media, sel, close
}

var stateSelectors = []struct {
	flag style.StateFlags
	css  string
	pick string // for the element of a choice, "" for the same
}{
	{style.StateHover, ":hover", ""}, {style.StateActive, ":active", ""}, {style.StateFocus, ":focus", ":has(>:focus)"},
	{style.StateFocusVisible, ":focus-visible", ":has(>:focus-visible)"}, {style.StateFocusWithin, ":focus-within", ""},
	{style.StatePlaceholderShown, ":placeholder-shown", ":has(>*>[hidden]:checked)"}, {style.StateInvalid, ":invalid", ""},
	{checkedStates, "", ":has(>:checked)"},
}

// rems writes a width of a media query, whose rem is the browser's own and
// not the page's.
func rems(px float32) string { return num(px/16) + "rem" }

// declarations writes the values of a part, with shorthands where the
// longhands are all there.
func declarations(vs []value, part uint8) string {
	at := func(prop string) int {
		for i := range vs {
			if vs[i].part == part && vs[i].prop == prop {
				return i
			}
		}
		return -1
	}
	done := map[int]bool{}
	var out []string
	at4 := func(short string, longs [4]string) {
		var v [4]string
		var idx [4]int
		for i, l := range longs {
			if idx[i] = at(l); idx[i] < 0 {
				return
			}
			if v[i] = vs[idx[i]].value; v[i] == "" {
				return
			}
		}
		for _, i := range idx {
			done[i] = true
		}
		s := v[0]
		switch {
		case v[0] == v[1] && v[1] == v[2] && v[2] == v[3]:
		case v[0] == v[2] && v[1] == v[3]:
			s = v[0] + " " + v[1]
		case v[1] == v[3]:
			s = v[0] + " " + v[1] + " " + v[2]
		default:
			s = strings.Join(v[:], " ")
		}
		out = append(out, short+":"+s)
	}
	at2 := func(short string, a, b string) {
		i, j := at(a), at(b)
		if i < 0 || j < 0 || done[i] || vs[i].value == "" || vs[i].value != vs[j].value {
			return
		}
		done[i], done[j] = true, true
		out = append(out, short+":"+vs[i].value)
	}
	for _, p := range []string{"margin", "padding"} {
		at4(p, [4]string{p + "-top", p + "-right", p + "-bottom", p + "-left"})
		at2(p+"-block", p+"-top", p+"-bottom")
		at2(p+"-inline", p+"-left", p+"-right")
	}
	at4("inset", [4]string{"top", "right", "bottom", "left"})
	at2("inset-block", "top", "bottom")
	at2("inset-inline", "left", "right")
	for _, p := range []string{"width", "style", "color"} {
		at4("border-"+p, [4]string{"border-top-" + p, "border-right-" + p, "border-bottom-" + p, "border-left-" + p})
	}
	at4("border-radius", [4]string{"border-top-left-radius", "border-top-right-radius", "border-bottom-right-radius", "border-bottom-left-radius"})
	at2("gap", "row-gap", "column-gap")
	at2("overflow", "overflow-x", "overflow-y")
	at2("overscroll-behavior", "overscroll-behavior-x", "overscroll-behavior-y")
	for i, v := range vs {
		if v.prop == "" || v.part != part || done[i] {
			continue
		}
		val := v.value
		if val == "" {
			val = "inherit"
			if part != partSelf {
				val = "unset"
			}
		}
		out = append(out, v.prop+":"+val)
		switch {
		case v.prop == "background-clip" && val == "text":
			out = append(out, "-webkit-background-clip:text")
		case v.prop == "user-select":
			out = append(out, "-webkit-user-select:"+val)
		case v.prop == "backdrop-filter":
			out = append(out, "-webkit-backdrop-filter:"+val)
		case v.prop == "-webkit-line-clamp" && val != "none":
			out = append(out, "-webkit-box-orient:vertical")
		}
	}
	return strings.Join(out, ";")
}

// className is the name of the i-th rule of a page.
func className(i int) string { return "t" + strconv.FormatInt(int64(i), 36) }
