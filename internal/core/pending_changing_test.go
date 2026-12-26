package core

import "testing"

// An endless animation alone changes nothing: its frames neither build nor
// lay out, and Changing is false until something pending can change what
// the window shows (tela mcp --attach).
func TestChanging(t *testing.T) {
	root := div(
		div(Key("s"), Class("size-8 animate-spin")),
		div(Key("p"), Class("size-8 animate-pulse")),
		div(Key("b"), Class("size-8 animate-bounce")),
		div(Key("g"), Class("size-8 animate-ping")),
		div(Key("h"), Class(hoverBox)),
	)
	x := newInput(t, root, 200, 300)
	tr := x.tree()
	x.frame()
	x.frame()
	tr.SetInstrument(true)
	t.Cleanup(func() { tr.SetInstrument(false) })
	for range 5 {
		x.frame()
	}
	ps := tr.FrameProfiles(0)
	if len(ps) == 0 {
		t.Fatal("no frames recorded")
	}
	for _, p := range ps {
		if p.Built != 0 || p.LaidOut != 0 {
			t.Errorf("a frame of endless animations built %d and laid out %d", p.Built, p.LaidOut)
		}
	}
	if tr.Changing() {
		t.Errorf("endless animations alone: %v", tr.Pending(0))
	}
	x.send(move(50, 4*32+10)) // the transition of the last box
	x.frame()
	if !tr.Changing() {
		t.Errorf("with a transition running: %v", tr.Pending(0))
	}
}
