package remote

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/headless"
)

func (a *app) keepAwake(on bool, failed func(error)) error {
	var err error
	a.ui(func() { err = a.b.Desktop().(platform.AwakeDesktop).KeepAwake(on, "", failed) })
	return err
}

func (a *app) online() (online bool) {
	a.ui(func() { online = a.b.Desktop().(platform.NetworkDesktop).Online() })
	return online
}

func (a *app) badge(n int) error {
	var err error
	a.ui(func() {
		err = a.b.Desktop().(platform.BadgeDesktop).SetBadge(platform.HandlerApp{ID: "org.example.Mail", Name: "Mail"}, n)
	})
	return err
}

func (a *app) unsaved(w platform.Window, unsaved bool) {
	a.ui(func() { w.(platform.UnsavedWindow).SetUnsaved(unsaved) })
}

// locations collects what a follower gets.
type locations struct {
	mu  sync.Mutex
	got []platform.Location
	err []error
}

func (l *locations) add(at platform.Location, err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err != nil {
		l.err = append(l.err, err)
	} else {
		l.got = append(l.got, at)
	}
}

func (l *locations) wait(t *testing.T, what string, got, errs int) {
	t.Helper()
	waitFor(t, what, func() bool {
		l.mu.Lock()
		defer l.mu.Unlock()
		return len(l.got) == got && len(l.err) == errs
	})
}

func TestKeepAwakeForwarded(t *testing.T) {
	p := newPair(t, HostOptions{}, headless.Options{})
	a := p.dial("a").start()
	failed := make(chan error, 4)
	fail := func(err error) { failed <- err }
	if err := a.keepAwake(true, fail); err != nil || !p.hb.KeptAwake() {
		t.Fatalf("on: %v, kept %v", err, p.hb.KeptAwake())
	}
	if err := a.keepAwake(false, nil); err != nil || p.hb.KeptAwake() {
		t.Fatalf("off: %v, kept %v", err, p.hb.KeptAwake())
	}
	if err := a.keepAwake(true, fail); err != nil {
		t.Fatal(err)
	}
	p.hb.FailAwake(platform.ErrUnsupported)
	select {
	case err := <-failed:
		if !errors.Is(err, platform.ErrUnsupported) {
			t.Error(err)
		}
	case <-time.After(waitTimeout):
		t.Fatal("the late failure does not cross")
	}
	if err := a.keepAwake(true, fail); err != nil || !p.hb.KeptAwake() {
		t.Errorf("after a failure: %v, kept %v", err, p.hb.KeptAwake())
	}
	_ = a.keepAwake(false, nil)
	p.hb.SetUnsupported(headless.ServiceKeepAwake)
	if err := a.keepAwake(true, fail); !errors.Is(err, platform.ErrUnsupported) {
		t.Errorf("without the service: %v", err)
	}
	p.roundTrip(a, p.child(0))
	if len(failed) != 0 {
		t.Errorf("told again: %v", <-failed)
	}
}

func TestNetworkForwarded(t *testing.T) {
	p := newPair(t, HostOptions{}, headless.Options{})
	a := p.dial("a").start()
	p.hb.SetOnline(false)
	p.ui(func() {})
	if a.online() {
		t.Error("online with a host that is not")
	}
	news := make(chan bool, 4)
	var stop func()
	a.ui(func() {
		stop = a.b.Desktop().(platform.NetworkDesktop).WatchNetwork(func(online bool) { news <- online })
	})
	p.hb.SetOnline(true)
	select {
	case online := <-news:
		if !online || !a.online() {
			t.Error("told that it is offline")
		}
	case <-time.After(waitTimeout):
		t.Fatal("the change does not cross")
	}
	a.ui(stop)
	p.hb.SetOnline(false)
	waitFor(t, "the change without a watcher", func() bool { return !a.online() })
	if len(news) != 0 {
		t.Error("told after stop")
	}
	a.b.Quit()
	c := p.child(0)
	<-c.Done()
	p.ui(func() {
		if p.host.opt.stopNetwork != nil {
			t.Error("the host watches for no child")
		}
	})
}

