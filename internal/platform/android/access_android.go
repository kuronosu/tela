//go:build android && cgobindings

package android

import "C"

import (
	"fmt"
	"sync"
	"unicode/utf16"
	"unsafe"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/internal/reader"
)

// TalkBack (ADR-389). The view of the Activity has a tree of virtual views
// (Access.java, an AccessibilityNodeProvider), one for each stop and group of
// package reader. TalkBack asks for them on Android's main thread, which
// answers from the last tree without waiting for the UI thread; what it does
// goes to the app as events, and what changes comes back as Android's.

// accessShared is what both threads use.
type accessShared struct {
	sync.Mutex
	accessState
	events []record // for Android, the oldest first
}

// accessBridge is the UI thread's.
type accessBridge struct {
	wanted, on bool
	tree       *platform.AccessTree
}

// wantAccess follows the services of accessibility: TalkBack, a switch, a test.
func (b *Backend) wantAccess(on bool) {
	b.access.wanted = on
	b.syncAccess()
}

// syncAccess tells the window, once it has a size, whether somebody reads it.
func (b *Backend) syncAccess() {
	a := &b.access
	w := b.window()
	if w == nil || b.metrics.Scale == 0 || a.on == a.wanted {
		return
	}
	a.on = a.wanted
	if !a.on {
		b.dropAccess()
	}
	b.loop.Enqueue(w, platform.AccessibilityEvent{Active: a.on})
}

// dropAccess forgets the tree.
func (b *Backend) dropAccess() {
	b.access.on, b.access.tree = false, nil
	h := &host.access
	h.Lock()
	h.accessState = accessState{words: h.words, ids: virtualIDs{last: h.ids.last}}
	h.events = nil
	h.Unlock()
}

// SetAccessibility: see platform.Window.
func (w *Window) SetAccessibility(u platform.AccessUpdate) {
	platform.CheckAccessUpdate(&u)
	a := &w.b.access
	if w.Closed() || !a.on {
		return
	}
	tree, _, err := a.tree.Apply(&u)
	if err != nil {
		panic(fmt.Sprintf("android: SetAccessibility: %v", err))
	}
	a.tree = tree
	view := reader.New(tree)
	h := &host.access
	h.Lock()
	old := h.view
	h.view, h.scale = view, w.b.metrics.Scale
	for _, e := range h.accessEvents(old, u.Announcements) {
		h.queue(e)
	}
	h.ids.keep(view)
	if view.Entry(h.at) == nil {
		h.at = 0
	}
	h.Unlock()
	host.ask(flagAccess, 0)
}

// queue leaves an event for Android: of those that say that the nodes changed,
// one is enough. An Activity that is not there takes none, and needs none.
func (h *accessShared) queue(e record) {
	const most = 100
	changed := func(e record) bool { return e[1] == accessEventChanged }
	if changed(e) && len(h.events) > 0 && changed(h.events[0]) {
		return
	}
	if len(h.events) >= most {
		h.events = nil
	}
	if h.events = append(h.events, e); changed(e) {
		h.events[0], h.events[len(h.events)-1] = e, h.events[0]
	}
}

// act does what TalkBack asked for.
func (b *Backend) act(e platform.AccessActionEvent) {
	w := b.window()
	if w == nil || !b.access.on {
		return
	}
	b.loop.Enqueue(w, e)
	if e.Action == platform.AccessActionFocus {
		// The field may have the focus already, without the keyboard.
		b.loop.Post(func() {
			if w.text != nil {
				host.ask(flagShowKeys, flagHideKeys)
			}
		})
	}
}

// Java_dev_telaui_Shim_access tells whether a service of accessibility is on.
//
//export Java_dev_telaui_Shim_access
func Java_dev_telaui_Shim_access(env, class unsafe.Pointer, on int32) {
	host.post(func(b *Backend) { b.wantAccess(on != 0) })
}

// give leaves a record for Shim.receive, and returns its length.
func (h *hostState) give(r record) int32 {
	h.out = r
	return int32(len(r))
}

// Java_dev_telaui_Shim_accessNode gives the record of a virtual view, 0 units
// when there is none. View 0 is the one that has them all.
//
//export Java_dev_telaui_Shim_accessNode
func Java_dev_telaui_Shim_accessNode(env, class unsafe.Pointer, id int32) int32 {
	host.access.Lock()
	defer host.access.Unlock()
	return host.give(host.access.record(id))
}

// Java_dev_telaui_Shim_accessHit is the virtual view at a pixel, or 0.
//
//export Java_dev_telaui_Shim_accessHit
func Java_dev_telaui_Shim_accessHit(env, class unsafe.Pointer, x, y float32) int32 {
	h := &host.access
	h.Lock()
	defer h.Unlock()
	if h.view == nil {
		return 0
	}
	if e := h.view.Hit(x/float32(h.scale), y/float32(h.scale)); e != nil {
		return h.ids.id(e.ID)
	}
	return 0
}

// Java_dev_telaui_Shim_accessFocus is the virtual view with the keyboard's
// focus, or 0.
//
//export Java_dev_telaui_Shim_accessFocus
func Java_dev_telaui_Shim_accessFocus(env, class unsafe.Pointer) int32 {
	h := &host.access
	h.Lock()
	defer h.Unlock()
	if h.view != nil {
		if e := h.view.Focus(); e != nil {
			return h.ids.id(e.ID)
		}
	}
	return 0
}

// Java_dev_telaui_Shim_accessAt has the virtual view that TalkBack is at, or 0.
//
//export Java_dev_telaui_Shim_accessAt
func Java_dev_telaui_Shim_accessAt(env, class unsafe.Pointer, id int32) {
	h := &host.access
	h.Lock()
	defer h.Unlock()
	h.at = h.ids.node[id]
}

// Java_dev_telaui_Shim_accessDo is an action of TalkBack, after the units of
// the text it writes, if any. a and b are the selection, the bits of the
// number, or the granularity of a movement and whether it selects. It returns 0
// when the view does not do it.
//
//export Java_dev_telaui_Shim_accessDo
func Java_dev_telaui_Shim_accessDo(env, class unsafe.Pointer, id, action, a, b int32) int32 {
	text := platform.SanitizeIMEText(string(utf16.Decode(host.taken16())))
	h := &host.access
	h.Lock()
	defer h.Unlock()
	e := h.entry(id)
	if e == nil || e.Node == nil {
		return 0
	}
	switch action {
	case actDismiss:
		host.post(func(b *Backend) {
			if b.window() != nil {
				b.press(platform.CodeEscape, platform.KeyEscape)
			}
		})
		return 1
	case actNextText, actPreviousText:
		ev, moved, ok := h.move(id, e, action, a, b != 0)
		if !ok {
			return 0
		}
		h.queue(moved)
		host.post(func(b *Backend) { b.act(ev) })
		host.ask(flagAccess, 0)
		return 1
	}
	ev, ok := h.request(e, action, a, b, text)
	if !ok {
		return 0
	}
	host.post(func(b *Backend) { b.act(ev) })
	return 1
}

// Java_dev_telaui_Shim_accessEvent gives the next event, 0 units when there is
// none left.
//
//export Java_dev_telaui_Shim_accessEvent
func Java_dev_telaui_Shim_accessEvent(env, class unsafe.Pointer) int32 {
	h := &host.access
	h.Lock()
	defer h.Unlock()
	if len(h.events) == 0 {
		return 0
	}
	r := h.events[0]
	h.events = h.events[1:]
	return host.give(r)
}
