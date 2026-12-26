//go:build windows

package win32

import (
	"math"
	"runtime"
	"slices"
	"testing"
	"time"
	"unsafe"

	"github.com/kuronosu/tela/internal/platform"
)

// The providers called the way UI Automation calls them, through their
// vtables, without a window or a UIA client (live_uia_test.go has the real
// client). They run anywhere, a service session included.

// uiaCall calls method i of interface pointer p. Like comObject.call it
// is uintptrescapes: the pointers its callers convert in its argument list
// stay on the heap.
//
//go:uintptrescapes
func uiaCall(p uintptr, i int, args ...uintptr) uint32 { return uint32(comObject(p).call(i, args...)) }

// uiaQI returns interface iid of p, or 0.
func uiaQI(t *testing.T, p uintptr, iid guid) uintptr {
	t.Helper()
	var out uintptr
	if hr := uiaCall(p, vtQueryInterface, uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&out))); hr != sOK {
		return 0
	}
	return out
}

// variantValue returns a VARIANT's value as a Go value and clears it.
func variantValue(v *variant) any {
	defer v.clear()
	switch v.vt {
	case vtEmpty:
		return nil
	case vtBool:
		return uint16(v.val) != 0
	case vtI4:
		return *(*int32)(unsafe.Pointer(&v.val))
	case vtR8:
		return *(*float64)(unsafe.Pointer(&v.val))
	case vtBSTR:
		return bstrString(v.val)
	case vtUnknown:
		return "unknown"
	}
	return v.vt
}

// prop returns property id of the element at p.
func prop(t *testing.T, p uintptr, id int32) any {
	t.Helper()
	v := new(variant)
	if hr := uiaCall(p, 5, uintptr(id), uintptr(unsafe.Pointer(v))); hr != sOK {
		t.Fatalf("GetPropertyValue(%d) = %#x", id, hr)
	}
	return variantValue(v)
}

// safeArrayLen returns the number of elements of a one-dimensional
// SAFEARRAY.
func safeArrayLen(sa uintptr) int {
	if sa == 0 {
		return -1
	}
	var ub int32
	procSafeArrayGetUBound.Call(sa, 1, uintptr(unsafe.Pointer(&ub)))
	return int(ub) + 1
}

// safeArrayAt returns element i of a SAFEARRAY of VT_UNKNOWN (with a
// reference), VT_I4 or VT_R8 (into out).
func safeArrayAt(sa uintptr, i int, out unsafe.Pointer) {
	idx := int32(i)
	procSafeArrayGetElement.Call(sa, uintptr(unsafe.Pointer(&idx)), uintptr(out))
}

func destroySafeArray(sa uintptr) {
	if sa != 0 {
		procSafeArrayDestroy.Call(sa)
	}
}

// navigate calls IRawElementProviderFragment::Navigate on the element at
// p (any of its interfaces) and returns the Simple interface found, or 0.
func navigate(t *testing.T, p uintptr, dir int32) uintptr {
	t.Helper()
	f := uiaQI(t, p, iidRawElementProviderFragment)
	if f == 0 {
		t.Fatal("no IRawElementProviderFragment")
	}
	defer comObject(f).release()
	var out uintptr
	if hr := uiaCall(f, 3, uintptr(dir), uintptr(unsafe.Pointer(&out))); hr != sOK {
		t.Fatalf("Navigate(%d) = %#x", dir, hr)
	}
	if out == 0 {
		return 0
	}
	defer comObject(out).release()
	return uiaQI(t, out, iidRawElementProviderSimple)
}

// pattern returns pattern id of the element at p, or 0.
func pattern(t *testing.T, p uintptr, id int32) uintptr {
	t.Helper()
	var out uintptr
	if hr := uiaCall(p, 4, uintptr(id), uintptr(unsafe.Pointer(&out))); hr != sOK {
		t.Fatalf("GetPatternProvider(%d) = %#x", id, hr)
	}
	return out
}

// needUIA skips the test on a system without UI Automation.
func needUIA(t *testing.T) {
	t.Helper()
	if !uiaAvailable() {
		t.Skip("no UI Automation on this system")
	}
}

