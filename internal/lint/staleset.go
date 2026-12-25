package lint

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"slices"
	"strings"
)

// The stale-set rule.
//
// The state variable of tela.UseState is the value of one build: a Set does
// not change it, so a second Set computed from it in the same run of a
// function overwrites the first (two setCount.Set(count + 1) add one).
//
// A Set of a Setter is reported when all of these hold:
//
//   - the Setter and the state variable are declared by the same
//     count, setCount := tela.UseState(...), and nothing in the file changes
//     either of them afterwards (an assignment to it, to a field or an
//     element of it, its address taken): a handler that changes its copy and
//     sets it does not read a stale value;
//   - its argument reads the variable, outside of any function literal, and
//     is more than the variable alone: setLiked.Set(liked) after
//     setLiked.Set(!liked) puts the old value back, on purpose;
//   - a Set or an Update of the same Setter may have run before it in the
//     same run of the same function body: control flow is followed through
//     if, switch, select, loops, break, continue and return. The Set itself,
//     in a loop that comes back to it, counts. A function with a goto is not
//     looked at, and neither are deferred calls and go statements;
//   - the conditions the two are under do not exclude each other
//     (if key == "a" { ... } if key == "b" { ... }, x and !x, n < 0 and
//     n >= 0). Whether a variable of the condition changed in between, or
//     between two passes of a loop, is not looked at: the rule misses then,
//     it does not guess.
//
// The fix writes the argument in an Update whose parameter has the name of
// the state variable. Update runs its function later, with a value the
// program has not seen here, so the fix is given only for an argument that
// means the same there and cannot panic: constants, the state variable,
// local variables that are never assigned again, fields of struct values,
// operators, composite literals, len, cap, min, max, append and conversions
// to basic types. The type of the state must be writable in the file with
// the imports it has, and the state variable must still be used after it.

// statePair is the state variable of a UseState and its Setter.
type statePair struct{ state, setter types.Object }

// checkStaleSets runs the stale-set rule on a file.
func (p *pass) checkStaleSets(f *ast.File) {
	pairs := p.statePairs(f)
	if len(pairs) == 0 {
		return
	}
	mutated := p.mutatedVars(f)
	for setter, pair := range pairs {
		if mutated[pair.state] || mutated[setter] {
			delete(pairs, setter)
		}
	}

	var found []*staleSet
	ast.Inspect(f, func(n ast.Node) bool {
		var body *ast.BlockStmt
		switch n := n.(type) {
		case *ast.FuncDecl:
			body = n.Body
		case *ast.FuncLit:
			body = n.Body
		}
		if body != nil {
			w := &setWalk{p: p, pairs: pairs, facts: map[*ast.CallExpr][]fact{}, before: map[*ast.CallExpr]setFlow{}}
			w.block(body, setFlow{})
			if !w.gaveUp {
				found = append(found, w.stale()...)
			}
		}
		return true
	})
	if len(found) == 0 {
		return
	}

	// The fix moves the reads of the state variable to a parameter: when
	// no other use is left, the variable would be unused and the file
	// would not compile.
	left := map[types.Object]int{}
	ast.Inspect(f, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok {
			if obj := p.info.Uses[id]; obj != nil {
				left[obj]++
			}
		}
		return true
	})
	for _, s := range found {
		s.edits = p.updateEdits(f, s, mutated)
		if s.edits != nil {
			left[s.pair.state] -= p.reads(s.call.Args[0], s.pair.state)
		}
	}
	for _, s := range found {
		if left[s.pair.state] <= 0 {
			s.edits = nil
		}
		p.reportFix(s.call.Pos(), RuleStaleSet, SeverityError, p.staleMessage(f, s), "", s.edits)
	}
}

// staleSet is a finding: the call, and the Set or Update that may have run
// before it (nil when it is only the loop around it that comes back).
type staleSet struct {
	pair    statePair
	call    *ast.CallExpr
	earlier *ast.CallExpr
	edits   []edit
}

