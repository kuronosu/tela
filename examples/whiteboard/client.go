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

// step is something that can be undone.
type step struct {
	back []Op // what undoes it, in order
	// after has the items as the step left them, nil for one that it removed,
	// and title the board's. What is no longer so, someone changed since.
	after map[string]*Item
	title string
}

// sendGap is the time between two messages of a client, which sends none when
// nothing happens.
const sendGap = 35 * time.Millisecond

const maxUndo = 200

// rejoinDelay is how long a client that was on the board waits after it was
// refused, for the board to be full or its file not to be read.
const rejoinDelay = 10 * time.Second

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
		it.Z = min(items[len(items)-1].Z+1, maxZ)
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
		s = s.goesOn(c.undo[n-1])
		c.undo = c.undo[:n-1]
	}
	if len(s.back) > 0 {
		c.undo = append(c.undo, s)
	}
	c.undo = slices.Delete(c.undo, 0, max(len(c.undo)-maxUndo, 0))
	c.redo = nil
	c.show(false)
	return nil
}

// goesOn returns the step of both before and s, which came after it. Of an item
// that s only set, after has what s set and the rest as before left it: what
// someone else changed between the two is not this person's.
func (s step) goesOn(before step) step {
	set := map[string]Props{} // by s, of each item; -1 is all
	renamed := false
	for _, op := range s.back {
		switch op.Do {
		case Set:
			set[op.Item.ID] |= op.Props
		case Rename:
			renamed = true
		default:
			set[op.Item.ID] = -1
		}
	}
	for id, was := range before.after {
		it, ok := s.after[id]
		switch {
		case !ok:
			s.after[id] = was
		case was != nil && it != nil && set[id] != -1:
			both := *was
			both.set(*it, set[id])
			s.after[id] = &both
		}
	}
	if !renamed {
		s.title = before.title
	}
	s.back = joinBack(s.back, before.back)
	return s
}