func TestUIAProvidersThroughVtables(t *testing.T) {
	needUIA(t)
	b := newUIABridge(0, 1.5, 0)
	defer b.close()
	root := b.root.srv.iface(uiaIfSimple)

	// Before the first update the root has no children.
	if c := navigate(t, root, uiaNavigateFirstChild); c != 0 {
		t.Fatal("the root has a child before the first update")
	}
	u := loginTree()
	b.apply(&u)

	var opts int32
	uiaCall(root, 3, uintptr(unsafe.Pointer(&opts)))
	if opts != uiaProviderOptionsServerSideProvider {
		t.Errorf("ProviderOptions = %d", opts)
	}
	if v := prop(t, root, uiaFrameworkIDPropertyID); v != "Tela" {
		t.Errorf("root FrameworkId = %v", v)
	}
	if v := prop(t, root, uiaControlTypePropertyID); v != nil {
		t.Errorf("root ControlType = %v, want the host's", v)
	}
	if fr := uiaQI(t, root, iidRawElementProviderFragmentRoot); fr == 0 {
		t.Error("the root is no fragment root")
	} else {
		comObject(fr).release()
	}

	heading := navigate(t, root, uiaNavigateFirstChild)
	defer comObject(heading).release()
	if v := prop(t, heading, uiaControlTypePropertyID); v != int32(uiaTextControlTypeID) {
		t.Errorf("heading ControlType = %v", v)
	}
	if v := prop(t, heading, uiaLocalizedControlTypePropertyID); v != "heading" {
		t.Errorf("heading LocalizedControlType = %v", v)
	}
	if fr := uiaQI(t, heading, iidRawElementProviderFragmentRoot); fr != 0 {
		t.Error("an element answers IRawElementProviderFragmentRoot")
	}
	field := navigate(t, heading, uiaNavigateNextSibling)
	defer comObject(field).release()
	checkbox := navigate(t, field, uiaNavigateNextSibling)
	defer comObject(checkbox).release()
	button := navigate(t, root, uiaNavigateLastChild)
	defer comObject(button).release()
	if v := prop(t, button, uiaNamePropertyID); v != "Sign in" {
		t.Errorf("button Name = %v", v)
	}
	if v := prop(t, button, uiaControlTypePropertyID); v != int32(uiaButtonControlTypeID) {
		t.Errorf("button ControlType = %v", v)
	}
	if v := prop(t, button, uiaIsKeyboardFocusablePropertyID); v != true {
		t.Errorf("button IsKeyboardFocusable = %v", v)
	}
	if c := navigate(t, button, uiaNavigateFirstChild); c != 0 {
		t.Error("the button exposes its text")
	}
	if p := navigate(t, button, uiaNavigatePreviousSibling); p != checkbox {
		t.Error("the button's previous sibling is not the checkbox's object")
	} else {
		comObject(p).release()
	}
	if p := navigate(t, field, uiaNavigateParent); p != root {
		t.Error("the field's parent is not the root's object")
	} else {
		comObject(p).release()
	}

	// Runtime ID and bounds (scale 1.5, no window: origin 0, 0).
	frag := uiaQI(t, button, iidRawElementProviderFragment)
	var sa uintptr
	uiaCall(frag, 4, uintptr(unsafe.Pointer(&sa)))
	var rid []int32
	for i := range safeArrayLen(sa) {
		var v int32
		safeArrayAt(sa, i, unsafe.Pointer(&v))
		rid = append(rid, v)
	}
	destroySafeArray(sa)
	if !slices.Equal(rid, []int32{uiaAppendRuntimeID, 0, 8}) {
		t.Errorf("runtime ID %v", rid)
	}
	var r uiaRect
	uiaCall(frag, 5, uintptr(unsafe.Pointer(&r)))
	if r != (uiaRect{15, 180, 150, 45}) {
		t.Errorf("BoundingRectangle %+v", r)
	}
	comObject(frag).release()

	// ElementProviderFromPoint through the double-argument thunk: Go's
	// syscalls copy the first arguments into the XMM registers too, as a
	// C caller passes doubles.
	fr := uiaQI(t, root, iidRawElementProviderFragmentRoot)
	var hit uintptr
	hr := uiaCall(fr, 3, append(doubles(30, 80), uintptr(unsafe.Pointer(&hit)))...)
	if hr != sOK || hit == 0 {
		t.Errorf("ElementProviderFromPoint = %#x, %#x", hr, hit)
	} else {
		s := uiaQI(t, hit, iidRawElementProviderSimple)
		if s != field {
			t.Errorf("the point (30, 80) px is not on the field")
		}
		comObject(s).release()
		comObject(hit).release()
	}
	comObject(fr).release()

	// Patterns: Invoke on the button queues the default action.
	if pattern(t, button, uiaTogglePatternID) != 0 {
		t.Error("the button has a Toggle pattern")
	}
	inv := pattern(t, button, uiaInvokePatternID)
	if inv == 0 {
		t.Fatal("no Invoke pattern on the button")
	}
	if hr := uiaCall(inv, 3); hr != sOK {
		t.Errorf("Invoke = %#x", hr)
	}
	comObject(inv).release()
	tog := pattern(t, checkbox, uiaTogglePatternID)
	var state int32 = -1
	uiaCall(tog, 4, uintptr(unsafe.Pointer(&state)))
	if state != uiaToggleOff {
		t.Errorf("ToggleState = %d", state)
	}
	uiaCall(tog, 3)
	comObject(tog).release()
	val := pattern(t, field, uiaValuePatternID)
	var bs uintptr
	uiaCall(val, 4, uintptr(unsafe.Pointer(&bs)))
	if s := bstrString(bs); s != "ana@example.com" {
		t.Errorf("Value = %q", s)
	}
	procSysFreeString.Call(bs)
	newValue := utf16("bob@example.com")
	if hr := uiaCall(val, 3, uintptr(unsafe.Pointer(newValue))); hr != sOK {
		t.Errorf("SetValue = %#x", hr)
	}
	comObject(val).release()
	acts := b.takeActions()
	want := []platform.AccessActionEvent{
		{Node: 8, Action: platform.AccessActionDefault},
		{Node: 6, Action: platform.AccessActionDefault},
		{Node: 5, Action: platform.AccessActionSetValue, Value: "bob@example.com"},
	}
	if !slices.Equal(acts, want) {
		t.Errorf("actions %+v, want %+v", acts, want)
	}

	// Text: the document, the selection (a caret after "ana"), a word.
	text := pattern(t, field, uiaTextPatternID)
	if text == 0 {
		t.Fatal("no Text pattern on the field")
	}
	defer comObject(text).release()
	var doc uintptr
	uiaCall(text, 7, uintptr(unsafe.Pointer(&doc)))
	if s := rangeText(doc); s != "ana@example.com" {
		t.Errorf("document text %q", s)
	}
	var moved int32
	uiaCall(doc, 6, uiaUnitWord) // ExpandToEnclosingUnit: the first word
	if s := rangeText(doc); s != "ana" {
		t.Errorf("first word %q", s)
	}
	uiaCall(doc, 13, uiaUnitWord, 2, uintptr(unsafe.Pointer(&moved))) // Move +2 words: "@", "example.com"
	if s := rangeText(doc); s != "example.com" || moved != 2 {
		t.Errorf("after moving two words: %q, moved %d", s, moved)
	}
	comObject(doc).release()
	var sel uintptr
	uiaCall(text, 3, uintptr(unsafe.Pointer(&sel)))
	if n := safeArrayLen(sel); n != 1 {
		t.Fatalf("selection has %d ranges", n)
	}
	var caret uintptr
	safeArrayAt(sel, 0, unsafe.Pointer(&caret))
	destroySafeArray(sel)
	if s := rangeText(caret); s != "" {
		t.Errorf("caret range text %q", s)
	}
	uiaCall(caret, 14, uiaTextPatternRangeEndpointEnd, uiaUnitCharacter, 4, uintptr(unsafe.Pointer(&moved)))
	if s := rangeText(caret); s != "@exa" {
		t.Errorf("caret extended by four: %q", s)
	}
	uiaCall(caret, 16) // Select
	if acts := b.takeActions(); !slices.Equal(acts, []platform.AccessActionEvent{
		{Node: 5, Action: platform.AccessActionSetSelection, Selection: platform.AccessSelection{Anchor: 3, Focus: 7}}}) {
		t.Errorf("Select queued %+v", acts)
	}

	// The button goes: its object answers UIA_E_ELEMENTNOTAVAILABLE, and
	// so do ranges of a node that is gone.
	u2 := loginTree()
	u2.Nodes = u2.Nodes[1:2]
	u2.Nodes[0].Children = []platform.AccessID{3, 5, 6}
	b.apply(&u2)
	v := new(variant)
	if hr := uiaCall(button, 5, uiaNamePropertyID, uintptr(unsafe.Pointer(v))); hr != uiaEElementNotAvailable {
		t.Errorf("a removed node's GetPropertyValue = %#x", hr)
	}
	if c := navigate(t, root, uiaNavigateLastChild); c != checkbox {
		t.Error("the checkbox is not the root's last child after the removal")
	} else {
		comObject(c).release()
	}
	comObject(caret).release()
	if _, ok := b.nodes[8]; ok {
		t.Error("the cache keeps the removed button")
	}
}

