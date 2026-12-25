//go:build windows

package win32

import (
	"sync"
	unicode16 "unicode/utf16"
	"unsafe"

	"github.com/kuronosu/tela/internal/platform"
)

// The Text pattern (ADR-246, ADR-376): ITextProvider2 on the nodes with a
// text of their own (fields, texts) and on documents, and
// ITextRangeProvider objects over their text, with the rules of uiatext.go
// and uiatextview.go. A range names its node by ID and answers from the
// text of the current snapshot: its ends follow the text nodes they are in
// when the text changed. Once the node is gone it answers
// UIA_E_ELEMENTNOTAVAILABLE. The text of a node is made when a client asks
// for it, and kept (uiaBridge.text) while it asks for the same.

// uiaRange is a text range object.
type uiaRange struct {
	b   *uiaBridge
	id  platform.AccessID
	srv *comServer

	mu sync.Mutex
	r  uiaTextRange
	t  *uiaUnitText // the text r is in
}

// newRange creates a range of node id, whose text is t, with one reference.
func (b *uiaBridge) newRange(id platform.AccessID, t *uiaUnitText, r uiaTextRange) *uiaRange {
	tr := &uiaRange{b: b, id: id, r: r, t: t}
	tr.srv = newComServerOf([]comIface{{&uiaRangeVtbl[0], []guid{iidTextRangeProvider}}}, tr, nil)
	return tr
}

// uiaRangeOf returns the range behind an interface pointer, or nil.
func uiaRangeOf(this uintptr) *uiaRange {
	s := comServerOf(this)
	if s == nil {
		return nil
	}
	r, _ := s.impl.(*uiaRange)
	return r
}

// uiaTextCache is the last text a client asked for: that of node n, and for
// a document also of snapshot s, as the nodes in it change without it.
type uiaTextCache struct {
	n    *platform.AccessNode
	s    *uiaSnapshot
	lang string
	t    *uiaUnitText
}

// textOf returns the text of node n of s.
func (b *uiaBridge) textOf(s *uiaSnapshot, n *platform.AccessNode) *uiaUnitText {
	k, cache := uiaTextCache{n: n, lang: s.tree.Language(n.ID)}, &b.text
	if uiaIsDocument(n) {
		k.s, cache = s, &b.doc
	}
	if c := cache.Load(); c != nil && c.n == k.n && c.s == k.s && c.lang == k.lang {
		return c.t
	}
	k.t = s.textOf(n)
	cache.Store(&k)
	return k.t
}

// resolveText is resolveFor for the Text pattern, with the node's text.
func resolveText(this uintptr) (u *uiaNode, s *uiaSnapshot, n *platform.AccessNode, t *uiaUnitText, hr uintptr) {
	if u, s, n, hr = resolveFor(this, uiaTextPatternID); hr == sOK {
		t = u.b.textOf(s, n)
	}
	return u, s, n, t, hr
}

// resolveRange returns the range behind this with its node and text.
func resolveRange(this uintptr) (tr *uiaRange, s *uiaSnapshot, n *platform.AccessNode, t *uiaUnitText, hr uintptr) {
	tr = uiaRangeOf(this)
	if tr == nil || tr.b.closed.Load() {
		return nil, nil, nil, nil, uiaEElementNotAvailable
	}
	s = tr.b.snap.Load()
	n, ok := s.node(tr.id)
	if !ok || !s.supports(n, uiaTextPatternID) {
		return nil, nil, nil, nil, uiaEElementNotAvailable
	}
	return tr, s, n, tr.b.textOf(s, n), sOK
}

// get returns the range in t, the text of its node now.
func (tr *uiaRange) get(t *uiaUnitText) uiaTextRange {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	tr.r, tr.t = t.rebase(tr.t, tr.r), t
	return tr.r
}

func (tr *uiaRange) put(t *uiaUnitText, r uiaTextRange) {
	tr.mu.Lock()
	tr.r, tr.t = r, t
	tr.mu.Unlock()
}

// rangeOut stores a new range of node id in *ret.
func (b *uiaBridge) rangeOut(ret uintptr, id platform.AccessID, t *uiaUnitText, r uiaTextRange) uintptr {
	*(*uintptr)(ptrFromUintptr(ret)) = b.newRange(id, t, r).srv.ptr()
	return sOK
}

