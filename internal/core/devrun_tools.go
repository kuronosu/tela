//go:build teladev && !js && !android && !ios

package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync/atomic"
	"time"

	"github.com/kuronosu/tela/internal/devloop"
	"github.com/kuronosu/tela/internal/platform/remote"
	"github.com/kuronosu/tela/internal/semantics"
)

// The DevTools side of the child runtime (ADR-299): the handlers of the
// tela.dev.tools.* requests the supervisor relays from its tools socket,
// over the instrumentation of the windows' trees (instrument.go), and the
// pushes of what the instrumentation records: the elements picked, and the
// frame profiles and log entries, batched (devloop.ToolsBatch). The kinds
// and their JSON payloads are devloop's.
//
// Everything runs on the UI thread: the handlers (remote.Backend.Handle),
// the hook after each frame (devToolsFrame) and the flush that a timer
// posts to the main tree.

// devTools is the DevTools state of the child; UI thread only.
var devTools struct {
	h  *Host
	rb *remote.Backend
	on bool
	// frames and logs are the last frame and log entry pushed per tree;
	// the trees of windows that closed are dropped at the next flush.
	frames map[*Tree]int
	logs   map[*Tree]uint64
	// armed: a flush is due (its timer runs); last is when the last one
	// ran.
	armed bool
	last  time.Time
	// gen counts the times the instrumentation turned on, so a flush
	// armed before it turned off and on again does nothing.
	gen int
}

// devToolsAttached asks the supervisor whether a client of its tools
// socket holds the instrumentation (devloop.KindToolsStart), before the
// first build: a reload's new child then starts with it on. An older
// supervisor, or no answer, means no.
func devToolsAttached(rb *remote.Backend) bool {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	b, err := rb.Request(ctx, devloop.KindToolsStart, nil)
	if err != nil {
		return false
	}
	var r struct {
		On bool `json:"on"`
	}
	return json.Unmarshal(b, &r) == nil && r.On
}

