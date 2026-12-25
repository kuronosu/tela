package codec

import (
	"testing"
	"time"
)

func TestLosses(t *testing.T) {
	const at = time.Second
	var l Losses
	for i := range 3 { // it tells at one packet or another
		if !l.Failed(at, false) || l.Failed(at+time.Duration(i), false) {
			t.Error("a decoder that never worked is not tried twice, no more")
		}
	}
	// A damaged packet in the middle: the frames before it come again.
	for _, later := range []time.Duration{0, 1, -1} {
		l = Losses{}
		l.Frame(at / 2)
		first := l.Failed(at, false)
		l.Frame(at / 4)
		l.Frame(at / 2)
		if second := l.Failed(at+later, false); !first || second {
			t.Errorf("a packet that fails twice after frames: tried again %v, %v, want true, false", first, second)
		}
	}
	l.Frame(at + 1)
	if !l.Failed(2*at, false) {
		t.Error("another packet is not tried again")
	}
	// The system has it, for as long as it wants.
	for range 1000 {
		if !l.Failed(at, true) {
			t.Fatal("a decoder that the system took is not tried again")
		}
	}
	// It does not say so.
	l.Frame(at)
	n := 0
	for l.Failed(at, false) {
		n++
	}
	if n < patience || n > 2*patience {
		t.Errorf("a decoder that worked is tried %d times", n)
	}
	// The system takes it at the same place every time, after frames: the packet
	// is to blame.
	l = Losses{}
	n = 1
	for ; n < 1000; n++ {
		l.Frame(at / 4)
		l.Frame(at / 2)
		if !l.Failed(at, true) {
			break
		}
		l.Failed(0, true) // there is none for a while
	}
	if n != patience+1 {
		t.Errorf("a decoder that is taken at the same packet is tried %d times", n)
	}
	for i := range 1000 { // and at others it is not
		l.Frame(at + time.Duration(i))
		if !l.Failed(at+time.Duration(i+1), true) {
			t.Fatal("a decoder that is taken at another packet is not tried again")
		}
	}
}
