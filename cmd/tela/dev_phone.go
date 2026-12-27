package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/kuronosu/tela/cmd/tela/internal/term"
	"github.com/kuronosu/tela/internal/devloop"
	"github.com/kuronosu/tela/internal/watch"
)

// tela dev -android and -ios (ADR-452): each build is installed over the one
// before. The app that ends keeps its state on the phone and the new one takes
// it (devloop.Phone); on an iPhone the user opens it.

// The waits of the calls to the app; tests shorten them.
var (
	phoneCall  = 300 * time.Millisecond // between calls to an app that does not answer
	phoneHello = 5 * time.Second        // for it to say which build it is
	phoneQuit  = 2 * time.Second        // for it to end
)

// phoneDev is the state of one tela dev on a phone.
type phoneDev struct {
	opts   devOptions
	goBin  string
	phone  phoneDevice
	log    *devLog
	stdout io.Writer
	tmp    string
	app    devloop.Phone // of the session: without a build

	ctx     context.Context // of the session
	changed func([]listedPackage)
	calling sync.Once
	calls   sync.WaitGroup // of call
	said    string         // what the last good build printed

	// unfollow ends the copy of the log of the app that is installed, and
	// the app where tela opened it. Nil before the first install.
	unfollow func()

	mu     sync.Mutex
	caller *json.Encoder // to the app, nil while it does not answer
	gone   chan struct{} // closed when the call of caller ends
	saved  chan error    // the answer to the last PhoneSave
	shown  phoneShown
	// problem is why the last save is not on the phone, for the app to show.
	problem *devloop.Problem
	// reopens is whether an app that crashes is opened again, to show why: not
	// one that had nothing to show the last time.
	reopens bool
}

// phoneShown is the build that was installed last, for the line that says that
// it runs.
type phoneShown struct {
	build int
	since time.Time // the save that it comes from; zero once the line is out
	fresh bool      // R, or --no-state
}

// phoneResult is a build that was installed, or why not.
type phoneResult struct {
	work   string // its folder
	what   string // that failed
	output string
	err    error
}

func (r phoneResult) isCancelled() bool { return errors.Is(r.err, context.Canceled) }
func (r phoneResult) remove()           { _ = os.RemoveAll(r.work) }

// build builds the app, has the one on the phone keep its state, and installs
// the new one. Once the old one has to end, a newer save waits for this build.
func (d *phoneDev) build(ctx context.Context, gen int, since time.Time, keep bool) phoneResult {
	res := phoneResult{work: filepath.Join(d.tmp, strconv.Itoa(gen))}
	if res.err = os.Mkdir(res.work, 0o700); res.err != nil {
		return res.failed("no folder for the build", nil)
	}
	app := d.app
	app.Build, app.Fresh, app.NoState = gen, !keep, d.opts.NoState
	opts := d.opts.Phone
	opts.dev = app.String()
	var out bytes.Buffer
	start := time.Now()
	p, err := d.phone.pack(ctx, d.goBin, opts, "dev", res.work, &out)
	if ctx.Err() != nil {
		res.err = context.Canceled
		return res
	}
	if res.err = err; err != nil {
		return res.failed("build failed", &out)
	}
	if s := strings.TrimSpace(out.String()); s != d.said { // the same notes come with each build
		if d.said = s; s != "" {
			d.log.printf("%s", s)
		}
	}
	built := time.Now()
	if keep && !d.opts.NoState && d.unfollow != nil {
		if err := d.save(); err != nil {
			d.log.verbosef("the app could not be asked for its state (%v); the next build takes the state of when it last left the screen", err)
		}
	}
	kept := time.Now()
	if d.unfollow != nil {
		d.unfollow()
	} else {
		d.log.printf("installing %s on %s", p.name, d.phone.name())
	}
	if !d.phone.opens() {
		d.quitApp()
	}
	d.mu.Lock()
	d.shown = phoneShown{gen, since, !keep || d.opts.NoState}
	d.problem, d.reopens = nil, true
	d.mu.Unlock()
	if res.err = installPhone(d.ctx, d.phone, p, d.log.printf); res.err != nil {
		d.unfollow = nil
		if d.ctx.Err() != nil {
			return res
		}
		return res.failed("the app could not be installed", nil)
	}
	d.log.verbosef("timing: save→build start %v, build %v, state save %v, install %v",
		ms(start.Sub(since)), ms(built.Sub(start)), ms(kept.Sub(built)), ms(time.Since(kept)))
	if !d.phone.opens() {
		d.log.printf("installed in %v: open %s on the iPhone", ms(time.Since(since)), p.name)
	}
	d.follow(p)
	d.calling.Do(func() { d.calls.Go(d.call) })
	return res
}

