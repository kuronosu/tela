package main

import (
	"crypto/rand"
	"slices"
	"sync"

	"github.com/kuronosu/tela"
)

// Client is a board as the person at this screen has it: what the server
// confirmed, and on top of it what they did that is still on its way. So their
// own changes show at once, and do not jump back when someone else's arrive
// first.
//
// Its methods never wait for the server, so a handler may call them, and they
// are safe from any goroutine. Changes and their undo are in undo.go, and what
// goes to the server and comes from it in connection.go.
type Client struct {
	views Views         // zero in a test without a screen
	wake  chan struct{} // there may be something to send

	mu        sync.Mutex
	visit     Visit
	leave     func() // ends the connection there is, for run to join again
	state     State
	me        int      // the Person.ID of this connection
	seq       int      // of the last change in confirmed
	confirmed *Doc     // what the server says
	view      *Doc     // with pending done to it
	pending   []Change // not confirmed yet, the oldest first
	last      int      // the N of the last change made
	undo      []step
	redo      []step
	others    []Person // by ID; a Drawing has all its points
	broken    error    // why the line that was being drawn ended before Finish
	now       Doing    // of this person; its Draw has all its points
}

// Views are what a Client shows, as Values: a Canvas that reads one draws again
// when it changes, and no component builds for it.
type Views struct {
	// Items are in the order to draw them. They have what is being drawn and
	// dragged, by anyone, where it is now.
	Items *tela.Value[[]*Item]
	// Cursors are the others with what they do, new at each of their moves,
	// and People are the same when someone comes, leaves or changes their
	// name: a list of names
	// reads that one.
	Cursors *tela.Value[[]Person]
	People  *tela.Value[[]Person]
	// State has Saving only while Offline, so that no component builds each time
	// that a change is on its way or arrived.
	State *tela.Value[State]
}

// State is what a screen says of the board around it.
type State struct {
	Phase Phase
	Err   string // why, when it Failed
	// Name and Tone are of the person at this screen. The server gives the
	// tone, so that of few people none has another's.
	Name  string
	Tone  Tone
	Title string
	// Saving is whether a change is still on its way.
	Saving           bool
	CanUndo, CanRedo bool
	// Refusals counts the changes that the server refused, which are gone from
	// the screen, and Refused says why the last one was.
	Refusals int
	Refused  string
}

// Phase is how the connection is.
type Phase int

// The phases. A board can be changed while it is Offline: what is done then is
// sent later.
const (
	Connecting Phase = iota
	Online
	Offline // lost, and trying again
	Failed  // for good: there is no such board, or it was full of people at first
)

func newClient(board, name string) *Client {
	return &Client{
		visit: Visit{Board: board, Name: name, Session: rand.Text()},
		wake:  make(chan struct{}, 1),
		state: State{Name: name},
		// Before the first snapshot there is nothing to see, or to change.
		confirmed: newDoc("", nil), view: newDoc("", nil),
	}
}

// useClient joins a board, for as long as the component is there. Give the
// component a key with the board: a Client is of one.
func useClient(board, name string) (*Client, Views) {
	v := Views{
		Items:   tela.UseValue([]*Item(nil)),
		Cursors: tela.UseValue([]Person(nil)),
		People:  tela.UseValue([]Person(nil)),
		State:   tela.UseValue(State{Name: name}),
	}
	c := tela.UseOnce(func() *Client {
		c := newClient(board, name)
		c.views = v
		return c
	})
	tela.UseGo(c.run, tela.Once)
	tela.UseEffectDo(func() { c.SetName(name) }, name)
	return c, v
}

// SetName gives the person another name, which the others see once it joins
// again: the same session, so what is pending is sent then, and Undo has all
// there was.
func (c *Client) SetName(name string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if name == c.visit.Name {
		return
	}
	c.visit.Name, c.state.Name = name, name
	if c.leave != nil {
		c.leave()
	}
	c.show(false)
}

// Items returns what Views.Items has, as it is right now.
func (c *Client) Items() []*Item {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.items()
}

// Item returns an item of the board, nil when there is none.
func (c *Client) Item(id string) *Item {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.view.items[id]
}

// Others returns who else is on the board and what they do.
func (c *Client) Others() []Person {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.others
}

// State returns how things are.
func (c *Client) State() State {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state
}

// Do makes a change of the board, all of ops or, with an error that says why,
// none. One Undo takes it back.
func (c *Client) Do(ops ...Op) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.do(ops, false)
}

// DoMore is Do for what goes on with the last change: the next letter of a
// text, a slider that is still moving. One Undo takes back all of it.
func (c *Client) DoMore(ops ...Op) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.do(ops, true)
}

// AddItem puts an item on the board, in front of the others unless it has a Z,
// and returns its ID.
func (c *Client) AddItem(it Item) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	it = c.mine(it)
	return it.ID, c.do([]Op{{Do: Add, Item: it}}, false)
}

// Begin starts to draw an item, which others see and the board does not have
// before Finish. That of a pen begins at X and Y, and Extend draws its line;
// any other changes with Redraw.
func (c *Client) Begin(it Item) {
	c.mu.Lock()
	defer c.mu.Unlock()
	it = c.mine(it)
	it.X, it.Y = round(it.X), round(it.Y)
	if it.Kind == KindPen {
		it.Points = Points{0, 0}
	}
	c.now.Draw, c.broken = &Drawing{Item: it}, nil
	c.moves()
}

