package main

import (
	"errors"
	"fmt"
	"runtime"
	"runtime/debug"
	"strings"
	"time"

	"github.com/kuronosu/tela"
)

// check is one thing to try. run gets a T to show something, act on it and say
// what is wrong; it runs on a goroutine of its own, not on the UI thread.
type check struct {
	group, name string
	run         func(*T)
	// limit is how long it may take, 10 s when zero.
	limit time.Duration
	// hand is for what needs a person: a permission, an ear, a dialog of the
	// system. It runs only when it is chosen, and asks with T.ask.
	hand bool
}

func (c check) String() string { return c.group + ": " + c.name }

// checks is every check, in the order in which they run.
var checks []check

func init() {
	for _, g := range []struct {
		name   string
		checks []check
	}{
		{"layout", layoutChecks},
		{"input", inputChecks},
		{"state", stateChecks},
		{"motion", motionChecks},
		{"kit", kitChecks},
		{"media", mediaChecks},
		{"sound", soundChecks},
		{"camera", cameraChecks},
		{"services", serviceChecks},
		{"system", systemChecks},
	} {
		for _, c := range g.checks {
			c.group = g.name
			checks = append(checks, c)
		}
	}
}

type outcome uint8

const (
	passed outcome = iota
	failed
	skipped
)

func (o outcome) String() string { return [...]string{"ok", "FAIL", "skip"}[o] }

// result is how a check ended.
type result struct {
	check
	how outcome
	// lines are what is wrong, why it was skipped, or what it noted.
	lines []string
	took  time.Duration
}

// T is a check that runs, like testing.T.
type T struct {
	*runner
	out   outcome
	lines []string
	// ended is closed when the check gave up its time: what it asks for later
	// ends its goroutine.
	ended chan struct{}
}

func (t *T) notef(format string, args ...any) {
	t.lines = append(t.lines, fmt.Sprintf(format, args...))
}

// errorf says what is wrong and goes on, fatalf ends the check.
func (t *T) errorf(format string, args ...any) {
	t.out = failed
	t.notef(format, args...)
}

func (t *T) fatalf(format string, args ...any) {
	t.errorf(format, args...)
	runtime.Goexit()
}

// skipf ends the check, which this device cannot do.
func (t *T) skipf(format string, args ...any) {
	if t.out == passed {
		t.out = skipped
	}
	t.notef(format, args...)
	runtime.Goexit()
}

// must ends the check for an error, as skipped when Tela says that the system
// does not have the feature.
func (t *T) must(what string, err error) {
	switch {
	case err == nil:
	case errors.Is(err, errors.ErrUnsupported):
		t.skipf("%s: %v", what, err)
	default:
		t.fatalf("%s: %v", what, err)
	}
}

// equal compares what came with what it should be.
func equal[V comparable](t *T, what string, got, want V) {
	if got != want {
		t.errorf("%s: %v, want %v", what, got, want)
	}
}

// about compares lengths in pixels: a phone's scale rounds them.
func about(t *T, what string, got, want float32) {
	if d := got - want; d < -1 || d > 1 {
		t.errorf("%s: %.2f, want %.2f", what, got, want)
	}
}

// do runs one check.
func (r *runner) do(c check) result {
	t := &T{runner: r, ended: make(chan struct{})}
	done := make(chan struct{})
	start := time.Now()
	go func() {
		defer close(done)
		defer func() {
			if p := recover(); p != nil {
				t.errorf("panic: %v", p)
				t.notef("%s", stackOf(debug.Stack()))
			}
		}()
		c.run(t)
	}()
	limit := c.limit
	if limit == 0 {
		limit = 10 * time.Second
	}
	limit = r.atMost(limit)
	if c.hand {
		limit = time.Hour
	}
	out := result{check: c}
	select {
	case <-done:
		out.how, out.lines = t.out, t.lines
	case <-time.After(limit):
		// Its lines are its goroutine's, which may still write them.
		close(t.ended)
		out.how, out.lines = failed, []string{fmt.Sprintf("it did not end in %v", limit)}
	}
	out.took = time.Since(start)
	return out
}

// stackOf keeps the lines of the app in a stack.
func stackOf(b []byte) string {
	var out []string
	lines := strings.Split(string(b), "\n")
	for i := 1; i+1 < len(lines); i += 2 {
		if strings.HasPrefix(lines[i], "main.") {
			out = append(out, strings.TrimSpace(lines[i+1]))
		}
	}
	return strings.Join(out, "\n")
}

// show puts something on the stage in place of what was there, and waits until
// it is on the screen.
func (t *T) show(n tela.Node) {
	t.mounts++
	id := t.mounts
	t.set(func(m *model) { m.stage, m.stageID = n, id })
	t.frame()
}
