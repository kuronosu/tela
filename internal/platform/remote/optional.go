package remote

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/kuronosu/tela/internal/platform"
)

// The optional services of platform contract v22, and the device's location
// (protocol 23, ADR-375). They are the host backend's: the child implements all
// of them, and one that the host lacks answers as a backend without it does.
//
//   - KeepAwake and SetUnsaved are the active child's: a starting build's are
//     kept, and applied at its promotion. They end with the child that has them,
//     replaced or gone: a build that crashed keeps no screen on and holds no
//     logout, though its window stays.
//   - SetBadge too, but the number of a build that is gone stays until the next
//     one sets its own, at most HostOptions.ReloadGrace, as the media session.
//   - The network: the host watches from the first question of a child on, and
//     tells the changes to every child that asked, starting builds too. The
//     child answers later questions by itself.
//   - Share is a dialog like the others.
//   - The lock of the pointer is the active child's, and ends with its turn.
//   - Location: messages that nobody waits for, since FollowLocation may run on
//     the UI thread and the answers come from any. A child's requests end with
//     it.

// Control kinds of these services, all notifications.
const (
	kindNetwork  = "tela.remote.network"  // host→child: online
	kindFollow   = "tela.remote.follow"   // child→host: ID, whether it starts, precise
	kindLocation = "tela.remote.location" // host→child: ID, outcome, location
)

// --- child side ---

var (
	_ platform.AwakeDesktop      = childDesktop{}
	_ platform.NetworkDesktop    = childDesktop{}
	_ platform.BadgeDesktop      = childDesktop{}
	_ platform.ShareDesktop      = childDesktop{}
	_ platform.Locator           = childDesktop{}
	_ platform.UnsavedWindow     = (*Window)(nil)
	_ platform.PointerLockWindow = (*Window)(nil)
)

// childNetwork is what the child knows of the host's network. UI thread.
type childNetwork struct {
	asked    bool
	offline  bool
	watchers []*func(bool)
}

// KeepAwake asks the host. The request is a dialog, whose answer is why the
// screen is not kept on any more, or nothing once it was turned off.
func (d childDesktop) KeepAwake(on bool, reason string, failed func(error)) error {
	b := d.b
	b.awakes++ // an answer to an earlier one is not for this
	n := b.awakes
	if !on {
		_, err := d.call(dKeepAwake, 0, func(e *enc) { e.boolean(false); e.str("") })
		return err
	}
	return d.dialog(dKeepAwake, func(e *enc) { e.boolean(true); e.str(reason) }, func(_ *dec, err error) {
		if err != nil && n == b.awakes && failed != nil {
			failed(err)
		}
	})
}

// Online asks the host the first time, which tells the changes from then on.
func (d childDesktop) Online() bool {
	n := &d.b.network
	if !n.asked {
		r, err := d.call(dNetwork, 0, nil)
		if err != nil {
			return true
		}
		n.asked, n.offline = true, !r.boolean()
	}
	return !n.offline
}

// WatchNetwork: see platform.NetworkDesktop.
func (d childDesktop) WatchNetwork(f func(online bool)) (stop func()) {
	d.Online()
	n := &d.b.network
	n.watchers = append(n.watchers, &f)
	return func() {
		n.watchers = slices.DeleteFunc(n.watchers, func(x *func(bool)) bool { return x == &f })
	}
}

// networkChanged is the host's kindNetwork (UI thread).
func (b *Backend) networkChanged(payload []byte) {
	d := &dec{b: payload}
	online := d.boolean()
	n := &b.network
	if d.end() != nil || online == !n.offline {
		return
	}
	n.offline = !online
	for _, f := range slices.Clone(n.watchers) {
		if slices.Contains(n.watchers, f) {
			(*f)(online)
		}
	}
}

// SetBadge asks the host, for the child's app.
func (d childDesktop) SetBadge(app platform.HandlerApp, n int) error {
	platform.CheckHandlerApp("SetBadge", app, false)
	platform.CheckBadge(n)
	_, err := d.call(dSetBadge, 0, func(e *enc) { e.handlerApp(app); e.i64(int64(n)) })
	return err
}

// Share asks the host for its share sheet.
func (d childDesktop) Share(s platform.Share, done func(shared bool, err error)) error {
	if done == nil {
		panic("remote: Share called with a nil callback")
	}
	if err := platform.CheckShare(s); err != nil {
		return err
	}
	id := d.windowID(s.Parent)
	return d.dialog(dShare, func(e *enc) { e.u32(id); e.share(s) }, func(r *dec, err error) {
		shared := err == nil && r.boolean()
		if err == nil {
			err = r.end()
		}
		done(shared && err == nil, err)
	})
}