func (p *pass) staleMessage(f *ast.File, s *staleSet) string {
	setter, state := s.pair.setter.Name(), s.pair.state.Name()
	arg := types.ExprString(s.call.Args[0])
	if len(arg) > 60 || strings.ContainsAny(arg, "\n…") || strings.Contains(arg, "(func") {
		arg = "..."
	}
	typ, ok := p.typeText(f, s.call.Pos(), s.pair.state.Type())
	if !ok {
		typ = types.TypeString(s.pair.state.Type(), func(pkg *types.Package) string {
			if pkg == p.u.pkg {
				return ""
			}
			return pkg.Name()
		})
	}
	body := "return " + arg
	if arg == "..." {
		body = arg
	}
	why := fmt.Sprintf("runs in a loop, and %s is the value of the same build in every pass, so each pass overwrites the one before", state)
	if s.earlier != nil {
		why = fmt.Sprintf("comes after the %s.%s of line %d, but %s is still the value of this build, so it overwrites that update",
			setter, ast.Unparen(s.earlier.Fun).(*ast.SelectorExpr).Sel.Name, p.r.l.fset.Position(s.earlier.Pos()).Line, state)
	}
	return fmt.Sprintf("%s.Set(%s) %s; compute from the current state: %s.Update(func(%s %s) %s { %s })",
		setter, arg, why, setter, state, typ, typ, body)
}

// statePairs returns the UseState declarations of f, by their Setter.
func (p *pass) statePairs(f *ast.File) map[types.Object]statePair {
	pairs := map[types.Object]statePair{}
	add := func(names []*ast.Ident, value ast.Expr) {
		call, ok := ast.Unparen(value).(*ast.CallExpr)
		if !ok || !p.isFunc(p.callee(call), "", "UseState") {
			return
		}
		state, setter := p.info.Defs[names[0]], p.info.Defs[names[1]]
		if state != nil && setter != nil { // neither is _ or declared before
			pairs[setter] = statePair{state, setter}
		}
	}
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.AssignStmt:
			if n.Tok == token.DEFINE && len(n.Lhs) == 2 && len(n.Rhs) == 1 {
				a, ok1 := n.Lhs[0].(*ast.Ident)
				b, ok2 := n.Lhs[1].(*ast.Ident)
				if ok1 && ok2 {
					add([]*ast.Ident{a, b}, n.Rhs[0])
				}
			}
		case *ast.ValueSpec:
			if len(n.Names) == 2 && len(n.Values) == 1 {
				add(n.Names, n.Values[0])
			}
		}
		return true
	})
	return pairs
}

// mutatedVars returns the variables that f may change after their
// declaration: assigned (they, a field or an element), or with their
// address taken, also by a method with a pointer receiver.
func (p *pass) mutatedVars(f *ast.File) map[types.Object]bool {
	out := map[types.Object]bool{}
	mark := func(e ast.Expr) {
		for {
			switch x := e.(type) {
			case *ast.ParenExpr:
				e = x.X
				continue
			case *ast.SelectorExpr:
				e = x.X
				continue
			case *ast.IndexExpr:
				e = x.X
				continue
			case *ast.StarExpr:
				e = x.X
				continue
			case *ast.Ident:
				if obj := p.info.Uses[x]; obj != nil {
					out[obj] = true
				}
			}
			return
		}
	}
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.AssignStmt:
			for _, l := range n.Lhs {
				mark(l) // a name that := declares is not in Uses
			}
		case *ast.IncDecStmt:
			mark(n.X)
		case *ast.RangeStmt:
			if n.Tok == token.ASSIGN {
				mark(n.Key)
				if n.Value != nil {
					mark(n.Value)
				}
			}
		case *ast.UnaryExpr:
			if n.Op == token.AND {
				mark(n.X)
			}
		case *ast.SliceExpr:
			if t := p.info.TypeOf(n.X); t != nil {
				if _, ok := t.Underlying().(*types.Array); ok {
					mark(n.X)
				}
			}
		case *ast.SelectorExpr:
			if s := p.info.Selections[n]; s != nil && s.Kind() == types.MethodVal && isPointer(s.Obj().(*types.Func).Signature().Recv().Type()) && !isPointer(s.Recv()) {
				mark(n.X)
			}
		case *ast.CallExpr:
			switch p.builtin(n) {
			case "copy", "delete", "clear":
				if len(n.Args) > 0 {
					mark(n.Args[0])
				}
			}
		}
		return true
	})
	return out
}