// objects returns how many COM objects there are.
func objects() int {
	comServers.Lock()
	defer comServers.Unlock()
	seen := map[*comServer]bool{}
	for _, s := range comServers.m {
		seen[s] = true
	}
	return len(seen)
}

// element returns the object of node id with a reference, as Navigate
// would.
func element(t *testing.T, b *uiaBridge, id platform.AccessID) uintptr {
	t.Helper()
	u := b.provider(id)
	if u == nil {
		t.Fatalf("node %d is not exposed", id)
	}
	return u.srv.iface(uiaIfSimple)
}

// idsOf returns the nodes of the objects of a SAFEARRAY, and destroys it.
func idsOf(sa uintptr) []platform.AccessID {
	var ids []platform.AccessID
	for i := range safeArrayLen(sa) {
		p := new(uintptr)
		safeArrayAt(sa, i, unsafe.Pointer(p))
		ids = append(ids, uiaNodeOf(*p).id)
		comObject(*p).release()
	}
	destroySafeArray(sa)
	return ids
}

// arrayOf calls method i of p, a getter of a SAFEARRAY of elements.
func arrayOf(t *testing.T, p uintptr, i int) []platform.AccessID {
	t.Helper()
	sa := new(uintptr)
	if hr := uiaCall(p, i, uintptr(unsafe.Pointer(sa))); hr != sOK {
		t.Errorf("method %d = %#x", i, hr)
	}
	return idsOf(*sa)
}

func intOf(t *testing.T, p uintptr, i int) int32 {
	t.Helper()
	v := new(int32)
	if hr := uiaCall(p, i, uintptr(unsafe.Pointer(v))); hr != sOK {
		t.Errorf("method %d = %#x", i, hr)
	}
	return *v
}

// doubles are double arguments as uiaCall takes them: two words each on
// 32-bit Windows.
func doubles(v ...float64) []uintptr {
	var out []uintptr
	for _, f := range v {
		b := math.Float64bits(f)
		if runtime.GOARCH == "386" {
			out = append(out, uintptr(uint32(b)), uintptr(b>>32))
		} else {
			out = append(out, uintptr(b))
		}
	}
	return out
}

// waitDisconnected waits for the objects given to uiaDisconnect.
func waitDisconnected(t *testing.T) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(time.Millisecond) {
		uiaGone.Lock()
		busy := uiaGone.running
		uiaGone.Unlock()
		if !busy {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("UiaDisconnectProvider did not return")
		}
	}
}

// newTestBridge returns a bridge at scale 1.5 with the tree of u. At the
// end, every object it made must be released but by the bridge itself.
func newTestBridge(t *testing.T, u platform.AccessUpdate) *uiaBridge {
	t.Helper()
	needUIA(t)
	waitDisconnected(t)
	before := objects()
	b := newUIABridge(0, 1.5, 0)
	b.apply(&u)
	t.Cleanup(func() {
		for id, n := range b.nodes {
			if r := n.srv.refs.Load(); r != 1 {
				t.Errorf("node %d keeps %d references, want the cache's", id, r)
			}
		}
		b.close()
		waitDisconnected(t)
		if n := objects(); n != before {
			t.Errorf("%d COM objects left", n-before)
		}
	})
	return b
}

func rangeText(r uintptr) string {
	s := new(uintptr)
	uiaCall(r, 12, ^uintptr(0), uintptr(unsafe.Pointer(s)))
	defer procSysFreeString.Call(*s)
	return bstrString(*s)
}