// SetUnsaved tells the host.
func (w *Window) SetUnsaved(unsaved bool) {
	w.ctl(ctlUnsaved, func(e *enc) { e.boolean(unsaved) })
}

// LockPointer asks the host.
func (w *Window) LockPointer() { w.ctl(ctlPointerLock, func(e *enc) { e.boolean(true) }) }

// UnlockPointer tells the host.
func (w *Window) UnlockPointer() { w.ctl(ctlPointerLock, func(e *enc) { e.boolean(false) }) }

// FollowLocation asks the host. The answers run on the reader goroutine.
func (d childDesktop) FollowLocation(precise bool, f func(platform.Location, error)) (stop func()) {
	b := d.b
	b.mu.Lock()
	if err := b.lost; err != nil {
		b.mu.Unlock()
		f(platform.Location{}, lostLocation(err))
		return func() {}
	}
	b.nextFollow++
	id := b.nextFollow
	b.followers[id] = f
	b.mu.Unlock()
	send := func(on bool) {
		e := &enc{}
		e.u32(id)
		e.boolean(on)
		e.boolean(precise)
		b.ctl.post(kindFollow, e.b)
	}
	send(true)
	return func() {
		b.mu.Lock()
		_, on := b.followers[id]
		delete(b.followers, id)
		b.mu.Unlock()
		if on {
			send(false)
		}
	}
}

// located gives a follower the host's answer (reader goroutine).
func (b *Backend) located(payload []byte) error {
	d := &dec{b: payload}
	id := d.u32()
	err := outcome(d)
	var l platform.Location
	if err == nil {
		l = d.location()
	}
	if e := d.end(); e != nil {
		return e
	}
	if err == nil {
		l, err = platform.CheckLocationAnswer(l)
	}
	b.mu.Lock()
	f := b.followers[id]
	if locationEnds(err) {
		delete(b.followers, id)
	}
	b.mu.Unlock()
	if f != nil {
		f(l, err)
	}
	return nil
}

// loseFollowers ends the requests of a connection that is lost (reader
// goroutine, its last act).
func (b *Backend) loseFollowers(why error) {
	b.mu.Lock()
	lost := b.followers
	b.followers = map[uint32]func(platform.Location, error){}
	b.mu.Unlock()
	for _, f := range lost {
		f(platform.Location{}, lostLocation(why))
	}
}

func lostLocation(why error) error {
	return fmt.Errorf("remote: %w: %w", platform.ErrLocationUnavailable, why)
}

// locationEnds reports whether nothing follows an answer of a Locator.
func locationEnds(err error) bool {
	return err != nil && !errors.Is(err, platform.ErrLocationUnavailable)
}

// --- host side ---

// hostOptional is what the host's backend has of the children. UI thread.
type hostOptional struct {
	awake       *childAwake // in force, nil for none
	badge       *childBadge // shown, nil for none
	stopNetwork func()      // nil while no child asks
}

// childOptional is what a child has. UI thread.
type childOptional struct {
	awake     *childAwake // nil while it is off
	badge     *childBadge // nil before the first
	network   bool        // it asked
	followers map[uint32]func()
}

// childAwake is a KeepAwake. ended answers the child, once: with why it is over,
// or nil.
type childAwake struct {
	reason string
	ended  func(error)
}

type childBadge struct {
	app platform.HandlerApp
	n   int
}

type caller = func(func() error) error

// serveOptional serves the calls of this file; handled is false for another's.
func (h *Host) serveOptional(c *Child, op uint8, d *dec, call caller, answer func(error, func(*enc)), result *func(*enc)) (handled bool, err error) {
	switch op {
	case dKeepAwake:
		on, reason := d.boolean(), d.str()
		if err := d.end(); err != nil {
			return true, err
		}
		var a *childAwake
		if on {
			a = &childAwake{reason, func(err error) { answer(err, func(*enc) {}) }}
		}
		return true, h.keepAwake(c, a, call)
	case dNetwork:
		if err := d.end(); err != nil {
			return true, err
		}
		online := h.online(c)
		*result = func(e *enc) { e.boolean(online) }
		return true, nil
	case dSetBadge:
		app, n := d.handlerApp(), d.i64()
		if err := d.end(); err != nil {
			return true, err
		}
		if n < 0 || n > math.MaxInt32 && int64(int(n)) != n {
			return true, fmt.Errorf("remote: a badge of %d", n)
		}
		return true, h.setBadge(c, &childBadge{app, int(n)}, call)
	case dShare:
		parent, s := d.u32(), d.share()
		if err := d.end(); err != nil {
			return true, err
		}
		if c.state == stateDetached {
			return true, errReplaced
		}
		svc, ok := h.b.Desktop().(platform.ShareDesktop)
		if !ok {
			return true, platform.ErrUnsupported
		}
		s.Parent = h.parentOf(c, parent)
		return true, call(func() error {
			return svc.Share(s, func(shared bool, err error) { answer(err, func(e *enc) { e.boolean(shared) }) })
		})
	}
	return false, nil
}