func isPointer(t types.Type) bool {
	_, ok := t.Underlying().(*types.Pointer)
	return ok
}

// builtin returns the name of the builtin function that call calls, or "".
func (p *pass) builtin(call *ast.CallExpr) string {
	if id, ok := ast.Unparen(call.Fun).(*ast.Ident); ok {
		if b, ok := p.info.Uses[id].(*types.Builtin); ok {
			return b.Name()
		}
	}
	return ""
}

// reads counts the uses of obj in e, function literals left out.
func (p *pass) reads(e ast.Expr, obj types.Object) int {
	n := 0
	ast.Inspect(e, func(x ast.Node) bool {
		switch x := x.(type) {
		case *ast.FuncLit:
			return false
		case *ast.Ident:
			if p.info.Uses[x] == obj {
				n++
			}
		}
		return true
	})
	return n
}

// setFlow is what may have run when control is at a point of a function:
// the calls of Set and Update. nil is a point that is not reached.
type setFlow map[*ast.CallExpr]bool

func joinFlows(a, b setFlow) setFlow {
	if a == nil {
		return b
	}
	if b == nil {
		return a
	}
	out := make(setFlow, len(a)+len(b))
	for c := range a {
		out[c] = true
	}
	for c := range b {
		out[c] = true
	}
	return out
}

// jumpTarget is a statement that break or continue leave or repeat, with
// what had run at the jumps.
type jumpTarget struct {
	label     string
	loop      bool // continue may name it
	labelOnly bool // only a break with its label leaves it
	brk, cont setFlow
}

// setWalk follows the control flow of one function body, function literals
// left out.
type setWalk struct {
	p     *pass
	pairs map[types.Object]statePair

	// holds are the conditions known at the statement being walked, and
	// facts those that each call was under.
	holds []fact
	facts map[*ast.CallExpr][]fact
	// before is what may have run before each call.
	before map[*ast.CallExpr]setFlow
	calls  []*ast.CallExpr

	targets []*jumpTarget
	label   string // the label of the statement about to be walked
	gaveUp  bool   // a goto
}

// setterCall returns the pair and the method of a call of Set or Update on
// a known Setter.
func (w *setWalk) setterCall(call *ast.CallExpr) (pair statePair, method string) {
	sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	if !ok || len(call.Args) != 1 || (sel.Sel.Name != "Set" && sel.Sel.Name != "Update") {
		return pair, ""
	}
	if id, ok := ast.Unparen(sel.X).(*ast.Ident); ok {
		if pair, ok := w.pairs[w.p.info.Uses[id]]; ok {
			return pair, sel.Sel.Name
		}
	}
	return pair, ""
}

// stale returns the findings of the function, once it is walked.
func (w *setWalk) stale() []*staleSet {
	var out []*staleSet
	for _, call := range w.calls {
		pair, method := w.setterCall(call)
		if method != "Set" {
			continue
		}
		arg := ast.Unparen(call.Args[0])
		if _, alone := arg.(*ast.Ident); alone || w.p.reads(arg, pair.state) == 0 {
			continue
		}
		reported := false
		s := &staleSet{pair: pair, call: call}
		for e := range w.before[call] {
			if ep, _ := w.setterCall(e); ep != pair || exclusive(w.facts[e], w.facts[call]) {
				continue
			}
			reported = true
			if e.Pos() < call.Pos() && (s.earlier == nil || e.Pos() > s.earlier.Pos()) {
				s.earlier = e
			}
		}
		if reported {
			out = append(out, s)
		}
	}
	return out
}

func (w *setWalk) block(b *ast.BlockStmt, in setFlow) setFlow { return w.list(b.List, in) }

// list walks statements in order. What an if that leaves the block tells
// about the statements after it holds until the end of the list.
func (w *setWalk) list(list []ast.Stmt, in setFlow) setFlow {
	n := len(w.holds)
	for _, s := range list {
		in = w.stmt(s, in)
	}
	w.holds = w.holds[:n:n]
	return in
}

