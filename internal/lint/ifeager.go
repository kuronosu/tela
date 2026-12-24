package lint

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
)

// The if-eager rule.
//
// h.If and h.IfElse are functions, so Go evaluates every argument before the
// call: If(u != nil, Text(u.Name)) panics when u is nil. An expression of an
// argument is reported when it panics exactly when the condition, or one of
// its conjuncts, is false:
//
//   - under x != nil: a field of the pointer x, *x, a method with a value
//     receiver called through the pointer x (it copies *x), or a method of
//     the interface x. x is a variable or fields of one (p.User). A method
//     with a pointer receiver is not reported: it may be called on nil;
//   - under a condition on len(xs), of a slice or a string, that is false
//     only when xs[i] does not exist, i being a constant: xs[0] under
//     len(xs) > 0, len(xs) != 0 or len(xs) >= 1, xs[2] under len(xs) > 2.
//     xs[0] under len(xs) > 2 is not reported: xs may never be empty there.
//
// The conditions of If and of the second argument of IfElse are those that
// hold when the condition is true (the operands of &&), and those of the
// third argument of IfElse the ones that hold when it is false (u == nil,
// len(xs) == 0, the operands of ||).
//
// Not looked at, because they may not run when the argument is evaluated:
// function literals, and the right side of && and || in the argument. Nor is
// what the function has already checked: a call inside an if, a case or a
// for that tests the same x, or after one that leaves the function or
// assigns x. Each argument gets one finding.

// guard is what a condition checks: the pointer or interface x is not nil,
// or the slice or string x has at least min elements.
type guard struct {
	x    chain
	expr ast.Expr // x as it is written
	min  int64    // 0 for a nil check
}

// chain identifies a variable, or a field of one (path ".User.Name").
type chain struct {
	root types.Object
	path string
}

// chainOf returns the chain that e is, if it is one.
func (p *pass) chainOf(e ast.Expr) (chain, bool) {
	switch e := ast.Unparen(e).(type) {
	case *ast.Ident:
		if v, ok := p.info.Uses[e].(*types.Var); ok {
			return chain{root: v}, true
		}
	case *ast.SelectorExpr:
		s := p.info.Selections[e]
		if s == nil { // a variable of another package
			v, ok := p.info.Uses[e.Sel].(*types.Var)
			return chain{root: v}, ok
		}
		if s.Kind() == types.FieldVal {
			c, ok := p.chainOf(e.X)
			c.path += "." + e.Sel.Name
			return c, ok
		}
	}
	return chain{}, false
}

// checkIfEager runs the if-eager rule on a call.
func (p *pass) checkIfEager(call *ast.CallExpr, fn *types.Func) {
	ifElse := p.isFunc(fn, "h", "IfElse")
	if !ifElse && !p.isFunc(fn, "h", "If") {
		return
	}
	for i, arg := range call.Args {
		if i == 0 || i > 2 {
			continue
		}
		var guards []guard
		for _, g := range p.guards(call.Args[0], i == 1) {
			if !p.alreadyChecked(call, g) {
				guards = append(guards, g)
			}
		}
		if len(guards) > 0 {
			p.checkEagerArg(fn.Name(), arg, guards)
		}
	}
}

// guards returns what cond checks, known when it is holds.
func (p *pass) guards(cond ast.Expr, holds bool) []guard {
	switch c := ast.Unparen(cond).(type) {
	case *ast.UnaryExpr:
		if c.Op == token.NOT {
			return p.guards(c.X, !holds)
		}
	case *ast.BinaryExpr:
		if c.Op == token.LAND && holds || c.Op == token.LOR && !holds {
			return append(p.guards(c.X, holds), p.guards(c.Y, holds)...)
		}
		if g, ok := p.comparisonGuard(c, holds); ok {
			return []guard{g}
		}
	}
	return nil
}

// negated and swapped give the operator of !(a op b) and of b op a.
var (
	negated = map[token.Token]token.Token{
		token.EQL: token.NEQ, token.NEQ: token.EQL, token.LSS: token.GEQ,
		token.GEQ: token.LSS, token.GTR: token.LEQ, token.LEQ: token.GTR,
	}
	swapped = map[token.Token]token.Token{
		token.EQL: token.EQL, token.NEQ: token.NEQ, token.LSS: token.GTR,
		token.GTR: token.LSS, token.LEQ: token.GEQ, token.GEQ: token.LEQ,
	}
)

func (p *pass) comparisonGuard(c *ast.BinaryExpr, holds bool) (guard, bool) {
	op, ok := negated[c.Op]
	if !ok {
		return guard{}, false
	}
	if holds {
		op = c.Op
	}
	x, y := c.X, c.Y
	if p.isNil(x) || p.info.Types[x].Value != nil {
		x, y, op = y, x, swapped[op]
	}
	if p.isNil(y) {
		ch, ok := p.chainOf(x)
		t := p.info.TypeOf(x)
		return guard{x: ch, expr: x}, ok && op == token.NEQ && t != nil && (isPointer(t) || isInterface(t))
	}
	v := p.info.Types[y].Value
	xs := p.lenArg(x)
	if v == nil || xs == nil {
		return guard{}, false
	}
	n, exact := constant.Int64Val(constant.ToInt(v))
	switch op {
	case token.GTR:
		n++
	case token.GEQ:
	case token.NEQ:
		if n != 0 {
			return guard{}, false
		}
		n = 1
	default:
		return guard{}, false
	}
	ch, ok := p.chainOf(xs)
	return guard{x: ch, expr: xs, min: n}, ok && exact && n > 0
}

func (p *pass) isNil(e ast.Expr) bool { return p.info.Types[ast.Unparen(e)].IsNil() }