// devToolsRegister registers the tools handlers on the connection to the
// supervisor. A child that started instrumented (devToolsAttached) pushes
// its frames and logs from the start.
func devToolsRegister(rb *remote.Backend, h *Host) {
	devTools.h, devTools.rb = h, rb
	logged := devToolsLogged(h)
	insLogAdded.Store(&logged)
	if h.tree.Instrumented() {
		devTools.on = true
		devTools.frames = map[*Tree]int{}
		devTools.logs = map[*Tree]uint64{}
	}
	handle := func(kind string, needOn bool, fn func(h *Host, t *Tree, p devloop.ToolsParams) (any, error)) {
		rb.Handle(kind, func(payload []byte) ([]byte, error) {
			var p devloop.ToolsParams
			if len(payload) > 0 {
				if err := json.Unmarshal(payload, &p); err != nil {
					return nil, fmt.Errorf("bad parameters: %v", err)
				}
			}
			if needOn && !devTools.on {
				return nil, fmt.Errorf("the instrumentation is off")
			}
			var t *Tree
			if kind != devloop.KindToolsInstrument && kind != devloop.KindToolsLogs {
				var err error
				if t, err = devToolsTree(h, p.Window); err != nil {
					return nil, err
				}
			}
			res, err := fn(h, t, p)
			if err != nil {
				return nil, err
			}
			return json.Marshal(res)
		})
	}
	handle(devloop.KindToolsInstrument, false, devToolsInstrument)
	handle(devloop.KindToolsElements, true, func(_ *Host, t *Tree, p devloop.ToolsParams) (any, error) {
		if p.Diff && !p.Detail {
			return t.ElementsSince(p.Version), nil
		}
		els := t.Elements(p.Detail)
		if els == nil {
			els = []ElementInfo{}
		}
		return map[string]any{"elements": els}, nil
	})
	handle(devloop.KindToolsElement, true, func(_ *Host, t *Tree, p devloop.ToolsParams) (any, error) {
		info, ok := t.Element(ElementID(p.ID))
		if !ok {
			return nil, devToolsNoElement(p)
		}
		return info, nil
	})
	handle(devloop.KindToolsInspect, true, func(_ *Host, t *Tree, p devloop.ToolsParams) (any, error) {
		depth := -1
		if p.Depth != nil {
			depth = *p.Depth
		}
		if p.ID != 0 && !t.HasElement(ElementID(p.ID)) {
			return nil, devToolsNoElement(p)
		}
		n, err := t.InspectDepth(ElementID(p.ID), depth)
		return n.JSON(), err
	})
	handle(devloop.KindToolsSemantics, true, func(_ *Host, t *Tree, _ devloop.ToolsParams) (any, error) {
		yaml, ids, texts := semantics.SnapshotTexts(t.Semantics())
		nodes := make([]uint64, len(ids))
		els := make([]uint64, len(ids))
		srcs := make([]string, len(ids))
		// parts are, per text line that joins texts of several elements,
		// those texts: a tool acts on the one it was asked for.
		parts := map[int][]devloop.ToolsTextPart{}
		for i, id := range ids {
			nodes[i] = uint64(id)
			if id != 0 {
				el := t.ElementOfNode(id)
				els[i] = uint64(el)
				srcs[i] = t.AppSite(el).Rel() // "settings.go:42", as the app's working directory shows it
				continue
			}
			var line []devloop.ToolsTextPart
			several := false
			for _, r := range texts[i] {
				var el uint64
				if r.Node != 0 && semantics.NormalizeWhiteSpace(r.Text) != "" {
					el = uint64(t.ElementOfNode(r.Node))
				}
				if el != 0 {
					if els[i] == 0 {
						els[i] = el // the first text a text line shows
					}
					several = several || el != els[i]
				}
				line = append(line, devloop.ToolsTextPart{Element: el, Text: r.Text})
			}
			if several {
				parts[i] = line
			}
		}
		return map[string]any{"yaml": yaml, "nodes": nodes, "elements": els, "srcs": srcs, "parts": parts}, nil
	})
	handle(devloop.KindToolsProfiles, true, func(_ *Host, t *Tree, p devloop.ToolsParams) (any, error) {
		ps := t.FrameProfiles(p.Since)
		if ps == nil {
			ps = []FrameProfile{}
		}
		return map[string]any{"profiles": ps}, nil
	})
	handle(devloop.KindToolsChanging, true, func(_ *Host, t *Tree, _ devloop.ToolsParams) (any, error) {
		return map[string]any{"changing": t.Changing()}, nil
	})
	handle(devloop.KindToolsLogs, true, func(h *Host, _ *Tree, _ devloop.ToolsParams) (any, error) {
		return map[string]any{"logs": devToolsNewLogs(h)}, nil
	})
	handle(devloop.KindToolsPick, true, func(_ *Host, t *Tree, p devloop.ToolsParams) (any, error) {
		if !p.On {
			t.SetPick(false, nil)
			return struct{}{}, nil
		}
		win := devToolsWindowID(t)
		t.SetPick(true, func(id ElementID) {
			msg := map[string]any{"window": win, "id": id}
			if info, ok := t.Element(id); ok && id != 0 {
				msg["element"] = info
			}
			devToolsNotify(devloop.KindToolsPicked, msg)
		})
		return struct{}{}, nil
	})
	handle(devloop.KindToolsHit, true, func(_ *Host, t *Tree, p devloop.ToolsParams) (any, error) {
		id, node, within := t.HitElement(p.X, p.Y, ElementID(p.ID))
		return map[string]any{"id": id, "node": uint64(node), "within": within}, nil
	})
	handle(devloop.KindToolsReveal, true, func(_ *Host, t *Tree, p devloop.ToolsParams) (any, error) {
		vis, moved, err := t.RevealElement(ElementID(p.ID))
		if errors.Is(err, ErrNodeGone) {
			return nil, devToolsNoElement(p)
		}
		if err != nil {
			return nil, err
		}
		res := map[string]any{"moved": moved}
		if !vis.Empty() {
			res["visible"] = vis
			if !moved {
				if pt, ok := t.ActionPoint(ElementID(p.ID), vis); ok {
					res["point"] = pt
				}
			}
		}
		return res, nil
	})
	handle(devloop.KindToolsHighlight, true, func(_ *Host, t *Tree, p devloop.ToolsParams) (any, error) {
		if p.ID != 0 && !t.HasElement(ElementID(p.ID)) {
			return nil, devToolsNoElement(p)
		}
		t.Highlight(ElementID(p.ID))
		return struct{}{}, nil
	})
}

func devToolsNoElement(p devloop.ToolsParams) error {
	return fmt.Errorf("no element %d in window %d (it unmounted, or the IDs started again with a reload)", p.ID, p.Window)
}

// devToolsInstrument turns the instrumentation of every window on or off.
func devToolsInstrument(h *Host, _ *Tree, p devloop.ToolsParams) (any, error) {
	if p.On != devTools.on {
		h.SetInstrument(p.On)
		devTools.on = p.On
		devTools.gen++
		devTools.frames = map[*Tree]int{}
		devTools.logs = map[*Tree]uint64{}
		devTools.armed = false
	}
	return map[string]any{"on": devTools.on}, nil
}