// under walks statements with more conditions known.
func (w *setWalk) under(facts []fact, list []ast.Stmt, in setFlow) setFlow {
	n := len(w.holds)
	w.holds = append(w.holds[:n:n], facts...)
	out := w.list(list, in)
	w.holds = w.holds[:n:n]
	return out
}

// stmt walks a statement that is reached after in and returns what may have
// run after it, nil when control does not go on to the next statement.
func (w *setWalk) stmt(s ast.Stmt, in setFlow) setFlow {
	label := w.label
	w.label = ""
	if in == nil || s == nil {
		return in
	}
	switch s := s.(type) {
	case *ast.ExprStmt:
		call, ok := ast.Unparen(s.X).(*ast.CallExpr)
		if !ok {
			return in
		}
		if w.p.neverReturns(call) {
			return nil
		}
		if _, method := w.setterCall(call); method != "" {
			if _, seen := w.before[call]; !seen {
				w.calls = append(w.calls, call)
			}
			w.before[call] = joinFlows(w.before[call], in)
			w.facts[call] = w.holds[:len(w.holds):len(w.holds)]
			return joinFlows(in, setFlow{call: true})
		}
	case *ast.AssignStmt:
		return w.redeclared(s, in)
	case *ast.DeclStmt:
		return w.redeclared(s, in)
	case *ast.BlockStmt:
		return w.block(s, in)
	case *ast.ReturnStmt:
		return nil
	case *ast.BranchStmt:
		w.jump(s, in)
		return nil
	case *ast.LabeledStmt:
		switch s.Stmt.(type) {
		case *ast.ForStmt, *ast.RangeStmt, *ast.SwitchStmt, *ast.TypeSwitchStmt, *ast.SelectStmt:
			w.label = s.Label.Name
			return w.stmt(s.Stmt, in)
		}
		t := w.push(&jumpTarget{label: s.Label.Name, labelOnly: true})
		out := w.stmt(s.Stmt, in)
		w.pop()
		return joinFlows(out, t.brk)
	case *ast.IfStmt:
		in = w.stmt(s.Init, in)
		yes, no := w.p.facts(s.Cond, true), w.p.facts(s.Cond, false)
		out := w.under(yes, s.Body.List, in)
		other := in
		if s.Else != nil {
			other = w.under(no, []ast.Stmt{s.Else}, in)
		}
		if out == nil {
			w.holds = append(w.holds, no...)
		} else if other == nil {
			w.holds = append(w.holds, yes...)
		}
		return joinFlows(out, other)
	case *ast.ForStmt:
		in = w.stmt(s.Init, in)
		return w.loop(label, s.Body, s.Post, s.Cond != nil, in)
	case *ast.RangeStmt:
		return w.loop(label, s.Body, nil, true, in)
	case *ast.SwitchStmt:
		in = w.stmt(s.Init, in)
		return w.clauses(label, s.Body, s.Tag, true, in)
	case *ast.TypeSwitchStmt:
		in = w.stmt(s.Init, in)
		return w.clauses(label, s.Body, nil, false, in)
	case *ast.SelectStmt:
		t := w.push(&jumpTarget{label: label})
		var out setFlow
		for _, c := range s.Body.List {
			out = joinFlows(out, w.list(c.(*ast.CommClause).Body, in))
		}
		w.pop()
		return joinFlows(out, t.brk)
	}
	return in
}

// redeclared drops from in the calls on a Setter that s declares: in a
// loop, each pass has its own.
func (w *setWalk) redeclared(s ast.Stmt, in setFlow) setFlow {
	var out setFlow
	for c := range in {
		pair, _ := w.setterCall(c)
		if pos := pair.setter.Pos(); s.Pos() <= pos && pos < s.End() {
			if out == nil {
				out = joinFlows(in, setFlow{})
			}
			delete(out, c)
		}
	}
	if out == nil {
		return in
	}
	return out
}

// loop walks a loop until another pass adds nothing. ends says that the
// loop can end by itself (it has a condition or a range).
func (w *setWalk) loop(label string, body *ast.BlockStmt, post ast.Stmt, ends bool, in setFlow) setFlow {
	for {
		t := w.push(&jumpTarget{label: label, loop: true})
		out := w.block(body, in)
		w.pop()
		again := joinFlows(in, w.stmt(post, joinFlows(out, t.cont)))
		if len(again) > len(in) {
			in = again
			continue
		}
		if ends {
			return joinFlows(in, t.brk)
		}
		return t.brk
	}
}