// keepAwake serves a child's KeepAwake; a is nil to turn it off.
func (h *Host) keepAwake(c *Child, a *childAwake, call caller) error {
	if c.state == stateDetached {
		if a != nil {
			return errReplaced
		}
		return nil // it ended when the build was replaced
	}
	if old := c.opt.awake; old != nil {
		c.opt.awake = nil
		defer old.ended(nil)
	}
	if a != nil {
		if _, ok := h.b.Desktop().(platform.AwakeDesktop); !ok {
			return platform.ErrUnsupported
		}
	}
	c.opt.awake = a
	if c.state != stateActive {
		return nil // until its promotion
	}
	err := h.applyAwake(c, call)
	if err != nil {
		c.opt.awake = nil
	}
	return err
}

// applyAwake has the backend do what c, the active child, asks for; nil for
// nothing.
func (h *Host) applyAwake(c *Child, call caller) error {
	var a *childAwake
	if c != nil {
		a = c.opt.awake
	}
	svc, ok := h.b.Desktop().(platform.AwakeDesktop)
	if !ok || a == h.opt.awake {
		return nil
	}
	if h.opt.awake != nil {
		h.opt.awake = nil
		if err := call(func() error { return svc.KeepAwake(false, "", nil) }); err != nil || a == nil {
			return err
		}
	}
	h.opt.awake = a
	err := call(func() error {
		return svc.KeepAwake(true, a.reason, func(err error) {
			if h.opt.awake == a {
				h.opt.awake = nil
			}
			if c.opt.awake == a {
				c.opt.awake = nil
			}
			a.ended(err)
		})
	})
	if err != nil {
		h.opt.awake = nil
	}
	return err
}

// online serves a child's first question about the network.
func (h *Host) online(c *Child) bool {
	svc, ok := h.b.Desktop().(platform.NetworkDesktop)
	if !ok {
		return true
	}
	if c.state != stateDetached {
		c.opt.network = true
		if h.opt.stopNetwork == nil {
			h.opt.stopNetwork = svc.WatchNetwork(func(online bool) {
				e := &enc{}
				e.boolean(online)
				for _, c := range h.children {
					if c.opt.network {
						c.ctl.post(kindNetwork, e.b)
					}
				}
			})
		}
	}
	return svc.Online()
}

// setBadge serves a child's SetBadge. A replaced child's is dropped.
func (h *Host) setBadge(c *Child, badge *childBadge, call caller) error {
	if _, ok := h.b.Desktop().(platform.BadgeDesktop); !ok {
		return platform.ErrUnsupported
	}
	if c.state == stateDetached {
		return nil
	}
	c.opt.badge = badge
	if c.state != stateActive {
		return nil // until its promotion
	}
	return h.applyBadge(badge, call)
}

func (h *Host) applyBadge(badge *childBadge, call caller) error {
	err := call(func() error { return h.b.Desktop().(platform.BadgeDesktop).SetBadge(badge.app, badge.n) })
	if err == nil {
		h.opt.badge = badge
	}
	return err
}

// follow serves a child's kindFollow.
func (h *Host) follow(c *Child, payload []byte) {
	d := &dec{b: payload}
	id, on, precise := d.u32(), d.boolean(), d.boolean()
	if err := d.end(); err != nil {
		h.reportError(err)
		return
	}
	stop, going := c.opt.followers[id]
	if !on {
		if going {
			delete(c.opt.followers, id)
			stop()
		}
		return
	}
	tell := func(l platform.Location, err error) {
		e := &enc{}
		e.u32(id)
		encodeOutcome(e, err)
		if err == nil {
			e.location(l)
		}
		c.ctl.post(kindLocation, e.b)
	}
	svc, ok := h.b.Desktop().(platform.Locator)
	switch {
	case going:
		return
	case c.state == stateDetached:
		tell(platform.Location{}, errReplaced)
		return
	case !ok:
		tell(platform.Location{}, platform.ErrUnsupported)
		return
	}
	if c.opt.followers == nil {
		c.opt.followers = map[uint32]func(){}
	}
	c.opt.followers[id] = svc.FollowLocation(precise, func(l platform.Location, err error) {
		tell(l, err)
		if locationEnds(err) {
			h.post(func() { delete(c.opt.followers, id) })
		}
	})
}