// rangeArray returns a SAFEARRAY of new ranges of node id.
func (b *uiaBridge) rangeArray(id platform.AccessID, t *uiaUnitText, rs ...uiaTextRange) uintptr {
	objs := make([]*uiaRange, len(rs))
	for i, r := range rs {
		objs[i] = b.newRange(id, t, r)
	}
	sa := safeArray(vtUnknown, len(objs), func(i int) uintptr { return objs[i].srv.ptr() })
	for _, o := range objs {
		o.srv.release() // the array holds them
	}
	return sa
}

// --- ITextProvider ---

// ITextProvider::GetSelection: the field's selection, or the part of the
// static text selected that is in the element; an empty array without one.
func uiaTextGetSelection(this, ret uintptr) (hr uintptr) {
	defer uiaRecover(&hr)
	*(*uintptr)(ptrFromUintptr(ret)) = 0
	u, s, n, t, hr := resolveText(this)
	if hr != sOK {
		return hr
	}
	var rs []uiaTextRange
	if r, ok := s.selection(t); ok {
		rs = append(rs, r)
	}
	*(*uintptr)(ptrFromUintptr(ret)) = u.b.rangeArray(n.ID, t, rs...)
	return sOK
}

// ITextProvider::GetVisibleRanges: the lines that show.
func uiaTextGetVisibleRanges(this, ret uintptr) (hr uintptr) {
	defer uiaRecover(&hr)
	*(*uintptr)(ptrFromUintptr(ret)) = 0
	u, s, n, t, hr := resolveText(this)
	if hr != sOK {
		return hr
	}
	*(*uintptr)(ptrFromUintptr(ret)) = u.b.rangeArray(n.ID, t, t.visible(s)...)
	return sOK
}

// ITextProvider::RangeFromChild: the text of an element inside a document.
func uiaTextRangeFromChild(this, child, ret uintptr) (hr uintptr) {
	defer uiaRecover(&hr)
	*(*uintptr)(ptrFromUintptr(ret)) = 0
	u, _, n, t, hr := resolveText(this)
	if hr != sOK {
		return hr
	}
	c := uiaNodeOf(child)
	if c == nil || c.b != u.b {
		return eInvalidArg
	}
	r, ok := t.elems[c.id]
	if !ok {
		return eInvalidArg
	}
	return u.b.rangeOut(ret, n.ID, t, r)
}

// ITextProvider::RangeFromPoint (the point arrives through
// uiacall_windows_*.go, in physical screen pixels): before the character
// there, or the nearest.
func uiaTextRangeFromPoint(this uintptr, x, y float64, ret uintptr) (hr uintptr) {
	defer uiaRecover(&hr)
	*(*uintptr)(ptrFromUintptr(ret)) = 0
	u, s, n, t, hr := resolveText(this)
	if hr != sOK {
		return hr
	}
	cx, cy := u.b.toContent(x, y)
	off := t.offsetAt(s, cx, cy)
	return u.b.rangeOut(ret, n.ID, t, uiaTextRange{off, off})
}

// ITextProvider::get_DocumentRange.
func uiaTextDocumentRange(this, ret uintptr) (hr uintptr) {
	defer uiaRecover(&hr)
	*(*uintptr)(ptrFromUintptr(ret)) = 0
	u, _, n, t, hr := resolveText(this)
	if hr != sOK {
		return hr
	}
	return u.b.rangeOut(ret, n.ID, t, uiaTextRange{0, len(t.text)})
}

// ITextProvider::get_SupportedTextSelection.
func uiaTextSupportedSelection(this, ret uintptr) (hr uintptr) {
	defer uiaRecover(&hr)
	setI32(ret, uiaSupportedTextSelectionNone)
	_, _, n, hr := resolveFor(this, uiaTextPatternID)
	if hr == sOK && (n.HasSelection || !uiaIsTextField(n)) {
		setI32(ret, uiaSupportedTextSelectionSingle)
	}
	return hr
}

// ITextProvider2::RangeFromAnnotation: the text has no annotations.
func uiaTextRangeFromAnnotation(this, annotation, ret uintptr) (hr uintptr) {
	defer uiaRecover(&hr)
	*(*uintptr)(ptrFromUintptr(ret)) = 0
	return eInvalidArg
}

// ITextProvider2::GetCaretRange: the caret of a field; NULL for a text
// without one.
func uiaTextGetCaretRange(this, isActive, ret uintptr) (hr uintptr) {
	defer uiaRecover(&hr)
	setBool(isActive, false)
	*(*uintptr)(ptrFromUintptr(ret)) = 0
	u, s, n, t, hr := resolveText(this)
	if hr != sOK || !s.supports(n, uiaTextPattern2ID) {
		return hr
	}
	setBool(isActive, s.focus == n.ID)
	off := t.at(&t.pieces[0], n.Selection.Focus)
	return u.b.rangeOut(ret, n.ID, t, uiaTextRange{off, off})
}

