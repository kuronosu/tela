//go:build linux

package atspi

import (
	"math/bits"
	"slices"
	"strings"

	"github.com/godbus/dbus/v5"
)

// org.a11y.atspi.Collection: the objects below one that match a rule, in one
// call. Orca finds with it the next heading, link or button, and finds none
// without it. Every object of a window has it. The answers are at-spi2-atk's
// (atk-adaptor/adaptors/collection-adaptor.c, which Chromium uses too), but:
//
//   - invert and the match type "empty" count, as Collection.xml and
//     atspi-constants.h describe them: the adaptor reads the first and forgets
//     it, and matches nothing with the second;
//   - an empty list of interfaces with the type "any" matches everything, as
//     the other empty criteria do;
//   - GetMatchesTo stops at the object wherever it is, and with a count gives
//     the nearest matches: there only its in-order traversal does.

// AtspiCollectionMatchType.
const (
	matchAll   = 1
	matchAny   = 2
	matchNone  = 3
	matchEmpty = 4 // as all, but an empty criterion matches only an object with nothing of the kind
)

// AtspiCollectionSortOrder: the others are reserved, and match nothing.
const (
	sortCanonical        = 1 // the order of the tree, parents first
	sortReverseCanonical = 4
)

// AtspiCollectionTreeTraversalType.
const (
	treeRestrictChildren = 0
	treeRestrictSibling  = 1
	treeInorder          = 2
)

// matchRule is a rule as it comes, (aiia{ss}iaiiasib); its states and roles
// are sets of bits.
type matchRule struct {
	States         []int32
	StateMatch     int32
	Attributes     map[string]string
	AttributeMatch int32
	Roles          []int32
	RoleMatch      int32
	Interfaces     []string
	InterfaceMatch int32
	Invert         bool
}

// matcher is a rule ready to be applied to the objects of the call's window.
type matcher struct {
	matchRule
	c             *call
	states, roles []int
	attributes    [][2]string // name and value; a name is there once for each value
}

func newMatcher(c *call, r matchRule) *matcher {
	m := &matcher{matchRule: r, c: c, states: bitList(r.States), roles: bitList(r.Roles)}
	for name, values := range r.Attributes {
		for _, v := range splitValues(values) {
			m.attributes = append(m.attributes, [2]string{strings.ToLower(name), v})
		}
	}
	return m
}

// bitList returns the numbers in a set of bits, the lowest first.
func bitList(words []int32) []int {
	var out []int
	for i, w := range words {
		for w := uint32(w); w != 0; w &= w - 1 {
			out = append(out, i*32+bits.TrailingZeros32(w))
		}
	}
	return out
}

// splitValues splits the values of an attribute of a rule at its colons; a
// backslash makes the next character part of a value.
func splitValues(s string) []string {
	var out []string
	var v strings.Builder
	for i := 0; i < len(s); i++ {
		switch {
		case s[i] == ':':
			out = append(out, v.String())
			v.Reset()
			continue
		case s[i] == '\\' && i+1 < len(s):
			i++
		}
		v.WriteByte(s[i])
	}
	return append(out, v.String())
}

// criterion says whether an object meets a criterion of n values, of which it
// has those that has reports; empty is that it has nothing of the kind.
func criterion(match int32, n int, empty bool, has func(i int) bool) bool {
	switch {
	case match < matchAll || match > matchEmpty:
		return false
	case n == 0:
		return match != matchEmpty || empty
	}
	for i := range n {
		if has(i) != (match == matchAll || match == matchEmpty) {
			return match == matchAny
		}
	}
	return match != matchAny
}

func (m *matcher) match(x *vnode) bool { return m.criteria(x) != m.Invert }

// criteria applies the four criteria, the cheapest first.
func (m *matcher) criteria(x *vnode) bool {
	// An object has one role: all of several is none.
	if !criterion(m.RoleMatch, len(m.roles), false, func(i int) bool { return int(x.role) == m.roles[i] }) {
		return false
	}
	st := nodeStates(m.c.s, x)
	if !criterion(m.StateMatch, len(m.states), st == 0, func(i int) bool { return st.has(m.states[i]) }) {
		return false
	}
	var ifaces []string
	if len(m.Interfaces) > 0 {
		ifaces = m.c.on(x).interfaces()
	}
	if !criterion(m.InterfaceMatch, len(m.Interfaces), false, func(i int) bool { return hasInterface(x, ifaces, m.Interfaces[i]) }) {
		return false
	}
	var attrs map[string]string
	if len(m.attributes) > 0 {
		attrs = m.c.s.view.attributes(x.n)
	}
	return criterion(m.AttributeMatch, len(m.attributes), false, func(i int) bool {
		v, ok := attrs[m.attributes[i][0]]
		return ok && strings.EqualFold(v, m.attributes[i][1])
	})
}

