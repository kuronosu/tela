package core

import (
	"fmt"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
)

// Dev-mode diagnostics of hooks and components (ARCHITECTURE section 3:
// errors that teach): the hook-order check with call sites, dependency
// warnings and anonymous functions given to ComponentProps or Memo.

// devAny is the process default of dev mode, for the node constructors
// called outside any build (devNow). It starts as ResolveDev(nil)
// (TELA_DEV, else on unless the binary is a release build; ADR-085); a
// Tree created in dev mode turns it on, and Run sets it to the app's dev
// mode (one app per process), so that tela.App.Dev = false turns those
// checks off too.
var devAny atomic.Bool

func init() {
	devAny.Store(ResolveDev(nil))
}

// The node constructors (Role, Type, Dir, h.If, CP, Memo, List...) do not
// know their Tree, but most run inside a component's build, and the build
// phases of all Trees are serialized by buildMu. While a phase runs, the
// goroutine running it and its Tree's dev mode are published here, so that
// a constructor called from that goroutine follows the Tree being built
// (telatest.NoDev turns its checks off while another test's Tree is in dev
// mode); everything else, a root built before Mount or a node made in a
// goroutine, follows devAny.
//
// Go has no goroutine-local storage, so the phase is told apart by the
// stack. It is only looked at when the process has, or had, Trees of both
// modes, or one whose mode differs from devAny (devMixed), and a phase is
// recorded (buildG): a release app, or a test binary whose Trees are all
// in dev mode, never pays for it. The build phases and every component
// function run inside buildFrame, so a caller that finds buildFrame's
// frame among the nearest frames of its stack (inBuildFrame, a short
// runtime.Callers) is the goroutine of the phase, and holds buildMu.
// Only a stack deeper than that scan without the frame falls back to the
// goroutine's id (goid, the header of a stack trace, which formats the
// whole stack: 15 to 60 µs, against about 0.6 µs for the scan). buildDev
// is written before buildG by the owner and read only by the owner (the
// goroutine in buildFrame, or one that finds its own id in buildG), so the
// pair needs no lock.
var (
	buildG                     atomic.Uint64 // goid of the goroutine in a build phase, 0 when none is recorded
	buildDev                   atomic.Bool   // the dev mode of the Tree of that phase
	devTreeSeen, noDevTreeSeen atomic.Bool   // a Tree in dev mode, or not, was created
)

// devNow reports whether dev mode is on for a node constructor: the mode
// of the Tree being built when the caller runs inside its build phase,
// else the process default (devAny).
func devNow() bool {
	d := devAny.Load()
	if !devMixed(d) || buildG.Load() == 0 {
		// One mode, or no phase that recorded its own: the default.
		return d
	}
	in, known := inBuildFrame()
	if !known {
		// A stack deeper than the scan: the goroutine's id decides.
		g := buildG.Load()
		in = g != 0 && g == goid()
	}
	if in && buildG.Load() != 0 {
		// The goroutine of the phase: buildG is its own (0 when its
		// phase recorded nothing, which leaves the default).
		return buildDev.Load()
	}
	return d
}

// devMaybe reports whether devNow may report true (a Tree in dev mode
// exists, or it is the default), without looking at the stack: a
// constructor whose check is cheaper than devNow runs it first when
// devMaybe, and asks devNow only about a value the check rejects.
func devMaybe() bool { return devAny.Load() || devTreeSeen.Load() }

// buildScan is how many frames above devNow inBuildFrame looks at. A node
// constructor called from a component function is a few frames below
// buildFrame (constructor, helpers, the function, compDesc.run): at most
// 12 in the tests of kit, aria and examples/kit, measured.
const buildScan = 16

// buildFrame runs f as the frame devNow looks for: the build phases
// (withBuildLock) and each component function (build) run inside it, on
// the goroutine that holds buildMu.
//
//go:noinline
func buildFrame(f func()) { f() }

// buildFramePC is the return address of buildFrame's call of f, as
// runtime.Callers records it for the frame of buildFrame: the same for
// every f, since buildFrame makes one call.
var buildFramePC = func() uintptr {
	var pc [1]uintptr
	buildFrame(func() { runtime.Callers(2, pc[:]) })
	return pc[0]
}()

