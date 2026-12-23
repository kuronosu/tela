//go:build !js

package main

import (
	"errors"
	"testing"

	"github.com/kuronosu/tela/web"
)

// A Client without a connection: the test is the server.

// joined is a client whose server has some items; its person has the ID 1.
func joined(items ...Item) *Client {
	c := newClient("BOARD", "Ana")
	var list []*Item
	for _, it := range items {
		list = append(list, &it)
	}
	c.receive(Event{Snapshot: &Snapshot{Me: Person{ID: 1, Name: "Ana", Tone: Red}, Title: "Garden", Items: list}})
	return c
}

// from is an event with a change of someone else.
func from(by int, ops ...Op) Event { return Event{Changes: []Change{{N: 1, By: by, Ops: ops}}} }

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// One's own change stays on the screen from the moment it is made, whatever
// arrives before the server's word on it.
func TestPendingOverConfirmed(t *testing.T) {
	c := joined(note("a", "one"))
	must(t, c.Do(set(SetPlace, Item{ID: "a", X: 10})))
	if it := c.Item("a"); it.X != 10 || !c.State().Saving {
		t.Errorf("at once it is at %v", it.X)
	}
	c.receive(from(2, set(SetPlace, Item{ID: "a", X: 99}), set(SetText, Item{ID: "a", Text: "Ben's"})))
	if it := c.Item("a"); it.X != 10 || it.Text != "Ben's" {
		t.Errorf("with someone else's change: %v %q", it.X, it.Text)
	}
	if c.confirmed.items["a"].X != 99 {
		t.Error("the server's word is lost")
	}
	u, _ := c.take("token")
	c.receive(from(1, u.Changes[0].Ops...))
	if it := c.Item("a"); it.X != 10 || c.State().Saving {
		t.Errorf("confirmed: %v, saving %v", it.X, c.State().Saving)
	}
	c.receive(from(2, remove("a")))
	if c.Item("a") != nil {
		t.Error("it was deleted")
	}
	must(t, c.Do(set(SetPlace, Item{ID: "a", X: 11}))) // of what is not there: nothing
	if c.State().Saving {
		t.Error("a change of nothing is sent")
	}
}

// A refused change goes, and what was right stays.
func TestRefused(t *testing.T) {
	c := joined(note("a", "one"))
	must(t, c.Do(set(SetText, Item{ID: "a", Text: "no"})))
	must(t, c.Do(set(SetTone, Item{ID: "a", Tone: Red})))
	u, _ := c.take("token")
	c.posts(u, Answer{Refused: []Refusal{{N: 1, Why: "not that"}}}, nil)
	it, s := c.Item("a"), c.State()
	if it.Text != "one" || it.Tone != Red || !s.Saving || s.Refusals != 1 || s.Refused != "not that" {
		t.Errorf("%q %v, %+v", it.Text, it.Tone, s)
	}
	must(t, c.Undo()) // the tone
	must(t, c.Undo()) // the text, which is already so
	if it := c.Item("a"); it.Text != "one" || it.Tone != Plain || c.State().CanUndo {
		t.Errorf("undone: %+v", it)
	}

	// An error of the whole request refuses all of it; a lost one, nothing.
	c = joined(note("a", "one"))
	must(t, c.Do(set(SetText, Item{ID: "a", Text: "again"})))
	u, _ = c.take("token")
	c.posts(u, Answer{}, web.Unavailable)
	if !c.State().Saving {
		t.Error("a change was given up with the connection")
	}
	again, ok := c.take("token")
	if !ok || len(again.Changes) != len(u.Changes) {
		t.Fatalf("sent again: %v %+v", ok, again)
	}
	c.posts(again, Answer{}, web.Internal)
	if c.State().Saving || c.Item("a").Text != "one" {
		t.Error("a refused request is still there")
	}
}

