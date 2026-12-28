package main

import (
	"fmt"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/internal/core"
)

// runner runs the checks in the app's window.
type runner struct {
	// host is the app's, nil until its window is there.
	host   func() *core.Host
	mounts int
	// report hears how each check ended, for the test of the app.
	report func(result)
	busy   atomic.Bool
	// patience multiplies the time that a check waits before it fails, for the
	// test of the app, whose computer has other work; 0 is 1.
	patience int
}

// atMost is how long a check waits for what a device at rest does within d.
func (r *runner) atMost(d time.Duration) time.Duration { return d * time.Duration(max(r.patience, 1)) }

// model is what the window shows. Its state lives in screen, which gives its
// setter to setModel; set changes it from any goroutine.
type model struct {
	running bool
	now     check
	done    int
	total   int
	results []result
	// stage is what the check shows, a new one for each stageID.
	stage   tela.Node
	stageID int
	// ask is the question of a check that needs a person.
	ask    string
	answer chan bool
}

var setModel atomic.Pointer[tela.Setter[model]]

// theRunner is the one of the app's buttons.
var theRunner *runner

func newRunner(host func() *core.Host) *runner {
	theRunner = &runner{host: host}
	return theRunner
}

func (r *runner) set(change func(*model)) {
	setModel.Load().Update(func(m model) model { change(&m); return m })
}

// waitReady waits for the first frame of the window.
func (r *runner) waitReady() {
	for ; ; time.Sleep(10 * time.Millisecond) {
		if h := r.host(); h != nil && setModel.Load() != nil {
			n := 0
			h.Between(func() { n = h.Presents() })
			if n > 0 {
				return
			}
		}
	}
}

// run runs the checks that want chooses, and returns how many failed. It does
// nothing while others run.
func (r *runner) run(want func(check) bool) (bad int) {
	if !r.busy.CompareAndSwap(false, true) {
		return 0
	}
	defer r.busy.Store(false)
	var list []check
	for _, c := range checks {
		if want(c) {
			list = append(list, c)
		}
	}
	if len(list) > 1 {
		list = slices.DeleteFunc(list, func(c check) bool { return c.hand })
	}
	fmt.Printf("SELFTEST begins: %d checks on %s\n", len(list), r.device())
	start := time.Now()
	var counts [3]int
	for i, c := range list {
		r.set(func(m *model) { m.running, m.now, m.done, m.total = true, c, i, len(list) })
		res := r.do(c)
		counts[res.how]++
		if r.report != nil {
			r.report(res)
		}
		fmt.Printf("SELFTEST %-4s %s (%v)\n", res.how, c, res.took.Round(time.Millisecond))
		for _, l := range res.lines {
			fmt.Printf("SELFTEST      %s\n", strings.ReplaceAll(l, "\n", "\nSELFTEST      "))
		}
		r.set(func(m *model) {
			m.results = append(slices.DeleteFunc(slices.Clone(m.results), func(o result) bool { return o.String() == c.String() }), res)
			m.stage, m.ask, m.answer = nil, "", nil
		})
	}
	r.set(func(m *model) { m.running = false })
	// Said again: an iPhone's GPU may take over from the CPU after the first frames.
	fmt.Printf("SELFTEST ran on %s\n", r.device())
	fmt.Printf("SELFTEST ends: %d ok, %d failed, %d skipped in %v\n", counts[passed], counts[failed], counts[skipped], time.Since(start).Round(time.Millisecond))
	return counts[failed]
}

// ask shows a question under the stage and waits for the answer of a person.
func (t *T) ask(question string) bool {
	answer := make(chan bool, 1)
	t.set(func(m *model) { m.ask, m.answer = question, answer })
	defer t.set(func(m *model) { m.ask, m.answer = "", nil })
	return <-answer
}

// device says where the checks run.
func (r *runner) device() string {
	h := r.host()
	var size, by string
	h.Between(func() {
		m := h.Window().Metrics()
		size = fmt.Sprintf("%.0fx%.0f at %.4g", m.Size.W, m.Size.H, m.Scale)
		by = renderer(h)
	})
	return fmt.Sprintf("%s/%s, %s, drawn by the %s, %s", runtime.GOOS, runtime.GOARCH, size, by, runtime.Version())
}