// --- ITextChildProvider ---

// ITextChildProvider::get_TextContainer: the document around the element.
func uiaTextContainer(this, ret uintptr) (hr uintptr) {
	defer uiaRecover(&hr)
	*(*uintptr)(ptrFromUintptr(ret)) = 0
	u, s, n, hr := resolveFor(this, uiaTextChildPatternID)
	if hr != sOK {
		return hr
	}
	return out(ret, u.b.provider(s.textContainer(n.ID)), uiaIfSimple)
}

// ITextChildProvider::get_TextRange: the text of the element in that of the
// document.
func uiaTextChildRange(this, ret uintptr) (hr uintptr) {
	defer uiaRecover(&hr)
	*(*uintptr)(ptrFromUintptr(ret)) = 0
	u, s, n, hr := resolveFor(this, uiaTextChildPatternID)
	if hr != sOK {
		return hr
	}
	doc := s.textContainer(n.ID)
	dn, _ := s.tree.Node(doc)
	t := u.b.textOf(s, dn)
	return u.b.rangeOut(ret, doc, t, t.elems[n.ID])
}

// --- ITextRangeProvider ---

// ITextRangeProvider::Clone.
func trClone(this, ret uintptr) (hr uintptr) {
	defer uiaRecover(&hr)
	*(*uintptr)(ptrFromUintptr(ret)) = 0
	tr := uiaRangeOf(this)
	if tr == nil {
		return uiaEElementNotAvailable
	}
	tr.mu.Lock()
	r, t := tr.r, tr.t
	tr.mu.Unlock()
	return tr.b.rangeOut(ret, tr.id, t, r)
}

// ITextRangeProvider::Compare.
func trCompare(this, other, ret uintptr) (hr uintptr) {
	defer uiaRecover(&hr)
	setBool(ret, false)
	tr, o := uiaRangeOf(this), uiaRangeOf(other)
	if tr == nil || o == nil {
		return eInvalidArg
	}
	if tr.b == o.b && tr.id == o.id {
		a, b := bothRanges(this, tr, o)
		setBool(ret, a == b)
	}
	return sOK
}

// bothRanges returns two ranges of one node in one text: that of now, or
// the ones they had when the node is gone (AccessKit compares them then
// too).
func bothRanges(this uintptr, tr, o *uiaRange) (a, b uiaTextRange) {
	if _, _, _, t, hr := resolveRange(this); hr == sOK {
		return tr.get(t), o.get(t)
	}
	last := func(tr *uiaRange) uiaTextRange {
		tr.mu.Lock()
		defer tr.mu.Unlock()
		return tr.r
	}
	return last(tr), last(o)
}

// endpoint returns the offset of endpoint ep of r.
func endpoint(r uiaTextRange, ep uintptr) (int, bool) {
	switch int32(ep) {
	case uiaTextPatternRangeEndpointStart:
		return r.start, true
	case uiaTextPatternRangeEndpointEnd:
		return r.end, true
	}
	return 0, false
}

// ITextRangeProvider::CompareEndpoints.
func trCompareEndpoints(this, ep, other, otherEP, ret uintptr) (hr uintptr) {
	defer uiaRecover(&hr)
	setI32(ret, 0)
	tr, o := uiaRangeOf(this), uiaRangeOf(other)
	if tr == nil || o == nil || tr.b != o.b || tr.id != o.id {
		return eInvalidArg
	}
	r1, r2 := bothRanges(this, tr, o)
	a, ok1 := endpoint(r1, ep)
	b, ok2 := endpoint(r2, otherEP)
	if !ok1 || !ok2 {
		return eInvalidArg
	}
	setI32(ret, int32(a-b))
	return sOK
}

// ITextRangeProvider::ExpandToEnclosingUnit.
func trExpandToEnclosingUnit(this, unit uintptr) (hr uintptr) {
	defer uiaRecover(&hr)
	tr, _, _, t, hr := resolveRange(this)
	if hr != sOK {
		return hr
	}
	tr.put(t, t.expand(tr.get(t), int32(unit)))
	return sOK
}

