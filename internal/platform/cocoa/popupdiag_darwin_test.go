package cocoa

import (
	"fmt"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/darwin"
	"github.com/kuronosu/tela/internal/platform"
)

func diagPopup(t *testing.T, act bool, wait time.Duration, sel string) {
	b := newBackend(t)
	items := []platform.MenuItem{{ID: 1, Label: "Open"}, {ID: 2, Label: "Copy"}, {Separator: true}, {ID: 3, Label: "Off", Disabled: true}}
	var answers []string
	begin := time.Now()
	say := func(format string, args ...any) {
		t.Logf("%6d ms %s", time.Since(begin).Milliseconds(), fmt.Sprintf(format, args...))
	}
	cancel := darwin.Sel(sel)
	acted, wakes := 0, 0
	var shown time.Time
	desktopRun(t, b, 30*time.Second, func(w *Window) {
		say("start, active %v key %v", darwin.SendBool(app.ns, darwin.Sel("isActive")), darwin.SendBool(w.ns, darwin.Sel("isKeyWindow")))
		for range 2 {
			if err := w.PopupMenu(platform.Point{X: 20, Y: 30}, items, func(id platform.MenuItemID, err error) {
				answers = append(answers, fmt.Sprintf("%d %v", id, err))
				say("answer %d", id)
			}); err != nil {
				t.Errorf("PopupMenu: %v", err)
			}
		}
	}, func(w *Window, e platform.Event) bool {
		if _, ok := e.(platform.WakeEvent); !ok {
			if len(answers) < 2 {
				say("event %T", e)
			}
			return false
		}
		wakes++
		r := b.menus.popup
		mode := darwin.GoString(darwin.Send(darwin.SendClass(app.runLoop, plsel.currentRunLoop), plsel.currentMode))
		if r == nil || r.menu == 0 {
			shown = time.Time{}
			say("wake %d without a menu, mode %s", wakes, mode)
			return len(answers) == 2
		}
		if shown.IsZero() {
			shown = time.Now()
		}
		if wakes < 40 {
			say("wake %d with a menu, mode %s, for %v", wakes, mode, time.Since(shown))
		}
		if time.Since(shown) >= wait {
			if act && acted == 0 {
				acted++
				darwin.Send(r.menu, mtsel.performAtIndex, 1)
				say("performed")
			}
			darwin.Send(r.menu, cancel)
			if wakes < 40 {
				say("cancelled")
			}
		}
		return len(answers) == 2
	})
}

func TestDiagSame(t *testing.T)   { diagPopup(t, true, 0, "cancelTracking") }
func TestDiagNoAct(t *testing.T)  { diagPopup(t, false, 0, "cancelTracking") }
func TestDiagLater(t *testing.T)  { diagPopup(t, true, 400*time.Millisecond, "cancelTracking") }
func TestDiagAbrupt(t *testing.T) { diagPopup(t, true, 0, "cancelTrackingWithoutAnimation") }
