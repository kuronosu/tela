package main

import (
	"time"

	"github.com/kuronosu/tela/web"
)

// What crosses between the two sides.

// The functions. A board's ID is all it takes to use it: it is random and long,
// so who has it was given its link.
var (
	MakeBoard = web.Mutation[NewBoard, string]("board.make") // returns its ID
	FindBoard = web.Query[string, BoardInfo]("board.find")
	// Join tells what is on a board and then what changes, for as long as the
	// person is there.
	Join = web.Stream[Visit, Event]("board.join")
	// Post takes what a person who joined does: changes of the board, which
	// come back to everyone through Join, and where they point.
	Post = web.Mutation[Update, Answer]("board.post", web.MaxRequest(4<<20), web.Timeout(10*time.Second))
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
	Changes  []Change  `json:"ch,omitempty"`
	People   []Person  `json:"who,omitempty"`  // who came or moved
	Left     []int     `json:"left,omitempty"` // the Person.ID of who left
}

// Snapshot is a board when someone joins.
type Snapshot struct {
	Me Person
	// Token proves to Post who calls. Only this connection gets it.
	Token string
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

// Update is what a client sends.
type Update struct {
	Board, Token string
	Changes      []Change `json:",omitempty"`
	Now          *Doing   `json:",omitempty"` // nil when it did not change
}

// Answer to an Update says which of its changes were refused, and why. The
// others are done, or were before.
type Answer struct {
	Refused []Refusal `json:",omitempty"`
}

// Refusal is a Change that the server did not do.
type Refusal struct {
	N   int
	Why string
}

// maxDrag is how many items others see move before they are dropped. The rest
// of a larger selection moves at the end.
const maxDrag = 200

// check says what is wrong with what a person does.
func (p Doing) check() error {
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
	if !ok {
		return invalid("That is not on the board.")
	}
	return nil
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
	// slice is not disturbed. Some of More may be there too: a message whose
	// answer was lost comes again.
	whole.Item.Points = append(points, next.More[min(2*(points.Len()-next.From), len(next.More)):]...)
	return whole
}

// since returns the message that brings who has n points of the drawing up to
// date.
func (d *Drawing) since(n int) *Drawing {
	if d == nil || d.Item.Kind != KindPen {
		return d
	}
	next := &Drawing{Item: d.Item, From: n, More: d.Item.Points[2*n:]}
	next.Item.Points = nil
	return next
}
