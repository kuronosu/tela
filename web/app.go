package web

import (
	"context"
	"sync"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/internal/core"
)

// appState is what an app has of its own, so that the tests of a program, each
// with an app, run at once.
type appState struct {
	mu    sync.Mutex
	fakes map[string]runner
	local any // the cookies of the calls in process (local_http.go)
}

type appStateKey struct{}

// appOf returns the state of the app that ctx belongs to, or that runs the
// calling goroutine; nil when there is no app, as on a server.
func appOf(ctx context.Context) *appState {
	o, ok := core.OwnerOf(ctx)
	if !ok {
		if o, ok = core.RunningOwner(); !ok {
			return nil
		}
	}
	return stateOf(o)
}

func stateOf(o core.Owner) *appState {
	return o.Shared(appStateKey{}, func() any { return new(appState) }).(*appState)
}

// fake returns the app's own answer to a function, or nil.
func (a *appState) fake(name string) runner {
	if a == nil {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.fakes[name]
}

// Fake is an answer to a function in place of the server's: see [WithFakes].
type Fake struct {
	name string
	run  runner
}

// WithFakes returns root as an app whose functions are answered by fakes: a
// test, a preview of a screen, a demonstration without a server.
//
//	app := telatest.Mount(t, web.WithFakes(tela.C(Notes),
//	    ListNotes.Fake(func(ctx context.Context, f Filter) ([]Note, error) {
//	        return []Note{{ID: 1, Title: "Milk"}}, nil
//	    }),
//	    AddNote.Fake(func(ctx context.Context, n NewNote) (Note, error) {
//	        return Note{}, web.Unauthorized
//	    })))
//
// They are the whole app's, which other apps of the process do not see, so
// parallel tests have each their own. A function without a fake is answered as
// always, by its handler if the program has it; [Use] does not run around a
// fake.
func WithFakes(root tela.Node, fakes ...Fake) tela.Node {
	m := make(map[string]runner, len(fakes))
	for _, f := range fakes {
		if f.run == nil {
			panic("web.WithFakes: a zero web.Fake; make each one with the Fake method of a function")
		}
		m[f.name] = f.run
	}
	return withFakes{Children: root, fakes: m}
}

type withFakes struct {
	Children tela.Node
	fakes    map[string]runner
}

// Build gives the fakes to the app before what is below is built.
func (w withFakes) Build() tela.Node {
	a := stateOf(core.CurrentOwner())
	a.mu.Lock()
	a.fakes = w.fakes
	a.mu.Unlock()
	return w.Children
}
