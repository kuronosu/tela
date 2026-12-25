package remote

import (
	"math/rand"
	"reflect"
	"sync"
	"testing"
	"testing/quick"
	"unicode/utf8"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/headless"
	"github.com/kuronosu/tela/internal/platform/platformtest"
)

// TestAccessUpdateRoundTrip: an update with every field set, and random
// ones, survive the wire (a field added to AccessNode but not to its
// encoding fails here).
func TestAccessUpdateRoundTrip(t *testing.T) {
	trip := func(u platform.AccessUpdate) platform.AccessUpdate {
		t.Helper()
		e := newMsg(msgSetAccessibility)
		e.accessUpdate(&u)
		b := e.bytes()
		d := &dec{b: b[5:]}
		got := d.accessUpdate()
		if err := d.end(); err != nil {
			t.Fatalf("decode: %v", err)
		}
		return got
	}
	full := platform.AccessUpdate{Root: 1, Focus: 3, Nodes: []platform.AccessNode{
		{ID: 1, Kind: platform.AccessRoot, Children: []platform.AccessID{3}},
		{ID: 3, Role: "slider", Name: "Volume", Description: "d", Value: "40", Text: "t", URL: "u", Placeholder: "p", KeyShortcuts: "Control+V", AutomationID: "volume", Language: "es",
			Range:  platform.AccessRange{Now: 40, Min: -1.5, Max: 100, HasNow: true, HasMin: true, HasMax: true},
			States: platform.AccessFocused | platform.AccessInline, Checked: platform.ToggleMixed, Pressed: platform.ToggleTrue,
			Selected: platform.ToggleFalse, Expanded: platform.ToggleTrue, Actions: platform.AccessActionsOf(platform.AccessActionIncrement),
			Level: 2, PosInSet: 3, SetSize: -1, RowCount: 7, RowIndex: 2, Sort: "ascending", Current: "page", HasPopup: "menu",
			Orientation: "vertical", AutoComplete: "both", Live: "assertive", LiveRoot: 3, Controls: 9, ActiveDescendant: 10,
			LabelledBy: []platform.AccessID{4, 5}, DescribedBy: 6, ErrorMessage: 7,
			Selection: platform.AccessSelection{Anchor: 4, Focus: 1}, HasSelection: true,
			Scroll: platform.AccessScroll{X: 1, Y: 2, ViewW: 3, ViewH: 4, ContentW: 5, ContentH: 6}, Bounds: platform.Rect{X: -3, Y: 4.5, W: 10, H: 20},
			Scroller: 1, Origin: platform.Point{X: -1.5, Y: 7}},
	}, Announcements: []platform.Announcement{{Text: "Saved", Assertive: true}, {Text: "Polite"}}}
	if got := trip(full); !reflect.DeepEqual(got, full) {
		t.Errorf("round trip\n got %+v\nwant %+v", got, full)
	}
	r := rand.New(rand.NewSource(2))
	for range 100 {
		u := randomAccessUpdate(r)
		got := trip(u)
		if len(got.Nodes) != len(u.Nodes) {
			t.Fatalf("%d nodes, want %d", len(got.Nodes), len(u.Nodes))
		}
		for i := range u.Nodes {
			if a, b := got.Nodes[i].Layout, u.Nodes[i].Layout; !a.Equal(b) {
				t.Fatalf("layout %+v, want %+v", a.Lines(), b.Lines())
			}
			got.Nodes[i].Layout, u.Nodes[i].Layout = nil, nil
		}
		if !reflect.DeepEqual(got, u) {
			t.Fatalf("random round trip\n got %+v\nwant %+v", got, u)
		}
	}
	// Lines that do not cover their text fail.
	bad := full
	bad.Nodes = []platform.AccessNode{{ID: 1, Kind: platform.AccessText, Text: "ab",
		Layout: platform.FixedAccessText([]platform.AccessLine{{End: 1}}, [][]platform.AccessChar{{{End: 1}}})}}
	m := newMsg(msgSetAccessibility)
	m.accessUpdate(&bad)
	db := &dec{b: m.bytes()[5:]}
	if db.accessUpdate(); db.end() == nil {
		t.Error("a layout shorter than its text decoded")
	}
	// A count the message cannot hold fails instead of allocating.
	e := newMsg(msgSetAccessibility)
	e.u64(1)
	e.u64(1)
	e.u32(1 << 21)
	b := e.bytes()
	d := &dec{b: b[5:]}
	d.accessUpdate()
	if d.end() == nil {
		t.Error("a corrupt node count decoded")
	}
}

// accessUpdate is a small tree: a root with buttons named names, IDs from
// 2, in its content.
func accessUpdate(names ...string) platform.AccessUpdate {
	u := platform.AccessUpdate{Root: 1, Focus: 1, Nodes: []platform.AccessNode{{ID: 1, Kind: platform.AccessRoot}}}
	for i, n := range names {
		id := platform.AccessID(i + 2)
		u.Nodes[0].Children = append(u.Nodes[0].Children, id)
		u.Nodes = append(u.Nodes, platform.AccessNode{ID: id, Role: "button", Name: n, Scroller: 1})
	}
	return u
}