// rectsOf returns GetBoundingRectangles of range r.
func rectsOf(r uintptr) []float64 {
	sa := new(uintptr)
	uiaCall(r, 10, uintptr(unsafe.Pointer(sa)))
	defer destroySafeArray(*sa)
	var out []float64
	for i := range safeArrayLen(*sa) {
		v := new(float64)
		safeArrayAt(*sa, i, unsafe.Pointer(v))
		out = append(out, *v)
	}
	return out
}

func TestUIATextThroughVtables(t *testing.T) {
	u := docTree()
	u.Selection = platform.AccessTextRange{Anchor: platform.AccessTextPosition{Node: 4, Offset: 6}, Focus: platform.AccessTextPosition{Node: 6, Offset: 2}}
	b := newTestBridge(t, u)
	doc := element(t, b, 2)
	defer comObject(doc).release()
	text := pattern(t, doc, uiaTextPatternID)
	defer comObject(text).release()
	if p := pattern(t, doc, uiaTextPattern2ID); p != 0 {
		t.Error("a document has a caret of its own")
	}
	get := func(p uintptr, i int, args ...uintptr) uintptr { // a new range
		out := new(uintptr)
		var hr uint32
		if len(args) == 0 {
			hr = uiaCall(p, i, uintptr(unsafe.Pointer(out)))
		} else {
			hr = uiaCall(p, i, args[0], uintptr(unsafe.Pointer(out)))
		}
		if hr != sOK || *out == 0 {
			t.Fatalf("method %d = %#x, %#x", i, hr, *out)
		}
		return *out
	}
	all := get(text, 7) // get_DocumentRange
	defer comObject(all).release()
	if s := rangeText(all); s != docText {
		t.Errorf("document %q", s)
	}
	// The static text selected, over two nodes, and its box at 150%.
	sa := new(uintptr)
	uiaCall(text, 3, uintptr(unsafe.Pointer(sa)))
	if n := safeArrayLen(*sa); n != 1 {
		t.Fatalf("%d ranges selected", n)
	}
	sel := new(uintptr)
	safeArrayAt(*sa, 0, unsafe.Pointer(sel))
	destroySafeArray(*sa)
	defer comObject(*sel).release()
	if s := rangeText(*sel); s != "world" {
		t.Errorf("selected %q", s)
	}
	if got := rectsOf(*sel); !slices.Equal(got, []float64{105, 15, 75, 30}) {
		t.Errorf("rectangles %v", got)
	}
	if hr := uiaCall(*sel, 16); hr != uiaEInvalidOperation {
		t.Errorf("Select on static text, without the root's action = %#x", hr)
	}
	root := u.Nodes[0]
	root.Actions = platform.AccessActionsOf(platform.AccessActionSetSelection)
	b.apply(&platform.AccessUpdate{Root: 1, Focus: 1, Nodes: []platform.AccessNode{root}, Selection: u.Selection})
	hr := uiaCall(*sel, 16)
	if acts := b.takeActions(); hr != sOK || !slices.Equal(acts, []platform.AccessActionEvent{{Node: 1, Action: platform.AccessActionSetSelection, Range: u.Selection}}) {
		t.Errorf("Select on static text = %#x with %+v", hr, acts)
	}
	// Lines, as they wrap.
	moved := new(int32)
	line := get(all, 3) // Clone
	uiaCall(line, 6, uiaUnitLine)
	if s := rangeText(line); s != "Hello world of " {
		t.Errorf("first line %q", s)
	}
	uiaCall(line, 13, uiaUnitLine, 1, uintptr(unsafe.Pointer(moved)))
	if s := rangeText(line); s != "text end\n" || *moved != 1 {
		t.Errorf("second line %q, moved %d", s, *moved)
	}
	cmp := new(int32)
	uiaCall(line, 5, uiaTextPatternRangeEndpointStart, all, uiaTextPatternRangeEndpointStart, uintptr(unsafe.Pointer(cmp)))
	if *cmp != 15 {
		t.Errorf("CompareEndpoints %d", *cmp)
	}
	enc := get(line, 11)
	if id := uiaNodeOf(enc).id; id != 3 {
		t.Errorf("the line is in node %d", id)
	}
	comObject(enc).release()
	comObject(line).release()
	// Attributes: a value, a mixed one, one there is not, and a color.
	attr := func(r uintptr, id int32) *variant {
		v := new(variant)
		if hr := uiaCall(r, 9, uintptr(id), uintptr(unsafe.Pointer(v))); hr != sOK {
			t.Errorf("GetAttributeValue(%d) = %#x", id, hr)
		}
		return v
	}
	for id, want := range map[int32]any{uiaFontNameAttributeID: "Inter", uiaFontSizeAttributeID: 12.0, uiaCultureAttributeID: int32(0x0C0A)} {
		if got := variantValue(attr(*sel, id)); got != want {
			t.Errorf("attribute %d = %v, want %v", id, got, want)
		}
	}
	mixed, none := new(uintptr), new(uintptr)
	procUiaGetReservedMixedAttributeValue.Call(uintptr(unsafe.Pointer(mixed)))
	procUiaGetReservedNotSupportedValue.Call(uintptr(unsafe.Pointer(none)))
	if v := attr(*sel, uiaFontWeightAttributeID); v.vt != vtUnknown || v.val != *mixed {
		t.Errorf("mixed weight = %+v", v)
	}
	if v := attr(*sel, 40002); v.vt != vtUnknown || v.val != *none {
		t.Errorf("bullet style = %+v", v)
	}
	// FindAttribute takes a VARIANT by value: a number and a string.
	find := func(id int32, val uiaVal) string {
		v, out := new(variant), new(uintptr)
		v.set(val)
		defer v.clear()
		args := append([]uintptr{uintptr(id)}, variantArgs(v)...)
		if hr := uiaCall(all, 7, append(args, 0, uintptr(unsafe.Pointer(out)))...); hr != sOK {
			t.Errorf("FindAttribute(%d) = %#x", id, hr)
		}
		runtime.KeepAlive(v)
		if *out == 0 {
			return ""
		}
		defer comObject(*out).release()
		return rangeText(*out)
	}
	if s := find(uiaFontWeightAttributeID, uiaI(700)); s != "ld of text" {
		t.Errorf("bold text %q", s)
	}
	if s := find(uiaFontNameAttributeID, uiaS("Inter")); s != docText {
		t.Errorf("text in Inter %q", s)
	}
	if s := find(uiaFontNameAttributeID, uiaS("Arial")); s != "" {
		t.Errorf("text in Arial %q", s)
	}
	// RangeFromPoint, in screen pixels: a UiaPoint goes by reference on x64.
	if runtime.GOARCH == "amd64" {
		pt := &[2]float64{75 * 1.5, 15 * 1.5}
		r := get(text, 6, uintptr(unsafe.Pointer(pt)))
		uiaCall(r, 6, uiaUnitWord)
		if s := rangeText(r); s != "world " {
			t.Errorf("the word at the point %q", s)
		}
		comObject(r).release()
	}
	// The elements in the text.
	if got := arrayOf(t, all, 20); !slices.Equal(got, []platform.AccessID{3, 8, 10}) {
		t.Errorf("children %v", got)
	}
	button := element(t, b, 8)
	child := get(text, 5, button)
	if s := rangeText(child); s != "Save" {
		t.Errorf("the button's text %q", s)
	}
	comObject(child).release()
	comObject(button).release()
	out := new(uintptr)
	if hr := uiaCall(text, 5, doc, uintptr(unsafe.Pointer(out))); hr != eInvalidArg || *out != 0 {
		t.Errorf("RangeFromChild of the document itself = %#x", hr)
	}
	// The field's caret, through ITextProvider2.
	field := element(t, b, 10)
	defer comObject(field).release()
	text2 := pattern(t, field, uiaTextPattern2ID)
	defer comObject(text2).release()
	if p := uiaQI(t, text2, iidTextProvider2); p != text2 {
		t.Errorf("ITextProvider2 at %#x, want %#x", p, text2)
	} else {
		comObject(p).release()
	}
	active, caret := new(int32), new(uintptr)
	*active = 7
	if hr := uiaCall(text2, 10, uintptr(unsafe.Pointer(active)), uintptr(unsafe.Pointer(caret))); hr != sOK || *caret == 0 || *active != 0 {
		t.Fatalf("GetCaretRange = %#x, active %d", hr, *active)
	}
	uiaCall(*caret, 14, uiaTextPatternRangeEndpointStart, uiaUnitCharacter, ^uintptr(1), uintptr(unsafe.Pointer(moved)))
	if s := rangeText(*caret); s != "b\n" || *moved != -2 {
		t.Errorf("the two characters before the caret %q, moved %d", s, *moved)
	}
	comObject(*caret).release()

	// A range follows its nodes when the text before them changes.
	n := u.Nodes[3]
	n.Text, n.Layout = "Bye wor", nil
	b.apply(&platform.AccessUpdate{Root: 1, Focus: 10, Nodes: []platform.AccessNode{n}})
	uiaCall(*sel, 15, uiaTextPatternRangeEndpointEnd, all, uiaTextPatternRangeEndpointEnd)
	if s := rangeText(*sel); s != "r"+docText[9:] {
		t.Errorf("after an update %q", s)
	}
	uiaCall(text2, 10, uintptr(unsafe.Pointer(active)), uintptr(unsafe.Pointer(caret)))
	if *active == 0 {
		t.Error("the caret of the field with the focus is not active")
	}
	comObject(*caret).release()
}