// clauses walks the cases of a switch. tag is nil without one; conds says
// that the expressions of the cases are conditions or values of the tag,
// not types.
func (w *setWalk) clauses(label string, body *ast.BlockStmt, tag ast.Expr, conds bool, in setFlow) setFlow {
	t := w.push(&jumpTarget{label: label})
	var out, fall setFlow
	hasDefault := false
	for _, s := range body.List {
		c := s.(*ast.CaseClause)
		hasDefault = hasDefault || c.List == nil
		var known []fact
		if conds && fall == nil {
			known = w.p.caseFacts(tag, c)
		}
		end := w.under(known, c.Body, joinFlows(in, fall))
		fall = nil
		if n := len(c.Body); n > 0 {
			if b, ok := c.Body[n-1].(*ast.BranchStmt); ok && b.Tok == token.FALLTHROUGH {
				// jump has kept what had run there in the target.
				fall, t.cont = t.cont, nil
			}
		}
		out = joinFlows(out, end)
	}
	w.pop()
	if !hasDefault {
		out = joinFlows(out, in)
	}
	return joinFlows(out, t.brk)
}

func (w *setWalk) push(t *jumpTarget) *jumpTarget {
	w.targets = append(w.targets, t)
	return t
}

func (w *setWalk) pop() { w.targets = w.targets[:len(w.targets)-1] }

// jump records what had run at a break, a continue or a fallthrough in the
// statement it jumps to.
func (w *setWalk) jump(b *ast.BranchStmt, in setFlow) {
	if b.Tok == token.GOTO {
		w.gaveUp = true
		return
	}
	for i := len(w.targets) - 1; i >= 0; i-- {
		t := w.targets[i]
		switch {
		case b.Label != nil && t.label != b.Label.Name,
			b.Label == nil && t.labelOnly,
			b.Tok == token.CONTINUE && !t.loop:
			continue
		}
		if b.Tok == token.BREAK {
			t.brk = joinFlows(t.brk, in)
		} else {
			t.cont = joinFlows(t.cont, in)
		}
		return
	}
}

// neverReturns reports whether a call statement ends the function: panic,
// os.Exit, runtime.Goexit, log.Fatal and the like, and those of testing.
func (p *pass) neverReturns(call *ast.CallExpr) bool {
	if p.builtin(call) == "panic" {
		return true
	}
	fn := p.callee(call)
	if fn == nil || fn.Pkg() == nil {
		return false
	}
	name := fn.Name()
	switch fn.Pkg().Path() {
	case "os":
		return name == "Exit"
	case "runtime":
		return name == "Goexit"
	case "log":
		return strings.HasPrefix(name, "Fatal") || strings.HasPrefix(name, "Panic")
	case "testing":
		return strings.HasPrefix(name, "Fatal") || strings.HasPrefix(name, "Skip") && name != "Skipped" || name == "FailNow"
	}
	return false
}

// A fact is what a condition says when it holds: the expression x has one
// of the values, or none of them when neg is set.
type fact struct {
	x      string
	values []string
	neg    bool
}

// exclusive reports whether two sets of facts cannot hold together.
func exclusive(a, b []fact) bool {
	for _, f := range a {
		for _, g := range b {
			if f.x != g.x || (f.neg && g.neg) {
				continue
			}
			if g.neg {
				f, g = g, f
			}
			// g has one of its values: is any of them left by f?
			left := false
			for _, v := range g.values {
				if slices.Contains(f.values, v) != f.neg {
					left = true
				}
			}
			if !left {
				return true
			}
		}
	}
	return false
}

// orders are the outcomes of comparing two values that make each operator
// hold.
var orders = map[token.Token][]string{
	token.LSS: {"<"},
	token.LEQ: {"<", "="},
	token.GTR: {">"},
	token.GEQ: {">", "="},
	token.EQL: {"="},
	token.NEQ: {"<", ">"},
}