// TestAccessibilityForwarded: the host's bridge activation reaches the
// active child, its updates reach the real window with the child's
// serial in their IDs, actions come back with the child's IDs; a reload
// is activated at its promotion and takes the tree over, and the outgoing
// build's updates and the actions on its nodes that are gone are dropped.
func TestAccessibilityForwarded(t *testing.T) {
	release, started := make(chan struct{}), make(chan struct{})
	var once sync.Once
	p := newPair(t, HostOptions{Input: func(w platform.Window, e platform.Event) bool {
		if _, ok := e.(platform.ScrollEvent); ok {
			once.Do(func() { close(started); <-release })
			return true
		}
		return false
	}}, headless.Options{})
	a := p.dial("a").start()
	wa := a.newWindow(platform.WindowOptions{Title: "a11y"})
	a.configured()
	hw := p.window(0)
	ca := p.child(0)

	// Updates before the activation are dropped by the host.
	a.ui(func() { wa.SetAccessibility(accessUpdate("Early")) })
	p.roundTrip(a, ca)
	if hw.AccessIgnored() != 0 || len(hw.AccessUpdates()) != 0 {
		t.Errorf("an update before the activation reached the window: %d ignored, %d recorded", hw.AccessIgnored(), len(hw.AccessUpdates()))
	}

	hw.Inject(platform.AccessibilityEvent{Active: true})
	if got := a.waitEvent("the activation", isType[platform.AccessibilityEvent]); got != (platform.AccessibilityEvent{Active: true}) {
		t.Fatalf("got %+v", got)
	}
	// An action before the child sent its tree is dropped. The host's UI
	// thread is held (in Input, by a scroll) while the action is queued,
	// as a loaded machine may hold it: had the child sent its tree then,
	// the host would have handled the tree first and rightly delivered the
	// action ("an action reached a child that had not sent its tree", once
	// in a full run). So the tree goes only once the host has handled the
	// action (settled).
	hw.Inject(platform.ScrollEvent{Pos: platform.Point{X: 1, Y: 1}})
	<-started
	hw.Inject(platform.AccessActionEvent{Node: 1<<accessShift | 2, Action: platform.AccessActionDefault})
	close(release)
	for _, e := range p.settled(a) {
		if isType[platform.AccessActionEvent](e.e) {
			t.Errorf("an action reached a child that had not sent its tree: %+v", e.e)
		}
	}
	a.ui(func() { wa.SetAccessibility(accessUpdate("Save", "Cancel")) })
	waitFor(t, "the tree on the real window", func() bool { return hw.AccessTree() != nil })
	tree := hw.AccessTree()
	const sa = platform.AccessID(1) << accessShift // child a's serial is 1
	if tree.Root() != sa|1 || tree.Len() != 3 {
		t.Fatalf("real window's tree: root %#x, %d nodes", tree.Root(), tree.Len())
	}
	if n, ok := tree.Node(sa | 3); !ok || n.Name != "Cancel" || n.Scroller != sa|1 {
		t.Errorf("node %#x: %+v", sa|3, n)
	}
	for _, e := range p.settled(a) {
		if isType[platform.AccessActionEvent](e.e) {
			t.Errorf("the action dropped before the tree reached the child later: %+v", e.e)
		}
	}
	hw.Inject(platform.AccessActionEvent{Node: sa | 3, Action: platform.AccessActionSetValue, Value: "x"})
	if got := a.waitEvent("the action", isType[platform.AccessActionEvent]); got != (platform.AccessActionEvent{Node: 3, Action: platform.AccessActionSetValue, Value: "x"}) {
		t.Errorf("action %+v", got)
	}

	// A reload: pending, it is not told; at its promotion it is, and its
	// tree takes the old one's place.
	p.ui(p.host.Freeze)
	b := p.dial("b").start()
	wb := b.newWindow(platform.WindowOptions{Title: "a11y"})
	cb := p.child(1)
	b.configured()
	hw.Inject(platform.AccessActionEvent{Node: sa | 2, Action: platform.AccessActionDefault}) // frozen: it waits, for nothing
	b.waitEvent("B's frame", isType[platform.FrameEvent])
	b.presentNow(wb, 1, nil)
	waitChan(t, cb.FirstFrame(), "B's first frame")
	for _, e := range p.settled(b) {
		if isType[platform.AccessibilityEvent](e.e) {
			t.Errorf("a pending child was told about the bridge: %+v", e.e)
		}
	}
	p.promote(cb)
	if got := b.waitEvent("B's activation", isType[platform.AccessibilityEvent]); got != (platform.AccessibilityEvent{Active: true}) {
		t.Fatalf("got %+v", got)
	}
	a.ui(func() { wa.SetAccessibility(accessUpdate("Stale")) }) // detached: dropped
	b.ui(func() { wb.SetAccessibility(accessUpdate("Reloaded")) })
	const sb = platform.AccessID(2) << accessShift
	waitFor(t, "B's tree", func() bool { return hw.AccessTree().Len() == 2 })
	if tree := hw.AccessTree(); tree.Root() != sa|1 {
		t.Errorf("the reload has another root: %#x", tree.Root())
	} else if n, _ := tree.Node(sb | 2); n.Name != "Reloaded" {
		t.Errorf("B's button %+v", n)
	}
	hw.Inject(platform.AccessActionEvent{Node: sa | 2, Action: platform.AccessActionDefault}) // the old build's node
	hw.Inject(platform.AccessActionEvent{Node: sb | 2, Action: platform.AccessActionFocus})
	if got := b.waitEvent("B's action", isType[platform.AccessActionEvent]); got != (platform.AccessActionEvent{Node: 2, Action: platform.AccessActionFocus}) {
		t.Errorf("B's action %+v (the old build's should have been dropped)", got)
	}
	for _, e := range a.take() {
		if isType[platform.AccessActionEvent](e.e) {
			t.Errorf("the outgoing build got an action: %+v", e.e)
		}
	}

	hw.Inject(platform.AccessibilityEvent{Active: false})
	if got := b.waitEvent("B's deactivation", isType[platform.AccessibilityEvent]); got != (platform.AccessibilityEvent{Active: false}) {
		t.Errorf("got %+v", got)
	}
	b.ui(func() { wb.SetAccessibility(accessUpdate("After")) })
	p.roundTrip(b, cb)
	if hw.AccessIgnored() != 0 {
		t.Errorf("%d updates reached an inactive bridge", hw.AccessIgnored())
	}
}

