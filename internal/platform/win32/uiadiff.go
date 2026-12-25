package win32

import (
	"slices"

	"github.com/kuronosu/tela/internal/platform"
)

// What changed in the nodes of an update, as UIA's events (pure Go): a
// client keeps the properties it read, so each one that changed raises its
// changed event (platform.AccessUpdate says how to find them).

// uiaDiff finds the events of an update from the snapshot old to cur.
type uiaDiff struct {
	old, cur *uiaSnapshot
	known    func(platform.AccessID) bool // see uiaEvents
	out      []uiaEvent
	// The tables whose cells were asked for, before and now, and those that
	// cells went over.
	tables map[platform.AccessID][2]*platform.AccessTable
	placed map[platform.AccessID]bool
}

// uiaElementProperties are the properties of a node itself, and
// uiaPatternProperties those of its patterns, which UIA also gives as
// properties. HasKeyboardFocus has the focus event instead.
var (
	uiaElementProperties = [...]int32{uiaNamePropertyID, uiaControlTypePropertyID, uiaLocalizedControlTypePropertyID, uiaClassNamePropertyID, uiaAutomationIDPropertyID,
		uiaFullDescriptionPropertyID, uiaHelpTextPropertyID, uiaAcceleratorKeyPropertyID, uiaIsEnabledPropertyID,
		uiaIsKeyboardFocusablePropertyID, uiaIsPasswordPropertyID, uiaIsDataValidForFormPropertyID, uiaIsRequiredForFormPropertyID,
		uiaPositionInSetPropertyID, uiaSizeOfSetPropertyID, uiaLevelPropertyID, uiaHeadingLevelPropertyID,
		uiaLiveSettingPropertyID, uiaItemStatusPropertyID, uiaOrientationPropertyID, uiaLandmarkTypePropertyID,
		uiaLocalizedLandmarkTypePropertyID, uiaIsDialogPropertyID, uiaAriaRolePropertyID, uiaAriaPropertiesPropertyID}
	uiaPatternProperties = [...]int32{uiaToggleStatePropertyID, uiaExpandCollapseStatePropertyID, uiaValueValuePropertyID, uiaValueIsReadOnlyPropertyID,
		uiaRangeValueValuePropertyID, uiaRangeValueIsReadOnlyPropertyID, uiaRangeValueMinimumPropertyID, uiaRangeValueMaximumPropertyID,
		uiaWindowIsModalPropertyID}
	uiaScrollProperties = [...]int32{uiaHorizontallyScrollablePropertyID, uiaVerticallyScrollablePropertyID, uiaHorizontalViewSizePropertyID,
		uiaVerticalViewSizePropertyID, uiaHorizontalScrollPercentPropertyID, uiaVerticalScrollPercentPropertyID}
)

// uiaPatternAvailable are the properties that say whether an element has a
// pattern, which UIA answers itself (UIAutomationClient.h).
var uiaPatternAvailable = [...]struct{ pattern, property int32 }{
	{uiaExpandCollapsePatternID, 30028}, {uiaGridItemPatternID, 30029}, {uiaGridPatternID, 30030}, {uiaInvokePatternID, 30031},
	{uiaRangeValuePatternID, 30033}, {uiaScrollPatternID, 30034}, {uiaScrollItemPatternID, 30035}, {uiaSelectionItemPatternID, 30036},
	{uiaSelectionPatternID, 30037}, {uiaTablePatternID, 30038}, {uiaTableItemPatternID, 30039}, {uiaTextPatternID, 30040},
	{uiaTogglePatternID, 30041}, {uiaValuePatternID, 30043}, {uiaWindowPatternID, 30044}, {uiaTextPattern2ID, 30119},
}

// uiaDefault returns what a client reads for a property that a node does
// not have.
func uiaDefault(id int32) uiaVal {
	switch id {
	case uiaPositionInSetPropertyID, uiaSizeOfSetPropertyID, uiaLevelPropertyID, uiaOrientationPropertyID, uiaLandmarkTypePropertyID, uiaCulturePropertyID:
		return uiaI(0)
	case uiaHeadingLevelPropertyID:
		return uiaI(uiaHeadingLevelNone)
	}
	return uiaS("")
}

func (d *uiaDiff) prop(node platform.AccessID, id int32, o, n uiaVal) {
	if o != n {
		d.out = append(d.out, uiaEvent{kind: uiaEventProperty, node: node, id: id, old: o, new: n})
	}
}

