package core

import (
	"reflect"
	"strconv"
	"strings"
)

// ---------------------------------------------------------------------
// UseCallback.

// cbSlot is the slot of one UseCallback call.
type cbSlot[F any] struct {
	latest F // the latest build's function
	fwd    F // calls latest; made once per slot
}

// Callback is a stable handle on the latest function given to
// UseCallback in one hook slot (React's useEffectEvent, a "latest ref").
// It is a small comparable value, the same on every build of the slot,
// so a props struct holding one stays comparable and tela.CP can skip
// the component that receives it.
type Callback[F any] struct{ s *cbSlot[F] }

// Fn returns the slot's forwarding function: one function of type F,
// the same on every build, that calls the latest function given to
// UseCallback at the time it is called. Call it on the UI thread (event
// handlers and effects run there); from other goroutines, use Post.
func (c Callback[F]) Fn() F {
	if c.s == nil {
		panic("tela: Fn called on a zero Callback; use the Callback returned by tela.UseCallback")
	}
	return c.s.fwd
}

// IsZero reports whether c is the zero Callback, which is not tied to any
// UseCallback slot: Fn panics. A Callback left unset in a props struct,
// or read from a context default without a Provider, is zero.
func (c Callback[F]) IsZero() bool { return c.s == nil }

func (c Callback[F]) zeroHandle() bool { return c.s == nil }

// UseCallback stores fn as the latest function of this hook slot and
// returns the slot's Callback, whose Fn always calls the latest fn. F
// must be a func type. There are no dependencies: the forwarder never
// changes, and what it calls is always the latest build's fn.
func UseCallback[F any](fn F) Callback[F] {
	el, i := nextSlot(hookCallback)
	if s, ok := existingSlotOf[*cbSlot[F], F](el, i, "UseCallback"); ok {
		checkFunc(fn)
		s.latest = fn
		return Callback[F]{s}
	}
	if k := reflect.TypeFor[F]().Kind(); k != reflect.Func {
		panic("tela: UseCallback[" + typeName[F]() + "]: the argument must be a function, such as tela.UseCallback(func(e tela.MouseEvent) { ... }); for other values use tela.UseRef or tela.UseMemo")
	}
	checkFunc(fn)
	s := &cbSlot[F]{latest: fn}
	s.fwd = forwarder(&s.latest)
	el.hooks = append(el.hooks, s)
	return Callback[F]{s}
}

// checkFunc panics when fn is a nil function.
func checkFunc[F any](fn F) {
	if reflect.ValueOf(any(fn)).IsNil() {
		panic("tela: UseCallback(nil): pass the function the Callback calls")
	}
}

// forwarder returns a function of type F that calls *latest: direct
// closures for the common shapes and the event handler types,
// reflect.MakeFunc (which allocates on every call) for the rest.
func forwarder[F any](latest *F) F {
	var f F
	switch p := any(&f).(type) {
	case *func():
		l := any(latest).(*func())
		*p = func() { (*l)() }
	case *func(bool):
		l := any(latest).(*func(bool))
		*p = func(v bool) { (*l)(v) }
	case *func(int):
		l := any(latest).(*func(int))
		*p = func(v int) { (*l)(v) }
	case *func(float32):
		l := any(latest).(*func(float32))
		*p = func(v float32) { (*l)(v) }
	case *func(float64):
		l := any(latest).(*func(float64))
		*p = func(v float64) { (*l)(v) }
	case *func(string):
		l := any(latest).(*func(string))
		*p = func(v string) { (*l)(v) }
	case *func(any):
		l := any(latest).(*func(any))
		*p = func(v any) { (*l)(v) }
	case *func() error:
		l := any(latest).(*func() error)
		*p = func() error { return (*l)() }
	case *func(MouseEvent):
		l := any(latest).(*func(MouseEvent))
		*p = func(e MouseEvent) { (*l)(e) }
	case *func(PointerEvent):
		l := any(latest).(*func(PointerEvent))
		*p = func(e PointerEvent) { (*l)(e) }
	case *func(DragEvent):
		l := any(latest).(*func(DragEvent))
		*p = func(e DragEvent) { (*l)(e) }
	case *func(KeyboardEvent):
		l := any(latest).(*func(KeyboardEvent))
		*p = func(e KeyboardEvent) { (*l)(e) }
	case *func(FocusEvent):
		l := any(latest).(*func(FocusEvent))
		*p = func(e FocusEvent) { (*l)(e) }
	case *func(WheelEvent):
		l := any(latest).(*func(WheelEvent))
		*p = func(e WheelEvent) { (*l)(e) }
	case *func(ScrollEvent):
		l := any(latest).(*func(ScrollEvent))
		*p = func(e ScrollEvent) { (*l)(e) }
	case *func(InputEvent):
		l := any(latest).(*func(InputEvent))
		*p = func(e InputEvent) { (*l)(e) }
	case *func(ChangeEvent):
		l := any(latest).(*func(ChangeEvent))
		*p = func(e ChangeEvent) { (*l)(e) }
	case *func(CompositionEvent):
		l := any(latest).(*func(CompositionEvent))
		*p = func(e CompositionEvent) { (*l)(e) }
	case *func(SelectEvent):
		l := any(latest).(*func(SelectEvent))
		*p = func(e SelectEvent) { (*l)(e) }
	case *func(SubmitEvent):
		l := any(latest).(*func(SubmitEvent))
		*p = func(e SubmitEvent) { (*l)(e) }
	default:
		ty := reflect.TypeFor[F]()
		lv := reflect.ValueOf(latest).Elem()
		variadic := ty.IsVariadic()
		return reflect.MakeFunc(ty, func(args []reflect.Value) []reflect.Value {
			if variadic {
				return lv.CallSlice(args)
			}
			return lv.Call(args)
		}).Interface().(F)
	}
	return f
}

// ---------------------------------------------------------------------
// UseRef.

// Ref is a mutable box that persists across builds: the same pointer on
// every build of its hook slot. Changing Current does not rebuild.
type Ref[T any] struct {
	Current T
}

// UseRef returns the Ref of this hook slot; the first build sets
// Current to initial.
func UseRef[T any](initial T) *Ref[T] {
	el, i := nextSlot(hookRef)
	if r, ok := existingSlotOf[*Ref[T], T](el, i, "UseRef"); ok {
		return r
	}
	r := &Ref[T]{Current: initial}
	el.hooks = append(el.hooks, r)
	if devStateEnabled {
		devSeed(el, i)
	}
	return r
}

// ---------------------------------------------------------------------
// UseID.

// idSlot is the slot of one UseID call.
type idSlot struct{ id string }

// UseID returns a string that identifies this hook slot: the same on
// every build, different from every other UseID of the process. It is
// the Tree's ID prefix (Config.IDPrefix) followed by a counter of the
// Tree's UseID slots in the order they were created, so the same mount
// order gives the same IDs.
func UseID() string {
	el, i := nextSlot(hookID)
	if s, ok := existingSlot[*idSlot](el, i, "UseID"); ok {
		return s.id
	}
	t := el.tree
	s := &idSlot{id: t.idPrefix + strconv.FormatUint(t.idNext, 36)}
	t.idNext++
	el.hooks = append(el.hooks, s)
	return s.id
}

// madeID reports whether id is one of UseID, or made from one, in this window or
// in the ones that it is in: another run may give another.
func (t *Tree) madeID(id string) bool {
	root, _, _ := strings.Cut(t.idPrefix, "-") // childConfig adds to the parent's
	return strings.HasPrefix(id, root+"-")
}
