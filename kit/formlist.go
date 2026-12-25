package kit

import (
	"fmt"
	"maps"
	"reflect"
	"slices"
)

// FormList is a slice of the values of a [Form] that the user edits row by row.
// [Form.List] makes it, and [FormList.List] that of a row.
//
// Its methods take the index of a row, as in what [Form.Get] returns in a build,
// and as in [Form.Latest] in a handler, where each change counts for the next.
// When the slice was in a row that has been removed, it has no rows, and what
// changes it does nothing and warns in dev mode.
type FormList[E any] struct {
	slice *FormField[[]E]
	path  string // see listKeys
}

func (l *FormList[E]) formField() formField { return l.slice }

// List returns the slice of the values that at points to, whose rows are fields
// of the form too. It is not a hook, and it returns the same for the same slice.
//
//	type Line struct{ Product, Note string }
//
//	type Order struct {
//	    Customer string
//	    Lines    []Line
//	}
//
//	func (o *Order) Check(e *form.Errors) {
//	    if len(o.Lines) == 0 {
//	        e.Add(&o.Lines, "Add a product.")
//	    }
//	    for i := range o.Lines {
//	        if o.Lines[i].Product == "" {
//	            e.Add(&o.Lines[i].Product, "Write the product.")
//	        }
//	    }
//	}
//
//	func order() tela.Node {
//	    f := kit.UseForm(Order{Lines: make([]Line, 1)}, (*Order).Check)
//	    lines := f.List(func(o *Order) *[]Line { return &o.Lines })
//	    var rows []tela.Node
//	    for i := range lines.Len() {
//	        product := lines.Field(i, func(l *Line) *string { return &l.Product })
//	        rows = append(rows, Div(Key(lines.Key(i)),
//	            kit.Field{Label: "Product", Error: product.Error(), Children: kit.Input{Bind: product}},
//	            kit.Button{Type: "button", Text: "Remove", OnClick: func() { lines.Remove(i) }}))
//	    }
//	    return Form(f.OnSubmit(send),
//	        Nodes(rows),
//	        kit.Field{Error: lines.Error(), Children: kit.Button{Type: "button", Text: "Add", OnClick: func() { lines.Add(Line{}) }}},
//	        kit.Button{Type: "submit", Text: "Send"})
//	}
//
// The errors of a row, and what the user did in it, go with it when rows are
// added, removed or moved.
//
// The component that has the rows builds again when an error comes or goes, or
// the rows change, and not while the user types, as it would with [Form.Get].
// Each row needs its [FormList.Key]: h.Range gives it the index.
//
// The elements are values and not pointers. For a slice in an element see
// [FormList.List].
func (f *Form[T]) List[E any](at func(*T) *[]E) *FormList[E] {
	return listOf(f.whole(), "Form.List", at)
}

func listOf[P, E any](p formPart[P], method string, at func(*P) *[]E) *FormList[E] {
	if t := reflect.TypeFor[E](); t.Size() == 0 {
		panic(fmt.Sprintf("kit: %s got a slice of %s, which has no size: there is nothing to edit in its elements", method, t))
	}
	l := &FormList[E]{slice: fieldOf(p, method, at)}
	l.path = fmt.Sprintf("%s%d", p.path, l.slice.key.offset)
	f := p.f
	f.mu.Lock()
	defer f.mu.Unlock()
	if old, ok := f.lists[l.path]; ok {
		return old.list.(*FormList[E])
	}
	f.lists[l.path] = formList{l, l.size}
	if l.size(f.values.latest()) != l.size(f.values.seen()) {
		// A change that is still queued did not know of the list, and what
		// builds with it now must build again.
		last := f.last
		f.shown.Set(&last)
	}
	return l
}

// size returns how many rows there are in v, -1 when the row that has the list is
// gone.
func (l *FormList[E]) size(v *formView) int {
	if rows := l.slice.in(v, false); rows != nil {
		return len(*rows)
	}
	return -1
}

// Len returns how many rows there are, for a loop over them. In a build it
// subscribes the component to the rows, and not to what is typed in them.
func (l *FormList[E]) Len() int { return max(l.size(l.slice.f.values.seen()), 0) }

// Error returns the error of the slice as a whole, as [FormField.Error] does. It
// shows when the user tries to send the form.
func (l *FormList[E]) Error() string { return l.slice.Error() }

// Key returns what tells a row from the others for as long as it is in the list,
// for the Key of its element. No other row of the list gets the same one, not even
// later. Rows keep it by index when [Form.Update] or [Form.Reset] change the slice.
func (l *FormList[E]) Key(i int) int { return l.slice.f.values.seen().rows.of(l.path).at(i) }

// Field returns a field of the row at i, as [Form.Field] does: at returns its
// address in the element that it is given, or that element for the whole row. It
// is of that row wherever it moves to.
func (l *FormList[E]) Field[V any](i int, at func(*E) *V) *FormField[V] {
	return fieldOf(l.row(i), "FormList.Field", at)
}

// List returns a slice of the row at i as a list, as [Form.List] does. It is of
// that row wherever it moves to, and goes with it when it is removed.
//
//	notes := lines.List(i, func(l *Line) *[]Note { return &l.Notes })
func (l *FormList[E]) List[N any](i int, at func(*E) *[]N) *FormList[N] {
	return listOf(l.row(i), "FormList.List", at)
}