func TestUIAGridThroughVtables(t *testing.T) {
	u := gridTree()
	u.Nodes[len(u.Nodes)-6].RowSpan, u.Nodes[len(u.Nodes)-6].ColSpan = 3, 1 // cell 15
	b := newTestBridge(t, u)
	table := element(t, b, 2)
	defer comObject(table).release()
	grid := pattern(t, table, uiaGridPatternID)
	defer comObject(grid).release()
	if r, c := intOf(t, grid, 4), intOf(t, grid, 5); r != 100 || c != 3 {
		t.Errorf("%d rows, %d columns", r, c)
	}
	item := new(uintptr)
	if hr := uiaCall(grid, 3, 41, 1, uintptr(unsafe.Pointer(item))); hr != sOK || *item == 0 {
		t.Fatalf("GetItem = %#x", hr)
	}
	cell := *item
	defer comObject(cell).release()
	if id := uiaNodeOf(cell).id; id != 15 {
		t.Errorf("GetItem(41, 1) is node %d", id)
	}
	if hr := uiaCall(grid, 3, 20, 0, uintptr(unsafe.Pointer(item))); hr != sOK || *item != 0 {
		t.Errorf("a row that is not in the tree = %#x, %#x", hr, *item)
	}
	if hr := uiaCall(grid, 3, 0, 9, uintptr(unsafe.Pointer(item))); hr != eInvalidArg {
		t.Errorf("GetItem outside = %#x", hr)
	}
	gi := pattern(t, cell, uiaGridItemPatternID)
	defer comObject(gi).release()
	for i, want := range []int32{41, 1, 3, 1} {
		if got := intOf(t, gi, 3+i); got != want {
			t.Errorf("GridItem method %d = %d, want %d", 3+i, got, want)
		}
	}
	uiaCall(gi, 7, uintptr(unsafe.Pointer(item)))
	if *item != table {
		t.Error("ContainingGrid is not the table")
	}
	comObject(*item).release()
	tp := pattern(t, table, uiaTablePatternID)
	defer comObject(tp).release()
	if got := arrayOf(t, tp, 3); !slices.Equal(got, []platform.AccessID{12, 14}) {
		t.Errorf("row headers %v", got)
	}
	if got := arrayOf(t, tp, 4); !slices.Equal(got, []platform.AccessID{10, 11}) {
		t.Errorf("column headers %v", got)
	}
	if got := intOf(t, tp, 5); got != uiaRowOrColumnMajorRowMajor {
		t.Errorf("RowOrColumnMajor %d", got)
	}
	ti := pattern(t, cell, uiaTableItemPatternID)
	defer comObject(ti).release()
	if got := arrayOf(t, ti, 3); !slices.Equal(got, []platform.AccessID{14}) {
		t.Errorf("the cell's row headers %v", got)
	}
	if got := arrayOf(t, ti, 4); !slices.Equal(got, []platform.AccessID{11}) {
		t.Errorf("the cell's column headers %v", got)
	}
}