// failed is r for the terminal: what failed, with what the go command or the
// error says of it.
func (r phoneResult) failed(what string, out *bytes.Buffer) phoneResult {
	r.what = what
	if out != nil {
		r.output = strings.TrimSpace(out.String())
	}
	if r.output == "" || !errors.Is(r.err, errGoBuild) {
		r.output = strings.TrimSpace(r.output + "\n" + r.err.Error())
	}
	return r
}

// built says how the build went.
func (d *phoneDev) built(res phoneResult, deps []listedPackage, _ time.Time, _ bool) (again bool) {
	res.remove()
	if res.err != nil {
		d.log.printf("%s:\n%s", res.what, res.output)
		d.tell(devloop.Problem{Title: strings.ToUpper(res.what[:1]) + res.what[1:], Note: "The previous build stays on the phone.", Text: res.output})
		return false
	}
	if deps != nil {
		d.changed(deps)
	}
	return false
}

// follow opens the app where tela can and copies its log to the terminal, in
// the background.
func (d *phoneDev) follow(p phonePackage) {
	ctx, cancel := context.WithCancel(d.ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for again := true; again; {
			end, err := d.phone.follow(ctx, p, d.stdout)
			if ctx.Err() != nil {
				return
			}
			d.mu.Lock()
			again = end.status == phoneCrash && d.reopens && d.phone.opens()
			d.reopens = d.reopens && !again
			d.mu.Unlock()
			switch {
			case err != nil:
				d.log.printf("%v", err)
			case again:
				d.log.printf("%s %s; it opens again to show why", p.name, end.how)
			case end.how != "":
				d.log.printf("%s %s; save a change or press r to open it again", p.name, end.how)
			}
		}
	}()
	d.unfollow = func() {
		cancel()
		<-done
	}
}

// tell has the app show the problem, now or when it opens.
func (d *phoneDev) tell(p devloop.Problem) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.problem = &p; d.caller != nil {
		_ = d.caller.Encode(devloop.PhoneMessage{Kind: devloop.PhoneProblem, Problem: &p}) // or when it calls again
	}
}

// save asks the app to keep its state for the next build.
func (d *phoneDev) save() error {
	saved := make(chan error, 1)
	d.mu.Lock()
	to := d.caller
	d.saved = saved
	var err error
	if to == nil {
		err = errors.New("it is not open")
	} else {
		err = to.Encode(devloop.PhoneMessage{Kind: devloop.PhoneSave})
	}
	d.mu.Unlock()
	if err != nil {
		return err
	}
	select {
	case err := <-saved:
		return err
	case <-time.After(devloop.SaveTimeout):
		return fmt.Errorf("no answer in %v", devloop.SaveTimeout)
	}
}

// quitApp ends the app if it is open, for an iPhone installs nothing over an app that is.
func (d *phoneDev) quitApp() {
	d.mu.Lock()
	to, gone := d.caller, d.gone
	if to != nil && to.Encode(devloop.PhoneMessage{Kind: devloop.PhoneQuit}) != nil {
		to = nil
	}
	d.mu.Unlock()
	if to == nil {
		return
	}
	select {
	case <-gone:
	case <-time.After(phoneQuit):
	}
}

// call keeps a connection to the app, whichever build runs, until the session
// ends.
func (d *phoneDev) call() {
	for d.ctx.Err() == nil {
		if c, err := d.phone.dial(d.ctx, d.app); err == nil {
			stop := context.AfterFunc(d.ctx, func() { _ = c.Close() })
			_ = c.SetDeadline(time.Now().Add(phoneHello))
			d.converse(json.NewEncoder(c), json.NewDecoder(c), func() { _ = c.SetDeadline(time.Time{}) })
			stop()
			_ = c.Close()
		}
		select {
		case <-d.ctx.Done():
		case <-time.After(phoneCall):
		}
	}
}

