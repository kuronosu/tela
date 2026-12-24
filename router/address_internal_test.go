package router

import (
	"slices"
	"testing"

	"github.com/kuronosu/tela/internal/platform"
)

// atOnce is a page whose moves arrive at once.
type atOnce struct{ s platform.SessionEntries }

func (p *atOnce) Entries() ([]string, int) { return p.s.Entries() }
func (p *atOnce) Push(loc string)          { p.s.Push(loc) }
func (p *atOnce) Replace(loc string)       { p.s.Replace(loc) }
func (p *atOnce) Href(loc string) string   { return loc }
func (p *atOnce) Open(string, platform.Modifiers) error {
	return nil
}
func (p *atOnce) Go(delta int) {
	es, i := p.s.Entries()
	i += p.s.Clamp(delta)
	p.s.Arrive(i, es[i])
}

// The page has the Router's history after each build, whatever happened in it:
// every way to go to two pages, back and forward, in one build or in two.
func TestSyncAfterAnyMoves(t *testing.T) {
	a, b := parseLocation("/a"), parseLocation("/b")
	ops := []struct {
		name string
		do   func(h history) history
	}{
		{"to a", func(h history) history { return h.push(a) }},
		{"to b", func(h history) history { return h.push(b) }},
		{"replace with a", func(h history) history { return h.replace(a) }},
		{"back", func(h history) history { return h.move(-1) }},
		{"forward", func(h history) history { return h.move(1) }},
	}
	const steps = 6
	n := 1
	for range steps {
		n *= len(ops)
	}
	failed := 0
	for seq := range n {
		for split := range steps {
			page := &atOnce{}
			page.s.Reset([]string{"/a"}, 0)
			addr := &address{page: page, at: history{Entries: []string{"/a"}}}
			h := addr.at
			var did []string
			for i, code := 0, seq; i < steps; i, code = i+1, code/len(ops) {
				op := ops[code%len(ops)]
				h, did = op.do(h), append(did, op.name)
				if i != split && i != steps-1 {
					continue
				}
				addr.sync(h)
				did = append(did, "|")
				if es, at := page.Entries(); at != h.Index || !slices.Equal(es, h.Entries) {
					t.Errorf("%q: the page has %q at %d, and the Router %q at %d", did, es, at, h.Entries, h.Index)
					if failed++; failed == 5 {
						t.FailNow()
					}
					break
				}
			}
		}
	}
}