// inBuildFrame reports whether the caller of its caller runs inside
// buildFrame, from the nearest buildScan frames; known is false when the
// stack is deeper and buildFrame is not among them.
func inBuildFrame() (in, known bool) {
	var pcs [buildScan]uintptr
	n := runtime.Callers(3, pcs[:])
	for _, pc := range pcs[:n] {
		if pc == buildFramePC {
			return true, true
		}
	}
	return false, n < len(pcs)
}

// DevNow reports whether dev mode is on for code that knows no Tree, such
// as package i18n's reports: the mode of the Tree being built when called
// from its build, else the process default (on unless the binary is a
// release build, the app's mode once Run starts; ADR-085). It does not
// read TELA_DEV again: the default was resolved with it.
func DevNow() bool { return devNow() }

// devMixed reports whether a Tree may be in another mode than dev (a
// sticky answer: a Tree is never known to be gone).
func devMixed(dev bool) bool {
	if dev {
		return noDevTreeSeen.Load()
	}
	return devTreeSeen.Load()
}

// noteTreeDev records the creation of a Tree in dev mode or not.
func noteTreeDev(dev bool) {
	if dev {
		devTreeSeen.Store(true)
		devAny.Store(true)
	} else {
		noDevTreeSeen.Store(true)
	}
}

// withBuildLock runs f as a build phase of t: under buildMu, inside
// buildFrame, publishing its goroutine for devNow when another mode may be
// the default. A transition of devAny or of the modes seen while the phase
// runs (a Tree of the other mode created by another goroutine at that
// moment) is seen from the next phase on.
func (t *Tree) withBuildLock(f func()) {
	buildMu.Lock()
	defer func() {
		buildG.Store(0)
		if t.markup != nil {
			pageLocale.Store(nil)
		}
		buildMu.Unlock()
	}()
	if t.markup != nil && t.markup.locale != "" {
		pageLocale.Store(&t.markup.locale)
	}
	if t.dev != devAny.Load() || devMixed(t.dev) {
		buildDev.Store(t.dev)
		buildG.Store(goid())
	}
	buildFrame(f)
}

// goid returns the id of the calling goroutine, read from the header of
// its stack trace ("goroutine 18 [running]:"), or 0 if it cannot be read
// (which devNow treats as "not the goroutine of the build phase").
func goid() uint64 {
	const prefix = "goroutine "
	var buf [32]byte
	n := runtime.Stack(buf[:], false)
	if n <= len(prefix) || string(buf[:len(prefix)]) != prefix {
		return 0
	}
	var id uint64
	for _, c := range buf[len(prefix):n] {
		if c < '0' || c > '9' {
			break
		}
		id = id*10 + uint64(c-'0')
	}
	return id
}

var (
	// corePkg and telaPkg are the import paths of this package and of
	// the public package tela, whose frames call sites skip.
	corePkg = reflect.TypeFor[Node]().PkgPath()
	telaPkg = strings.TrimSuffix(corePkg, "/internal/core")
)

// callStack is a few return PCs captured with runtime.Callers; resolved
// to a call site only when a message needs it.
type callStack [8]uintptr

// capture records the stack above the caller of capture's caller: skip
// 0 is the function that calls capture's caller.
func (s *callStack) capture(skip int) {
	runtime.Callers(skip+3, s[:])
}

// site returns the first frame of s that is user code: not a hook or
// node constructor of this package and not a wrapper in package tela.
// It reads "pkg.Func (file.go:12)".
func (s *callStack) site() string {
	f, ok := s.userFrame()
	if !ok {
		return "an unknown location"
	}
	fn := f.Function
	if i := strings.LastIndexByte(fn, '/'); i >= 0 {
		fn = fn[i+1:]
	}
	return fmt.Sprintf("%s (%s:%d)", fn, filepath.Base(f.File), f.Line)
}

// userFrame returns the frame of s that site describes, false when there
// is none.
func (s *callStack) userFrame() (runtime.Frame, bool) {
	n := 0
	for n < len(s) && s[n] != 0 {
		n++
	}
	if n == 0 {
		return runtime.Frame{}, false
	}
	frames := runtime.CallersFrames(s[:n])
	for {
		f, more := frames.Next()
		if f.Function != "" && (strings.HasSuffix(f.File, "_test.go") || !apiFrame(f.Function)) {
			return f, true
		}
		if !more {
			return runtime.Frame{}, false
		}
	}
}

