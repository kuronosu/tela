//go:build darwin

package cocoa

import (
	"errors"
	"fmt"
	"os"
	"sync"

	"github.com/kuronosu/tela/internal/darwin"
	"github.com/kuronosu/tela/internal/platform"
)

// The share sheet (ADR-375): NSSharingServicePicker, over the window at the
// pointer, or in its middle when the pointer is elsewhere, as WebKit
// (WKShareSheet) and Chromium show it.
//
//   - It is shown from a run loop block, outside any pass: before macOS 13 it is
//     a menu, whose tracking loop runs inside the call.
//   - The picker's delegate hears nil when the user closes it, and else the
//     service, whose delegate it is too: that one tells whether it shared, or
//     failed, with NSUserCancelledError when the user canceled there.
//   - A service may tell nothing (Copy, or an extension of another program). The
//     request then stays open until the next one, which answers it as shared:
//     the user chose where to, and that is all that the system tells.
//   - The delegates are weak: the request holds the objects (+1), and lets them
//     go in the pass after, since the answer comes from inside one of them.

// shareRequest is a share sheet that has not answered. Main thread.
type shareRequest struct {
	b        *Backend
	w        *Window
	title    string
	picker   darwin.ID // NSSharingServicePicker (+1)
	delegate darwin.ID // TelaShareDelegate (+1)
	chosen   bool      // the user chose a service
	done     func(shared bool, err error)
}

// shares maps the delegates to their requests.
var shares = struct {
	sync.Mutex
	m map[darwin.ID]*shareRequest
}{m: map[darwin.ID]*shareRequest{}}

// Not a sync.OnceValues, which every app would link.
var shareDelegateClass struct {
	once  sync.Once
	class darwin.Class
	err   error
}

func shareClass() (darwin.Class, error) {
	c := &shareDelegateClass
	c.once.Do(func() {
		c.class, c.err = darwin.RegisterClass("TelaShareDelegate", darwin.GetClass("NSObject"), nil, []darwin.Method{
			{Sel: darwin.Sel("sharingServicePicker:didChooseSharingService:"), Fn: shareChosen},
			{Sel: darwin.Sel("sharingServicePicker:delegateForSharingService:"), Fn: shareDelegateFor},
			{Sel: darwin.Sel("sharingService:didShareItems:"), Fn: shareDid},
			{Sel: darwin.Sel("sharingService:didFailToShareItems:error:"), Fn: shareFailed},
			{Sel: darwin.Sel("sharingService:sourceWindowForShareItems:sharingContentScope:"), Fn: shareWindow},
		})
	})
	return c.class, c.err
}

var _ platform.ShareDesktop = desktop{}

// Share: see platform.ShareDesktop.
func (d desktop) Share(s platform.Share, done func(shared bool, err error)) error {
	if done == nil {
		panic("cocoa: Share called with a nil callback; pass a func(shared bool, err error)")
	}
	if err := platform.CheckShare(s); err != nil {
		return err
	}
	b := d.b
	if b.closed {
		return errClosed
	}
	pool := darwin.PoolPush()
	defer darwin.PoolPop(pool)
	w := b.sheetParent(s.Parent)
	if w == nil {
		return errors.New("cocoa: Share: macOS shows the share sheet over a window; pass one that is on screen as the Parent")
	}
	r, err := b.newShare(s, w, done)
	if err != nil {
		return err
	}
	if b.desk.shareEnd != nil {
		b.desk.shareEnd(true)
	}
	b.desk.shareEnd = r.end
	b.onMain(r.show)
	return nil
}

// newShare makes the picker of s, which show shows.
func (b *Backend) newShare(s platform.Share, w *Window, done func(shared bool, err error)) (*shareRequest, error) {
	items, err := shareItems(s)
	if err != nil {
		return nil, err
	}
	class, err := shareClass()
	if err != nil {
		return nil, errNoHelpers("Share", err)
	}
	r := &shareRequest{b: b, w: w, title: s.Title, done: done}
	r.picker = darwin.Send(darwin.SendClass(darwin.GetClass("NSSharingServicePicker"), sel.alloc), darwin.Sel("initWithItems:"), items)
	if r.picker == 0 {
		return nil, fmt.Errorf("cocoa: Share: no NSSharingServicePicker: %w", platform.ErrUnsupported)
	}
	r.delegate = darwin.Send(darwin.SendClass(class, sel.alloc), sel.init)
	shares.Lock()
	shares.m[r.delegate] = r
	shares.Unlock()
	darwin.Send(r.picker, sel.setDelegate, r.delegate)
	return r, nil
}

