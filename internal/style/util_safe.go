package style

import (
	"errors"
	"strings"
)

// The safe area classes (ADR-385), with the names and the meaning of the
// plugin tailwindcss-safe-area: padding, margins and insets of what the bars
// of the system and the cutouts of the screen cover (Context.Safe), CSS's
// env(safe-area-inset-*).
//
//	pt-safe             env(safe-area-inset-top)
//	pt-safe-or-4        max(env(safe-area-inset-top), 1rem)
//	pt-safe-offset-4    calc(env(safe-area-inset-top) + 1rem)
//
// Each side has its own inset, so p-safe sets four values.

// safeSides are the physical sides in the order of Sides, and of the
// argument of fnSafe.
var safeSides = [4]struct {
	mask sideMask
	name string
}{{sTop, "top"}, {sRight, "right"}, {sBottom, "bottom"}, {sLeft, "left"}}

// exprSafe is the inset of side i of safeSides.
func exprSafe(i int) lenExpr {
	return lenExpr{fn: &lenFn{kind: fnSafe, args: []lenExpr{exprPx(float32(i))}}}
}

// safeInset is the value of an fnSafe expression.
func (e *env) safeInset(i int) float32 {
	return [4]float32{e.safe.Top, e.safe.Right, e.safe.Bottom, e.safe.Left}[i&3]
}

// safeCSS writes an fnSafe expression.
func safeCSS(i int) string { return "env(safe-area-inset-" + safeSides[i&3].name + ", 0px)" }

// Forms of the classes.
const (
	safeAlone  = "safe"
	safeOr     = "safe-or-"
	safeOffset = "safe-offset-"
)

// safeUtil adds the safe area classes to a per-side root: set gives one
// side, the one in mask, its value.
func (r *registry) safeUtil(root string, mask sideMask, neg bool, set func(*env, sideMask, Dim)) {
	r.add(root, neg, func(c *pctx, a *arg) (Op, error) {
		form, rest := safeAlone, ""
		for _, f := range []string{safeOr, safeOffset} {
			if v, ok := strings.CutPrefix(a.raw, f); ok {
				form, rest = f, v
			}
		}
		if form == safeAlone && a.raw != safeAlone {
			return Op{}, errNoMatch
		}
		var more lenExpr
		if form != safeAlone {
			b, err := newArg(c, root, rest, false)
			if err != nil {
				return Op{}, err
			}
			d, err := parseDim(c, b, dimSpacing, axisX)
			if err != nil {
				return Op{}, err
			}
			if d.kind != DimLength || d.expr.hasPercent() {
				return Op{}, errors.New("a safe area class takes a length: a number of the spacing scale, px or [20px]")
			}
			more = d.expr
		}
		var exprs [4]lenExpr
		for i := range exprs {
			x := exprSafe(i)
			switch form {
			case safeOr:
				x = lenExpr{fn: &lenFn{kind: fnMax, args: []lenExpr{x, more}}}
			case safeOffset:
				x = x.add(more)
			}
			if a.neg {
				x = x.scaled(-1)
			}
			exprs[i] = x
		}
		return op(func(e *env) {
			m := e.sides(mask)
			for i := range exprs {
				if s := safeSides[i].mask; m&s != 0 {
					set(e, s, DimOf(e.lp(&exprs[i])))
				}
			}
		}), nil
	}, func(*Theme) []string {
		return []string{safeAlone, safeOr + "2", safeOr + "4", safeOr + "6", safeOffset + "2", safeOffset + "4", safeOffset + "6"}
	})
}

// describeSafe is the description of the safe area classes of a root whose
// properties are props, one for each side in mask; other values are next's.
func describeSafe(mask sideMask, properties func(side string) string, next descFn) descFn {
	return func(c *descCtx, v string) []Declaration {
		or, isOr := strings.CutPrefix(v, safeOr)
		offset, isOffset := strings.CutPrefix(v, safeOffset)
		if v != safeAlone && !isOr && !isOffset {
			return next(c, v)
		}
		var out []Declaration
		plain := *c
		plain.neg = false
		m := (&env{s: &ComputedStyle{}}).sides(mask)
		for _, s := range safeSides {
			if m&s.mask == 0 {
				continue
			}
			x := "env(safe-area-inset-" + s.name + ")"
			if isOr || isOffset {
				more, ok := plain.spacing(or)
				if isOffset {
					more, ok = plain.spacing(offset)
				}
				if !ok {
					return nil
				}
				if isOr {
					x = "max(" + x + ", " + more + ")"
				} else {
					x = "calc(" + x + " + " + more + ")"
				}
			}
			if c.neg {
				x = "calc(" + x + " * -1)"
			}
			out = append(out, Declaration{properties(s.name), x})
		}
		return out
	}
}

// descInitSafe adds the safe area classes to the roots of descRoots.
func descInitSafe() {
	for _, f := range []struct{ root, property string }{{"p", "padding-"}, {"m", "margin-"}} {
		for _, p := range sideRoots(f.root, "") {
			descRoots[p.root] = describeSafe(p.mask, func(side string) string { return f.property + side }, descRoots[p.root])
		}
	}
	for _, p := range insetRoots {
		descRoots[p.root] = describeSafe(p.mask, func(side string) string { return side }, descRoots[p.root])
	}
}
