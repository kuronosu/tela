package main

import (
	"slices"

	"github.com/kuronosu/tela/web"
)

// How a change is made here, and taken back.

// step is something that can be undone.
type step struct {
	back []Op // what undoes it, in order
	// after has the items as the step left them, nil for one that it removed,
	// and title the board's. What is no longer so, someone changed since.
	after map[string]*Item
	title string
}

const maxUndo = 200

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

// The rest is with c.mu held.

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