// hasInterface reports whether x, whose interfaces are given, has the one that
// a rule names by the last part of its name ("Text"), or for "Action(click)"
// the action.
func hasInterface(x *vnode, ifaces []string, name string) bool {
	last := func(s string) string { return s[strings.LastIndexByte(s, '.')+1:] }
	name, action, one := strings.Cut(name, "(")
	name = last(name)
	if !slices.ContainsFunc(ifaces, func(i string) bool { return strings.EqualFold(last(i), name) }) {
		return false
	}
	action = strings.TrimSuffix(action, ")")
	return !one || strings.EqualFold(name, "Action") &&
		slices.ContainsFunc(nodeActions(x.n), func(a nodeAction) bool { return strings.EqualFold(a.name, action) })
}

// walk calls f with the exposed nodes below x (its children alone if not deep)
// in the order of the tree, until f returns false.
func (v *view) walk(x *vnode, deep bool, f func(*vnode) bool) bool {
	for _, id := range x.children {
		if c := v.get(id); c != nil && (!f(c) || deep && !v.walk(c, deep, f)) {
			return false
		}
	}
	return true
}

func (c *call) collection(name string) ([]any, error) {
	// What the methods take around the rule: the object, then the rest.
	var from dbus.ObjectPath
	var rule matchRule
	var order, tree uint32
	var limit, deep bool // limit: only below the object's parent
	var count int32
	var err error
	switch name {
	case "GetActiveDescendant":
		return []any{c.refOrNull(c.s.node(c.v.n.ActiveDescendant))}, nil
	case "GetMatches":
		err = dbus.Store(c.args, &rule, &order, &count, &deep)
	case "GetMatchesFrom":
		err = dbus.Store(c.args, &from, &rule, &order, &tree, &count, &deep)
	case "GetMatchesTo":
		err = dbus.Store(c.args, &from, &rule, &order, &tree, &limit, &count, &deep)
	default:
		return nil, unknownMethod(ifaceCollection, name)
	}
	if err != nil || tree > treeInorder {
		return nil, errArgs
	}
	var cur *vnode
	if from != "" {
		if cur, err = c.nodeAt(from); err != nil {
			return nil, err
		}
	}
	found := []*vnode{}
	if order == sortCanonical || order == sortReverseCanonical {
		found = c.matches(name, newMatcher(c, rule), cur, tree, limit, int(max(count, 0)), deep)
	}
	if order == sortReverseCanonical {
		slices.Reverse(found)
	}
	out := make([]ref, len(found))
	for i, x := range found {
		out[i] = c.b.ref(c.w, x)
	}
	return []any{out}, nil
}

// matches returns the matches of one of the three methods, the nearest to cur
// first; count 0 is all of them.
func (c *call) matches(name string, m *matcher, cur *vnode, tree uint32, limit bool, count int, deep bool) []*vnode {
	v, scope := c.s.view, c.v
	deep = deep || cur != nil && tree == treeInorder
	switch {
	case cur == nil:
	case name == "GetMatchesFrom" && tree == treeRestrictChildren:
		scope, cur = cur, nil
	case name == "GetMatchesFrom" && tree == treeRestrictSibling, name == "GetMatchesTo" && tree != treeInorder && limit:
		if scope = c.on(cur).parentNode(); scope == nil {
			return nil // the frame
		}
	}
	var out []*vnode
	if name == "GetMatchesTo" {
		v.walk(scope, deep, func(x *vnode) bool {
			if x != cur && m.match(x) {
				out = append(out, x)
			}
			return x != cur
		})
		slices.Reverse(out)
		if count > 0 {
			out = out[:min(count, len(out))]
		}
		return out
	}
	on := cur == nil
	v.walk(scope, deep, func(x *vnode) bool {
		if on && m.match(x) {
			out = append(out, x)
		}
		on = on || x == cur
		return count == 0 || len(out) < count
	})
	return out
}

// nodeAt returns the node of the call's window that a path names.
func (c *call) nodeAt(p dbus.ObjectPath) (*vnode, error) {
	so, _ := (&handler{b: c.b}).LookupObject(p)
	o, ok := so.(*object)
	if !ok || o.wid != c.o.wid || o.kind != objFrame && o.kind != objNode {
		return nil, errArgs
	}
	if o.kind == objFrame {
		return c.s.root(), nil
	}
	if x := c.s.node(o.id); x != nil {
		return x, nil
	}
	return nil, errGone
}