// randomAccessUpdate returns an update with random values in every field of
// its nodes, some with a layout of their text.
func randomAccessUpdate(r *rand.Rand) platform.AccessUpdate {
	value := func(typ reflect.Type) reflect.Value {
		v, ok := quick.Value(typ, r)
		if !ok {
			panic("no random " + typ.String())
		}
		c := reflect.New(typ).Elem()
		c.Set(v)
		nilEmpty(c)
		return c
	}
	var u platform.AccessUpdate
	u.Root, u.Focus = platform.AccessID(r.Uint64()), platform.AccessID(r.Uint64())
	u.Selection = value(reflect.TypeOf(u.Selection)).Interface().(platform.AccessTextRange)
	u.Announcements = value(reflect.TypeOf(u.Announcements)).Interface().([]platform.Announcement)
	for range r.Intn(20) {
		var n platform.AccessNode
		v := reflect.ValueOf(&n).Elem()
		for i := range v.NumField() {
			if f := v.Field(i); f.Type() != reflect.TypeOf(n.Layout) {
				f.Set(value(f.Type())) // Style too, sometimes nil
			}
		}
		if r.Intn(2) == 0 {
			n.Layout = randomLayout(r, &n)
		}
		u.Nodes = append(u.Nodes, n)
	}
	return u
}

// randomLayout returns lines and characters that cover n's text.
func randomLayout(r *rand.Rand, n *platform.AccessNode) *platform.AccessTextLayout {
	left := utf8.RuneCountInString(n.Text)
	if n.HasSelection {
		left = utf8.RuneCountInString(n.Value)
	}
	var lines []platform.AccessLine
	var chars [][]platform.AccessChar
	at := 0
	for len(lines) == 0 || left > 0 {
		ln := platform.AccessLine{Start: at, Continued: r.Intn(2) == 0, Rect: platform.Rect{X: r.Float32(), Y: r.Float32(), W: 100, H: 16}}
		var cs []platform.AccessChar
		for left > 0 && r.Intn(9) > 0 {
			k := 1 + r.Intn(min(left, 3))
			c := platform.AccessChar{Start: at, End: at + k, Rect: platform.Rect{X: r.Float32(), Y: ln.Rect.Y, W: r.Float32(), H: ln.Rect.H}}
			if r.Intn(4) == 0 {
				c.Rect.Y++
			}
			cs = append(cs, c)
			at += k
			left -= k
		}
		ln.End = at
		lines, chars = append(lines, ln), append(chars, cs)
	}
	return platform.FixedAccessText(lines, chars)
}

// BenchmarkAccessNotch writes and reads a wheel notch over a list of 8,600
// nodes, as tela dev does.
func BenchmarkAccessNotch(b *testing.B) {
	l := platformtest.NewAccessList(1428)
	b.ReportAllocs()
	size := 0
	for b.Loop() {
		b.StopTimer()
		u := l.Notch()
		b.StartTimer()
		e := newMsg(msgSetAccessibility)
		e.accessUpdate(&u)
		buf := e.bytes()
		size = len(buf)
		d := &dec{b: buf[5:]}
		d.accessUpdate()
		if err := d.end(); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportMetric(float64(size), "bytes/op")
}