// ITextRangeProvider::FindAttribute (the arguments arrive through
// uiacall_windows_*.go). The value stays the caller's.
func uiaFindAttribute(this, attr uintptr, value *variant, backward, ret uintptr) (hr uintptr) {
	defer uiaRecover(&hr)
	*(*uintptr)(ptrFromUintptr(ret)) = 0
	tr, _, _, t, hr := resolveRange(this)
	if hr != sOK {
		return hr
	}
	if found, ok := t.findAttribute(int32(attr), value.get(), tr.get(t), int32(backward) != 0); ok {
		return tr.b.rangeOut(ret, tr.id, t, found)
	}
	return sOK
}

// ITextRangeProvider::FindText.
func trFindText(this, text, backward, ignoreCase, ret uintptr) (hr uintptr) {
	defer uiaRecover(&hr)
	*(*uintptr)(ptrFromUintptr(ret)) = 0
	tr, _, _, t, hr := resolveRange(this)
	if hr != sOK {
		return hr
	}
	if found, ok := uiaFind(t.text, tr.get(t), bstrString(text), int32(backward) != 0, int32(ignoreCase) != 0); ok {
		return tr.b.rangeOut(ret, tr.id, t, found)
	}
	return sOK
}

// ITextRangeProvider::GetAttributeValue: UIA's reserved objects stand for a
// value that changes in the range and for an attribute there is not. The
// VARIANT takes the reference that comes with them.
func trGetAttributeValue(this, attr, ret uintptr) (hr uintptr) {
	defer uiaRecover(&hr)
	v := (*variant)(ptrFromUintptr(ret))
	*v = variant{}
	tr, _, _, t, hr := resolveRange(this)
	if hr != sOK {
		return hr
	}
	x, mixed := t.attribute(int32(attr), tr.get(t))
	if x.kind != uiaEmpty {
		v.set(x)
		return sOK
	}
	reserved := procUiaGetReservedNotSupportedValue
	if mixed {
		reserved = procUiaGetReservedMixedAttributeValue
	}
	p := new(uintptr)
	if r, _, _ := reserved.Call(uintptr(unsafe.Pointer(p))); int32(uint32(r)) < 0 {
		return r
	}
	v.vt, v.val = vtUnknown, *p
	return sOK
}

// ITextRangeProvider::GetBoundingRectangles: a rectangle for each line that
// shows, in physical screen pixels. Microsoft's page asks for none for a
// range without characters, and that of GetCaretRange says that a client
// finds the caret with them: it has the caret's, without width.
func trGetBoundingRectangles(this, ret uintptr) (hr uintptr) {
	defer uiaRecover(&hr)
	*(*uintptr)(ptrFromUintptr(ret)) = 0
	tr, s, _, t, hr := resolveRange(this)
	if hr != sOK {
		return hr
	}
	var out []float64
	for _, r := range t.rects(s, tr.get(t)) {
		q := tr.b.screenRect(r)
		out = append(out, q[:]...)
	}
	*(*uintptr)(ptrFromUintptr(ret)) = safeArrayR8(out)
	return sOK
}

// ITextRangeProvider::GetEnclosingElement: the node, or in a document the
// innermost element that holds the range.
func trGetEnclosingElement(this, ret uintptr) (hr uintptr) {
	defer uiaRecover(&hr)
	*(*uintptr)(ptrFromUintptr(ret)) = 0
	tr, s, n, t, hr := resolveRange(this)
	if hr != sOK {
		return hr
	}
	return out(ret, tr.b.provider(s.enclosing(t, n.ID, tr.get(t))), uiaIfSimple)
}

// ITextRangeProvider::GetText (maxLength -1: all).
func trGetText(this, maxLength, ret uintptr) (hr uintptr) {
	defer uiaRecover(&hr)
	*(*uintptr)(ptrFromUintptr(ret)) = 0
	tr, _, _, t, hr := resolveRange(this)
	if hr != sOK {
		return hr
	}
	r := tr.get(t)
	s := t.text[r.start:r.end]
	if m := int(int32(maxLength)); m >= 0 && m < len(s) {
		s = s[:m]
	}
	*(*uintptr)(ptrFromUintptr(ret)) = bstr(string(unicode16.Decode(s)))
	return sOK
}

// ITextRangeProvider::Move.
func trMove(this, unit, count, ret uintptr) (hr uintptr) {
	defer uiaRecover(&hr)
	setI32(ret, 0)
	tr, _, _, t, hr := resolveRange(this)
	if hr != sOK {
		return hr
	}
	r, moved := t.move(tr.get(t), int32(unit), int32(count))
	tr.put(t, r)
	setI32(ret, moved)
	return sOK
}