// joinBack returns what undoes two steps: later, and then before. Of each item
// it has one Set, with the oldest value of each property, so a step that goes on
// for long does not grow past what one change may have. An item that came and
// went leaves nothing.
func joinBack(later, before []Op) []Op {
	all := slices.Clone(before)
	slices.Reverse(all) // the last one to do first, to add at the end
	first := map[string]int{}
	for i, op := range all {
		first[op.Item.ID] = i // the first one to do of an item; of a Rename it is ""
	}
	for _, op := range slices.Backward(later) {
		id := op.Item.ID
		if i, ok := first[id]; ok {
			old := all[i]
			if op.Do == Set && old.Do == Remove || op.Do == Rename {
				continue // the older one makes it nothing
			}
			if op.Do == Set && old.Do == Set {
				op.Item.set(old.Item, old.Props)
				op.Props |= old.Props
				all[i] = op
				continue
			}
			if op.Do == Add && old.Do == Remove {
				all[i] = Op{}
				delete(first, id)
				continue
			}
		}
		first[id] = len(all)
		all = append(all, op)
	}
	slices.Reverse(all)
	return slices.DeleteFunc(all, func(op Op) bool { return op.Do == "" })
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
// changed after it. An item that it added stays if someone changed it.
func (c *Client) stillMine(s step) []Op {
	var ops []Op
	for _, op := range s.back {
		now, after := c.view.items[op.Item.ID], s.after[op.Item.ID]
		switch op.Do {
		case Rename:
			if c.view.Title != s.title {
				continue
			}
		case Set:
			if now != nil && after != nil {
				op.Props &^= now.differs(*after, op.Props)
			}
		case Remove:
			if now != nil && after != nil && now.differs(*after, -1) != 0 {
				continue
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

// run is the connection: it joins the board, listens, and joins again when the
// connection is lost or the person has another name. Who was on the board has
// changes that may not have arrived, so to be refused is not the end for them.
func (c *Client) run(ctx context.Context) {
	for ctx.Err() == nil {
		here, leave := context.WithCancel(ctx)
		c.mu.Lock()
		visit := c.visit
		c.leave = leave
		c.mu.Unlock()
		err := c.join(here, visit)
		if here.Err() == nil {
			var again <-chan time.Time
			switch {
			case err == nil:
			case c.wasHere() && !errors.Is(err, web.NotFound) && !errors.Is(err, web.Invalid):
				c.phase(Offline, "")
				again = time.After(rejoinDelay)
			default:
				c.phase(Failed, err.Error())
			}
			select {
			case <-again:
			case <-here.Done(): // with another name it is tried again
			}
			if ctx.Err() == nil {
				c.phase(Offline, "")
			}
		}
		leave()
	}
}

func (c *Client) join(ctx context.Context, visit Visit) error {
	return Live.Call(ctx, visit, func(ctx context.Context, conn *web.Conn[Update, Event]) error {
		// The sender ends with its connection, and does not take c.wake from
		// the next one.
		var sender sync.WaitGroup
		defer sender.Wait()
		for {
			ev, err := conn.Receive()
			if err != nil {
				return err
			}
			c.receive(ev)
			if ev.Snapshot != nil {
				sender.Go(func() { c.send(ctx, conn.Send) })
			}
		}
	}, web.Reconnect(func(error) { c.phase(Offline, "") }))
}

// wasHere reports whether the person was on the board.
func (c *Client) wasHere() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.me != 0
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
	items := len(ev.Changes)+len(ev.Refused) > 0
	again := items && len(c.pending) > 0 // the view has to be made again
	if s := ev.Snapshot; s != nil {
		items, again = true, true
		c.confirmed, c.seq = newDoc(s.Title, s.Items), s.Seq
		c.state.Phase, c.state.Err, c.state.Tone = Online, "", s.Me.Tone
		c.me, c.others = s.Me.ID, nil
		// What the connection before was sent may have arrived: those changes
		// are in the snapshot. The rest is sent again.
		c.settle(s.Last)
	}
	for _, no := range ev.Refused {
		c.pending = slices.DeleteFunc(c.pending, func(ch Change) bool { return ch.N == no.N })
		c.state.Refusals++
		c.state.Refused = no.Why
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

// meet notes who came, moved or left. It returns whether someone came or left
// or has another name,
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
		came, doing = came || p.Name != others[i].Name, doing || busy(p) || busy(others[i])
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

// sent is what went over a connection.
type sent struct {
	some bool  // the first message went
	last int   // the N of the last change
	now  Doing // as it was
}

// send sends what the person does, until the connection ends. What waits is not
// messages but the difference to the last one, so on a slow network there are
// fewer, and none is old.
func (c *Client) send(ctx context.Context, send func(Update) error) {
	var s sent
	for {
		u, some := c.take(&s)
		if !some {
			select {
			case <-c.wake:
				continue
			case <-ctx.Done():
				return
			}
		}
		if err := send(u); errors.Is(err, web.TooLarge) {
			// It did not go, and would not the next time.
			var no []Refusal
			for _, ch := range u.Changes {
				no = append(no, Refusal{ch.N, err.Error()})
			}
			c.receive(Event{Refused: no})
		} else if err != nil {
			return
		}
		select {
		case <-time.After(sendGap):
		case <-ctx.Done():
			return
		}
	}
}

// maxSend is about how many bytes of changes go together; what a person did
// while there was no connection may take several messages.
const maxSend = 500_000

// take returns what to send over a connection that sent s, false for nothing.
// The first message goes even if it says nothing: this client has the board.
func (c *Client) take(s *sent) (u Update, some bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	size := 0
	for _, ch := range c.pending {
		if ch.N <= s.last {
			continue
		}
		if size += weigh(ch.Ops); size > maxSend && len(u.Changes) > 0 {
			// What the person does now goes after all that they did: a line
			// that is finished is not taken away before it is on the board.
			return u, true
		}
		u.Changes, s.last = append(u.Changes, ch), ch.N
	}
	if now := c.now; !s.some || now != s.now {
		now.Draw = now.Draw.since(s.now.Draw)
		if d := now.Drag; d != nil && len(d.IDs) > maxDrag {
			now.Drag = &Drag{IDs: d.IDs[:maxDrag], From: d.From, To: d.To}
		}
		u.Now, s.now, s.some = &now, c.now, true
	}
	return u, u.Now != nil || len(u.Changes) > 0
}