// apiFrame reports whether fn is a frame between the user's call and the
// capture: a wrapper of package tela or h, or a hook or node constructor
// of core (Use..., use..., ComponentProps, Memo, List, Map, MapIndex).
func apiFrame(fn string) bool {
	if rest, ok := strings.CutPrefix(fn, telaPkg+"."); ok {
		return !strings.Contains(rest, "/")
	}
	if rest, ok := strings.CutPrefix(fn, telaPkg+"/h."); ok {
		return !strings.Contains(rest, "/")
	}
	for _, pkg := range []string{"/aria.", "/audio.", "/camera."} {
		// The hooks of these packages: the call site is the component that
		// called the hook.
		if rest, ok := strings.CutPrefix(fn, telaPkg+pkg); ok {
			return strings.HasPrefix(rest, "Use") || strings.HasPrefix(rest, "use")
		}
	}
	if rest, ok := strings.CutPrefix(fn, corePkg+"."); ok {
		return strings.HasPrefix(rest, "Use") || strings.HasPrefix(rest, "use") ||
			strings.HasPrefix(rest, "ComponentProps") || strings.HasPrefix(rest, "Memo") ||
			strings.HasPrefix(rest, "noteAnon") || strings.HasPrefix(rest, "nextSlot") ||
			strings.HasPrefix(rest, "existingSlot") ||
			strings.HasPrefix(rest, "List") || strings.HasPrefix(rest, "Map") ||
			strings.HasPrefix(rest, "(*Value[") || strings.HasPrefix(rest, "(*Tree).checkHook")
	}
	return false
}

// ---------------------------------------------------------------------
// Anonymous component functions.

// anonSite is an anonymous function given to ComponentProps or Memo, and
// where.
type anonSite struct {
	api   string // "CP" or "Memo"
	name  string // the function's runtime name
	stack callStack
}

// anonNames caches, per code pointer, the runtime name of anonymous
// functions and method values ("" for named functions).
var anonNames sync.Map

// noteAnon returns the call site of a ComponentProps or Memo whose
// function (code pointer pc) is anonymous, or nil.
func noteAnon(pc uintptr, api string) *anonSite {
	var name string
	if v, ok := anonNames.Load(pc); ok {
		name = v.(string)
	} else {
		if f := runtime.FuncForPC(pc); f != nil && isAnonymous(f.Name()) {
			name = f.Name()
		}
		anonNames.Store(pc, name)
	}
	if name == "" {
		return nil
	}
	if i := strings.LastIndexByte(name, '/'); i >= 0 {
		name = name[i+1:]
	}
	a := &anonSite{api: api, name: name}
	a.stack.capture(0)
	return a
}

// isAnonymous reports whether a runtime function name is a closure
// ("pkg.Outer.func1", "pkg.Outer.func1.2", "pkg.init.func1") or a method
// value ("pkg.T.M-fm"), whose captured variables or receiver are not part
// of the props.
func isAnonymous(name string) bool {
	if strings.HasSuffix(name, "-fm") {
		return true
	}
	if i := strings.LastIndexByte(name, '/'); i >= 0 {
		name = name[i+1:]
	}
	parts := strings.Split(name, ".")
	for _, s := range parts[1:] {
		if s == "" {
			continue
		}
		if d, ok := strings.CutPrefix(s, "func"); ok && d != "" && allDigits(d) {
			return true
		}
		if allDigits(s) {
			return true
		}
	}
	return false
}

func allDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return s != ""
}

// reportAnon warns, once per call site, about a component node made from
// an anonymous function or a method value.
func (t *Tree) reportAnon(c *compDesc) {
	a := c.anon
	site := a.stack.site()
	if !t.once("anon:" + site) {
		return
	}
	what := "an anonymous function (" + a.name + "): the variables it captures are not compared with the props, so the component skips its build while they change"
	if strings.HasSuffix(a.name, "-fm") {
		what = "a method value (" + a.name + "): its receiver is not compared with the props, so the component skips its build while the receiver changes"
	}
	t.warnf("tela: %s(...) at %s gets %s. Make the component a named function and pass everything it uses in its props, or use tela.C, which never skips because of props",
		a.api, site, what)
}

// ---------------------------------------------------------------------
// Hook order.

// hookKind is the kind of a hook slot, for the dev-mode order check.
type hookKind uint8

