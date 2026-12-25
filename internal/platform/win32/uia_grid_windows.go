//go:build windows

package win32

import "github.com/kuronosu/tela/internal/platform"

// The Window pattern of dialogs and the Grid, GridItem, Table and TableItem
// patterns of tables (ADR-376), with the rules of uiagrid.go.

const (
	uiaWindowVisualStateNormal            = 0
	uiaWindowInteractionStateReadyForUser = 2
	uiaRowOrColumnMajorRowMajor           = 0
)

// --- IWindowProvider ---

// uiaWindowGet returns an IWindowProvider getter of a BOOL or an enum.
func uiaWindowGet(f func(*platform.AccessNode) int32) func(this, ret uintptr) uintptr {
	return func(this, ret uintptr) (hr uintptr) {
		defer uiaRecover(&hr)
		setI32(ret, 0)
		_, _, n, hr := resolveFor(this, uiaWindowPatternID)
		if hr == sOK {
			setI32(ret, f(n))
		}
		return hr
	}
}

// IWindowProvider::SetVisualState: a dialog is drawn in the window, in one
// state.
func uiaWindowSetVisualState(this, state uintptr) (hr uintptr) {
	defer uiaRecover(&hr)
	if _, _, _, hr = resolveFor(this, uiaWindowPatternID); hr == sOK && int32(state) != uiaWindowVisualStateNormal {
		return uiaEInvalidOperation
	}
	return hr
}

// IWindowProvider::Close: the tree has no action that closes a dialog; its
// buttons do.
func uiaWindowClose(this uintptr) (hr uintptr) {
	defer uiaRecover(&hr)
	if _, _, _, hr = resolveFor(this, uiaWindowPatternID); hr == sOK {
		return uiaEInvalidOperation
	}
	return hr
}

// IWindowProvider::WaitForInputIdle: actions wait for the UI thread by
// themselves.
func uiaWindowWaitForInputIdle(this, milliseconds, ret uintptr) (hr uintptr) {
	defer uiaRecover(&hr)
	setBool(ret, false)
	if _, _, _, hr = resolveFor(this, uiaWindowPatternID); hr == sOK {
		setBool(ret, true)
	}
	return hr
}

// --- grids ---

// uiaGridCache is the last table a client asked for: that of node id in
// tree.
type uiaGridCache struct {
	tree *platform.AccessTree
	id   platform.AccessID
	t    *platform.AccessTable
}

// resolveGrid is resolveFor for a pattern of a table or of its cells, with
// the table.
func resolveGrid(this uintptr, pattern int32) (u *uiaNode, n *platform.AccessNode, id platform.AccessID, t *platform.AccessTable, hr uintptr) {
	u, s, n, hr := resolveFor(this, pattern)
	if hr != sOK {
		return nil, nil, 0, nil, hr
	}
	if id = n.ID; !uiaIsGrid(n) {
		id = s.gridOf(n)
	}
	if c := u.b.grid.Load(); c != nil && c.tree == s.tree && c.id == id {
		return u, n, id, c.t, sOK
	}
	t = s.tree.Table(id)
	u.b.grid.Store(&uiaGridCache{s.tree, id, t})
	return u, n, id, t, sOK
}

// uiaGridGet returns a getter of an int of a table or of a cell.
func uiaGridGet(pattern int32, f func(t *platform.AccessTable, c platform.AccessCell) int) func(this, ret uintptr) uintptr {
	return func(this, ret uintptr) (hr uintptr) {
		defer uiaRecover(&hr)
		setI32(ret, 0)
		_, n, _, t, hr := resolveGrid(this, pattern)
		if hr == sOK {
			c, _ := t.Cell(n.ID)
			setI32(ret, int32(f(t, c)))
		}
		return hr
	}
}

// uiaGridList returns a getter of a SAFEARRAY of cells of a table.
func uiaGridList(pattern int32, f func(t *platform.AccessTable, id platform.AccessID) []platform.AccessID) func(this, ret uintptr) uintptr {
	return func(this, ret uintptr) (hr uintptr) {
		defer uiaRecover(&hr)
		*(*uintptr)(ptrFromUintptr(ret)) = 0
		u, n, _, t, hr := resolveGrid(this, pattern)
		if hr == sOK {
			*(*uintptr)(ptrFromUintptr(ret)) = u.b.providerArray(f(t, n.ID))
		}
		return hr
	}
}

// IGridProvider::GetItem: NULL for a cell that the tree does not have (a
// row scrolled away in a table that has some).
func uiaGridGetItem(this, row, col, ret uintptr) (hr uintptr) {
	defer uiaRecover(&hr)
	*(*uintptr)(ptrFromUintptr(ret)) = 0
	u, _, _, t, hr := resolveGrid(this, uiaGridPatternID)
	if hr != sOK {
		return hr
	}
	id, ok := uiaGridItem(t, int(int32(row)), int(int32(col)))
	if !ok {
		return eInvalidArg
	}
	return out(ret, u.b.provider(id), uiaIfSimple)
}

// IGridItemProvider::get_ContainingGrid.
func uiaContainingGrid(this, ret uintptr) (hr uintptr) {
	defer uiaRecover(&hr)
	*(*uintptr)(ptrFromUintptr(ret)) = 0
	u, _, id, _, hr := resolveGrid(this, uiaGridItemPatternID)
	if hr != sOK {
		return hr
	}
	return out(ret, u.b.provider(id), uiaIfSimple)
}
