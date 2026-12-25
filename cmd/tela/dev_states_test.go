package main

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/platform/remote"
)

// The transitions of the supervisor's states that no fake child can be made
// to take at a chosen moment. Like the build rules (directSupervisor), they
// have no host and no process: the swap is set by hand.

// swapAt puts s, which shows build 1, in a swap to build 2 in the given
// phase, and returns both processes (the second is nil while saving).
func swapAt(t *testing.T, s *supervisor, at string) (old, new *proc) {
	t.Helper()
	old = runningApp(s, 1)
	s.gen, s.started = 2, true
	sw := &swapState{res: buildResult{gen: 2}, trig: trigger{at: time.Now(), keep: true}, state: "reset"}
	s.swap = sw
	if at != "saving" {
		new = &proc{gen: 2, exited: make(chan struct{})}
		s.procs[2] = new
		sw.phase, sw.proc, sw.started, sw.timer = swapStarting, new, time.Now(), time.NewTimer(time.Hour)
	}
	if at == "promoting" {
		sw.phase, sw.first = swapPromoting, time.Now()
	}
	return old, new
}

// exit ends p with err and gives s the events of it, both ways its end can be
// told: the exit is classified when the first one comes, once.
func exit(s *supervisor, p *proc, err error) {
	p.waitErr = err
	close(p.exited)
	s.handle(evSettled{p})
	s.handle(evSettled{p})
}

var errGone = errors.New("exit status 3")

// An event that comes in a phase of the swap that does not wait for it, or
// that is of another build, changes nothing.
func TestDevSwapIgnoresLateEvents(t *testing.T) {
	for _, c := range []struct {
		at string
		e  any
	}{
		{"saving", evSaved{gen: 1}},
		{"saving", evTimeout{gen: 2}},
		{"saving", evPromoted{gen: 1}},
		{"starting", evSaved{gen: 2}}, // it would start a second process
		{"starting", evTimeout{gen: 1}},
		{"starting", evPromoted{gen: 1, err: errGone}},
		{"promoting", evSaved{gen: 2}},
		{"promoting", evTimeout{gen: 2}},
		{"promoting", evPromoted{gen: 1}},
	} {
		s, _, view, out := directSupervisor(t)
		old, _ := swapAt(t, s, c.at)
		sw := s.swap
		before := *sw
		s.handle(c.e)
		if s.swap != sw || !reflect.DeepEqual(*sw, before) || s.active != old || old.stopping || len(view.entries()) != 0 || out.String() != "" {
			t.Errorf("%s: %T%+v changed the swap: %+v, active %v, problems %v, log %q", c.at, c.e, c.e, s.swap, s.active, view.entries(), out)
		}
	}
}

// The ways a swap fails, and what each says. The old build stays.
func TestDevSwapFails(t *testing.T) {
	for _, c := range []struct {
		name, at string
		fail     func(s *supervisor, p *proc)
		want     string
		stops    bool // the new process is alive and has to be stopped
	}{
		{"exit", "starting", func(s *supervisor, p *proc) { exit(s, p, errGone) },
			"the new build exit status 3 before its first frame; the previous build stays", false},
		{"no frame", "starting", func(s *supervisor, p *proc) { s.handle(evTimeout{2}) },
			"the new build showed no frame in 15s; the previous build stays", true},
		{"not promoted", "promoting", func(s *supervisor, p *proc) { s.handle(evPromoted{2, errors.New("no child")}) },
			"the new build went away before it was shown (no child); the previous build stays", true},
		{"exit, not promoted", "promoting", func(s *supervisor, p *proc) {
			exit(s, p, errGone)
			if s.swap == nil || len(s.procs) != 2 {
				t.Error("the exit did not wait for the promotion's result")
			}
			s.handle(evPromoted{2, errors.New("no child")})
		}, "the new build showed its first frame, then exit status 3 before it could take over; the previous build stays", false},
		{"panic, not promoted", "promoting", func(s *supervisor, p *proc) {
			p.panic = "panic: boom\n\nstack"
			exit(s, p, errGone)
			s.handle(evPromoted{2, errors.New("no child")})
		}, "the new build showed its first frame, then panicked before it could take over: boom; the previous build stays", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, _, view, _ := directSupervisor(t)
			old, p := swapAt(t, s, c.at)
			c.fail(s, p)
			if got := view.lastProblem(); got.summary != c.want || got.gen != 2 || !got.live {
				t.Errorf("problem %+v, want %q over a live app", got, c.want)
			}
			if s.swap != nil || s.active != old || old.stopping || p.stopping != c.stops {
				t.Errorf("swap %v, active %v, old stopping %v, new stopping %v", s.swap, s.active, old.stopping, p.stopping)
			}
			if c.stops { // its exit is only that of a stopped child
				exit(s, p, nil)
			}
			if len(s.procs) != 1 || len(view.entries()) != 1 {
				t.Errorf("after the exit: %d processes, problems %v", len(s.procs), view.entries())
			}
		})
	}
}