func TestUIAScrollThroughVtables(t *testing.T) {
	u := platform.AccessUpdate{Root: 1, Focus: 1, Nodes: []platform.AccessNode{
		{ID: 1, Kind: platform.AccessRoot, Children: []platform.AccessID{2}},
		{ID: 2, Kind: platform.AccessElement, Role: "list", States: platform.AccessScrollable, Actions: platform.AccessActionsOf(platform.AccessActionScrollBy),
			Scroll: platform.AccessScroll{Y: 75, ViewW: 200, ViewH: 100, ContentW: 200, ContentH: 400}, Origin: platform.Point{X: 10, Y: -55}, Children: []platform.AccessID{3}},
		{ID: 3, Kind: platform.AccessElement, Role: "listitem", Name: "Song", Scroller: 2, Bounds: platform.Rect{Y: 80, W: 200, H: 20}},
	}}
	b := newTestBridge(t, u)
	list := element(t, b, 2)
	defer comObject(list).release()
	sp := pattern(t, list, uiaScrollPatternID)
	defer comObject(sp).release()
	for i, want := range []float64{-1, 25, 100, 25} {
		v := new(float64)
		if hr := uiaCall(sp, 5+i, uintptr(unsafe.Pointer(v))); hr != sOK || *v != want {
			t.Errorf("Scroll method %d = %v (%#x), want %v", 5+i, *v, hr, want)
		}
	}
	if h, v := intOf(t, sp, 9), intOf(t, sp, 10); h != 0 || v != 1 {
		t.Errorf("scrollable %d, %d", h, v)
	}
	expect := func(what string, hr, want uint32, dy float32) {
		t.Helper()
		var acts []platform.AccessActionEvent
		if dy != 0 {
			acts = []platform.AccessActionEvent{{Node: 2, Action: platform.AccessActionScrollBy, DY: dy}}
		}
		if got := b.takeActions(); hr != want || !slices.Equal(got, acts) {
			t.Errorf("%s = %#x with %+v, want %#x with %+v", what, hr, got, want, acts)
		}
	}
	const none = uiaScrollNoAmount
	expect("Scroll(a page)", uiaCall(sp, 3, none, uiaScrollLargeIncrement), sOK, 87.5)
	expect("Scroll(nothing)", uiaCall(sp, 3, none, none), sOK, 0)
	expect("Scroll(aside)", uiaCall(sp, 3, uiaScrollSmallIncrement, none), uiaEInvalidOperation, 0)
	expect("Scroll(9)", uiaCall(sp, 3, none, 9), eInvalidArg, 0)
	set := func(x, y float64) uint32 { // through the double-argument thunk
		return uiaCall(sp, 4, doubles(x, y)...)
	}
	expect("SetScrollPercent(-, 50)", set(-1, 50), sOK, -12.5) // from the page asked for
	expect("SetScrollPercent(-, 50) again", set(-1, 50), sOK, 0)
	expect("SetScrollPercent(50, -)", set(50, -1), uiaEInvalidOperation, 0)
	expect("SetScrollPercent(-, 101)", set(-1, 101), eInvalidArg, 0)

	// The container alone moves what a client has of its content (at 150%).
	song := element(t, b, 3)
	defer comObject(song).release()
	f := uiaQI(t, song, iidRawElementProviderFragment)
	defer comObject(f).release()
	at := func(want uiaRect) {
		t.Helper()
		r := new(uiaRect)
		if hr := uiaCall(f, 5, uintptr(unsafe.Pointer(r))); hr != sOK || *r != want {
			t.Errorf("BoundingRectangle = %#x, %v, want %v", hr, *r, want)
		}
	}
	at(uiaRect{15, 37.5, 300, 30})
	u.Nodes = u.Nodes[1:2]
	u.Nodes[0].Scroll.Y, u.Nodes[0].Origin.Y = 65, -45
	b.apply(&u)
	at(uiaRect{15, 52.5, 300, 30})
}

