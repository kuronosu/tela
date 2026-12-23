package main

import (
	"context"
	"crypto/rand"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/web"
)

// Client is a board as the person at this screen has it: what the server
// confirmed, and on top of it what they did that is still on its way. So their
// own changes show at once, and do not jump back when someone else's arrive
// first.
//
// Its methods never wait for the server, so a handler may call them, and they
// are safe from any goroutine.
type Client struct {
	visit Visit
	views Views         // zero in a test without a screen
	wake  chan struct{} // there may be something to send

	mu        sync.Mutex
	state     State
	me        int      // the Person.ID of this connection
	seq       int      // of the last change in confirmed
	confirmed *Doc     // what the server says
	view      *Doc     // with pending done to it
	pending   []Change // not confirmed yet, the oldest first
	last      int      // the N of the last change made
	posted    int      // the N of the last one that this connection took
	undo      []step
	redo      []step
	others    []Person // by ID; a Drawing has all its points

	now      Doing // of this person; its Draw has all its points
	unsent   bool  // there may be something that was not sent
	sentDraw int   // how many points of now.Draw were
}

// Views are what a Client shows, as Values: a Canvas that reads one draws again
// when it changes, and no component builds for it.
type Views struct {
	// Items are in the order to draw them. They have what is being drawn and
	// dragged, by anyone, where it is now.
	Items *tela.Value[[]*Item]
	// Cursors are the others with what they do, new at each of their moves,
	// and People are the same when someone comes or leaves: a list of names
	// reads that one.
	Cursors *tela.Value[[]Person]
	People  *tela.Value[[]Person]
	// State is without its Saving, so that no component builds each time that
	// a change is on its way or arrived.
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
	Failed  // for good: there is no such board, or it is full of people
)

// step is something that can be undone.
type step struct {
	back []Op // what undoes it, in order
	// after has the items as the step left them, nil for one that it removed,
	// and title the board's. What is no longer so, someone changed since.
	after map[string]*Item
	title string
}

// How often a client sends: 20 times a second at most, and when nothing happens
// often enough for the server to know that it is there (maxSilence).
const (
	postGap   = 50 * time.Millisecond
	postRetry = time.Second
	postIdle  = 20 * time.Second
)

const maxUndo = 200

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
// component a key with both arguments: a Client is of one board and one name.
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
	return c, v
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
	c.now.Draw, c.sentDraw = &Drawing{Item: it}, 0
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
		if c.finish() != nil {
			return
		}
		next.Z = 0
		next = c.mine(next)
		px, py = int32((round(x-next.X))*10), int32((round(y-next.Y))*10)
		d, c.sentDraw = &Drawing{Item: next}, 0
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
		return "", nil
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
	c.now.Draw, c.now.Drag = nil, nil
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

// Undo takes back this person's last change, and nobody else's: what someone
// changed after it stays as they left it. Of a step that has nothing left to
// take back it goes on to the one before.
func (c *Client) Undo() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.takeBack(&c.undo, &c.redo)
}

// Redo does again what Undo took back.
func (c *Client) Redo() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.takeBack(&c.redo, &c.undo)
}

// The rest is with c.mu held, but for the goroutines.

// mine gives a new item its ID, its author and a place in front.
func (c *Client) mine(it Item) Item {
	it.ID, it.By = newID(), c.visit.Name
	if items := c.view.Items(); it.Z == 0 && len(items) > 0 {
		it.Z = items[len(items)-1].Z + 1
	}
	return it
}

func (c *Client) do(ops []Op, more bool) error {
	s, err := c.change(ops)
	if err != nil || len(s.back) == 0 {
		return err
	}
	if n := len(c.undo); more && n > 0 && len(c.redo) == 0 {
		// Back to before both, from what the second one left.
		before := c.undo[n-1]
		s.back = append(s.back, before.back...)
		for id, it := range before.after {
			if _, ok := s.after[id]; !ok {
				s.after[id] = it
			}
		}
		c.undo = c.undo[:n-1]
	}
	c.undo = append(c.undo, s)
	c.undo = slices.Delete(c.undo, 0, max(len(c.undo)-maxUndo, 0))
	c.redo = nil
	c.show(false)
	return nil
}