// ITextRangeProvider::MoveEndpointByUnit.
func trMoveEndpointByUnit(this, ep, unit, count, ret uintptr) (hr uintptr) {
	defer uiaRecover(&hr)
	setI32(ret, 0)
	tr, _, _, t, hr := resolveRange(this)
	if hr != sOK {
		return hr
	}
	if _, ok := endpoint(uiaTextRange{}, ep); !ok {
		return eInvalidArg
	}
	r, moved := t.moveEndpoint(tr.get(t), int32(ep) == uiaTextPatternRangeEndpointEnd, int32(unit), int32(count))
	tr.put(t, r)
	setI32(ret, moved)
	return sOK
}

// ITextRangeProvider::MoveEndpointByRange.
func trMoveEndpointByRange(this, ep, other, otherEP uintptr) (hr uintptr) {
	defer uiaRecover(&hr)
	tr, _, _, t, hr := resolveRange(this)
	if hr != sOK {
		return hr
	}
	o := uiaRangeOf(other)
	if o == nil || o.b != tr.b || o.id != tr.id {
		return eInvalidArg
	}
	pos, ok := endpoint(o.get(t), otherEP)
	if _, ok2 := endpoint(uiaTextRange{}, ep); !ok || !ok2 {
		return eInvalidArg
	}
	tr.put(t, tr.get(t).setEndpoint(int32(ep) == uiaTextPatternRangeEndpointEnd, pos))
	return sOK
}

// ITextRangeProvider::Select: the field's selection becomes the range. The
// tree has no action that selects static text.
func trSelect(this uintptr) (hr uintptr) {
	defer uiaRecover(&hr)
	tr, _, _, t, hr := resolveRange(this)
	if hr != sOK {
		return hr
	}
	r := tr.get(t)
	i := t.pieceAt(r.start, false)
	if i < 0 {
		return uiaEInvalidOperation
	}
	p := &t.pieces[i]
	if !p.node.Actions.Has(platform.AccessActionSetSelection) || r.start < p.start || r.end > p.end {
		return uiaEInvalidOperation
	}
	sel := platform.AccessSelection{Anchor: t.cpIn(p, r.start), Focus: t.cpIn(p, r.end)}
	tr.b.post(platform.AccessActionEvent{Node: p.node.ID, Action: platform.AccessActionSetSelection, Selection: sel})
	return sOK
}

// ITextRangeProvider::AddToSelection and RemoveFromSelection: one
// selection only.
func trNoMultipleSelection(this uintptr) uintptr { return uiaEInvalidOperation }

// ITextRangeProvider::ScrollIntoView: the node where the range starts
// scrolls into view, or the nearest one around it that can.
func trScrollIntoView(this, alignToTop uintptr) (hr uintptr) {
	defer uiaRecover(&hr)
	tr, s, n, t, hr := resolveRange(this)
	if hr != sOK {
		return hr
	}
	id := n.ID
	if i := t.pieceAt(tr.get(t).start, false); i >= 0 {
		id = t.pieces[i].node.ID
	}
	for ; id != 0; id, _ = s.tree.Parent(id) {
		if p, ok := s.tree.Node(id); ok && p.Actions.Has(platform.AccessActionScrollIntoView) {
			tr.b.post(platform.AccessActionEvent{Node: id, Action: platform.AccessActionScrollIntoView})
			break
		}
	}
	return sOK
}

// ITextRangeProvider::GetChildren: the elements inside the range of a
// document.
func trGetChildren(this, ret uintptr) (hr uintptr) {
	defer uiaRecover(&hr)
	*(*uintptr)(ptrFromUintptr(ret)) = 0
	tr, s, n, t, hr := resolveRange(this)
	if hr != sOK {
		return hr
	}
	*(*uintptr)(ptrFromUintptr(ret)) = tr.b.providerArray(s.children(t, n.ID, tr.get(t)))
	return sOK
}

// --- languages ---

// localeID returns the LCID of a BCP 47 tag, or that of the tag without its
// last parts when Windows gives it none, 0 without one.
func localeID(tag string) int32 {
	const unspecified = 0x1000 // LOCALE_CUSTOM_UNSPECIFIED: a locale without an LCID
	for tag != "" {
		if r, _, _ := procLocaleNameToLCID.Call(uintptr(unsafe.Pointer(utf16(tag))), 0); r != 0 && r != unspecified {
			return int32(uint32(r))
		}
		i := len(tag) - 1
		for ; i > 0 && tag[i] != '-'; i-- {
		}
		tag = tag[:max(i, 0)]
	}
	return 0
}