// Extend takes the line that is being drawn to a point of the board. A line
// longer than an item may have goes on in another one.
func (c *Client) Extend(x, y float64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	d := c.now.Draw
	if d == nil || d.Item.Kind != KindPen {
		return
	}
	dx, dy := round(x-d.Item.X), round(y-d.Item.Y)
	// Half of what an item may measure, on each side of where it began.
	if !within(dx, -maxSide/2, maxSide/2) || !within(dy, -maxSide/2, maxSide/2) {
		return
	}
	px, py := int32(dx*10), int32(dy*10)
	n := len(d.Item.Points)
	if d.Item.Points[n-2] == px && d.Item.Points[n-1] == py {
		return
	}
	if d.Item.Points.Len() == maxPoints {
		lastX, lastY := d.Item.Points.At(maxPoints - 1)
		next := d.Item
		next.Points = Points{0, 0}
		next.X, next.Y = round(d.Item.X+lastX), round(d.Item.Y+lastY)
		if c.broken = c.finish(); c.broken != nil {
			return
		}
		next.Z = 0
		next = c.mine(next)
		px, py = int32((round(x-next.X))*10), int32((round(y-next.Y))*10)
		d = &Drawing{Item: next}
	}
	// Another Drawing, and the same points with one after them: the one there
	// was may be on its way to the server.
	longer := *d
	longer.Item.Points = append(d.Item.Points, px, py)
	c.now.Draw = &longer
	c.moves()
}

// Redraw changes the item that is being drawn, a shape or an arrow, to it.
func (c *Client) Redraw(it Item) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if d := c.now.Draw; d != nil && d.Item.Kind != KindPen {
		it.ID, it.Kind, it.Z, it.By = d.Item.ID, d.Item.Kind, d.Item.Z, d.Item.By
		c.now.Draw = &Drawing{Item: it}
		c.moves()
	}
}

// Finish puts what is being drawn on the board, and returns its ID.
func (c *Client) Finish() (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.now.Draw == nil {
		err := c.broken
		c.broken = nil
		return "", err
	}
	id := c.now.Draw.Item.ID
	return id, c.finish()
}

func (c *Client) finish() error {
	it := c.now.Draw.Item.tidy()
	c.now.Draw = nil
	c.moves()
	return c.do([]Op{{Do: Add, Item: it}}, false)
}

// Cancel forgets what is being drawn or dragged.
func (c *Client) Cancel() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now.Draw, c.now.Drag, c.broken = nil, nil, nil
	c.moves()
}

// Drag shows some items as they are when what is in the box from fills the box
// to (Item.Fit), here and to the others, until Drop or Cancel.
func (c *Client) Drag(ids []string, from, to Box) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now.Drag = &Drag{IDs: slices.Clone(ids), From: from, To: to}
	c.moves()
}

// Drop leaves the items that are being dragged where they are.
func (c *Client) Drop() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	d := c.now.Drag
	if d == nil {
		return nil
	}
	c.now.Drag = nil
	c.moves()
	var ops []Op
	for _, id := range d.IDs {
		if it := c.view.items[id]; it != nil {
			moved, props := it.Fit(d.From, d.To)
			ops = append(ops, Op{Do: Set, Props: props, Item: moved})
		}
	}
	return c.do(ops, false)
}

// Point says where on the board the person points, and Leave that they do not.
func (c *Client) Point(x, y float64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	x, y = round(min(max(x, -maxPlace), maxPlace)), round(min(max(y, -maxPlace), maxPlace))
	if !c.now.Here || x != c.now.X || y != c.now.Y {
		c.now.X, c.now.Y, c.now.Here = x, y, true
		c.sends()
	}
}

// Leave is for when the pointer leaves the board.
func (c *Client) Leave() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.now.Here {
		c.now.Here = false
		c.sends()
	}
}

// The rest is with c.mu held.

// mine gives a new item its ID, its author and a place in front.
func (c *Client) mine(it Item) Item {
	it.ID, it.By = newID(), c.visit.Name
	if items := c.view.Items(); it.Z == 0 && len(items) > 0 {
		it.Z = min(items[len(items)-1].Z+1, maxZ)
	}
	return it
}

// moves is after a change of what is being drawn or dragged.
func (c *Client) moves() {
	c.show(true)
	c.sends()
}

// sends is after a change of what there is to send.
func (c *Client) sends() {
	select {
	case c.wake <- struct{}{}:
	default: // it is awake
	}
}

// items are those of the board, with what is being dragged where it is now, and
// what is being drawn.
func (c *Client) items() []*Item {
	items := c.view.Items()
	drags := map[string]*Drag{}
	var drawn []*Item
	doing := func(p Doing) {
		if p.Drag != nil {
			for _, id := range p.Drag.IDs {
				drags[id] = p.Drag
			}
		}
		if p.Draw != nil && c.view.items[p.Draw.Item.ID] == nil {
			drawn = append(drawn, &p.Draw.Item)
		}
	}
	for _, p := range c.others {
		doing(p.Doing)
	}
	doing(c.now) // the last one, which counts
	if len(drags) == 0 {
		return append(slices.Clip(items), drawn...)
	}
	items = slices.Clone(items)
	for i, it := range items {
		if d := drags[it.ID]; d != nil {
			// Someone else's boxes may be anything.
			if moved, _ := it.Fit(d.From, d.To); moved.check() == nil {
				items[i] = &moved
			}
		}
	}
	return append(items, drawn...)
}

// show gives the screen the state, and the items if they changed. A Value only
// takes note, so this is no work for each message, and it is done with the lock
// for the last one to be the last.
func (c *Client) show(items bool) {
	c.state.Title = c.view.Title
	c.state.Saving = len(c.pending) > 0
	c.state.CanUndo, c.state.CanRedo = len(c.undo) > 0, len(c.redo) > 0
	if c.views.State == nil {
		return
	}
	// While there is a connection Saving changes with every word of the server.
	state := c.state
	state.Saving = state.Saving && state.Phase == Offline
	c.views.State.Set(state)
	if items {
		c.views.Items.Set(c.items())
	}
}