func TestUIASelectionThroughVtables(t *testing.T) {
	const sel, add, remove = platform.AccessActionSelect, platform.AccessActionAddToSelection, platform.AccessActionRemoveFromSelection
	item := func(id platform.AccessID, on platform.AccessToggle, as ...platform.AccessAction) platform.AccessNode {
		return platform.AccessNode{ID: id, Kind: platform.AccessElement, Role: "option", Selected: on, Actions: platform.AccessActionsOf(as...)}
	}
	off, on := platform.ToggleFalse, platform.ToggleTrue
	disabled := item(6, off)
	disabled.States = platform.AccessDisabled
	b := newTestBridge(t, platform.AccessUpdate{Root: 1, Focus: 1, Nodes: []platform.AccessNode{
		{ID: 1, Kind: platform.AccessRoot, Children: []platform.AccessID{2}},
		{ID: 2, Kind: platform.AccessElement, Role: "listbox", Children: []platform.AccessID{3, 4, 5, 6}},
		item(3, on, platform.AccessActionDefault, sel, add, remove), item(4, off, platform.AccessActionDefault, sel, add), item(5, off, platform.AccessActionDefault), disabled,
	}})
	list := element(t, b, 2)
	defer comObject(list).release()
	sp := pattern(t, list, uiaSelectionPatternID)
	defer comObject(sp).release()
	if multi, required := intOf(t, sp, 4), intOf(t, sp, 5); multi != 1 || required != 1 {
		t.Errorf("CanSelectMultiple %d, IsSelectionRequired %d", multi, required)
	}
	if got := arrayOf(t, sp, 3); !slices.Equal(got, []platform.AccessID{3}) {
		t.Errorf("selected %v", got)
	}
	for _, c := range []struct {
		node   platform.AccessID
		method int // 3 Select, 4 AddToSelection, 5 RemoveFromSelection
		want   platform.AccessAction
		hr     uint32
	}{{4, 3, sel, sOK}, {4, 4, add, sOK}, {3, 5, remove, sOK}, {3, 3, 0, sOK}, {4, 5, 0, sOK},
		{5, 3, platform.AccessActionDefault, sOK}, {6, 3, 0, uiaEElementNotEnabled}} {
		el := element(t, b, c.node)
		p := pattern(t, el, uiaSelectionItemPatternID)
		hr := uiaCall(p, c.method)
		var want []platform.AccessActionEvent
		if c.want != 0 {
			want = []platform.AccessActionEvent{{Node: c.node, Action: c.want}}
		}
		if got := b.takeActions(); hr != c.hr || !slices.Equal(got, want) {
			t.Errorf("method %d of %d = %#x with %+v, want %#x with %+v", c.method, c.node, hr, got, c.hr, want)
		}
		comObject(p).release()
		comObject(el).release()
	}
}

func TestUIAWindowTextThroughVtables(t *testing.T) {
	u := loginTree()
	u.Selection = platform.AccessTextRange{Anchor: platform.AccessTextPosition{Node: 4, Offset: 6}, Focus: platform.AccessTextPosition{Node: 9, Offset: 4}}
	b := newTestBridge(t, u)
	root := b.root.srv.iface(uiaIfSimple)
	text := pattern(t, root, uiaTextPatternID)
	if text == 0 {
		t.Fatal("the window has no Text pattern")
	}
	defer comObject(text).release()
	selected := func() (string, *uiaUnitText) {
		sa, r := new(uintptr), new(uintptr)
		uiaCall(text, 3, uintptr(unsafe.Pointer(sa)))
		if safeArrayLen(*sa) != 1 {
			t.Fatalf("%d ranges selected", safeArrayLen(*sa))
		}
		safeArrayAt(*sa, 0, unsafe.Pointer(r))
		destroySafeArray(*sa)
		defer comObject(*r).release()
		return rangeText(*r), uiaRangeOf(*r).t
	}
	s, made := selected()
	if s != "in\nana@example.com\nRemember me\nSign" {
		t.Errorf("selected %q", s)
	}
	// A selection that is dragged does not make the text again, nor does a
	// scroll; a change of a node does.
	u.Selection.Focus.Offset = 1
	b.apply(&platform.AccessUpdate{Root: 1, Focus: 1, Selection: u.Selection})
	if s, again := selected(); s != "in\nana@example.com\nRemember me\nS" || again != made {
		t.Errorf("selected %q, the same text: %v", s, again == made)
	}
	scrolled := u.Nodes[0]
	scrolled.Scroll.Y, scrolled.Origin.Y = 20, -20
	b.apply(&platform.AccessUpdate{Root: 1, Focus: 1, Selection: u.Selection, Nodes: []platform.AccessNode{scrolled}})
	if _, again := selected(); again != made {
		t.Error("a scroll made the text again")
	}
	n := u.Nodes[6]
	n.Text = "Remember"
	b.apply(&platform.AccessUpdate{Root: 1, Focus: 1, Selection: u.Selection, Nodes: []platform.AccessNode{n}})
	if b.doc.Load() != nil {
		t.Error("the bridge keeps the text of an old tree")
	}
	if s, _ := selected(); s != "in\nana@example.com\nRemember\nS" {
		t.Errorf("selected %q", s)
	}
	// The button's text, in the window's.
	button := element(t, b, 8)
	defer comObject(button).release()
	child := pattern(t, button, uiaTextChildPatternID)
	defer comObject(child).release()
	if p := uiaQI(t, button, iidTextChildProvider); p != child {
		t.Errorf("ITextChildProvider at %#x, want %#x", p, child)
	} else {
		comObject(p).release()
	}
	out := new(uintptr)
	if hr := uiaCall(child, 3, uintptr(unsafe.Pointer(out))); hr != sOK || *out != root {
		t.Errorf("TextContainer = %#x, %#x, want the root", hr, *out)
	}
	comObject(*out).release()
	if hr := uiaCall(child, 4, uintptr(unsafe.Pointer(out))); hr != sOK || rangeText(*out) != "Sign in" {
		t.Errorf("TextRange = %#x, %q", hr, rangeText(*out))
	}
	enc := new(uintptr)
	uiaCall(*out, 11, uintptr(unsafe.Pointer(enc)))
	if id := uiaNodeOf(*enc).id; id != 8 {
		t.Errorf("the button's text is in %d", id)
	}
	comObject(*enc).release()
	comObject(*out).release()
}