// The promotion of a build that already exited succeeded: the build was
// shown, so its exit is a crash of the app, told once.
func TestDevSwapShownThenGone(t *testing.T) {
	s, _, view, out := directSupervisor(t)
	old, p := swapAt(t, s, "promoting")
	exit(s, p, errGone)
	s.handle(evPromoted{gen: 2})
	if s.swap != nil || s.active != nil || !old.stopping || strings.Contains(out.String(), "loaded in") {
		t.Errorf("swap %v, active %v, old stopping %v, log %q", s.swap, s.active, old.stopping, out)
	}
	if got := view.entries(); len(got) != 1 || !strings.Contains(got[0], "the app exit status 3; save a change") || view.lastProblem().live {
		t.Errorf("problems %v (live %v)", got, view.lastProblem().live)
	}
	exit(s, old, nil)
}

// The app shown crashes during a swap: the swap goes on. The problem is over
// a live app only once the promotion is posted, and a swap that then fails
// leaves the window with its last frame.
func TestDevAppCrashesDuringSwap(t *testing.T) {
	for _, at := range []string{"saving", "starting", "promoting"} {
		t.Run(at, func(t *testing.T) {
			s, _, view, _ := directSupervisor(t)
			old, p := swapAt(t, s, at)
			sw := s.swap
			exit(s, old, errGone)
			if s.swap != sw || s.active != nil || s.alive() != nil {
				t.Errorf("swap %v, active %v", s.swap, s.active)
			}
			if got := view.lastProblem(); got.kind != problemExit || got.gen != 1 || got.live != (at == "promoting") {
				t.Errorf("problem %+v", got)
			}
			if at == "starting" {
				exit(s, p, errGone)
				if got := view.lastProblem(); !strings.HasSuffix(got.summary, "; the window keeps the last frame") || got.live {
					t.Errorf("problem %+v after the swap failed too", got)
				}
			}
		})
	}
}

// A quit ends the swap in any phase: nothing that comes later goes on with
// it, no build starts, and the processes are stopped.
func TestDevQuitDuringSwap(t *testing.T) {
	for _, at := range []string{"saving", "starting", "promoting"} {
		t.Run(at, func(t *testing.T) {
			s, _, view, _ := directSupervisor(t)
			old, p := swapAt(t, s, at)
			s.quit(3, "")
			s.quit(4, "") // the first one decides the status
			for _, e := range []any{evSaved{gen: 2}, evTimeout{2}, evPromoted{gen: 2}, evKey{'r'}, evBatch{}} {
				s.handle(e)
			}
			if s.swap != nil || s.active != old || !old.stopping || p != nil && !p.stopping || s.gen != 2 || s.inflight != 0 || s.exitCode != 3 {
				t.Errorf("swap %v, active %v, old %+v, new %+v, gen %d, inflight %d, code %d", s.swap, s.active, old, p, s.gen, s.inflight, s.exitCode)
			}
			if p != nil {
				exit(s, p, errGone)
				if len(s.procs) != 1 {
					t.Errorf("%d processes left, want the old one", len(s.procs))
				}
			}
			if got := view.entries(); len(got) != 0 {
				t.Errorf("problems %v", got)
			}
			close(old.exited) // for the goroutine that stops it
		})
	}
}

// A child that does not quit is killed at a second Ctrl+C, or when the time
// to quit is over. The time to stop never ends here, so only that ends it.
func TestDevForcedQuit(t *testing.T) {
	for name, second := range map[string]any{"second signal": evSignal{}, "timeout": evQuitTimeout{}} {
		t.Run(name, func(t *testing.T) {
			h := newDevHarnessHost(t, devOptions{}, func(c *supervisorConfig) { c.stopTimeout = time.Hour },
				func(h *devHarness, _ *remote.HostOptions) { h.fb.set(1, "noquit") })
			h.expect("first start", 1, 0, 0)
			h.logged("started in", 1)
			h.s.push(evSignal{})
			h.s.push(second)
			select {
			case code := <-h.done:
				if code != 0 {
					t.Errorf("exit code %d", code)
				}
			case <-time.After(devWait):
				t.Fatal("tela dev did not quit")
			}
			h.quit = true
			p := h.s.procs[1] // killed: nobody waited for its exit
			if p == nil {
				t.Fatal("the child quit by itself")
			}
			select {
			case <-p.exited:
			case <-time.After(devWait):
				t.Error("the child was not killed")
				p.cmd.Process.Kill()
			}
		})
	}
}

// A build that waits for the swap in progress and is replaced by a newer one
// leaves it what it was asked for, as a cancelled one does: R's fresh state,
// and the time of the first save.
func TestDevReplacedBuildKeepsItsTrigger(t *testing.T) {
	s, _, _, _ := directSupervisor(t)
	swapAt(t, s, "saving")
	s.handle(evKey{'R'})
	at := s.trig.at
	s.handle(next(t, s))
	s.handle(evKey{'r'})
	s.handle(next(t, s))
	if r := s.ready; r == nil || r.res.gen != 4 || r.trig.keep || !r.trig.at.Equal(at) {
		t.Errorf("ready %+v, want build 4 without state, since %v", r, at)
	}
}
