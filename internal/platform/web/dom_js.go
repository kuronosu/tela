package web

import (
	"fmt"
	"math"
	"strconv"
	"syscall/js"
)

// Small helpers over syscall/js. A call into JavaScript costs a fraction of
// a microsecond plus the decoding of its strings, so what runs per event
// keeps its values.

var (
	global   = js.Global()
	document = global.Get("document")
	undef    = js.Undefined()
)

// props makes a JavaScript object.
func props(kv ...any) js.Value {
	o := global.Get("Object").New()
	for i := 0; i < len(kv); i += 2 {
		o.Set(kv[i].(string), kv[i+1])
	}
	return o
}

// element makes a DOM element with CSS properties. They are set one by one
// on its style object, which a page's Content-Security-Policy allows without
// 'unsafe-inline'.
func element(tag string, css ...string) js.Value {
	el := document.Call("createElement", tag)
	setCSS(el, css...)
	return el
}

func setCSS(el js.Value, css ...string) {
	st := el.Get("style")
	for i := 0; i < len(css); i += 2 {
		st.Call("setProperty", css[i], css[i+1])
	}
}

func px(v float64) string {
	return strconv.FormatFloat(math.Round(v*1000)/1000, 'f', -1, 64) + "px"
}

// try runs f and returns the JavaScript exception it threw, or nil. Other
// panics go on.
func try(f func()) (err error) {
	defer func() {
		switch r := recover().(type) {
		case nil:
		case js.Error:
			err = r
		case *js.ValueError: // a method the browser does not have
			err = r
		default:
			panic(r)
		}
	}()
	f()
	return nil
}

// jsError turns what a promise was rejected with into an error.
func jsError(v js.Value) error {
	if v.Type() == js.TypeObject {
		return js.Error{Value: v}
	}
	return fmt.Errorf("javascript: %s", v.String())
}

// await calls done, from a callback of the browser's loop, when promise
// settles.
func await(promise js.Value, done func(v js.Value, err error)) {
	var ok, bad js.Func
	end := func() { ok.Release(); bad.Release() }
	ok = js.FuncOf(func(_ js.Value, args []js.Value) any {
		defer end()
		v := undef
		if len(args) > 0 {
			v = args[0]
		}
		done(v, nil)
		return nil
	})
	bad = js.FuncOf(func(_ js.Value, args []js.Value) any {
		defer end()
		done(undef, jsError(args[0]))
		return nil
	})
	promise.Call("then", ok, bad)
}

// listeners are the event listeners of a window or of the backend, removed
// with it.
type listeners struct{ list []listener }

type listener struct {
	target js.Value
	event  string
	f      js.Func
	opts   js.Value
}

// on calls f with target's events. Listeners are not passive: some prevent
// the default action.
func (l *listeners) on(target js.Value, event string, f func(e js.Value)) {
	l.add(target, event, f, false)
}

// capture is on for an event that does not bubble, of the elements in target
// too.
func (l *listeners) capture(target js.Value, event string, f func(e js.Value)) {
	l.add(target, event, f, true)
}

func (l *listeners) add(target js.Value, event string, f func(e js.Value), capture bool) {
	fn := js.FuncOf(func(_ js.Value, args []js.Value) any {
		e := undef
		if len(args) > 0 {
			e = args[0]
		}
		f(e)
		return nil
	})
	opts := props("passive", false, "capture", capture)
	target.Call("addEventListener", event, fn, opts)
	l.list = append(l.list, listener{target, event, fn, opts})
}

func (l *listeners) release() {
	for _, x := range l.list {
		x.target.Call("removeEventListener", x.event, x.f, x.opts)
		x.f.Release()
	}
	l.list = nil
}

// number returns v as a float64, or or when it is not a number.
func number(v js.Value, or float64) float64 {
	if v.Type() == js.TypeNumber {
		return v.Float()
	}
	return or
}

// toBytes copies an ArrayBuffer or a view of one.
func toBytes(v js.Value) []byte {
	a := global.Get("Uint8Array").New(v)
	b := make([]byte, a.Get("length").Int())
	js.CopyBytesToGo(b, a)
	return b
}

func fromBytes(b []byte) js.Value {
	a := global.Get("Uint8Array").New(len(b))
	js.CopyBytesToJS(a, b)
	return a
}