func isInterface(t types.Type) bool {
	_, param := types.Unalias(t).(*types.TypeParam)
	return types.IsInterface(t) && !param
}

// lenArg returns xs when e is len(xs) of a slice or a string, else nil.
func (p *pass) lenArg(e ast.Expr) ast.Expr {
	call, ok := ast.Unparen(e).(*ast.CallExpr)
	if !ok || p.builtin(call) != "len" || len(call.Args) != 1 {
		return nil
	}
	t := p.info.TypeOf(call.Args[0])
	if t == nil {
		return nil
	}
	switch t.Underlying().(type) {
	case *types.Slice, *types.Basic:
		return call.Args[0]
	}
	return nil
}

// checkEagerArg reports the first expression of arg that panics when one of
// the guards does not hold.
func (p *pass) checkEagerArg(ifName string, arg ast.Expr, guards []guard) {
	done := false
	var visit func(n ast.Node) bool
	visit = func(n ast.Node) bool {
		if done {
			return false
		}
		e, ok := n.(ast.Expr)
		if !ok {
			return true
		}
		if tv := p.info.Types[e]; tv.IsType() || tv.Value != nil {
			return false // not evaluated
		}
		switch e := e.(type) {
		case *ast.FuncLit:
			return false
		case *ast.BinaryExpr:
			if e.Op == token.LAND || e.Op == token.LOR {
				ast.Inspect(e.X, visit)
				return false
			}
		}
		for _, g := range guards {
			if !p.panicsWithout(e, g) {
				continue
			}
			done = true
			x, bad := types.ExprString(g.expr), types.ExprString(e)
			if sel, ok := e.(*ast.SelectorExpr); ok && p.info.Selections[sel].Kind() == types.MethodVal {
				bad += "()"
			}
			when := x + " is nil"
			if g.min > 0 {
				when = fmt.Sprintf("len(%s) is less than %d", x, g.min)
			}
			p.report(e.Pos(), RuleIfEager, SeverityError, fmt.Sprintf(
				"%s panics when %s: Go evaluates every argument of %s, whatever its condition is; use a Go if before the return, or pass a component that takes %s and reads it in its Build",
				bad, when, ifName, x), "")
			return false
		}
		return true
	}
	ast.Inspect(arg, visit)
}

// panicsWithout reports whether evaluating e, its operands aside, panics
// exactly when g does not hold.
func (p *pass) panicsWithout(e ast.Expr, g guard) bool {
	is := func(x ast.Expr) bool {
		c, ok := p.chainOf(x)
		return ok && c == g.x
	}
	if g.min > 0 {
		ix, ok := e.(*ast.IndexExpr)
		if !ok || !is(ix.X) {
			return false
		}
		v := p.info.Types[ix.Index].Value
		if v == nil {
			return false
		}
		i, exact := constant.Int64Val(constant.ToInt(v))
		return exact && i == g.min-1
	}
	switch e := e.(type) {
	case *ast.StarExpr:
		return is(e.X)
	case *ast.SelectorExpr:
		s := p.info.Selections[e]
		if s == nil || !is(e.X) {
			return false
		}
		switch s.Kind() {
		case types.FieldVal:
			return isPointer(s.Recv())
		case types.MethodVal:
			return isInterface(s.Recv()) || !isPointer(s.Obj().(*types.Func).Signature().Recv().Type())
		}
	}
	return false
}

// alreadyChecked reports whether the function has tested what g checks
// before call in a way that may make it hold there: call is inside an if, a
// case or a loop that tests it, or after one that leaves or assigns it.
func (p *pass) alreadyChecked(call *ast.CallExpr, g guard) bool {
	root, ok := p.outermostFunc()
	if !ok {
		return false
	}
	is := func(e ast.Expr) bool {
		c, ok := p.chainOf(e)
		return ok && c == g.x
	}
	tests := func(conds ...ast.Expr) bool {
		found := false
		for _, cond := range conds {
			if cond == nil {
				continue
			}
			ast.Inspect(cond, func(n ast.Node) bool {
				switch n := n.(type) {
				case *ast.BinaryExpr:
					if p.isNil(n.Y) && is(n.X) || p.isNil(n.X) && is(n.Y) {
						found = true
					}
				case *ast.CallExpr:
					if xs := p.lenArg(n); xs != nil && is(xs) {
						found = true
					}
				}
				return !found
			})
		}
		return found
	}
	// settles reports whether the statements leave, or assign x.
	settles := func(list []ast.Stmt) bool {
		if len(list) == 0 {
			return false
		}
		switch s := list[len(list)-1].(type) {
		case *ast.ReturnStmt, *ast.BranchStmt:
			return true
		case *ast.ExprStmt:
			if c, ok := s.X.(*ast.CallExpr); ok && p.neverReturns(c) {
				return true
			}
		}
		found := false
		for _, s := range list {
			ast.Inspect(s, func(n ast.Node) bool {
				if a, ok := n.(*ast.AssignStmt); ok {
					for _, l := range a.Lhs {
						found = found || is(l)
					}
				}
				return !found
			})
		}
		return found
	}
	checked := false
	ast.Inspect(root, func(n ast.Node) bool {
		if checked || n == nil || n.Pos() >= call.Pos() {
			return false
		}
		inside := n.End() >= call.End()
		switch n := n.(type) {
		case *ast.IfStmt:
			if tests(n.Cond) {
				checked = inside || settles(n.Body.List)
				if b, ok := n.Else.(*ast.BlockStmt); ok && !checked {
					checked = settles(b.List)
				}
			}
		case *ast.CaseClause:
			if tests(n.List...) {
				checked = inside || settles(n.Body)
			}
		case *ast.ForStmt:
			if inside && tests(n.Cond) {
				checked = true
			}
		}
		return !checked
	})
	return checked
}
