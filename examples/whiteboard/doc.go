package main

import (
	"cmp"
	"maps"
	"slices"

	"github.com/kuronosu/tela/web"
)

// Action is what an Op does.
type Action string

// The actions. None fails for want of an item, or for finding one: a change
// that someone else overtook does nothing.
const (
	Add    Action = "add"  // Item, unless its ID is there
	Set    Action = "set"  // the properties Props of the item with Item.ID
	Remove Action = "del"  // the item with Item.ID
	Rename Action = "name" // the board, as Item.Text
)

// Op is the smallest change of a board. A Set names the properties that it
// changes, so that of two people who change the same item at once, one its
// place and the other its text, both do.
type Op struct {
	Do    Action `json:"do"`
	Props Props  `json:"set,omitzero"`
	Item  Item   `json:"it"`
}

// clean returns op without what it does not use, which nobody would check, and
// with rounded lengths.
func (op Op) clean() Op {
	it := &op.Item
	it.X, it.Y, it.W, it.H = round(it.X), round(it.Y), round(it.W), round(it.H)
	switch op.Do {
	case Add:
		op.Props = 0
	case Set:
		it := Item{ID: op.Item.ID}
		it.set(op.Item, op.Props)
		op.Item = it
	case Remove:
		op = Op{Do: Remove, Item: Item{ID: op.Item.ID}}
	case Rename:
		op = Op{Do: Rename, Item: Item{Text: op.Item.Text}}
	}
	return op
}

// The limits of a board and of one change of it. A change may touch every item:
// all of them can be selected and moved.
const (
	maxItems  = 4000
	maxOps    = maxItems
	maxWeight = 1_500_000
)

// weight is about how many bytes an item takes, in memory and when it is sent.
func (it Item) weight() int { return 150 + len(it.Text) + 6*len(it.Points) }

func weigh(ops []Op) int {
	n := 0
	for _, op := range ops {
		n += op.Item.weight()
	}
	return n
}

// Doc is what a board has. The server and its clients apply the same changes to
// it in the same order, with this same code, so they have the same.
type Doc struct {
	Title  string
	items  map[string]*Item
	weight int
	order  []*Item // by Z, nil when it has to be made again
}

func newDoc(title string, items []*Item) *Doc {
	d := &Doc{Title: title, items: make(map[string]*Item, len(items))}
	for _, it := range items {
		d.put(it.ID, it)
	}
	return d
}

func (d *Doc) clone() *Doc {
	c := *d
	c.items = maps.Clone(d.items)
	return &c
}

// Items returns the items from the back to the front. It is a slice that never
// changes: the next change makes another one.
func (d *Doc) Items() []*Item {
	if d.order == nil {
		d.order = slices.SortedFunc(maps.Values(d.items), func(a, b *Item) int {
			return cmp.Or(cmp.Compare(a.Z, b.Z), cmp.Compare(a.ID, b.ID))
		})
	}
	return d.order
}

// put sets the item of an ID, nil for none.
func (d *Doc) put(id string, it *Item) {
	if old := d.items[id]; old != nil {
		d.weight -= old.weight()
		delete(d.items, id)
	}
	if it != nil {
		d.weight += it.weight()
		d.items[id] = it
	}
	d.order = nil
}

// apply does what is left to do of op. It returns that, false for nothing, and
// what undoes it.
func (d *Doc) apply(op Op) (did, back Op, ok bool) {
	id := op.Item.ID
	old := d.items[id]
	switch op.Do {
	case Add:
		if old != nil {
			return op, op, false
		}
		it := op.Item
		d.put(id, &it)
		return op, Op{Do: Remove, Item: Item{ID: id}}, true
	case Set:
		if old == nil {
			return op, op, false
		}
		if op.Props = old.differs(op.Item, op.Props); op.Props == 0 {
			return op, op, false
		}
		it := *old
		it.set(op.Item, op.Props)
		d.put(id, &it)
		return op.clean(), Op{Do: Set, Props: op.Props, Item: *old}.clean(), true
	case Remove:
		if old == nil {
			return op, op, false
		}
		d.put(id, nil)
		return op, Op{Do: Add, Item: *old}, true
	case Rename:
		back = Op{Do: Rename, Item: Item{Text: d.Title}}
		d.Title = op.Item.Text
		return op, back, back.Item.Text != d.Title
	}
	return op, op, false
}

// check says why op may not be done, nil when it may or when it does nothing.
func (d *Doc) check(op Op) error {
	switch op.Do {
	case Add:
		return op.Item.check()
	case Set:
		// What counts is the item that it makes: how many points are right
		// depends on its kind.
		if old := d.items[op.Item.ID]; old != nil {
			it := *old
			it.set(op.Item, op.Props)
			return it.check()
		}
		return nil
	case Remove:
		return nil
	case Rename:
		_, err := checkName(op.Item.Text)
		return err
	}
	return invalid("There is no such change.")
}

// change does all of ops or, with an error, none. It returns what they did and
// the changes that undo it, in the order to do them.
func (d *Doc) change(ops []Op) (did, back []Op, err error) {
	if len(ops) > maxOps || weigh(ops) > maxWeight {
		return nil, nil, web.Errorf(web.TooLarge, "That is too much at once.")
	}
	was := d.weight
	for _, op := range ops {
		op = op.clean()
		if err = d.check(op); err != nil {
			break
		}
		if op, undo, ok := d.apply(op); ok {
			did, back = append(did, op), append(back, undo)
		}
	}
	slices.Reverse(back)
	if len(d.items) > maxItems || d.weight > maxWeight && d.weight > was {
		err = web.Errorf(web.Conflict, "The board is full: delete something first.")
	}
	if err != nil {
		for _, op := range back {
			d.apply(op)
		}
		return nil, nil, err
	}
	return did, back, nil
}
