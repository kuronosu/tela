package android

import (
	"slices"
	"testing"
	"unicode/utf16"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/internal/reader"
)

// reads reads a record as Access.java does.
type reads struct {
	t *testing.T
	r record
}

func (r *reads) num() int32 {
	r.t.Helper()
	if len(r.r) < 2 {
		r.t.Fatal("the record ends early")
	}
	v := int32(uint32(r.r[0])<<16 | uint32(r.r[1]))
	r.r = r.r[2:]
	return v
}

func (r *reads) text() string {
	n := r.num()
	s := string(utf16.Decode(r.r[:n]))
	r.r = r.r[n:]
	return s
}

func (r *reads) nums(n int) []int32 {
	var out []int32
	for range n {
		out = append(out, r.num())
	}
	return out
}

func (r *reads) list() []int32 { return r.nums(int(r.num())) }

// form is a page with a list that scrolls, a slider and a field with the focus.
func form(value string, caret int, now float64, scrolled float32) *platform.AccessUpdate {
	acts := platform.AccessActionsOf
	return &platform.AccessUpdate{Root: 1, Focus: 4, Nodes: []platform.AccessNode{
		{ID: 1, Kind: platform.AccessRoot, Bounds: platform.Rect{W: 200, H: 400}, Children: []platform.AccessID{2, 3, 4, 5}},
		{ID: 2, Role: "button", Name: "Guardar", Description: "Todo", Bounds: platform.Rect{X: 10, Y: 20, W: 100, H: 40},
			Actions: acts(platform.AccessActionDefault, platform.AccessActionScrollIntoView)},
		{ID: 3, Role: "slider", Name: "Volumen", Value: "x", Range: platform.AccessRange{Now: now, Max: 10, HasNow: true, HasMax: true},
			Actions: acts(platform.AccessActionIncrement, platform.AccessActionDecrement, platform.AccessActionSetNumber)},
		{ID: 4, Role: "textbox", Name: "Correo", Value: value, HasSelection: true, States: platform.AccessFocused | platform.AccessFocusable,
			Selection: platform.AccessSelection{Anchor: caret, Focus: caret},
			Actions:   acts(platform.AccessActionFocus, platform.AccessActionSetValue, platform.AccessActionSetSelection)},
		{ID: 5, Role: "list", Name: "Filas", States: platform.AccessScrollable, Scroll: platform.AccessScroll{Y: scrolled, ViewW: 200, ViewH: 100, ContentW: 200, ContentH: 300},
			Origin: platform.Point{Y: 200 - scrolled}, Bounds: platform.Rect{Y: 200, W: 200, H: 100}, Children: []platform.AccessID{6}},
		{ID: 6, Role: "listitem", PosInSet: 1, SetSize: 3, Scroller: 5, Bounds: platform.Rect{W: 200, H: 300}, Children: []platform.AccessID{7}},
		{ID: 7, Kind: platform.AccessText, Text: "uno", Scroller: 5, Bounds: platform.Rect{W: 200, H: 20}},
	}}
}

func TestAccessRecord(t *testing.T) {
	s := accessState{scale: 2, view: view(t, form("hola 😀 tú", 6, 5, 0))}
	host := &reads{t, s.record(hostView)}
	kids := host.list()
	if len(kids) != 4 {
		t.Fatalf("kids %v", kids)
	}
	r := &reads{t, s.record(kids[0])}
	if p, k, class := r.num(), r.list(), r.text(); p != hostView || len(k) != 0 || class != classButton {
		t.Errorf("button: %v, %v, %v", p, k, class)
	}
	if b := r.nums(4); !slices.Equal(b, []int32{20, 40, 220, 120}) {
		t.Errorf("bounds %v", b)
	}
	if f := r.num(); f != nodeEnabled|nodeStop|nodeVisible {
		t.Errorf("flags %b", f)
	}
	if label, value, hint := r.text(), r.text(), r.text(); label != "Guardar" || value != "" || hint != "Todo" {
		t.Errorf("texts %q, %q, %q", label, value, hint)
	}
	for range 4 {
		r.text()
	}
	r.nums(11) // the selection, the toggles, the range and the places
	if a := r.list(); !slices.Equal(a, []int32{actShowOnScreen, actClick}) || len(r.r) != 0 {
		t.Errorf("actions %v, and %d units left", a, len(r.r))
	}
	if s.record(99) != nil {
		t.Error("a record of nothing")
	}
}