func TestShareForwarded(t *testing.T) {
	p := newPair(t, HostOptions{}, headless.Options{})
	a := p.dial("a").start()
	w := a.newWindow(platform.WindowOptions{Title: "share"})
	a.configured()
	file := t.TempDir()
	s := platform.Share{Parent: w, Title: "Trip", Text: "Lisbon", URL: "https://example.org/", Files: []string{file}}
	type answer struct {
		shared bool
		err    error
	}
	got := make(chan answer, 1)
	share := func() (err error) {
		a.ui(func() {
			err = a.b.Desktop().(platform.ShareDesktop).Share(s, func(shared bool, err error) { got <- answer{shared, err} })
		})
		return err
	}
	for _, r := range []headless.DialogResponse{{Shared: true}, {}, {Err: errors.New("the sheet broke")}} {
		if err := share(); err != nil {
			t.Fatal(err)
		}
		open := p.hb.OpenDialogs()
		if len(open) != 1 {
			t.Fatalf("%d sheets", len(open))
		}
		if d := open[0].Share; d.Parent != p.window(0) || d.Title != s.Title || d.Text != s.Text || d.URL != s.URL || len(d.Files) != 1 || d.Files[0] != file {
			t.Errorf("shares %+v", d)
		}
		p.hb.AnswerDialog(open[0].ID, r)
		select {
		case g := <-got:
			if g.shared != r.Shared || (g.err != nil) != (r.Err != nil) {
				t.Errorf("answered %+v, want %+v", g, r)
			}
		case <-time.After(waitTimeout):
			t.Fatal("no answer")
		}
	}
	p.hb.SetUnsupported(headless.ServiceShare)
	if err := share(); !errors.Is(err, platform.ErrUnsupported) {
		t.Errorf("without a sheet: %v", err)
	}
}

func TestLocationForwarded(t *testing.T) {
	p := newPair(t, HostOptions{}, headless.Options{})
	a := p.dial("a").start()
	loc := a.b.Desktop().(platform.Locator) // off the UI thread
	at := platform.Location{Latitude: 4.711, Longitude: -74.0721, Accuracy: 20, Time: time.Unix(1766500000, 250000000),
		Altitude: 2600, HasAltitude: true, Speed: 1.5, HasSpeed: true}
	var one, two locations
	stop := loc.FollowLocation(true, one.add)
	loc.FollowLocation(false, two.add)
	requests := func(want ...bool) {
		t.Helper()
		waitFor(t, "the requests", func() bool {
			r := p.hb.LocationRequests()
			if len(r) != len(want) {
				return false
			}
			for i := range r {
				if r[i] != want[i] {
					return false
				}
			}
			return true
		})
	}
	requests(true, false)
	p.hb.SetLocation(at)
	one.wait(t, "a position", 1, 0)
	if one.got[0] != at {
		t.Errorf("%+v, want %+v", one.got[0], at)
	}
	stop()
	stop()
	requests(false)
	p.hb.SetLocationError(platform.ErrLocationUnavailable)
	two.wait(t, "none for a while", 1, 1)
	p.hb.SetLocation(at)
	two.wait(t, "a position again", 2, 1)
	p.hb.SetLocationError(platform.ErrLocationDenied)
	two.wait(t, "the refusal", 2, 2)
	if !errors.Is(two.err[0], platform.ErrLocationUnavailable) || !errors.Is(two.err[1], platform.ErrLocationDenied) {
		t.Errorf("%v", two.err)
	}
	if one.wait(t, "nothing after stop", 1, 0); strings.Contains(two.err[1].Error(), "4.7") {
		t.Error("an error says the position")
	}
	p.hb.SetUnsupported(headless.ServiceLocation)
	var none locations
	loc.FollowLocation(true, none.add)
	none.wait(t, "no service", 0, 1)
	if !errors.Is(none.err[0], platform.ErrUnsupported) {
		t.Error(none.err)
	}

	// The host goes away while the app waits.
	p.hb.SetLocationError(nil)
	p.hb.SetUnsupported()
	var lost locations
	loc.FollowLocation(true, lost.add)
	requests(true)
	p.child(0).Close()
	lost.wait(t, "the lost connection", 0, 1)
	var after locations
	waitFor(t, "the end of the connection", func() bool { a.b.mu.Lock(); defer a.b.mu.Unlock(); return a.b.lost != nil })
	loc.FollowLocation(true, after.add)
	after.wait(t, "a request after it", 0, 1)
	if !errors.Is(lost.err[0], platform.ErrLocationUnavailable) || !errors.Is(after.err[0], platform.ErrLocationUnavailable) {
		t.Errorf("%v, %v", lost.err, after.err)
	}
	requests()
}