const (
	hookState hookKind = iota + 1 // UseState, UseStateSet, UseStateUpdate
	hookReducer
	hookEffect
	hookLayoutEffect
	hookMemo
	hookCallback
	hookRef
	hookContext
	hookID
	hookValue
	hookElementRef
	hookScroll
	hookVirtual       // the state of a VirtualList (virtual.go)
	hookBounds        // UseBounds (bounds.go)
	hookSpring        // UseSpring (valueanim.go)
	hookTween         // UseTween (valueanim.go)
	hookPresence      // UsePresence (presence.go)
	hookColorScheme   // UseColorScheme (env.go)
	hookReducedMotion // UseReducedMotion (env.go)
	hookMount         // UseMount (effects.go)
	hookOnce          // UseOnce (effects.go)
	hookEffectDo      // UseEffectDo (effects.go)
	hookUpdateEffect  // UseUpdateEffect (effects.go)
	hookInterval      // UseInterval (interval.go)
	hookGo            // UseGo (effects.go)
	hookTheme         // UseTheme (theme.go)
	hookSize          // UseSize (bounds.go)
	hookTimeout       // core.UseTimeout, the Timeout of package aria (interval.go)
	hookDirection     // UseDirection (direction.go)
	hookTimeoutAfter  // tela.UseTimeout(d, f, deps...) (interval.go)
	hookWindow        // UseWindow (window.go)
	hookWindowSpec    // the slot of a tela.Window component (window.go)
	hookHighContrast  // UseHighContrast (env.go)
	hookTextScale     // UseTextScale (env.go)
	hookAccentColor   // UseAccentColor (env.go)
	hookAsync         // UseAsync (async.go)
	hookTexture       // UseTexture (texture.go)
	hookGameInput     // UseGameInput (gameinput.go)
	hookCoarsePointer // UseCoarsePointer (env.go)
	hookAccessKeyCues // core.UseAccessKeyCues, for aria and kit (env.go)
)

// hookNames name the kinds in dev messages and in the hook signatures of
// dev-loop state (ADR-113), so each name is distinct: hookTimeout is not
// "UseTimeout", which is tela.UseTimeout (hookTimeoutAfter); users only
// meet it inside aria's hooks (tooltips, collections, sliders, color pickers).
var hookNames = [...]string{
	hookState:         "UseState",
	hookReducer:       "UseReducer",
	hookEffect:        "UseEffect",
	hookLayoutEffect:  "UseLayoutEffect",
	hookMemo:          "UseMemo",
	hookCallback:      "UseCallback",
	hookRef:           "UseRef",
	hookContext:       "UseContext",
	hookID:            "UseID",
	hookValue:         "UseValue",
	hookElementRef:    "UseElementRef",
	hookScroll:        "UseScroll",
	hookVirtual:       "VirtualList",
	hookBounds:        "UseBounds",
	hookSpring:        "UseSpring",
	hookTween:         "UseTween",
	hookPresence:      "UsePresence",
	hookColorScheme:   "UseColorScheme",
	hookReducedMotion: "UseReducedMotion",
	hookMount:         "UseMount",
	hookOnce:          "UseOnce",
	hookEffectDo:      "UseEffectDo",
	hookUpdateEffect:  "UseUpdateEffect",
	hookInterval:      "UseInterval",
	hookGo:            "UseGo",
	hookTheme:         "UseTheme",
	hookSize:          "UseSize",
	hookTimeout:       "aria's Timeout",
	hookDirection:     "UseDirection",
	hookTimeoutAfter:  "UseTimeout",
	hookWindow:        "UseWindow",
	hookWindowSpec:    "tela.Window",
	hookHighContrast:  "UseHighContrast",
	hookTextScale:     "UseTextScale",
	hookAccentColor:   "UseAccentColor",
	hookAsync:         "UseAsync",
	hookTexture:       "UseTexture",
	hookGameInput:     "UseGameInput",
	hookCoarsePointer: "UseCoarsePointer",
	hookAccessKeyCues: "aria's UseAccessKeyCues",
}

func (k hookKind) String() string { return hookNames[k] }

// hookRecord is what dev mode remembers of a hook slot from the build that
// created it: its kind and where it was called.
type hookRecord struct {
	kind  hookKind
	stack callStack
	where string // stack.site(), resolved on first use
}

// orderAdvice ends every hook-order panic.
const orderAdvice = "Hooks must run in the same order on every build: call them at the top level of the component, never inside conditions, loops or after an early return. Move the conditional part into its own component with tela.C and render that conditionally (h.If)"