// converse greets the app and takes what it says until the connection ends.
// greeted is called when the app has said which build it is.
func (d *phoneDev) converse(to *json.Encoder, from *json.Decoder, greeted func()) {
	var m devloop.PhoneMessage
	if to.Encode(devloop.PhoneMessage{Kind: devloop.PhoneHello, Session: d.app.Session}) != nil ||
		from.Decode(&m) != nil || m.Kind != devloop.PhoneHello {
		return
	}
	greeted()
	build := m.Build
	gone := make(chan struct{})
	d.mu.Lock()
	d.caller, d.gone = to, gone
	problem := d.problem
	if m.Crash && build == d.shown.build {
		d.reopens, d.shown.since = true, time.Time{}
	}
	d.mu.Unlock()
	if problem != nil {
		go d.tell(*problem) // the app may be saying something too
	}
	defer func() {
		d.mu.Lock()
		d.caller = nil
		d.mu.Unlock()
		close(gone)
	}()
	if !m.Seeded {
		d.runs(build, nil)
	}
	for {
		m = devloop.PhoneMessage{}
		if from.Decode(&m) != nil {
			return
		}
		switch m.Kind {
		case devloop.PhoneSaved:
			var err error
			if m.Error != "" {
				err = errors.New(printable(m.Error))
			}
			d.mu.Lock()
			if d.saved != nil {
				d.saved <- err
				d.saved = nil
			}
			d.mu.Unlock()
		case devloop.PhoneReport:
			d.runs(build, m.Report)
		}
	}
}

// runs says once that the build that was installed last is running, with the
// report of the state it took, if any.
func (d *phoneDev) runs(build int, r *devloop.StateReport) {
	d.mu.Lock()
	s := d.shown
	if build == s.build {
		d.shown.since = time.Time{}
	}
	d.mu.Unlock()
	if build != s.build || s.since.IsZero() {
		return
	}
	verb, state := "reloaded", "state reset"
	switch {
	case build == 1:
		verb, state = "started", ""
	case r != nil:
		state = fmt.Sprintf("state: %d kept, %d reset", r.Kept, r.Reset)
	case s.fresh:
		verb, state = "restarted", "fresh state"
	}
	line := "opened"
	if d.phone.opens() {
		line = fmt.Sprintf("%s in %v", verb, ms(time.Since(s.since)))
	}
	if state != "" {
		line += " (" + state + ")"
	}
	d.log.printf("%s", line)
	if r != nil {
		for _, l := range r.Lines {
			d.log.verbosef("%s", printable(l))
		}
	}
}

// end waits for what runs in the background, once ctx is done.
func (d *phoneDev) end() {
	if d.unfollow != nil {
		d.unfollow()
	}
	d.calls.Wait()
}

// devPhoneMain is devMain for a phone.
func devPhoneMain(goBin string, opts devOptions, stdout, stderr io.Writer) (int, error) {
	target, err := resolveDevTarget(goBin, opts)
	if err != nil {
		return 1, err
	}
	ctx, quit := context.WithCancel(context.Background())
	defer quit()
	sigs := make(chan os.Signal, 2)
	signal.Notify(sigs, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(sigs)
	phone, err := connectPhone(ctx, opts.Phone)
	if err != nil {
		return 1, err
	}
	defer phone.close()
	tmp, _, err := newBuildDir()
	if err != nil {
		return 1, err
	}
	defer os.RemoveAll(tmp)

	set := newWatchSet(tmp)
	deps, err := listDepPackages(goBin, target)
	if err != nil {
		return 1, err
	}
	set.setDeps(target.depSet(deps))
	w, err := watch.New(watch.Options{Filter: set.relevant, SkipDir: set.skipDir}, set.roots()...)
	if err != nil {
		return 1, err
	}
	defer w.Close()
	d := &phoneDev{opts: opts, goBin: goBin, phone: phone, tmp: tmp, ctx: ctx, stdout: stdout,
		log: &devLog{w: stderr, verbose: opts.Verbose},
		app: devloop.Phone{Session: rand.Text(), Port: phone.devPort()},
		changed: func(deps []listedPackage) {
			set.setDeps(target.depSet(deps))
			w.SetRoots(set.roots())
		}}
	defer func() {
		quit()
		d.end()
	}()

	keys := opts.keys
	if keys == nil {
		keys = make(chan rune)
	}
	if !opts.noTerminal && term.IsTerminal(os.Stdin.Fd()) {
		if st, err := term.Cbreak(os.Stdin.Fd()); err == nil {
			defer st.Restore()
			go readRunes(os.Stdin, keys)
		}
	}
	d.log.printf("%s (%s) on %s%s; r reloads, R with fresh state, q quits", target.pkg.ImportPath, target.describe(), phone.name(), watchDescription(w))
	c := devCycle[phoneResult]{
		log:   d.log,
		deps:  func() ([]listedPackage, error) { return listDepPackages(goBin, target) },
		build: d.build, built: d.built, quit: quit,
	}
	return 0, c.run(w, keys, sigs, nil)
}
