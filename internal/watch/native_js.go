package watch

import (
	"path/filepath"
	"slices"
	"sync"
	"syscall/js"
)

// pageFiles is the watcher over the files of a page (internal/webdist's
// files.js), which tells every change: this program's and, as it arrives,
// the ones of the app's other tabs.
type pageFiles struct {
	w    *Watcher
	tell js.Func

	mu    sync.Mutex
	roots []string
}

// watchers is the set of functions the page calls with each changed path.
func watchers() js.Value { return js.Global().Get("telaFiles").Get("watchers") }

// newNative returns the page's watcher, or nil for a program without its
// file system (Node), whose files are polled.
func newNative(w *Watcher) (impl, error) {
	if !js.Global().Get("telaFiles").Truthy() {
		return nil, nil
	}
	p := &pageFiles{w: w}
	p.tell = js.FuncOf(func(_ js.Value, args []js.Value) any {
		// Not here: a callback of the browser's must not wait for a lock.
		go p.changed(args[0].String())
		return nil
	})
	watchers().Call("add", p.tell)
	return p, nil
}

func (p *pageFiles) changed(path string) {
	p.mu.Lock()
	roots := p.roots
	p.mu.Unlock()
	if p.w.opts.Flat && slices.Contains(roots, filepath.Dir(path)) || !p.w.opts.Flat && under(path, roots) {
		p.w.changed(path, false)
	}
}

func (p *pageFiles) setRoots(roots []string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.roots = roots
	return nil
}

func (p *pageFiles) close() error {
	watchers().Call("delete", p.tell)
	p.tell.Release()
	return nil
}
