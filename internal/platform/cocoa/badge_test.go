package cocoa

import "testing"

func TestBadgeLabel(t *testing.T) {
	for n, want := range map[int]string{0: "", 1: "1", 99: "99", 100: "99+", 1 << 40: "99+"} {
		if got := badgeLabel(n); got != want {
			t.Errorf("badgeLabel(%d) = %q, want %q", n, got, want)
		}
	}
}