func TestAccessRequest(t *testing.T) {
	s := accessState{scale: 1, view: view(t, form("hola 😀 tú", 6, 5, 0))}
	for _, tc := range []struct {
		node         platform.AccessID
		action, a, b int32
		text         string
		want         platform.AccessActionEvent
		ok           bool
	}{
		{node: 2, action: actClick, ok: true, want: platform.AccessActionEvent{Action: platform.AccessActionDefault}},
		{node: 2, action: actSetText},
		{node: 3, action: actScrollForward, ok: true, want: platform.AccessActionEvent{Action: platform.AccessActionIncrement}},
		{node: 3, action: actSetProgress, a: 0x40e00000, ok: true, want: platform.AccessActionEvent{Action: platform.AccessActionSetNumber, Number: 7}},
		{node: 4, action: actClick, ok: true, want: platform.AccessActionEvent{Action: platform.AccessActionFocus}},
		{node: 4, action: actSetText, text: "ñ", ok: true, want: platform.AccessActionEvent{Action: platform.AccessActionSetValue, Value: "ñ"}},
		{node: 4, action: actSetSelection, a: 0, b: 7, ok: true, want: platform.AccessActionEvent{Action: platform.AccessActionSetSelection, Selection: platform.AccessSelection{Focus: 6}}},
		{node: 5, action: actScrollForward, ok: true, want: platform.AccessActionEvent{Action: platform.AccessActionScrollBy, DY: 90}},
		{node: 5, action: actScrollBackward},
	} {
		ev, ok := s.request(s.view.Entry(tc.node), tc.action, tc.a, tc.b, tc.text)
		tc.want.Node = tc.node
		if ok != tc.ok || ok && ev != tc.want {
			t.Errorf("node %d, action %d: %+v, %v", tc.node, tc.action, ev, ok)
		}
	}
}

func TestAccessMove(t *testing.T) {
	s := accessState{scale: 1, view: view(t, form("hola 😀 tú", 6, 5, 0))}
	for _, tc := range []struct {
		action, granularity int32
		from, to            int32 // in units
		at                  int   // the caret, in code points
	}{
		{actNextText, granularityChar, 7, 8, 7},
		{actPreviousText, granularityChar, 5, 7, 5},
		{actNextText, granularityWord, 8, 10, 9},
		{actPreviousText, granularityWord, 5, 7, 5},
	} {
		ev, moved, ok := s.move(9, s.view.Entry(4), tc.action, tc.granularity, false)
		if !ok {
			t.Errorf("%+v: it does not move", tc)
			continue
		}
		r := &reads{t, moved}
		if got := r.nums(6); !slices.Equal(got, []int32{accessEventMove, 9, tc.action, tc.granularity, tc.from, tc.to}) || ev.Selection.Focus != tc.at {
			t.Errorf("%+v: %v, caret %d", tc, got, ev.Selection.Focus)
		}
	}
}

func TestAccessEvents(t *testing.T) {
	s := accessState{scale: 2, view: view(t, form("hol", 3, 5, 0))}
	old := s.view
	s.at = 3
	s.view = view(t, form("hola", 4, 6, 50))
	s.view.Entry(3).Node.Value = "y"
	var kinds []int32
	for _, e := range s.accessEvents(old, []platform.Announcement{{Text: "Listo", Assertive: true}}) {
		r := &reads{t, e}
		kind := r.num()
		kinds = append(kinds, kind)
		id := r.num()
		switch kind {
		case accessEventText:
			if got := r.nums(3); !slices.Equal(got, []int32{3, 0, 1}) || r.text() != "hol" || r.text() != "hola" {
				t.Errorf("text: %v", got)
			}
		case accessEventSelect:
			if got := r.nums(2); !slices.Equal(got, []int32{4, 4}) {
				t.Errorf("selection: %v", got)
			}
		case accessEventScroll:
			if got := r.nums(6); !slices.Equal(got, []int32{0, 100, 0, 400, 0, 100}) || id != s.ids.id(5) {
				t.Errorf("scroll: %v", got)
			}
		case accessEventState:
			if got := r.num(); got != contentState || id != s.ids.id(3) {
				t.Errorf("state: %v", got)
			}
		case accessEventSay:
			if r.num() != 1 || r.text() != "Listo" {
				t.Error("announcement")
			}
		}
	}
	if want := []int32{accessEventChanged, accessEventText, accessEventSelect, accessEventScroll, accessEventState, accessEventSay}; !slices.Equal(kinds, want) {
		t.Errorf("events %v, want %v", kinds, want)
	}
}

func TestVirtualIDs(t *testing.T) {
	var ids virtualIDs
	a, b := ids.id(1<<40), ids.id(2)
	if a == b || a == hostView || ids.id(1<<40) != a || ids.node[b] != 2 {
		t.Errorf("%v", ids)
	}
	ids.keep(view(t, form("", 0, 0, 0)))
	if ids.node[a] != 0 || ids.id(2) != b || ids.id(1<<40) == a {
		t.Errorf("%v", ids)
	}
}

func view(t *testing.T, u *platform.AccessUpdate) *reader.View {
	t.Helper()
	tree, _, err := (*platform.AccessTree)(nil).Apply(u)
	if err != nil {
		t.Fatal(err)
	}
	return reader.New(tree)
}
