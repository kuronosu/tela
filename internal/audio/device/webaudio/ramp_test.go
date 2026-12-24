package webaudio

import "testing"

func TestRampAt(t *testing.T) {
	r := ramp{from: 1, to: 0.5, start: 2, end: 4}
	for _, c := range []struct{ t, want float64 }{{0, 1}, {2, 1}, {3, 0.75}, {4, 0.5}, {9, 0.5}} {
		if got := r.at(c.t); got != c.want {
			t.Errorf("at(%v) = %v, want %v", c.t, got, c.want)
		}
	}
	if got := (ramp{to: 1}).at(0); got != 1 {
		t.Errorf("without a change it is %v, want 1", got)
	}
}
