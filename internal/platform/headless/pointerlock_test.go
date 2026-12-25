package headless

import (
	"testing"

	"github.com/kuronosu/tela/internal/platform"
)

func TestPointerLock(t *testing.T) {
	var got []platform.Event
	b := New(Options{})
	pw, err := b.NewWindow(platform.WindowOptions{Size: platform.Size{W: 100, H: 100}})
	if err != nil {
		t.Fatal(err)
	}
	w := pw.(*Window)
	rec := &recorder{react: func(_ platform.Window, e platform.Event) {
		switch e.(type) {
		case platform.PointerEvent, platform.PointerLockEvent, platform.FocusEvent:
			got = append(got, e)
		}
	}}
	step := func() {
		for b.Step(rec) > 0 {
		}
	}
	w.LockPointer()
	step()
	if len(got) != 1 || got[0].(platform.PointerLockEvent).Locked {
		t.Fatalf("without the focus: %v, want a refusal", got)
	}
	w.SetFocused(true)
	w.Inject(platform.PointerEvent{Action: platform.PointerMove, Pos: platform.Point{X: 30, Y: 40}})
	step()
	got = nil
	w.LockPointer()
	w.LockPointer() // does nothing
	w.Inject(platform.PointerEvent{Action: platform.PointerMove, Pos: platform.Point{X: 1}, Motion: platform.Point{X: 7}})
	w.Inject(platform.PointerEvent{Action: platform.PointerLeave})
	step()
	if len(got) != 2 || !got[0].(platform.PointerLockEvent).Locked || !w.PointerLocked() {
		t.Fatalf("locked: %v, want an answer and a move", got)
	}
	if m := got[1].(platform.PointerEvent); m.Pos != (platform.Point{X: 30, Y: 40}) || m.Motion.X != 7 {
		t.Errorf("a locked move is %+v, want it where the lock began with its Motion", m)
	}
	got = nil
	w.SetFocused(false)
	step()
	if len(got) != 2 || got[0] != (platform.PointerLockEvent{Time: got[0].(platform.PointerLockEvent).Time}) || got[1] != (platform.FocusEvent{}) {
		t.Errorf("losing the focus: %v, want the end of the lock and then the focus", got)
	}
	w.SetFocused(true)
	w.LockPointer()
	step()
	got = nil
	w.UnlockPointer()
	step()
	if len(got) != 0 || w.PointerLocked() {
		t.Errorf("UnlockPointer told %v, want nothing", got)
	}
	w.RefusePointerLock(true)
	w.LockPointer()
	step()
	if len(got) != 1 || got[0].(platform.PointerLockEvent).Locked {
		t.Errorf("refused by the system: %v", got)
	}
}
