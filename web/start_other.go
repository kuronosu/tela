//go:build !js

package web

import (
	"context"
	"maps"
	"slices"
	"sync"

	"github.com/kuronosu/tela/internal/core"
	"github.com/kuronosu/tela/internal/wire"
)

// pageData returns the answers that a test gives to an app as those of its
// page.
func pageData(o core.Owner) (data []byte, old bool) { return o.PageData(), false }

// answers are those of the page that a server is making.
type answers struct {
	mu   sync.Mutex
	list map[string]answer
	// failed: a function that the page shows failed for now, and missing: one
	// answered NotFound.
	failed, missing bool
	done            bool // the page is made
}

type answersKey struct{}

func answersOf(ctx context.Context) *answers {
	if ctx == nil {
		return nil
	}
	a, _ := ctx.Value(answersKey{}).(*answers)
	return a
}

// noteAnswer keeps what a function answered to the page of ctx.
func noteAnswer(ctx context.Context, e *entry, out []byte, err error) {
	a := answersOf(ctx)
	if a == nil {
		return
	}
	r := answer{Name: e.d.name, Req: e.body, Result: out}
	if err != nil {
		if r.Err, _ = settled(err); r.Err != nil {
			r.Result = nil
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	switch {
	case a.done:
	case err != nil && r.Err == nil:
		a.failed = true
	default:
		a.missing = a.missing || r.Err != nil && r.Err.Code == NotFound
		if a.list == nil {
			a.list = map[string]answer{}
		}
		a.list[e.key] = r
	}
}

// answerOf returns what noteAnswer kept: a page may be made more than once, as
// a light and a dark one.
func answerOf(ctx context.Context, e *entry) (answer, bool) {
	a := answersOf(ctx)
	if a == nil {
		return answer{}, false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	r, ok := a.list[e.key]
	return r, ok
}

// end returns the answers as the page has them, nil for none.
func (a *answers) end() ([]byte, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.done = true
	if len(a.list) == 0 {
		return nil, nil
	}
	list := make([]answer, 0, len(a.list))
	for _, k := range slices.Sorted(maps.Keys(a.list)) {
		list = append(list, a.list[k])
	}
	return wire.Marshal(list)
}