// row returns the row at i, wherever it moves to.
func (l *FormList[E]) row(i int) formPart[E] {
	key := l.Key(i)
	return formPart[E]{l.slice.f, fmt.Sprintf("%s[%d]", l.path, key), func(v *formView, own bool) *E {
		rows := l.slice.in(v, own)
		if rows == nil {
			return nil
		}
		i := v.rows.of(l.path).index(key, len(*rows))
		if i < 0 {
			return nil
		}
		if own {
			*rows = slices.Clip(slices.Clone(*rows)) // an append of the app does not write in it
		}
		return &(*rows)[i]
	}}
}

// Add adds a row at the end. Its errors show as those of any field: not yet, or
// at once if the user tried to send the form.
func (l *FormList[E]) Add(row E) {
	l.change(func(rows []E, k rowKeys) ([]E, rowKeys) {
		return append(rows, row), k.fit(len(rows) + 1)
	})
}

// Remove removes the row at i, with its errors. It does nothing when there is
// none.
func (l *FormList[E]) Remove(i int) {
	l.change(func(rows []E, k rowKeys) ([]E, rowKeys) {
		if !l.has("Remove", i, len(rows)) {
			return nil, k
		}
		k.Keys = slices.Delete(k.Keys, i, i+1)
		return slices.Delete(rows, i, i+1), k
	})
}

// Move takes the row at from to the index to, and the rows between them move by
// one. It does nothing when there is no row at one of the two.
func (l *FormList[E]) Move(from, to int) {
	l.change(func(rows []E, k rowKeys) ([]E, rowKeys) {
		if !l.has("Move", from, len(rows)) || !l.has("Move", to, len(rows)) {
			return nil, k
		}
		k.Keys = moved(k.Keys, from, to)
		return moved(rows, from, to), k
	})
}

func moved[E any](s []E, from, to int) []E {
	x := s[from]
	return slices.Insert(slices.Delete(s, from, from+1), to, x)
}

// change sets the rows and their keys to what do returns, given copies of them.
// Nil rows change nothing.
func (l *FormList[E]) change(do func(rows []E, k rowKeys) ([]E, rowKeys)) {
	l.slice.edit(func(v *formView, s *fieldState) {
		at := l.slice.in(v, true)
		if rows, keys := do(slices.Clone(*at), v.rows.of(l.path).fit(len(*at))); rows != nil {
			*at = slices.Clip(rows)
			v.rows = v.rows.with(l.path, keys)
			l.slice.f.edited(s, v, l.path)
		}
	})
}

// has reports whether i is one of n rows, and warns when it is not.
func (l *FormList[E]) has(method string, i, n int) bool {
	if i >= 0 && i < n {
		return true
	}
	l.slice.f.warn("kit.FormList:"+method, func() string {
		return fmt.Sprintf("kit: FormList.%s got the index %d and the list has %d rows, so it did nothing", method, i, n)
	})
	return false
}

// formList is a [FormList] of any type.
type formList struct {
	list any
	size func(v *formView) int
}

// listKeys has the keys of the rows of each list, by the path of the list. A nil
// one has none, and one that is in the values of a form never changes.
//
// The path of a list is that of the row that has it and where the slice is in the
// row, and that of a row is the one of its list and its key: in "16[3]0[1]", 16
// and 0 are places and 3 and 1 are keys. The struct is "".
type listKeys map[string]rowKeys

func (l *listKeys) of(path string) rowKeys {
	if l == nil {
		return rowKeys{}
	}
	return (*l)[path]
}

// with returns a copy with the keys k for a list.
func (l *listKeys) with(path string, k rowKeys) *listKeys {
	out := listKeys{}
	if l != nil {
		out = maps.Clone(*l)
	}
	out[path] = k
	return &out
}

// without returns a copy with no keys for a list, or l when it has none.
func (l *listKeys) without(path string) *listKeys {
	if l == nil {
		return l
	}
	if _, ok := (*l)[path]; !ok {
		return l
	}
	out := maps.Clone(*l)
	delete(out, path)
	return &out
}

// rowKeys has the keys of the rows of a list. A row past the end of Keys has the
// one it would get if it were added: a list has none here until its length
// changes. No key is used twice, and 0 is none.
type rowKeys struct {
	Keys []int
	Last int // the last key that was given
}

func (k rowKeys) at(i int) int {
	switch {
	case i < 0:
		return i // of no row
	case i < len(k.Keys):
		return k.Keys[i]
	}
	return k.Last + 1 + i - len(k.Keys)
}

// index returns where the row with a key is in a list of n, -1 when it is gone.
func (k rowKeys) index(key, n int) int {
	i := slices.Index(k.Keys, key)
	if key > k.Last {
		i = len(k.Keys) + key - k.Last - 1
	}
	if i >= n {
		return -1
	}
	return i
}

// fit returns a copy with the keys of n rows: the first ones, and new ones.
func (k rowKeys) fit(n int) rowKeys {
	out := rowKeys{slices.Clone(k.Keys[:min(n, len(k.Keys))]), k.Last}
	for len(out.Keys) < n {
		out.Last++
		out.Keys = append(out.Keys, out.Last)
	}
	return out
}