// devToolsTree returns the tree of the window with remote ID id, the main
// window's for 0.
func devToolsTree(h *Host, id uint32) (*Tree, error) {
	if id == 0 {
		return h.tree, nil
	}
	for _, v := range h.views {
		if rw, ok := v.win.(*remote.Window); ok && rw.ID() == id {
			return v.tree, nil
		}
	}
	return nil, fmt.Errorf("no window %d", id)
}

// devToolsWindowID returns the remote ID of the window of tree t (0 if it
// has none).
func devToolsWindowID(t *Tree) uint32 {
	for _, v := range devTools.h.views {
		if v.tree == t {
			if rw, ok := v.win.(*remote.Window); ok {
				return rw.ID()
			}
		}
	}
	return 0
}

// devToolsNotify pushes a notification to the supervisor.
func devToolsNotify(kind string, msg any) {
	b, err := json.Marshal(msg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "tela dev: %s: %v\n", kind, err)
		return
	}
	devTools.rb.Notify(kind, b)
}

// devToolsLogPosted is set while a log entry's arming (devToolsLogged) is
// on its way to the UI thread, so a burst of entries posts once.
var devToolsLogPosted atomic.Bool

// devToolsLogged is core's insLogAdded in a tela dev child: an entry was
// logged on any goroutine, maybe while the app is idle, when no frame
// will come to push it, so the push is armed from the UI thread. It
// posts from a goroutine of its own: the caller may hold the tree's lock,
// which enqueue takes.
func devToolsLogged(h *Host) func(*Tree) {
	return func(*Tree) {
		if !devToolsLogPosted.CompareAndSwap(false, true) {
			return
		}
		go h.tree.enqueue(update{post: func() {
			devToolsLogPosted.Store(false)
			devToolsFrame(h)
		}})
	}
}

// devToolsFrame runs after each frame of an instrumented window, and
// after an entry was logged (devToolsLogged): the frames recorded and the
// log entries are pushed at most every devloop.ToolsBatch, from a flush
// posted to the main tree. UI thread.
func devToolsFrame(h *Host) {
	if !devTools.on || devTools.armed || devTools.rb == nil {
		return
	}
	devTools.armed = true
	gen := devTools.gen
	delay := max(devloop.ToolsBatch-time.Since(devTools.last), 0)
	time.AfterFunc(delay, func() {
		h.tree.enqueue(update{post: func() {
			if devTools.gen == gen && devTools.armed {
				devToolsFlush(h)
			}
		}})
	})
}

// devToolsFlush pushes the frames recorded and the log entries since the
// last push.
func devToolsFlush(h *Host) {
	// The flush runs as a post inside the next frame's input span: its
	// marshal and writes are the tools' work, not the app's.
	if ins := h.mainIns(); ins != nil {
		d := ins.prof.spanBegin(phaseNone)
		defer ins.prof.spanEnd(d)
	}
	devTools.armed = false
	devTools.last = time.Now()
	devToolsPrune(h)
	for _, v := range h.views {
		t := v.tree
		ps := t.FrameProfiles(devTools.frames[t])
		if len(ps) == 0 {
			continue
		}
		devTools.frames[t] = ps[len(ps)-1].Frame
		devToolsNotify(devloop.KindToolsFrames, map[string]any{"window": devToolsWindowID(t), "profiles": ps})
	}
	for _, b := range devToolsNewLogs(h) {
		devToolsNotify(devloop.KindToolsLogs, b)
	}
}

// devToolsPrune drops the entries of the trees whose window closed.
func devToolsPrune(h *Host) {
	open := func(t *Tree) bool {
		for _, v := range h.views {
			if v.tree == t {
				return true
			}
		}
		return false
	}
	for t := range devTools.frames {
		if !open(t) {
			delete(devTools.frames, t)
		}
	}
	for t := range devTools.logs {
		if !open(t) {
			delete(devTools.logs, t)
		}
	}
}

// devToolsNewLogs returns the log entries of every window not pushed yet,
// and counts them as pushed.
func devToolsNewLogs(h *Host) []devloop.ToolsLogBatch {
	out := []devloop.ToolsLogBatch{}
	for _, v := range h.views {
		t := v.tree
		es := t.Logs(devTools.logs[t])
		if len(es) == 0 {
			continue
		}
		devTools.logs[t] = es[len(es)-1].Seq
		b := devloop.ToolsLogBatch{Window: devToolsWindowID(t)}
		for _, e := range es {
			raw, err := json.Marshal(e)
			if err == nil {
				b.Entries = append(b.Entries, raw)
			}
		}
		out = append(out, b)
	}
	return out
}

// mainIns is the main tree's instrumentation, nil when there is none.
func (h *Host) mainIns() *instrument {
	if h.tree == nil {
		return nil
	}
	return h.tree.ins
}
