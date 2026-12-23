package main

import "github.com/kuronosu/tela/web"

// What crosses between the two sides.

// The functions. A board's ID is all it takes to use it: it is random and long,
// so who has it was given its link.
var (
	MakeBoard = web.Mutation[NewBoard, string]("board.make") // returns its ID
	FindBoard = web.Query[string, BoardInfo]("board.find")
	// Live is a board for as long as a person is on it. The server says what is
	// there and then what happens, and the client what the person does: changes,
	// which come back to everyone in their order, and where they point.
	Live = web.Socket[Visit, Update, Event]("board.live", web.MaxRequest(4<<20))
)

// NewBoard asks for a board: an empty one, or a copy of the sample.
type NewBoard struct{ Sample bool }

// BoardInfo is what a page says of a board before anyone joins.
type BoardInfo struct{ Title string }

// Visit is how a person joins a board.
type Visit struct {
	Board, Name string
	// Session is a secret that the client makes once and keeps while it runs.
	// By it the server knows, when the client comes back after a lost
	// connection, which of its changes it has already.
	Session string
}

// Event is what happened since the last one. A client that could not keep up
// gets several things in one.
type Event struct {
	Snapshot *Snapshot `json:"snap,omitempty"` // in the first one only
	Changes  []Change  `json:"ch,omitempty"`   // of everyone, this client too
	Refused  []Refusal `json:"no,omitempty"`   // of this client
	People   []Person  `json:"who,omitempty"`  // who came or moved
	Left     []int     `json:"left,omitempty"` // the Person.ID of who left
}

// Snapshot is a board when someone joins.
type Snapshot struct {
	Me    Person
	Title string
	Items []*Item
	Seq   int // the number of the last change that is in it
	Last  int // the Change.N of the session's last change that is in it
}

// Change is what happens at once, all of it or nothing: moving a selection,
// undoing.
type Change struct {
	// N is the client's number for it, one more each time. The server does
	// not do a second time what a client sends again.
	N   int  `json:"n"`
	Ops []Op `json:"ops,omitempty"`
	// Seq is its place among the board's changes, and By the Person.ID of who
	// did it. The server sets them.
	Seq int `json:"seq,omitzero"`
	By  int `json:"by,omitzero"`
}

// Person is someone who is on a board now. None of it is kept.
type Person struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	Tone Tone   `json:"c"`
	Doing
}

// Doing is what a person does right now.
type Doing struct {
	// X and Y are where they point, if Here: their pointer is over the board.
	X    float64  `json:"x,omitzero"`
	Y    float64  `json:"y,omitzero"`
	Here bool     `json:"here,omitzero"`
	Draw *Drawing `json:"draw,omitempty"`
	Drag *Drag    `json:"drag,omitempty"`
}

// Drawing is an item that is being drawn and is not on the board yet. The line
// of a pen grows: each message has only what is new of it.
type Drawing struct {
	Item Item   `json:"it"`             // of a pen, without its points
	From int    `json:"from,omitzero"`  // how many came before
	More Points `json:"more,omitempty"` // of a pen
}

// Drag is a selection being moved or stretched, from the box around it to
// another one, and not dropped yet.
type Drag struct {
	IDs  []string `json:"ids"`
	From Box      `json:"from"`
	To   Box      `json:"to"`
}

// Update is what a person did since the last one.
type Update struct {
	Changes []Change `json:"ch,omitempty"`
	Now     *Doing   `json:"now,omitempty"` // nil when it did not change
}

// Refusal is a Change that the server did not do.
type Refusal struct {
	N   int    `json:"n"`
	Why string `json:"why"`
}

// maxDrag is how many items others see move before they are dropped. The rest
// of a larger selection moves at the end.
const maxDrag = 200

// valid is whether it can be shown to others.
func (p Doing) valid() bool {
	ok := within(p.X, -maxPlace, maxPlace) && within(p.Y, -maxPlace, maxPlace)
	if d := p.Drag; d != nil {
		ok = ok && len(d.IDs) <= maxDrag
		for _, id := range d.IDs {
			ok = ok && validID(id)
		}
		for _, b := range []Box{d.From, d.To} {
			ok = ok && within(b.X, -maxPlace, maxPlace) && within(b.Y, -maxPlace, maxPlace) &&
				within(b.W, 0, 2*maxPlace) && within(b.H, 0, 2*maxPlace)
		}
	}
	return ok
}

// extend returns the drawing d, nil for none, with the message next added to it:
// all the points are in its Item. It is nil if points between are missing.
func (d *Drawing) extend(next *Drawing) *Drawing {
	if next == nil || next.Item.Kind != KindPen {
		return next
	}
	var points Points
	if d != nil && d.Item.ID == next.Item.ID {
		points = d.Item.Points
	}
	if next.From < 0 || next.From > points.Len() {
		return nil
	}
	whole := &Drawing{Item: next.Item}
	// Points only ever go after those that are there, so who reads the shorter
	// slice is not disturbed.
	whole.Item.Points = append(points, next.More[min(2*(points.Len()-next.From), len(next.More)):]...)
	return whole
}

// since returns the message that brings who has the drawing before, nil for
// none, up to d.
func (d *Drawing) since(before *Drawing) *Drawing {
	if d == nil || d.Item.Kind != KindPen {
		return d
	}
	n := 0
	if before != nil && before.Item.ID == d.Item.ID && before.Item.Points.Len() <= d.Item.Points.Len() {
		n = before.Item.Points.Len()
	}
	next := &Drawing{Item: d.Item, From: n, More: d.Item.Points[2*n:]}
	next.Item.Points = nil
	return next
}