// facts returns what is known when cond is holds.
func (p *pass) facts(cond ast.Expr, holds bool) []fact {
	cond = ast.Unparen(cond)
	out := []fact{{x: types.ExprString(cond), values: []string{fmt.Sprint(holds)}}}
	switch c := cond.(type) {
	case *ast.UnaryExpr:
		if c.Op == token.NOT {
			return append(out, p.facts(c.X, !holds)...)
		}
	case *ast.BinaryExpr:
		if c.Op == token.LAND && holds || c.Op == token.LOR && !holds {
			return append(append(out, p.facts(c.X, holds)...), p.facts(c.Y, holds)...)
		}
		if when, ok := orders[c.Op]; ok {
			out = append(out, fact{x: types.ExprString(c.X) + " ? " + types.ExprString(c.Y), values: when, neg: !holds})
			if v := p.info.Types[c.Y].Value; v != nil && (c.Op == token.EQL || c.Op == token.NEQ) {
				out = append(out, fact{x: types.ExprString(c.X), values: []string{v.ExactString()}, neg: (c.Op == token.NEQ) == holds})
			}
		}
	}
	return out
}

// caseFacts returns what is known in a case of a switch on tag (nil for a
// switch of conditions).
func (p *pass) caseFacts(tag ast.Expr, c *ast.CaseClause) []fact {
	if tag == nil {
		if len(c.List) == 1 {
			return p.facts(c.List[0], true)
		}
		return nil
	}
	if c.List == nil {
		return nil
	}
	f := fact{x: types.ExprString(ast.Unparen(tag))}
	for _, e := range c.List {
		v := p.info.Types[e].Value
		if v == nil {
			return nil
		}
		f.values = append(f.values, v.ExactString())
	}
	return []fact{f}
}

// updateEdits returns the edits that turn setCount.Set(arg) into
// setCount.Update(func(count T) T { return arg }), or nil when that may not
// mean the same or not compile.
func (p *pass) updateEdits(f *ast.File, s *staleSet, mutated map[types.Object]bool) []edit {
	arg := s.call.Args[0]
	if s.call.Ellipsis.IsValid() || !p.movable(arg, s.pair.state, mutated) {
		return nil
	}
	typ, ok := p.typeText(f, s.call.Pos(), s.pair.state.Type())
	if !ok {
		return nil
	}
	sel, ok := s.call.Fun.(*ast.SelectorExpr)
	if !ok {
		return nil
	}
	for _, cg := range f.Comments {
		if cg.End() > s.call.Pos() && cg.Pos() < s.call.End() {
			return nil
		}
	}
	fset := p.r.l.fset
	method := fset.PositionFor(sel.Sel.Pos(), false)
	argStart := fset.PositionFor(arg.Pos(), false)
	argEnd := fset.PositionFor(arg.End(), false)
	end := fset.PositionFor(s.call.End(), false)
	if !method.IsValid() {
		return nil
	}
	return []edit{
		{file: method.Filename, start: method.Offset, end: argStart.Offset,
			text: fmt.Sprintf("Update(func(%s %s) %s { return ", s.pair.state.Name(), typ, typ)},
		{file: method.Filename, start: argEnd.Offset, end: end.Offset, text: " })"},
	}
}