// promoteOptional applies what c, the new active child, asked for while it
// started.
func (h *Host) promoteOptional(c *Child) {
	if err := h.applyAwake(c, callSafe); err != nil {
		a := c.opt.awake
		c.opt.awake = nil
		a.ended(err) // its KeepAwake returned nil
	}
	if b := c.opt.badge; b != nil {
		if err := h.applyBadge(b, callSafe); err != nil && !errors.Is(err, errors.ErrUnsupported) {
			h.reportError(fmt.Errorf("remote: the number on the app's icon: %w", err))
		}
	}
}

// dropOptional ends what c, which was detached or lost, had.
func (h *Host) dropOptional(c *Child) {
	o := c.opt
	c.opt = childOptional{}
	if o.awake != nil && h.opt.awake == o.awake {
		if err := h.applyAwake(nil, callSafe); err != nil {
			h.reportError(fmt.Errorf("remote: letting the screen go off: %w", err))
		}
	}
	for _, stop := range o.followers {
		stop()
	}
	if h.opt.stopNetwork != nil && !slices.ContainsFunc(h.children, func(c *Child) bool { return c.opt.network }) {
		h.opt.stopNetwork()
		h.opt.stopNetwork = nil
	}
	if b := o.badge; b != nil && b.n > 0 && h.opt.badge == b {
		time.AfterFunc(h.reloadGrace(), func() {
			h.post(func() {
				if h.opt.badge != b {
					return
				}
				if err := h.applyBadge(&childBadge{app: b.app}, callSafe); err != nil {
					h.reportError(fmt.Errorf("remote: the number on the app's icon: %w", err))
				}
			})
		})
	}
}

// applyUnsaved tells the real window whether it has unsaved changes.
func (h *Host) applyUnsaved(rw *realWin, unsaved bool) {
	if rw.closed || rw.unsaved == unsaved {
		return
	}
	rw.unsaved = unsaved
	if w, ok := rw.w.(platform.UnsavedWindow); ok {
		w.SetUnsaved(unsaved)
	}
}

// lockPointer locks the pointer of the real window for its active child, or
// frees it. A backend that cannot refuses.
func (h *Host) lockPointer(rw *realWin, lock bool) {
	if rw.closed || rw.locked == lock {
		return
	}
	w, ok := rw.w.(platform.PointerLockWindow)
	switch {
	case !ok:
		if rw.active != nil {
			h.deliver(rw.active, platform.PointerLockEvent{Time: h.b.Now()})
		}
	case lock:
		rw.locked = true
		w.LockPointer()
	default:
		rw.locked = false
		w.UnlockPointer()
	}
}

// --- encoding ---

func (e *enc) share(s platform.Share) {
	e.str(s.Title)
	e.str(s.Text)
	e.str(s.URL)
	e.strs(s.Files)
}

func (d *dec) share() platform.Share {
	return platform.Share{Title: d.str(), Text: d.str(), URL: d.str(), Files: d.strs()}
}

func (e *enc) location(l platform.Location) {
	for _, v := range [...]float64{l.Latitude, l.Longitude, l.Accuracy, l.Altitude, l.Heading, l.Speed} {
		e.f64(v)
	}
	e.i64(l.Time.Unix())
	e.u32(uint32(l.Time.Nanosecond()))
	e.boolean(l.HasAltitude)
	e.boolean(l.HasHeading)
	e.boolean(l.HasSpeed)
}

func (d *dec) location() platform.Location {
	l := platform.Location{Latitude: d.f64(), Longitude: d.f64(), Accuracy: d.f64(), Altitude: d.f64(), Heading: d.f64(), Speed: d.f64()}
	l.Time = time.Unix(d.i64(), int64(d.u32()))
	l.HasAltitude, l.HasHeading, l.HasSpeed = d.boolean(), d.boolean(), d.boolean()
	return l
}