// After a lost connection the snapshot has some of what was on its way.
func TestSnapshotSettles(t *testing.T) {
	c := joined()
	for _, id := range []string{"a", "b"} {
		must(t, c.Do(add(note(id, id))))
	}
	c.take("token")
	c.receive(Event{Snapshot: &Snapshot{Me: Person{ID: 1}, Items: []*Item{new(note("a", "a"))}, Last: 1}})
	u, _ := c.take("other")
	if len(u.Changes) != 1 || u.Changes[0].N != 2 || len(c.Items()) != 2 {
		t.Errorf("sent again: %+v; shown: %d", u.Changes, len(c.Items()))
	}
}

func TestUndoIsOnesOwn(t *testing.T) {
	c := joined(note("a", "one"), note("b", "two"))
	must(t, c.Do(set(SetPlace, Item{ID: "a", X: 10}), set(SetPlace, Item{ID: "b", X: 10})))
	must(t, c.Do(set(SetTone, Item{ID: "b", Tone: Red})))
	c.receive(from(2, set(SetPlace, Item{ID: "b", X: 50}), set(SetText, Item{ID: "a", Text: "Ben's"}), set(SetTone, Item{ID: "b", Tone: Blue})))
	// Ana's changes of b are pending, so they are still over Ben's.
	u, _ := c.take("token")
	for _, ch := range u.Changes {
		ch.By = 1
		c.receive(Event{Changes: []Change{ch}})
	}
	// Now Ben changes b's place and tone after her.
	c.receive(from(2, set(SetPlace, Item{ID: "b", X: 70}), set(SetTone, Item{ID: "b", Tone: Green})))
	must(t, c.Undo())
	if a, b := c.Item("a"), c.Item("b"); a.X != 0 || a.Text != "Ben's" || b.X != 70 || b.Tone != Green {
		t.Errorf("undone: %+v %+v", a, b)
	}
	if s := c.State(); s.CanUndo || !s.CanRedo {
		t.Errorf("a step with nothing left was not passed over: %+v", s)
	}
	must(t, c.Redo())
	if a, b := c.Item("a"), c.Item("b"); a.X != 10 || b.X != 70 {
		t.Errorf("redone: %+v %+v", a, b)
	}

	// What someone else deleted does not come back, and what Ana deleted does,
	// as it was then.
	c.receive(from(2, remove("a")))
	must(t, c.Undo())
	if c.Item("a") != nil {
		t.Error("undoing a move brought an item back")
	}
	must(t, c.Do(remove("b")))
	must(t, c.Undo())
	if b := c.Item("b"); b == nil || b.X != 70 || b.Text != "two" {
		t.Errorf("undeleted: %+v", b)
	}
	must(t, c.Redo())
	if c.Item("b") != nil {
		t.Error("deleted again, it is there")
	}
	// Undoing an item that someone else deleted already.
	id, err := c.AddItem(note("", "mine"))
	must(t, err)
	c.receive(from(2, remove(id)))
	c.rebase()
	must(t, c.Undo())
	must(t, c.Undo())
	if b := c.Item("b"); b == nil {
		t.Error("the step before was not undone")
	}
}

func TestDoMore(t *testing.T) {
	c := joined(note("a", ""))
	for _, text := range []string{"h", "hi", "hi!"} {
		must(t, c.DoMore(set(SetText, Item{ID: "a", Text: text})))
	}
	must(t, c.Undo())
	if text := c.Item("a").Text; text != "" || c.State().CanUndo {
		t.Errorf("one undo left %q", text)
	}
	must(t, c.Redo())
	if text := c.Item("a").Text; text != "hi!" {
		t.Errorf("one redo made %q", text)
	}
}

func TestBeforeJoining(t *testing.T) {
	c := newClient("BOARD", "Ana")
	if _, err := c.AddItem(note("", "")); !errors.Is(err, web.Unavailable) {
		t.Errorf("before the board is here: %v", err)
	}
	must(t, c.Undo())
}

