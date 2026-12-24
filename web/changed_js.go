//go:build js

package web

import (
	"strconv"
	"strings"
	"syscall/js"
	"time"
)

// What changed is noted in the tab's sessionStorage, which a reload keeps: the
// browser's HTTP cache may have answers from before it for as long as their
// MaxAge, and those are then asked of the server (ADR-362).

const changedKey = "tela:changed:"

var noteChanged = func(name string) {
	defer func() { _ = recover() }() // a browser that keeps nothing throws
	js.Global().Get("sessionStorage").Call("setItem", changedKey+name, strconv.FormatInt(time.Now().UnixMilli(), 10))
}

// changedBefore returns how long ago each function changed, "" for all.
var changedBefore = func() (out map[string]time.Duration) {
	defer func() { _ = recover() }()
	s := js.Global().Get("sessionStorage")
	out = map[string]time.Duration{}
	for i := range s.Get("length").Int() {
		key := s.Call("key", i).String()
		name, ok := strings.CutPrefix(key, changedKey)
		if !ok {
			continue
		}
		if at, err := strconv.ParseInt(s.Call("getItem", key).String(), 10, 64); err == nil {
			out[name] = max(0, time.Since(time.UnixMilli(at)))
		}
	}
	return out
}
