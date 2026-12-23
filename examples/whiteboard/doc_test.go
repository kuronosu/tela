//go:build !js

package main

import (
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/kuronosu/tela/web"
)

func note(id, text string) Item {
	return Item{ID: id, Kind: KindNote, W: 160, H: 140, Text: text}
}

func set(p Props, it Item) Op { return Op{Do: Set, Props: p, Item: it} }
func add(it Item) Op          { return Op{Do: Add, Item: it} }
func remove(id string) Op     { return Op{Do: Remove, Item: Item{ID: id}} }

// contents are the items of a Doc by value, to compare two.
func contents(d *Doc) []Item {
	var out []Item
	for _, it := range d.Items() {
		out = append(out, *it)
	}
	return out
}

// Every change can be taken back, and one that fails halfway leaves nothing.
func TestChange(t *testing.T) {
	d := newDoc("Garden", []*Item{new(note("a", "one")), new(note("b", "two"))})
	before, weight := contents(d), d.weight
	ops := []Op{
		set(SetPlace, Item{ID: "a", X: 10, Y: 20}),
		set(SetText, Item{ID: "a", Text: "changed"}),
		set(SetPlace, Item{ID: "a", X: 30}),
		remove("a"),
		add(note("c", "three")),
		{Do: Rename, Item: Item{Text: "Roof"}},
		remove("nobody"),
		set(SetTone, Item{ID: "nobody", Tone: Red}),
	}
	did, back, err := d.change(ops)
	if err != nil || len(did) != 6 || len(d.items) != 2 || d.Title != "Roof" {
		t.Fatalf("%v, did %d, %d items, %q", err, len(did), len(d.items), d.Title)
	}
	if _, _, err := d.change(back); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(contents(d), before) || d.weight != weight || d.Title != "Garden" {
		t.Errorf("undone it has %+v, %q", contents(d), d.Title)
	}

	_, _, err = d.change(append(ops, set(SetTone, Item{ID: "b", Tone: 99})))
	if !errors.Is(err, web.Invalid) || !reflect.DeepEqual(contents(d), before) || d.weight != weight {
		t.Errorf("a change that fails: %v, and it left %+v", err, contents(d))
	}
}

// What an op does not name is not looked at, so it must not get in.
func TestCleanOp(t *testing.T) {
	d := newDoc("", []*Item{new(note("a", "one"))})
	op := set(SetPlace, Item{ID: "a", X: 1.04, Text: strings.Repeat("x", maxText+1), Tone: 99})
	did, _, err := d.change([]Op{op})
	if err != nil {
		t.Fatal(err)
	}
	if want := (Item{ID: "a", X: 1}); !reflect.DeepEqual(did[0].Item, want) || d.items["a"].Text != "one" {
		t.Errorf("it did %+v", did[0])
	}
}