// A stroke is sent as it grows, each point once, and is one item at the end.
func TestStroke(t *testing.T) {
	c := joined()
	c.Begin(Item{Kind: KindPen, X: 100, Y: 100, Line: 2})
	sent := 0
	for i := range 50 {
		c.Extend(100-float64(i), 100+float64(i)/2)
		if i%10 == 9 {
			u, ok := c.take("token")
			if !ok || len(u.Now.Draw.Item.Points) != 0 {
				t.Fatalf("message %d: %v %+v", i, ok, u.Now)
			}
			sent += u.Now.Draw.More.Len()
			c.posts(u, Answer{}, nil)
		}
	}
	if items := c.Items(); sent != 50 || len(items) != 1 || c.Item(items[0].ID) != nil {
		t.Errorf("%d points sent, %d items shown", sent, len(items))
	}
	id, err := c.Finish()
	must(t, err)
	it := c.Item(id)
	if it == nil || it.X != 51 || it.Y != 100 || it.W != 49 || it.H != 24.5 || it.Points.Len() != 50 || it.By != "Ana" {
		t.Fatalf("finished: %+v", it)
	}
	if x, y := it.Points.At(0); x != 49 || y != 0 {
		t.Errorf("it begins at %v, %v", x, y)
	}

	c.Begin(Item{Kind: KindRect, X: 5, Y: 5})
	c.Redraw(Item{X: 5, Y: 5, W: 30, H: 20})
	if items := c.Items(); len(items) != 2 || items[1].W != 30 {
		t.Errorf("a shape that is drawn: %+v", items[1])
	}
	c.Cancel()
	if len(c.Items()) != 1 {
		t.Error("a cancelled shape is there")
	}
}

func TestLongStroke(t *testing.T) {
	c := joined()
	c.Begin(Item{Kind: KindPen})
	for i := range 2*maxPoints + 10 {
		c.Extend(float64(i%7), float64(i)/10+0.1)
	}
	c.Extend(1e9, 0) // from a mistake of the caller: too far
	_, err := c.Finish()
	must(t, err)
	items := c.Items()
	if len(items) != 3 {
		t.Fatalf("%d items", len(items))
	}
	for i, it := range items[1:] {
		before := items[i]
		x0, y0 := before.Points.At(before.Points.Len() - 1)
		x1, y1 := it.Points.At(0)
		if dx, dy := round(before.X+x0-it.X-x1), round(before.Y+y0-it.Y-y1); dx != 0 || dy != 0 {
			t.Errorf("a gap of %v, %v", dx, dy)
		}
	}
}

func TestDrag(t *testing.T) {
	c := joined(note("a", ""), note("b", ""))
	c.Drag([]string{"a", "b"}, Box{0, 0, 160, 140}, Box{30, 0, 160, 140})
	if items := c.Items(); items[0].X != 30 || c.Item("a").X != 0 || c.State().Saving {
		t.Errorf("dragged: %v", items[0].X)
	}
	must(t, c.Drop())
	must(t, c.Undo())
	if a, b := c.Item("a"), c.Item("b"); a.X != 0 || b.X != 0 || c.State().CanUndo {
		t.Error("a drop is more than one step")
	}

	// Someone else's, which may be anything.
	c.receive(Event{People: []Person{{ID: 2, Name: "Ben", Doing: Doing{Drag: &Drag{IDs: []string{"b"}, To: Box{X: 5}}}}}})
	if items := c.Items(); items[1].X != 5 {
		t.Errorf("Ben drags it to %v", items[1].X)
	}
	c.receive(Event{People: []Person{{ID: 2, Name: "Ben", Doing: Doing{Drag: &Drag{IDs: []string{"b"}, From: Box{W: 1e-300}, To: Box{W: maxPlace}}}}}})
	if items := c.Items(); items[1].W != 160 {
		t.Errorf("a drag that cannot be: %+v", items[1])
	}
	c.receive(Event{Left: []int{2}})
	if items := c.Items(); items[1].X != 0 || len(c.Others()) != 0 {
		t.Error("what Ben was doing stayed")
	}
}

// What is shown is made again for a change, not for each move of a pointer.
func TestMovesAreCheap(t *testing.T) {
	var many []Item
	for range 2000 {
		many = append(many, note(newID(), ""))
	}
	c := joined(many...)
	before := c.Items()
	for i := range 20 {
		c.receive(Event{People: []Person{{ID: i + 2, Doing: Doing{X: float64(i), Here: true}}}})
	}
	if after := c.Items(); &after[0] != &before[0] {
		t.Error("the list of items was made again for a cursor")
	}
}
