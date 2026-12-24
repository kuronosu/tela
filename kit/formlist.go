package kit

import (
	"fmt"
	"maps"
	"reflect"
	"slices"

	"github.com/kuronosu/tela/internal/core"
)

// FormList is a slice of the values of a [Form] that the user edits row by row.
// [Form.List] makes it.
//
// Its methods take the index of a row, as in what [Form.Get] returns in a build,
// and as in [Form.Latest] in a handler, where each change counts for the next.
type FormList[E any] struct{ rows formRows[E] }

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
//	    return Form(f.OnSubmit(send),
//	        MapIndex(f.Get().Lines, func(i int, _ Line) tela.Node {
//	            product := lines.Field(i, func(l *Line) *string { return &l.Product })
//	            return Div(Key(lines.Key(i)),
//	                kit.Field{Label: "Product", Error: product.Error(), Children: kit.Input{Bind: product}},
//	                kit.Button{Type: "button", Text: "Remove", OnClick: func() { lines.Remove(i) }})
//	        }),
//	        kit.Button{Type: "button", Text: "Add", OnClick: func() { lines.Add(Line{}) }},
//	        kit.Button{Type: "submit", Text: "Send"})
//	}
//
// The errors of a row, and what the user did in it, go with it when rows are
// added, removed or moved. What is wrong with the slice as a whole is in the
// Error of its own [Form.Field], and shows when the form is sent.
//
// The component that reads [Form.Get] builds at every change. With a long list,
// make each row a component, with lines and i as its fields: it builds again when
// an error comes or goes, or the rows change, and not while the user types.
//
// The elements are values and not pointers. A slice in an element has no FormList:
// edit it whole, with a field of the row, and give its errors to that field.
func (f *Form[T]) List[E any](at func(*T) *[]E) *FormList[E] {
	where := offsetOf("Form.List", at)
	if reflect.TypeFor[E]().Size() == 0 {
		panic(fmt.Sprintf("kit: Form.List got a slice of %s, which has no size: there is nothing to edit in its elements", reflect.TypeFor[E]()))
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if l, ok := f.lists[where]; ok {
		return l.list.(*FormList[E])
	}
	l := &FormList[E]{rowsOf[T, E]{f, where, at}}
	f.lists[where] = formList[T]{list: l, size: func(v *T) int { return len(*at(v)) }}
	return l
}

// Key returns what tells a row from the others for as long as it is in the list,
// for the Key of its element. No other row of the list gets the same one, not even
// later. Rows keep it by index when [Form.Update] or [Form.Reset] change the slice.
func (l *FormList[E]) Key(i int) int { return l.rows.key(i) }

// Field returns a field of the row at i, as [Form.Field] does: at returns its
// address in the element that it is given, or that element for the whole row. It
// is of that row wherever it moves to.
func (l *FormList[E]) Field[V any](i int, at func(*E) *V) *FormField[V] {
	return fieldOf(l.rows.part(i), "FormList.Field", at)
}

// Add adds a row at the end. Its errors show as those of any field: not yet, or
// at once if the user tried to send the form.
func (l *FormList[E]) Add(row E) {
	l.rows.change(func(rows []E, k rowKeys) ([]E, rowKeys) {
		return append(rows, row), k.fit(len(rows) + 1)
	})
}

// Remove removes the row at i, with its errors. It does nothing when there is
// none.
func (l *FormList[E]) Remove(i int) {
	l.rows.change(func(rows []E, k rowKeys) ([]E, rowKeys) {
		if !l.rows.has("Remove", i, len(rows)) {
			return nil, k
		}
		k.Keys = slices.Delete(k.Keys, i, i+1)
		return slices.Delete(rows, i, i+1), k
	})
}

// Move takes the row at from to the index to, and the rows between them move by
// one. It does nothing when there is no row at one of the two.
func (l *FormList[E]) Move(from, to int) {
	l.rows.change(func(rows []E, k rowKeys) ([]E, rowKeys) {
		if !l.rows.has("Move", from, len(rows)) || !l.rows.has("Move", to, len(rows)) {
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

// formRows is the slice of a FormList, for who does not know the type of the
// values of the form.
type formRows[E any] interface {
	key(i int) int
	part(i int) formPart[E]
	// change sets the rows and their keys to what do returns, given copies of
	// them. Nil rows change nothing.
	change(do func(rows []E, k rowKeys) ([]E, rowKeys))
	// has reports whether i is one of n rows, and warns when it is not.
	has(method string, i, n int) bool
}

// rowsOf is the formRows of a form of T.
type rowsOf[T, E any] struct {
	f     *Form[T]
	where uintptr // the slice, in T
	at    func(*T) *[]E
}

func (r rowsOf[T, E]) in(s *formState[T]) *[]E {
	return core.FieldIn("Form.List", &s.Values, r.at)
}

func (r rowsOf[T, E]) key(i int) int { return core.Seen(r.f.value, r.f.shown).Rows.of(r.where).at(i) }

func (r rowsOf[T, E]) part(i int) formPart[E] {
	key := r.key(i)
	return partOf[T, E]{f: r.f, list: r.where, row: key, in: func(s *formState[T], own bool) *E {
		rows := r.in(s)
		i := s.Rows.of(r.where).index(key, len(*rows))
		if i < 0 {
			return nil
		}
		if own {
			*rows = slices.Clip(slices.Clone(*rows)) // an append of the app does not write in it
		}
		return &(*rows)[i]
	}}
}

func (r rowsOf[T, E]) change(do func(rows []E, k rowKeys) ([]E, rowKeys)) {
	f := r.f
	f.change(func() {
		s := f.value.Latest()
		at := r.in(&s)
		rows, keys := do(slices.Clone(*at), s.Rows.of(r.where).fit(len(*at)))
		if rows == nil {
			return
		}
		*at = slices.Clip(rows)
		s.Rows = s.Rows.with(r.where, keys)
		f.value.Set(s)
		// It is an edit of the slice, too.
		k := fieldKey{offset: r.where, typ: reflect.TypeFor[[]E]()}
		if _, ok := f.fields[k]; ok {
			f.states[k] = fieldState{edited: true, left: f.states[k].left}
		}
	})
}

func (r rowsOf[T, E]) has(method string, i, n int) bool {
	if i >= 0 && i < n {
		return true
	}
	r.f.warn("kit.FormList:"+method, func() string {
		return fmt.Sprintf("kit: FormList.%s got the index %d and the list has %d rows, so it did nothing", method, i, n)
	})
	return false
}

// formList is what a form of T knows of a list.
type formList[T any] struct {
	list any // the FormList
	size func(*T) int
}

// listKeys has the keys of the rows of each list, by where its slice is. A nil
// one has none, and one that is in the values of a form never changes.
type listKeys map[uintptr]rowKeys

func (l *listKeys) of(where uintptr) rowKeys {
	if l == nil {
		return rowKeys{}
	}
	return (*l)[where]
}

// with returns a copy with the keys k in a list.
func (l *listKeys) with(where uintptr, k rowKeys) *listKeys {
	out := listKeys{}
	if l != nil {
		out = maps.Clone(*l)
	}
	out[where] = k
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