func (d *uiaDiff) event(node platform.AccessID, id int32) {
	d.out = append(d.out, uiaEvent{kind: uiaEventAutomation, node: node, id: id})
}

// moved adds the events of the place of node id, which was or is outside the
// window.
func (d *uiaDiff) moved(id platform.AccessID, was, is bool) {
	d.prop(id, uiaBoundingRectanglePropertyID, uiaVal{}, uiaVal{kind: uiaObject})
	d.prop(id, uiaIsOffscreenPropertyID, uiaB(was), uiaB(is))
}

// scrolled adds the events of the nodes that the update changed only by moving
// a scroll container that they are in: of those that show in the window or did.
// The others moved from one place that nobody sees to another, and the
// container's scroll percent says that it scrolled, the one sign that Chromium
// gives.
func (d *uiaDiff) scrolled(changed []platform.AccessID) {
	before, after := d.old.tree.Bounds(d.old.root()), d.cur.tree.Bounds(d.cur.root())
	d.cur.tree.Moved(d.old.tree, changed, func(n *platform.AccessNode, was, now platform.Rect) {
		o, c := uiaOutside(was, before), uiaOutside(now, after)
		if (!o || !c) && d.known(n.ID) && d.old.exposed(n.ID) && d.cur.exposed(n.ID) {
			d.moved(n.ID, o, c)
		}
	})
}

// node adds the events of a node that stayed exposed, from o to n.
func (d *uiaDiff) node(o, n *platform.AccessNode) {
	id := n.ID
	if n.Kind != platform.AccessRoot && d.known(id) && d.old.tree.Bounds(id) != d.cur.tree.Bounds(id) {
		d.moved(id, d.old.offscreen(o), d.cur.offscreen(n))
	}
	if o.Scroll != n.Scroll && uiaHasScroll(o) && uiaHasScroll(n) {
		for _, p := range uiaScrollProperties {
			d.prop(id, p, uiaScrollValue(o.Scroll, p), uiaScrollValue(n.Scroll, p))
		}
	}
	// Most nodes of an update that scrolls only moved.
	moved := *o
	moved.Bounds, moved.Scroll, moved.Layout, moved.Children = n.Bounds, n.Scroll, n.Layout, n.Children
	moved.Scroller, moved.Origin = n.Scroller, n.Origin
	if moved.Equal(n) || n.Kind == platform.AccessRoot { // the window's own provider has the rest of the root
		return
	}
	for _, p := range uiaElementProperties {
		ov, nv := uiaProperty(d.old, o, p), uiaProperty(d.cur, n, p)
		if ov == nv {
			continue
		}
		if ov.kind == uiaEmpty {
			ov = uiaDefault(p)
		}
		if nv.kind == uiaEmpty {
			nv = uiaDefault(p)
		}
		d.prop(id, p, ov, nv)
	}
	for _, p := range uiaPatternAvailable {
		d.prop(id, p.property, uiaB(d.old.supports(o, p.pattern)), uiaB(d.cur.supports(n, p.pattern)))
	}
	for _, p := range uiaPatternProperties {
		if nv := uiaProperty(d.cur, n, p); nv.kind != uiaEmpty {
			d.prop(id, p, uiaProperty(d.old, o, p), nv)
		}
	}
	if uiaHasSelection(n) && (o.Actions != n.Actions || o.States != n.States) {
		for _, p := range [...]int32{uiaCanSelectMultiplePropertyID, uiaIsSelectionRequiredPropertyID} {
			d.prop(id, p, uiaProperty(d.old, o, p), uiaProperty(d.cur, n, p))
		}
	}
	relation := func(p int32, same bool) {
		if !same {
			d.prop(id, p, uiaVal{}, uiaVal{kind: uiaObject})
		}
	}
	relation(uiaLabeledByPropertyID, d.old.labeledBy(o) == d.cur.labeledBy(n))
	relation(uiaDescribedByPropertyID, slices.Equal(d.old.describedBy(o), d.cur.describedBy(n)))
	relation(uiaControllerForPropertyID, d.old.controls(o) == d.cur.controls(n))
	if uiaHasSelectionItem(n) {
		was := uiaHasSelectionItem(o) && uiaIsSelected(o)
		if is := uiaIsSelected(n); is != was {
			d.out = uiaSelectionEvents(d.cur, id, is, d.out)
		}
	}
	if uiaHasText(o) && uiaHasText(n) {
		if uiaText(o) != uiaText(n) {
			d.event(id, uiaTextChangedEventID)
		}
		if o.Selection != n.Selection || o.HasSelection != n.HasSelection {
			d.event(id, uiaTextSelectionChangedEventID)
		}
	}
	// A live region whose own name changed is read again (AccessKit's
	// rule); the content of the others comes as core's announcements.
	if n.Live != "" && n.Name != "" && (o.Name != n.Name || o.Live != n.Live) {
		d.event(id, uiaLiveRegionChangedEventID)
	}
}

