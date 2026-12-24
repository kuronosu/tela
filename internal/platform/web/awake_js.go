package web

import (
	"syscall/js"

	"github.com/kuronosu/tela/internal/platform"
)

var _ platform.AwakeDesktop = (*desktop)(nil)

// awake is the page's wake lock. The browser takes it away while nobody sees the
// page, or for a low battery, and gives it to one that is seen only: so it is
// asked for again when the page is shown.
type awake struct {
	api    js.Value
	ls     listeners
	lock   js.Value // a WakeLockSentinel, undefined before the first
	asking bool
	on     bool
}

// KeepAwake: see platform.AwakeDesktop.
func (d *desktop) KeepAwake(on bool, _ string, _ func(error)) error {
	if !on {
		if d.awakeEnd != nil {
			d.awakeEnd()
		}
		return nil
	}
	if d.awakeEnd != nil {
		return nil
	}
	api := global.Get("navigator").Get("wakeLock")
	if !api.Truthy() {
		return platform.ErrUnsupported // an old browser, or a page without https
	}
	a := &awake{api: api, on: true}
	a.ls.on(document, "visibilitychange", func(js.Value) { a.ask() })
	d.awakeEnd = func() {
		d.awakeEnd = nil
		a.on = false
		a.ls.release()
		a.drop()
	}
	a.ask()
	return nil
}

func (a *awake) ask() {
	if !a.on || a.asking || a.held() || document.Get("visibilityState").String() == "hidden" {
		return
	}
	var p js.Value
	if try(func() { p = a.api.Call("request", "screen") }) != nil {
		return // the page's policy: never
	}
	a.asking = true
	await(p, func(lock js.Value, err error) {
		a.asking = false
		if err != nil {
			return // until the page is shown again
		}
		if a.lock = lock; !a.on {
			a.drop()
		}
	})
}

func (a *awake) held() bool { return a.lock.Truthy() && !a.lock.Get("released").Bool() }

func (a *awake) drop() {
	if a.held() {
		_ = try(func() { await(a.lock.Call("release"), func(js.Value, error) {}) })
	}
}
