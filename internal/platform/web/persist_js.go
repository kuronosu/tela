package web

import (
	"strings"
	"syscall/js"
)

// persist asks the browser to keep the app's files, which it may drop when it
// needs room, or in a site that was not used for a while. Firefox asks the user,
// so that is once the app wrote something worth it because of what the user did:
// not at the start, and not for a cache, a log or the place of a window. A page
// asks once: Chromium decides by itself, and may say yes another day.
type persist struct{ watch js.Func }

func (p *persist) init() {
	st := global.Get("navigator").Get("storage")
	if !pageFiles().Truthy() || !st.Truthy() || !st.Get("persist").Truthy() {
		return
	}
	p.watch = js.FuncOf(func(_ js.Value, args []js.Value) any {
		if act := global.Get("navigator").Get("userActivation"); act.Truthy() && act.Get("isActive").Bool() && worthKeeping(args[0].String()) {
			p.release()
			_ = try(func() { await(st.Call("persist"), func(js.Value, error) {}) })
		}
		return nil
	})
	pageFiles().Get("watchers").Call("add", p.watch)
}

func (p *persist) release() {
	if p.watch.Truthy() {
		pageFiles().Get("watchers").Call("delete", p.watch)
		p.watch.Release()
		p.watch = js.Func{}
	}
}

// worthKeeping reports whether a path of the page's file system has something
// the user would miss (desktop's ConfigDir and DataDir, and what the app has
// elsewhere at home).
func worthKeeping(path string) bool {
	rel, ok := strings.CutPrefix(path, "/home/web/")
	return ok && !strings.HasPrefix(rel, ".cache/") && !strings.HasPrefix(rel, ".local/state/")
}
