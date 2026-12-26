package cocoa

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/darwin"
	"github.com/kuronosu/tela/internal/platform"
)

// DIAG: words of
//
//	active    waits for the app to be active and its window key
//	repeat    cancels at every wake, not once
//	early     cancels at the first wake, though the menu does not track yet
//	late      cancels 400 ms after the first wake in the tracking mode
//	event     posts an event of the app after cancelTracking
//	esc       a second attempt, after 1 s, is Escape
//	one       only one menu
//	pause     the second menu opens 500 ms after the first answered
//	again     cancels again once each second
func TestDiag(t *testing.T) {
	words := os.Getenv("DIAG")
	has := func(w string) bool { return strings.Contains(" "+words+" ", " "+w+" ") }
	b := newBackend(t)
	items := []platform.MenuItem{{ID: 1, Label: "Open"}, {ID: 2, Label: "Copy"}, {Separator: true}, {ID: 3, Label: "Off", Disabled: true}}
	n := 2
	if has("one") {
		n = 1
	}
	asked, answered := 0, 0
	begin := time.Now()
	say := func(format string, args ...any) {
		fmt.Printf("  %6d ms %s\n", time.Since(begin).Milliseconds(), fmt.Sprintf(format, args...))
	}
	var win *Window
	var ready, lastAnswer time.Time
	var menu darwin.ID
	var tracked, cancelled time.Time
	open := func() {
		asked++
		say("open %d, active %v key %v", asked, darwin.SendBool(app.ns, darwin.Sel("isActive")), darwin.SendBool(win.ns, darwin.Sel("isKeyWindow")))
		if err := win.PopupMenu(platform.Point{X: 20, Y: 30}, items, func(id platform.MenuItemID, err error) {
			answered++
			lastAnswer = time.Now()
			say("answer")
		}); err != nil {
			t.Errorf("PopupMenu: %v", err)
		}
	}
	cancel := func(r *popupRequest, mode string) {
		darwin.Send(r.menu, msel.cancelTracking)
		if has("event") {
			ev := darwin.SendClass(app.event, sel.otherEvent,
				uintptr(darwin.NSEventTypeApplicationDefined), darwin.CGPoint{}, uintptr(0), float64(0),
				uintptr(0), uintptr(0), uintptr(0), uintptr(0), uintptr(0))
			darwin.Send(app.ns, sel.postEventAtStart, ev, false)
		}
		if cancelled.IsZero() || !has("repeat") {
			say("cancelled in %s", mode)
		}
		cancelled = time.Now()
	}
	desktopRun(t, b, 30*time.Second, func(w *Window) {
		win, ready = w, time.Now()
	}, func(w *Window, e platform.Event) bool {
		if f, ok := e.(platform.FocusEvent); ok {
			say("focus %v", f)
		}
		if _, ok := e.(platform.WakeEvent); !ok {
			return false
		}
		if asked == answered && asked < n && (!has("active") || darwin.SendBool(app.ns, darwin.Sel("isActive")) && darwin.SendBool(w.ns, darwin.Sel("isKeyWindow")) || time.Since(ready) > 3*time.Second) &&
			(!has("pause") || time.Since(lastAnswer) > 500*time.Millisecond) {
			open()
			return false
		}
		r := b.menus.popup
		if r == nil || r.menu == 0 {
			return answered == n
		}
		if r.menu != menu {
			menu, tracked, cancelled = r.menu, time.Time{}, time.Time{}
		}
		mode := darwin.GoString(darwin.Send(darwin.SendClass(app.runLoop, plsel.currentRunLoop), plsel.currentMode))
		if tracked.IsZero() {
			if mode != "NSEventTrackingRunLoopMode" && !has("early") {
				return false
			}
			tracked = time.Now()
			say("tracks, in %s", mode)
		}
		switch {
		case has("late") && time.Since(tracked) < 400*time.Millisecond:
		case cancelled.IsZero(), has("repeat"), has("again") && time.Since(cancelled) > time.Second:
			cancel(r, mode)
		case has("esc") && time.Since(cancelled) > time.Second:
			for _, down := range []bool{true, false} {
				ev := darwin.CGEventCreateKeyboardEvent(0, 53, down)
				darwin.CGEventPost(0, ev)
				darwin.CFRelease(ev)
			}
			say("escape")
			cancelled = time.Now()
		}
		return false
	})
}
