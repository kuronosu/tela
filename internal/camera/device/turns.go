package device

import (
	"context"
	"sync"
)

// Turns are those to open or to close each camera, by its ID, for the drivers whose
// system takes a camera that is still being opened for one that another program has:
// an Open whose context ended may go on for a while. Its zero value is ready.
type Turns struct{ all sync.Map }

// Turn is the turn of a camera, which one has at a time.
type Turn chan struct{}

// Of returns the turn of a camera, to take.
func (t *Turns) Of(id string) Turn {
	turn, _ := t.all.LoadOrStore(id, make(Turn, 1))
	return turn.(Turn)
}

// Take waits for the turn, or until ctx is done.
func (t Turn) Take(ctx context.Context) error {
	select {
	case t <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	if err := ctx.Err(); err != nil { // both were ready
		t.Give()
		return err
	}
	return nil
}

// Give gives it to the next.
func (t Turn) Give() { <-t }
