//go:build !js

package web

import (
	"context"
	"testing"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/internal/core"
	"github.com/kuronosu/tela/telatest"
)

var changedQuery = Query[int, int]("changed.query", MaxAge(time.Hour))

// What changed before a reload is known after it, so that the browser's cache
// is passed over.
func TestChangedIsRemembered(t *testing.T) {
	note, before := noteChanged, changedBefore
	t.Cleanup(func() { noteChanged, changedBefore = note, before })
	var noted []string
	noteChanged = func(name string) { noted = append(noted, name) }
	changedBefore = func() map[string]time.Duration {
		return map[string]time.Duration{"changed.query": time.Minute, "changed.old": 2 * time.Hour}
	}
	changedQuery.Handle(func(context.Context, int) (int, error) { return 1, nil })

	var c *cache
	telatest.Mount(t, tela.C(func() tela.Node {
		c = cacheOf(core.CurrentOwner())
		UseQuery(changedQuery, 1)
		return h.Div()
	}))
	if !c.changedWithin("changed.query", time.Hour) || c.changedWithin("changed.query", time.Second) || c.changedWithin("changed.old", time.Hour) {
		t.Errorf("what changed is %v at %v", c.changed, c.born)
	}
	c.invalidate("changed.query")
	c.reset(nil)
	if len(noted) != 2 || noted[0] != "changed.query" || noted[1] != "" {
		t.Errorf("noted %q", noted)
	}
}
