package main

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/kuronosu/tela/web"
)

// The connection of a Client: it joins the board, takes what the server says
// and sends what the person does.

// sendGap is the time between two messages of a client, which sends none when
// nothing happens.
const sendGap = 35 * time.Millisecond

// rejoinDelay is how long a client that was on the board waits after it was
// refused, for the board to be full or its file not to be read.
const rejoinDelay = 10 * time.Second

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
	return Live(ctx, visit, func(ctx context.Context, conn *web.Conn[Update, Event]) error {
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