// TestUIADisconnect: an object that somebody holds after its node is gone
// answers that it is not available, and the bridge gives its reference up.
func TestUIADisconnect(t *testing.T) {
	b := newTestBridge(t, loginTree())
	button := b.provider(8)
	u := loginTree()
	u.Nodes = u.Nodes[1:2]
	u.Nodes[0].Children = []platform.AccessID{3, 5, 6}
	b.apply(&u)
	waitDisconnected(t)
	if r := button.srv.refs.Load(); r != 1 {
		t.Errorf("%d references, want the client's", r)
	}
	v := new(variant)
	if hr := uiaCall(button.srv.iface(uiaIfSimple), 5, uiaNamePropertyID, uintptr(unsafe.Pointer(v))); hr != uiaEElementNotAvailable {
		t.Errorf("GetPropertyValue = %#x", hr)
	}
	button.srv.release()
}

func TestUIARelationsThroughVtables(t *testing.T) {
	el := platform.AccessElement
	b := newTestBridge(t, platform.AccessUpdate{Root: 1, Focus: 1, Nodes: []platform.AccessNode{
		{ID: 1, Kind: platform.AccessRoot, Language: "en-US", Children: []platform.AccessID{2}},
		{ID: 2, Kind: el, Role: "dialog", States: platform.AccessModal, Children: []platform.AccessID{3, 4, 5, 6}},
		{ID: 3, Kind: el, Role: "heading", Name: "Volume"}, {ID: 4, Kind: el, Role: "paragraph"}, {ID: 5, Kind: el, Role: "alert"},
		{ID: 6, Kind: el, Role: "slider", Language: "es", LabelledBy: []platform.AccessID{3}, DescribedBy: 4, ErrorMessage: 5, States: platform.AccessInvalid,
			Range:   platform.AccessRange{Now: 50, Max: 100, HasNow: true, HasMin: true, HasMax: true},
			Actions: platform.AccessActionsOf(platform.AccessActionSetNumber, platform.AccessActionIncrement)},
	}})
	slider, dialog, root := element(t, b, 6), element(t, b, 2), b.root.srv.iface(uiaIfSimple)
	defer comObject(slider).release()
	defer comObject(dialog).release()
	v := new(variant)
	uiaCall(slider, 5, uiaLabeledByPropertyID, uintptr(unsafe.Pointer(v)))
	if v.vt != vtUnknown || uiaNodeOf(v.val) == nil || uiaNodeOf(v.val).id != 3 {
		t.Errorf("LabeledBy %+v", v)
	}
	v.clear()
	uiaCall(slider, 5, uiaDescribedByPropertyID, uintptr(unsafe.Pointer(v)))
	if v.vt != vtUnknown|vtArray {
		t.Errorf("DescribedBy has the type %#x", v.vt)
	} else if got := idsOf(v.val); !slices.Equal(got, []platform.AccessID{4, 5}) {
		t.Errorf("DescribedBy %v", got)
	}
	if got := prop(t, dialog, uiaLabeledByPropertyID); got != nil {
		t.Errorf("a dialog without a label: LabeledBy %v", got)
	}
	for p, want := range map[uintptr]any{slider: int32(0x0C0A), dialog: int32(0x0409), root: int32(0x0409)} {
		if got := prop(t, p, uiaCulturePropertyID); got != want {
			t.Errorf("Culture %v, want %v", got, want)
		}
	}
	if got := prop(t, slider, uiaClassNamePropertyID); got != "Tela.slider" {
		t.Errorf("ClassName %v", got)
	}
	// SetValue through the double-argument thunk.
	rv := pattern(t, slider, uiaRangeValuePatternID)
	defer comObject(rv).release()
	if hr := uiaCall(rv, 3, doubles(72.5)...); hr != sOK {
		t.Errorf("SetValue = %#x", hr)
	}
	if got := b.takeActions(); !slices.Equal(got, []platform.AccessActionEvent{{Node: 6, Action: platform.AccessActionSetNumber, Number: 72.5}}) {
		t.Errorf("SetValue queued %+v", got)
	}
	// The dialog is a window of its own.
	w := pattern(t, dialog, uiaWindowPatternID)
	defer comObject(w).release()
	for i, want := range []int32{0, 0, 1, uiaWindowVisualStateNormal, uiaWindowInteractionStateReadyForUser, 0} {
		if got := intOf(t, w, 6+i); got != want {
			t.Errorf("Window method %d = %d, want %d", 6+i, got, want)
		}
	}
	idle := new(int32)
	if hr := uiaCall(w, 5, 100, uintptr(unsafe.Pointer(idle))); hr != sOK || *idle != 1 {
		t.Errorf("WaitForInputIdle = %#x, %d", hr, *idle)
	}
	if hr := uiaCall(w, 3, 1); hr != uiaEInvalidOperation {
		t.Errorf("SetVisualState(Maximized) = %#x", hr)
	}
	if hr := uiaCall(w, 4); hr != uiaEInvalidOperation {
		t.Errorf("Close = %#x", hr)
	}
}

func TestLocaleID(t *testing.T) {
	for tag, want := range map[string]int32{"en-US": 0x0409, "es": 0x0C0A, "ja": 0x0411, "es-CO": 0x240A, "": 0, "qqx": 0} {
		if got := localeID(tag); got != want {
			t.Errorf("localeID(%q) = %#x, want %#x", tag, got, want)
		}
	}
}
