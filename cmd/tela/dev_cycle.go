package main

import (
	"context"
	"os"
	"time"

	"github.com/kuronosu/tela/internal/watch"
)

// devOutcome is what a build of a devCycle gives.
type devOutcome interface {
	isCancelled() bool // by a newer one
	remove()           // deletes what it wrote
}

// devCycle is the loop of tela dev where nothing swaps in a window: in the
// browser and on a phone. One build runs at a time; a newer save cancels it.
type devCycle[R devOutcome] struct {
	log *devLog
	// deps lists the packages that the app is made of, beside each build.
	deps func() ([]listedPackage, error)
	// build runs on a goroutine of its own. since is when the change was
	// saved, and keep whether the app keeps its state (not after R).
	build func(ctx context.Context, gen int, since time.Time, keep bool) R
	// built takes a build that was not cancelled, and the packages, nil when
	// they could not be listed. It reports whether another build is needed.
	built func(res R, deps []listedPackage, since time.Time, keep bool) (again bool)
	// quit, if set, is told that the loop ends, before it waits for the build.
	quit func()
}

// run builds on every change until a signal, q or an error from failed.
func (c devCycle[R]) run(w *watch.Watcher, keys <-chan rune, sigs <-chan os.Signal, failed <-chan error) error {
	type result struct {
		res  R
		deps []listedPackage
	}
	results := make(chan result)
	var cancel context.CancelFunc
	gen, running := 0, false
	since, keep := time.Now(), true
	start := func() {
		if running {
			cancel() // its result starts the next build
			return
		}
		gen++
		var ctx context.Context
		ctx, cancel = context.WithCancel(context.Background())
		running = true
		g, from, k := gen, since, keep
		go func() {
			listed := make(chan []listedPackage, 1)
			go func() {
				deps, err := c.deps()
				if err != nil {
					deps = nil
				}
				listed <- deps
			}()
			res := c.build(ctx, g, from, k)
			results <- result{res, <-listed}
		}()
	}
	again := false
	stop := func() {
		if c.quit != nil {
			c.quit()
		}
		if running {
			cancel()
			<-results
		}
	}
	start()
	for {
		select {
		case b, ok := <-w.Events():
			if !ok {
				return nil
			}
			c.log.verbosef("changed: %s", describeChange(b))
			if !running {
				since = b.First
			}
			again = running
			start()
		case err := <-w.Errors():
			c.log.printf("watch: %v", err)
		case k := <-keys:
			switch k {
			case 'r', 'R':
				since, again = time.Now(), running
				keep = k == 'r'
				start()
			case 'q', 3:
				stop()
				return nil
			}
		case r := <-results:
			cancel()
			running = false
			if again || r.res.isCancelled() {
				again = false
				r.res.remove()
				start()
				continue
			}
			if c.built(r.res, r.deps, since, keep) {
				start()
				continue
			}
			keep = true
		case <-sigs:
			stop()
			return nil
		case err := <-failed:
			stop()
			return err
		}
	}
}