// movable reports whether e gives the same value when it is evaluated
// later, without effects, and cannot panic whatever the state is then.
func (p *pass) movable(e ast.Expr, state types.Object, mutated map[types.Object]bool) bool {
	if tv, ok := p.info.Types[e]; ok && (tv.Value != nil || tv.IsNil()) {
		return true
	}
	all := func(list ...ast.Expr) bool {
		for _, x := range list {
			if !p.movable(x, state, mutated) {
				return false
			}
		}
		return true
	}
	switch e := e.(type) {
	case *ast.ParenExpr:
		return all(e.X)
	case *ast.Ident:
		v, ok := p.info.Uses[e].(*types.Var)
		return ok && (v == state || !mutated[v] && v.Parent() != nil && v.Parent() != p.u.pkg.Scope() && v.Pkg() == p.u.pkg)
	case *ast.SelectorExpr:
		s := p.info.Selections[e]
		return s != nil && s.Kind() == types.FieldVal && !s.Indirect() && all(e.X)
	case *ast.UnaryExpr:
		if e.Op == token.AND {
			lit, ok := ast.Unparen(e.X).(*ast.CompositeLit)
			return ok && all(lit)
		}
		return e.Op != token.ARROW && all(e.X)
	case *ast.BinaryExpr:
		switch e.Op {
		case token.QUO, token.REM, token.SHL, token.SHR:
			if p.info.Types[e.Y].Value == nil {
				return false // zero, or negative, panics
			}
		}
		return all(e.X, e.Y)
	case *ast.CompositeLit:
		t := p.info.TypeOf(e)
		if t == nil {
			return false
		}
		_, isStruct := t.Underlying().(*types.Struct)
		for _, x := range e.Elts {
			if kv, ok := x.(*ast.KeyValueExpr); ok {
				if !isStruct && !all(kv.Key) {
					return false
				}
				x = kv.Value
			}
			if !all(x) {
				return false
			}
		}
		return true
	case *ast.CallExpr:
		if tv, ok := p.info.Types[e.Fun]; ok && tv.IsType() {
			_, basic := tv.Type.Underlying().(*types.Basic)
			return basic && all(e.Args...)
		}
		switch p.builtin(e) {
		case "len", "cap", "min", "max", "append":
			return all(e.Args...)
		}
	}
	return false
}

// typeText writes the type t as the file f can at pos, with the imports it
// has; not ok when it cannot, or for the types that are rare in a state
// (functions, channels, struct types without a name).
func (p *pass) typeText(f *ast.File, pos token.Pos, t types.Type) (string, bool) {
	scope := p.u.pkg.Scope().Innermost(pos)
	if scope == nil {
		return "", false
	}
	lookup := func(name string) types.Object {
		_, obj := scope.LookupParent(name, pos)
		return obj
	}
	// name writes a declared type: its name when that finds it here (its
	// own package, a dot import), or with the name of an import.
	name := func(o *types.TypeName) (string, bool) {
		found := lookup(o.Name())
		if found == types.Object(o) {
			return o.Name(), true
		}
		if o.Pkg() == nil || !o.Exported() || o.Parent() != o.Pkg().Scope() {
			return "", false
		}
		if found != nil && found.Pkg() != nil && found.Pkg().Path() == o.Pkg().Path() && found.Parent() == found.Pkg().Scope() {
			return o.Name(), true
		}
		for _, imp := range f.Imports {
			local := o.Pkg().Name()
			if imp.Name != nil {
				local = imp.Name.Name
			}
			if pn, ok := lookup(local).(*types.PkgName); ok && pn.Imported().Path() == o.Pkg().Path() {
				return local + "." + o.Name(), true
			}
		}
		return "", false
	}
	var write func(t types.Type) (string, bool)
	named := func(o *types.TypeName, args *types.TypeList) (string, bool) {
		s, ok := name(o)
		if !ok || args.Len() == 0 {
			return s, ok
		}
		list := make([]string, args.Len())
		for i := range list {
			if list[i], ok = write(args.At(i)); !ok {
				return "", false
			}
		}
		return s + "[" + strings.Join(list, ", ") + "]", true
	}
	prefixed := func(prefix string, elem types.Type) (string, bool) {
		s, ok := write(elem)
		return prefix + s, ok
	}
	write = func(t types.Type) (string, bool) {
		switch t := t.(type) {
		case *types.Basic:
			o := types.Universe.Lookup(t.Name())
			return t.Name(), o != nil && lookup(t.Name()) == o
		case *types.Alias:
			return named(t.Obj(), t.TypeArgs())
		case *types.Named:
			return named(t.Obj(), t.TypeArgs())
		case *types.TypeParam:
			return name(t.Obj())
		case *types.Pointer:
			return prefixed("*", t.Elem())
		case *types.Slice:
			return prefixed("[]", t.Elem())
		case *types.Array:
			return prefixed(fmt.Sprintf("[%d]", t.Len()), t.Elem())
		case *types.Map:
			k, ok := write(t.Key())
			if !ok {
				return "", false
			}
			return prefixed("map["+k+"]", t.Elem())
		}
		return "", false
	}
	return write(t)
}