// TestOptionalServicesAcrossReloads: a starting build's requests wait for its
// promotion, the replaced one's end with it, and a build that crashes keeps
// nothing.
func TestOptionalServicesAcrossReloads(t *testing.T) {
	p := newPair(t, HostOptions{ReloadGrace: 50 * time.Millisecond}, headless.Options{})
	is := func(when string, awake, unsaved bool, badge, followers int) {
		t.Helper()
		waitFor(t, when, func() bool {
			return p.hb.KeptAwake() == awake && p.window(0).Unsaved() == unsaved && p.hb.Badge() == badge && len(p.hb.LocationRequests()) == followers
		})
	}
	all := func(a *app, w platform.Window, badge int) {
		t.Helper()
		if err := errors.Join(a.keepAwake(true, func(err error) { t.Errorf("failed: %v", err) }), a.badge(badge)); err != nil {
			t.Fatal(err)
		}
		a.unsaved(w, true)
	}
	a := p.dial("a").start()
	wa := a.newWindow(platform.WindowOptions{Title: "one"})
	a.configured()
	all(a, wa, 3)
	var l locations
	a.b.Desktop().(platform.Locator).FollowLocation(false, l.add)
	is("a's", true, true, 3, 1)

	reload := func(n int) (*app, platform.Window, *Child) {
		p.ui(p.host.Freeze)
		b := p.dial("next").start()
		w := b.newWindow(platform.WindowOptions{Title: "one"})
		b.configured()
		return b, w, p.child(n)
	}
	// The next build says less, then more.
	b, wb, cb := reload(1)
	if err := b.badge(5); err != nil {
		t.Fatal(err)
	}
	is("while b starts", true, true, 3, 1)
	p.promote(cb)
	is("b's", false, false, 5, 0)
	if err := a.keepAwake(true, nil); err == nil {
		t.Error("a replaced build keeps the screen on")
	}
	_ = a.badge(9)
	a.unsaved(wa, true)
	all(b, wb, 5)
	is("b's own", true, true, 5, 0)

	// One that does not set a badge takes it away, after the grace.
	c, wc, cc := reload(2)
	_ = c.keepAwake(true, nil)
	p.promote(cc)
	is("c's", true, false, 0, 0)

	// It crashes: its window stays, and nothing else.
	all(c, wc, 7)
	c.b.Desktop().(platform.Locator).FollowLocation(false, l.add)
	is("c's own", true, true, 7, 1)
	cc.Close()
	is("after a crash", false, false, 0, 0)
}

// TestPointerLockForwarded: the active build locks the real window's pointer
// and gets its motion, and the lock ends with the build.
func TestPointerLockForwarded(t *testing.T) {
	p := newPair(t, HostOptions{}, headless.Options{})
	a := p.dial("a").start()
	w := a.newWindow(platform.WindowOptions{Size: platform.Size{W: 100, H: 100}})
	a.configured()
	hw := p.window(0)
	waitFrame(t, hw, "first frame", a.presentNow(w, 1, nil))
	lock := func(locked bool) {
		t.Helper()
		a.ui(w.(platform.PointerLockWindow).LockPointer)
		if e := a.waitEvent("the answer", isType[platform.PointerLockEvent]).(platform.PointerLockEvent); e.Locked != locked {
			t.Fatalf("locked %v, want %v", e.Locked, locked)
		}
		a.take()
	}
	lock(false) // without the focus
	hw.SetFocused(true)
	a.waitEvent("focus", isType[platform.FocusEvent])
	lock(true)
	hw.Inject(platform.PointerEvent{Action: platform.PointerMove, Motion: platform.Point{X: 3, Y: -4}})
	if e := a.waitEvent("the move", isType[platform.PointerEvent]).(platform.PointerEvent); e.Motion != (platform.Point{X: 3, Y: -4}) {
		t.Errorf("motion %v", e.Motion)
	}
	a.ui(w.(platform.PointerLockWindow).UnlockPointer)
	waitFor(t, "the end", func() bool { return !hw.PointerLocked() })
	lock(true)
	hw.EndPointerLock()
	a.waitEvent("the system's end", isType[platform.PointerLockEvent])
	a.take()
	lock(true)
	a.b.Quit()
	<-p.child(0).Done()
	waitFor(t, "the end of the build", func() bool { return !hw.PointerLocked() })
}