// change does ops here, and leaves them to be sent. It returns how to undo
// them, with no back when they changed nothing.
func (c *Client) change(ops []Op) (step, error) {
	if c.state.Phase == Connecting || c.state.Phase == Failed {
		return step{}, web.Errorf(web.Unavailable, "The board is not here yet.")
	}
	did, back, err := c.view.change(ops)
	if err != nil || len(did) == 0 {
		return step{}, err
	}
	c.last++
	c.pending = append(c.pending, Change{N: c.last, Ops: did})
	s := step{back: back, after: map[string]*Item{}, title: c.view.Title}
	for _, op := range did {
		if op.Do != Rename {
			s.after[op.Item.ID] = c.view.items[op.Item.ID]
		}
	}
	c.show(true)
	c.sends()
	return s, nil
}

// takeBack undoes the last step of from that still has something to undo, and
// leaves in to how to undo that.
func (c *Client) takeBack(from, to *[]step) error {
	defer func() { c.show(false) }()
	for len(*from) > 0 {
		s := (*from)[len(*from)-1]
		back, err := c.change(c.stillMine(s))
		if err != nil {
			return err // the step stays, for another try
		}
		*from = (*from)[:len(*from)-1]
		if len(back.back) > 0 {
			*to = append(*to, back)
			return nil
		}
	}
	return nil
}

// stillMine returns what undoes a step, without the properties that someone
// changed after it.
func (c *Client) stillMine(s step) []Op {
	var ops []Op
	for _, op := range s.back {
		switch op.Do {
		case Rename:
			if c.view.Title != s.title {
				continue
			}
		case Set:
			now, after := c.view.items[op.Item.ID], s.after[op.Item.ID]
			if now != nil && after != nil {
				op.Props &^= now.differs(*after, op.Props)
			}
		}
		ops = append(ops, op)
	}
	return ops
}

// moves is after a change of what is being drawn or dragged.
func (c *Client) moves() {
	c.show(true)
	c.sends()
}

// sends is after a change of what there is to send.
func (c *Client) sends() {
	c.unsent = true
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
	// Not Saving, which changes with every answer of the server.
	state := c.state
	state.Saving = false
	c.views.State.Set(state)
	if items {
		c.views.Items.Set(c.items())
	}
}

// run is the connection: it joins the board, listens, and joins again when the
// connection is lost.
func (c *Client) run(ctx context.Context) {
	stop := func() {}
	defer func() { stop() }()
	lost := func(error) {
		stop()
		c.phase(Offline, "")
	}
	for ev, err := range Join.Call(ctx, c.visit, web.Reconnect(lost)) {
		if err != nil {
			stop()
			c.phase(Failed, err.Error())
			return
		}
		c.receive(ev)
		if ev.Snapshot != nil {
			// What is sent belongs to this connection, and ends with it.
			posts, cancel := context.WithCancel(ctx)
			ended := make(chan struct{})
			go func() {
				defer close(ended)
				c.post(posts, ev.Snapshot.Token)
			}()
			stop = func() { cancel(); <-ended }
		}
	}
}

func (c *Client) phase(p Phase, why string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if p == Offline && c.me == 0 {
		p = Connecting // there is no board to change yet
	}
	c.state.Phase, c.state.Err = p, why
	c.others = nil // nobody knows what they do now
	c.show(true)
	c.showPeople(true)
}

func (c *Client) showPeople(came bool) {
	if c.views.Cursors == nil {
		return
	}
	c.views.Cursors.Set(c.others)
	if came {
		c.views.People.Set(c.others)
	}
}

// receive is what the server says.
func (c *Client) receive(ev Event) {
	c.mu.Lock()
	defer c.mu.Unlock()
	items := len(ev.Changes) > 0
	again := items && len(c.pending) > 0 // the view has to be made again
	if s := ev.Snapshot; s != nil {
		items, again = true, true
		c.confirmed, c.seq = newDoc(s.Title, s.Items), s.Seq
		c.state.Phase, c.state.Err, c.state.Tone = Online, "", s.Me.Tone
		c.me, c.others = s.Me.ID, nil
		// This connection was sent nothing yet. What the one before was sent
		// may have arrived: those changes are in the snapshot.
		c.posted, c.sentDraw, c.unsent = 0, 0, true
		c.settle(s.Last)
	}
	for _, ch := range ev.Changes {
		c.seq = ch.Seq
		for _, op := range ch.Ops {
			c.confirmed.apply(op)
			if !again {
				c.view.apply(op)
			}
		}
		if ch.By == c.me {
			c.settle(ch.N)
		}
	}
	if again {
		c.rebase()
	}
	came, doing := c.meet(ev)
	c.show(items || doing)
	if ev.Snapshot != nil || len(ev.People)+len(ev.Left) > 0 {
		c.showPeople(came || ev.Snapshot != nil)
	}
}