func TestCheckItem(t *testing.T) {
	line := func(points int) Item {
		return Item{ID: "a", Kind: KindPen, Points: make(Points, 2*points)}
	}
	for _, it := range []Item{
		note("a", ""), note("a", "two\nlines, \t<tab> and ñ"), line(1), line(maxPoints),
		{ID: "a", Kind: KindArrow, Points: make(Points, 6)}, {ID: "a", Kind: KindRect, X: -maxPlace, W: maxSide},
	} {
		if err := it.check(); err != nil {
			t.Errorf("%s: %v", it.Kind, err)
		}
	}
	wrong := func(change func(*Item)) Item {
		it := note("a", "text")
		change(&it)
		return it
	}
	for name, it := range map[string]Item{
		"kind":        wrong(func(it *Item) { it.Kind = "video" }),
		"no ID":       wrong(func(it *Item) { it.ID = "" }),
		"ID":          wrong(func(it *Item) { it.ID = "../a" }),
		"long ID":     wrong(func(it *Item) { it.ID = strings.Repeat("a", 33) }),
		"NaN":         wrong(func(it *Item) { it.X = math.NaN() }),
		"infinite":    wrong(func(it *Item) { it.Y = math.Inf(1) }),
		"far":         wrong(func(it *Item) { it.X = 2 * maxPlace }),
		"negative":    wrong(func(it *Item) { it.W = -1 }),
		"z":           wrong(func(it *Item) { it.Z = math.Inf(-1) }),
		"tone":        wrong(func(it *Item) { it.Tone = tones }),
		"font":        wrong(func(it *Item) { it.Font = -1 }),
		"long text":   wrong(func(it *Item) { it.Text = strings.Repeat("ñ", maxText+1) }),
		"control":     wrong(func(it *Item) { it.Text = "a\x00" }),
		"note points": wrong(func(it *Item) { it.Points = Points{1, 2} }),
		"empty line":  line(0),
		"long line":   line(maxPoints + 1),
		"odd line":    {ID: "a", Kind: KindPen, Points: Points{1, 2, 3}},
		"far point":   {ID: "a", Kind: KindPen, Points: Points{math.MinInt32, 0}},
	} {
		if err := it.check(); !errors.Is(err, web.Invalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestLimitsOfABoard(t *testing.T) {
	d := newDoc("", nil)
	var ops []Op
	for range maxItems {
		ops = append(ops, add(note(newID(), "")))
	}
	if _, _, err := d.change(ops); err != nil {
		t.Fatal(err)
	}
	if _, _, err := d.change([]Op{add(note("one-more", ""))}); !errors.Is(err, web.Conflict) || len(d.items) != maxItems {
		t.Errorf("%d items: %v", len(d.items), err)
	}
	if _, _, err := d.change(append(ops, ops[0])); !errors.Is(err, web.TooLarge) {
		t.Errorf("too many ops: %v", err)
	}

	d = newDoc("", nil)
	big := Item{Kind: KindPen, Points: make(Points, 2*maxPoints)}
	var err error
	for range maxItems {
		big.ID = newID()
		if _, _, err = d.change([]Op{add(big)}); err != nil {
			break
		}
	}
	if !errors.Is(err, web.Conflict) || d.weight > maxWeight {
		t.Errorf("a weight of %d: %v", d.weight, err)
	}
	if _, _, err := d.change([]Op{set(SetPlace, Item{ID: d.Items()[0].ID, X: 5}), remove(d.Items()[1].ID)}); err != nil {
		t.Errorf("a full board can still be changed: %v", err)
	}
}

func TestFit(t *testing.T) {
	it := Item{Kind: KindPen, X: 10, Y: 10, W: 20, H: 10, Points: Points{0, 0, 200, 100}}
	moved, props := it.Fit(it.Box(), Box{15, 5, 20, 10})
	if props != SetPlace || moved.X != 15 || moved.Y != 5 || &moved.Points[0] != &it.Points[0] {
		t.Errorf("moved: %b %+v", props, moved)
	}
	// Half as wide, in a selection that begins at the origin.
	half, props := it.Fit(Box{0, 0, 100, 100}, Box{0, 0, 50, 100})
	if props != SetPlace|SetSize|SetPoints || half.X != 5 || half.W != 10 || half.H != 10 || !reflect.DeepEqual(half.Points, Points{0, 0, 100, 100}) {
		t.Errorf("half: %b %+v", props, half)
	}
	if it.Points[2] != 200 {
		t.Error("Fit wrote to the item")
	}
	flat := Item{Kind: KindArrow, W: 50, Points: Points{0, 0, 250, 0, 500, 0}}
	if wide, _ := flat.Fit(flat.Box(), Box{0, 0, 100, 0}); wide.W != 100 || wide.H != 0 || wide.check() == nil && math.IsNaN(wide.Y) {
		t.Errorf("a flat arrow: %+v", wide)
	}
}

func TestSample(t *testing.T) {
	d := newDoc("", nil)
	var ops []Op
	for _, it := range sample() {
		ops = append(ops, add(*it))
	}
	did, _, err := d.change(ops)
	if err != nil || len(did) != len(ops) {
		t.Fatalf("%d of %d items: %v", len(did), len(ops), err)
	}
	for i, it := range d.Items() {
		if !reflect.DeepEqual(did[i].Item, ops[i].Item) {
			t.Errorf("%s has lengths that are not rounded: %+v", it.ID, ops[i].Item)
		}
	}
}