// checkHook is the dev-mode order check of hook slot i of el, called
// with the kind the build calls now. The first build records the kind
// and the call site; later builds panic with both call sites when the
// kind differs or the hook is new.
func (t *Tree) checkHook(el *Element, i int, kind hookKind) {
	if i < len(el.hookDev) {
		if r := &el.hookDev[i]; r.kind != kind {
			var now callStack
			now.capture(0)
			panic(fmt.Sprintf("tela: the hook order of %s changed: hook %d is %s at %s in this build, but it was %s at %s when the component first built. %s",
				t.describe(el), i+1, kind, now.site(), r.kind, el.hookSite(i), orderAdvice))
		}
		return
	}
	var r hookRecord
	r.kind = kind
	// One capture serves the call site and the boundary check: from
	// checkHook, 0 is runtime.Callers, 1 checkHook, 2 nextSlot.
	var pcs [boundaryDepth]uintptr
	n := runtime.Callers(2, pcs[:])
	copy(r.stack[:], pcs[:n])
	if el.builds > 1 {
		panic(fmt.Sprintf("tela: %s called %s at %s, a hook its previous builds did not call (they called %d hooks). %s",
			t.describe(el), kind, r.stack.site(), len(el.hookDev), orderAdvice))
	}
	t.checkBoundary(el, kind, pcs[:n])
	el.hookDev = append(el.hookDev, r)
}

// hookSite returns where hook slot i of el was first called, in dev mode.
func (el *Element) hookSite(i int) string {
	if i >= len(el.hookDev) {
		return "an unknown location"
	}
	r := &el.hookDev[i]
	if r.where == "" {
		r.where = r.stack.site()
	}
	return r.where
}

// hookCountPanic reports a build of el that called fewer or more hooks
// (now) than its previous build (before).
func (t *Tree) hookCountPanic(el *Element, now, before int) {
	if t.dev && now < before && now < len(el.hookDev) {
		r := &el.hookDev[now]
		panic(fmt.Sprintf("tela: %s called %d hooks in this build and %d in the previous one: %s at %s was not called. %s",
			t.describe(el), now, before, r.kind, el.hookSite(now), orderAdvice))
	}
	panic(fmt.Sprintf("tela: %s called %d hooks in this build and %d in the previous one; call hooks at the top level of the component, never inside conditions or loops (or move the conditional part into its own component with tela.C)",
		t.describe(el), now, before))
}

// slotMismatch panics because hook slot i of el holds another type of
// hook than the one called now (want, such as "UseState[int]").
func (t *Tree) slotMismatch(el *Element, i int, want string) {
	where := ""
	if t.dev && i < len(el.hookDev) {
		var now callStack
		now.capture(0)
		where = fmt.Sprintf(" (called at %s; the first build called %s at %s)", now.site(), el.hookDev[i].kind, el.hookSite(i))
	}
	panic(fmt.Sprintf("tela: hook %d of %s was %s in the previous build and is %s now%s; hooks must be called in the same order on every build (never inside conditions or loops)",
		i+1, t.describe(el), slotName(el.hooks[i]), want, where))
}

// slotName names the hook that owns a slot value, for messages:
// "UseState[int]".
func slotName(s any) string {
	if e, ok := s.(*effectSlot); ok {
		return e.kind.String()
	}
	if is, ok := s.(*intervalSlot); ok {
		return is.kind().String()
	}
	name := strings.TrimPrefix(fmt.Sprintf("%T", s), "*core.")
	for _, r := range [...][2]string{
		{"stateSlot", "UseState"}, {"reducerSlot", "UseReducer"}, {"memoSlot", "UseMemo"},
		{"onceSlot", "UseOnce"},
		{"cbSlot", "UseCallback"}, {"Ref", "UseRef"}, {"ctxSlot", "UseContext"}, {"idSlot", "UseID"},
		{"Value", "UseValue"}, {"elemRef", "UseElementRef"}, {"vlist", "VirtualList"}, {"boundsFollow", "UseBounds"},
	} {
		if rest, ok := strings.CutPrefix(name, r[0]); ok {
			return r[1] + rest
		}
	}
	return name
}

// ---------------------------------------------------------------------
// Dependencies.