// shareItems returns the items of s, an autoreleased NSArray: NSString for text,
// NSURL for the address and the files.
func shareItems(s platform.Share) (darwin.ID, error) {
	items := darwin.NewMutableArray()
	for _, text := range shareTexts(s) {
		darwin.ArrayAdd(items, darwin.AutoString(text))
	}
	if s.URL != "" {
		u := darwin.URLString(s.URL)
		if u == 0 {
			return 0, fmt.Errorf("cocoa: Share: NSURL does not accept the URL %q (percent-encode spaces and other characters outside RFC 3986)", s.URL)
		}
		darwin.ArrayAdd(items, u)
	}
	for _, path := range s.Files {
		fi, err := os.Stat(path)
		if err != nil {
			return 0, fmt.Errorf("cocoa: Share: %w", err)
		}
		darwin.ArrayAdd(items, darwin.FileURL(path, fi.IsDir()))
	}
	return items, nil
}

// show shows the picker.
func (r *shareRequest) show() {
	switch {
	case r.done == nil:
		return // answered meanwhile
	case r.b.pumping || !r.b.running:
		r.b.onMain(r.show) // not from inside a pass
		return
	case r.w.Closed():
		r.answer(false, nil)
		return
	}
	at, in := r.w.cursorInView()
	if !in {
		size := r.w.Metrics().Size
		at = platform.Point{X: size.W / 2, Y: size.H / 2}
	}
	const minYEdge = uint(1) // NSRectEdgeMinY, which WebKit and Chromium pass
	darwin.Send(r.picker, darwin.Sel("showRelativeToRect:ofView:preferredEdge:"), darwin.CGRect{
		Origin: darwin.CGPoint{X: float64(at.X), Y: float64(at.Y)}, Size: darwin.CGSize{Width: 1, Height: 1},
	}, r.w.view, minYEdge)
}

// answer ends the request, and tells the app, once.
func (r *shareRequest) answer(shared bool, err error) {
	done := r.done
	if done == nil {
		return
	}
	r.end(false)
	r.b.answer(func() { done(shared, err) })
}

// end lets the request go: without an answer when Run returns, or, because
// another one starts, with the one that its choice says.
func (r *shareRequest) end(replaced bool) {
	if r.done == nil {
		return
	}
	if replaced {
		r.answer(r.chosen, nil)
		return
	}
	r.done = nil
	r.b.desk.shareEnd = nil
	shares.Lock()
	delete(shares.m, r.delegate)
	shares.Unlock()
	darwin.Send(r.picker, sel.setDelegate, darwin.ID(0))
	r.b.releaseLater(r.picker, r.delegate)
}

// shareCall runs f with the request of a delegate, if it has not answered.
func shareCall(delegate darwin.ID, f func(r *shareRequest)) {
	shares.Lock()
	r := shares.m[delegate]
	shares.Unlock()
	if r != nil {
		r.b.guard(func() { f(r) })
	}
}

// shareChosen: the user chose a service, or closed the picker (nil).
func shareChosen(self darwin.ID, _ darwin.SEL, _, service darwin.ID) {
	shareCall(self, func(r *shareRequest) {
		if service == 0 {
			r.answer(false, nil)
			return
		}
		r.chosen = true
	})
}

// shareDelegateFor gives the service its delegate, and the Title.
func shareDelegateFor(self darwin.ID, _ darwin.SEL, _, service darwin.ID) darwin.ID {
	shareCall(self, func(r *shareRequest) {
		r.chosen = true
		if r.title != "" && service != 0 {
			darwin.Send(service, darwin.Sel("setSubject:"), darwin.AutoString(r.title))
		}
	})
	return self
}

func shareDid(self darwin.ID, _ darwin.SEL, _, _ darwin.ID) {
	shareCall(self, func(r *shareRequest) { r.answer(true, nil) })
}

func shareFailed(self darwin.ID, _ darwin.SEL, _, _, nserr darwin.ID) {
	shareCall(self, func(r *shareRequest) { r.answer(false, shareError(darwin.ErrorInfo(nserr))) })
}

// shareWindow returns the NSWindow that the service's own window goes with. Its
// last argument, an NSSharingContentScope to fill in, keeps its default.
func shareWindow(self darwin.ID, _ darwin.SEL, _, _ darwin.ID, _ uintptr) (window darwin.ID) {
	shareCall(self, func(r *shareRequest) {
		if !r.w.Closed() {
			window = r.w.ns
		}
	})
	return window
}