// around adds the events of what node id says of others: the language of
// what is in it, exposed or not, and the places of the cells of a table or
// a row. The cells that move because another came or went have none: the
// table's structure changed event is about them.
func (d *uiaDiff) around(id platform.AccessID) {
	o, was := d.old.tree.Node(id)
	n, ok := d.cur.tree.Node(id)
	if !was || !ok {
		return
	}
	if o.Language != n.Language {
		d.language(n, uiaCulture(d.old.tree.Language(id)), uiaCulture(d.cur.tree.Language(id)))
	}
	switch {
	case uiaIsGrid(n) && uiaIsGrid(o):
		if o.RowCount != n.RowCount || o.ColCount != n.ColCount {
			t := d.table(id)
			d.prop(id, uiaGridRowCountPropertyID, uiaI(int32(uiaRowCount(t[0]))), uiaI(int32(uiaRowCount(t[1]))))
			d.prop(id, uiaGridColumnCountPropertyID, uiaI(int32(uiaColCount(t[0]))), uiaI(int32(uiaColCount(t[1]))))
		}
	case uiaIsCell(n):
		if o.RowIndex != n.RowIndex || o.ColIndex != n.ColIndex || o.RowSpan != n.RowSpan || o.ColSpan != n.ColSpan {
			d.cells(d.cur.gridOf(n))
		}
	case n.Role == "row" && o.RowIndex != n.RowIndex:
		d.cells(d.cur.tree.TableOf(id))
	}
}

// language adds the changed event of the Culture of n and of what is in it
// and has no language of its own.
func (d *uiaDiff) language(n *platform.AccessNode, old, cur uiaVal) {
	if old == cur {
		return
	}
	if old.kind == uiaEmpty {
		old = uiaDefault(uiaCulturePropertyID)
	}
	if cur.kind == uiaEmpty {
		cur = uiaDefault(uiaCulturePropertyID)
	}
	var walk func(n *platform.AccessNode)
	walk = func(n *platform.AccessNode) {
		if d.old.exposed(n.ID) && d.cur.exposed(n.ID) && d.known(n.ID) {
			d.prop(n.ID, uiaCulturePropertyID, old, cur)
		}
		for _, c := range n.Children {
			if cn, ok := d.cur.tree.Node(c); ok && cn.Language == "" {
				walk(cn)
			}
		}
	}
	walk(n)
}

// table returns the cells of table id before and now, nil where it is not a
// table.
func (d *uiaDiff) table(id platform.AccessID) [2]*platform.AccessTable {
	t, ok := d.tables[id]
	if !ok {
		if d.tables == nil {
			d.tables = map[platform.AccessID][2]*platform.AccessTable{}
		}
		t = [2]*platform.AccessTable{d.old.tree.Table(id), d.cur.tree.Table(id)}
		d.tables[id] = t
	}
	return t
}

// cells adds the changed events of the places of the cells of table grid (0 for
// none), once: the index of a row or of a cell counts for those after it.
func (d *uiaDiff) cells(grid platform.AccessID) {
	if d.placed[grid] {
		return
	}
	if d.placed == nil {
		d.placed = map[platform.AccessID]bool{}
	}
	d.placed[grid] = true
	t := d.table(grid)
	if t[0] == nil || t[1] == nil {
		return
	}
	for i := range t[1].Cells {
		n := &t[1].Cells[i]
		o, was := t[0].Cell(n.ID)
		if !was || !d.known(n.ID) {
			continue
		}
		for _, p := range [...]struct {
			id   int32
			o, n int
		}{
			{uiaGridItemRowPropertyID, o.RowIndex - 1, n.RowIndex - 1}, {uiaGridItemColumnPropertyID, o.ColIndex - 1, n.ColIndex - 1},
			{uiaGridItemRowSpanPropertyID, o.RowSpan, n.RowSpan}, {uiaGridItemColumnSpanPropertyID, o.ColSpan, n.ColSpan},
		} {
			d.prop(n.ID, p.id, uiaI(int32(p.o)), uiaI(int32(p.n)))
		}
	}
}