// depsChanged compares the dependencies of hook slot i of el with those
// of its previous build: no dependencies means changed (run on every
// build); a different count is changed (reported in dev mode); otherwise
// the values are compared with ==. A value that is not comparable (a
// func, a slice, a map, or a struct or interface holding one) is changed
// and reported once per call site in dev mode. It never panics.
func (t *Tree) depsChanged(el *Element, i int, old, deps []any) bool {
	if len(old) != len(deps) {
		if t.dev && t.once("deps-count:"+el.hookSite(i)) {
			t.warnf("tela: %s at %s got %d dependencies in this build and %d in the previous one, so it counts as changed; pass the same dependencies on every build (none runs it on every build; tela.UseMount and tela.UseOnce run once)",
				el.hookDev[i].kind, el.hookSite(i), len(deps), len(old))
		}
		return true
	}
	if len(deps) == 0 {
		return true
	}
	changed := false
	for k, d := range deps {
		if ty := reflect.TypeOf(d); ty != nil && !ty.Comparable() {
			t.reportDep(el, i, k, ty)
			changed = true
			continue
		}
		eq, ok := cmpEqual(old[k], d)
		if !ok {
			t.reportDep(el, i, k, reflect.TypeOf(d))
			changed = true
		} else if !eq {
			changed = true
		}
	}
	return changed
}

// checkDeps reports, in dev mode, the dependencies of a new hook slot
// that are not comparable.
func (t *Tree) checkDeps(el *Element, i int, deps []any) {
	if !t.dev {
		return
	}
	for k, d := range deps {
		if ty := reflect.TypeOf(d); ty != nil && !ty.Comparable() {
			t.reportDep(el, i, k, ty)
		}
	}
}

// checkNilDeps panics, in dev mode, for a new hook slot whose dependency
// list is a single nil (ADR-097): React reads a null list as "after every
// render" and Tela used to read it as "only on mount", so it is rejected
// with the fix, tela.Once, UseMount or UseOnce. Outside dev mode nil keeps
// meaning "only on mount". UseUpdateEffect with Once never runs, which is
// a warning.
func (t *Tree) checkNilDeps(el *Element, i int, kind hookKind, deps []any) {
	if !t.dev || len(deps) != 1 {
		return
	}
	if kind == hookUpdateEffect && deps[0] == any(Once) {
		site := el.hookSite(i)
		if t.once("once-deps:" + site) {
			t.warnf("tela: UseUpdateEffect(f, tela.Once) at %s never runs: it skips the first build, and tela.Once never changes; pass the values it depends on, or use tela.UseMount for a run on mount", site)
		}
		return
	}
	if deps[0] != nil {
		return
	}
	site := el.hookSite(i)
	var advice string
	switch kind {
	case hookEffect:
		advice = "use tela.UseMount(f), or tela.UseEffect(f, tela.Once), for an effect that runs once, on mount, with its cleanup on unmount"
	case hookEffectDo:
		advice = "use tela.UseEffectDo(f, tela.Once) to run f once, on mount"
	case hookMemo:
		advice = "use tela.UseOnce(f), or tela.UseMemo(f, tela.Once), for a value computed once, on the first build"
	case hookUpdateEffect:
		advice = "pass the values it depends on (UseUpdateEffect skips the first build, so a mount-only dependency never runs it)"
	default:
		advice = fmt.Sprintf("use tela.%s(f, tela.Once) for one run on mount", kind)
	}
	panic(fmt.Sprintf("tela: %s(f, nil) at %s: nil is not a dependency list (React reads a null list as \"after every render\"; Tela used to read it as \"only on mount\"); %s",
		kind, site, advice))
}

// reportDep warns, once per call site, about dependency k of hook slot i
// of el, which cannot be compared.
func (t *Tree) reportDep(el *Element, i, k int, ty reflect.Type) {
	if !t.dev || !t.once("dep:"+el.hookSite(i)) {
		return
	}
	t.warnf("tela: dependency %d of %s at %s is a %v, which cannot be compared with ==, so it counts as changed on every build. Use tela.UseCallback for a function, and an ID or a comparable value (a string, a number, a struct of those) for the rest",
		k+1, el.hookDev[i].kind, el.hookSite(i), ty)
}

// cmpEqual compares a and b with ==; ok is false when == panicked (their
// dynamic type is not comparable).
func cmpEqual(a, b any) (eq, ok bool) {
	defer func() {
		if recover() != nil {
			eq, ok = false, false
		}
	}()
	return a == b, true
}