// settle forgets the changes up to number n: the server has them in order, so
// it did them, or refused them before that one.
func (c *Client) settle(n int) {
	c.pending = slices.DeleteFunc(c.pending, func(ch Change) bool { return ch.N <= n })
}

// rebase makes the view again: what is confirmed, and what is pending done to
// it. A change that cannot be done any more is for the server to refuse.
func (c *Client) rebase() {
	c.view = c.confirmed.clone()
	for _, ch := range c.pending {
		_, _, _ = c.view.change(ch.Ops)
	}
}

// meet notes who came, moved or left. It returns whether someone came or left,
// and whether what they draw or drag changed.
func (c *Client) meet(ev Event) (came, doing bool) {
	others := slices.Clone(c.others) // the screen has the one there was
	busy := func(p Person) bool { return p.Draw != nil || p.Drag != nil }
	for _, p := range ev.People {
		i := slices.IndexFunc(others, func(o Person) bool { return o.ID == p.ID })
		if i < 0 {
			came, doing = true, doing || busy(p)
			p.Draw = (*Drawing)(nil).extend(p.Draw)
			others = append(others, p)
			continue
		}
		doing = doing || busy(p) || busy(others[i])
		p.Draw = others[i].Draw.extend(p.Draw)
		others[i] = p
	}
	for _, id := range ev.Left {
		others = slices.DeleteFunc(others, func(o Person) bool {
			gone := o.ID == id
			came, doing = came || gone, doing || gone && busy(o)
			return gone
		})
	}
	slices.SortFunc(others, func(a, b Person) int { return a.ID - b.ID })
	c.others = others
	return came, doing
}

// post sends what there is to send, one request at a time and in order, until
// ctx ends.
func (c *Client) post(ctx context.Context, token string) {
	idle := time.NewTicker(postIdle)
	defer idle.Stop()
	for {
		if u, ok := c.take(token); ok {
			answer, err := Post.Call(ctx, u)
			if ctx.Err() != nil {
				return
			}
			wait := time.After(c.posts(u, answer, err))
			select {
			case <-wait:
				continue
			case <-ctx.Done():
				return
			}
		}
		select {
		case <-c.wake:
		case <-idle.C:
			c.mu.Lock()
			c.unsent = true // to say that this client is there
			c.mu.Unlock()
		case <-ctx.Done():
			return
		}
	}
}

// maxPost is about how many bytes of changes go together; what a person did
// while there was no connection may take several requests.
const maxPost = 500_000

// take returns what to send now, false for nothing.
func (c *Client) take(token string) (Update, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.unsent {
		return Update{}, false
	}
	c.unsent = false
	u, size := Update{Board: c.visit.Board, Token: token}, 0
	for _, ch := range c.pending {
		if ch.N <= c.posted {
			continue
		}
		if size += weigh(ch.Ops); size > maxPost && len(u.Changes) > 0 {
			// What the person does now goes after all that they did: a line
			// that is finished is not taken away before it is on the board.
			c.unsent = true
			return u, true
		}
		u.Changes = append(u.Changes, ch)
	}
	now := c.now
	now.Draw = now.Draw.since(c.sentDraw)
	if d := now.Drag; d != nil && len(d.IDs) > maxDrag {
		now.Drag = &Drag{IDs: d.IDs[:maxDrag], From: d.From, To: d.To}
	}
	u.Now = &now
	return u, true
}

// posts is after sending u, and returns how long to wait before the next one.
func (c *Client) posts(u Update, answer Answer, err error) time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case errors.Is(err, web.Unavailable), errors.Is(err, web.TimedOut), errors.Is(err, web.TooMany):
		// The server may have it. It does nothing twice, so ask again.
		c.unsent = true
		return postRetry
	case errors.Is(err, web.Unauthorized):
		// It does not know this connection any more, and Join will say so.
		return postRetry
	case err != nil:
		for _, ch := range u.Changes {
			answer.Refused = append(answer.Refused, Refusal{ch.N, err.Error()})
		}
	}
	if n := len(u.Changes); n > 0 {
		c.posted = u.Changes[n-1].N
	}
	if u.Now != nil && u.Now.Draw != nil && c.now.Draw != nil && u.Now.Draw.Item.ID == c.now.Draw.Item.ID {
		c.sentDraw = u.Now.Draw.From + u.Now.Draw.More.Len()
	}
	for _, r := range answer.Refused {
		c.pending = slices.DeleteFunc(c.pending, func(ch Change) bool { return ch.N == r.N })
		c.state.Refusals++
		c.state.Refused = r.Why
	}
	if len(answer.Refused) > 0 {
		c.rebase()
		c.show(true)
	}
	return postGap
}
