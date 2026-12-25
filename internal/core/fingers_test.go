package core

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/platform"
)

// Each finger presses and clicks what it is on, whichever are down (ADR-392).
func TestFingersClick(t *testing.T) {
	type step struct {
		finger platform.PointerID
		a      platform.PointerAction
		key    int // 0 is a, 100 pixels wide each
	}
	const slow = 400 * time.Millisecond
	const down, up, cancel = platform.PointerDown, platform.PointerUp, platform.PointerCancel
	for _, tc := range []struct {
		name  string
		every time.Duration // 300 ms end a double click
		steps []step
		want  []string
	}{
		{"two thumbs that type overlap", slow, []step{{1, down, 0}, {2, down, 1}, {1, up, 0}, {3, down, 2}, {2, up, 1}, {3, up, 2}},
			[]string{"a1", "b1", "c1"}},
		{"a second finger taps while the first stays", slow, []step{{1, down, 0}, {2, down, 1}, {2, up, 1}, {3, down, 1}, {3, up, 1}, {1, up, 0}},
			[]string{"b1", "b1", "a1"}},
		{"two fingers on one are one click", slow, []step{{1, down, 0}, {2, down, 0}, {2, up, 0}, {1, up, 0}}, []string{"a1"}},
		{"the first leaves it first", slow, []step{{1, down, 0}, {2, down, 0}, {1, up, 0}, {2, up, 0}}, []string{"a1"}},
		{"on one after the other is gone", slow, []step{{3, down, 2}, {1, down, 0}, {1, up, 0}, {2, down, 0}, {2, up, 0}, {3, up, 2}},
			[]string{"a1", "a1", "c1"}},
		{"a later one leaves the first one's double click", 50 * time.Millisecond,
			[]step{{1, down, 1}, {1, up, 1}, {1, down, 1}, {2, down, 2}, {2, up, 2}, {1, up, 1}}, []string{"b1", "c1", "b2"}},
		{"a cancelled one", slow, []step{{1, down, 0}, {2, down, 1}, {2, cancel, 1}, {1, up, 0}}, []string{"a1"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var clicks []string
			pressed := map[string]int{}
			key := func(n string) Child {
				return div(Key(n), Class("h-[100px] w-[100px] active:w-[90px]"),
					On("click", func(e MouseEvent) { clicks = append(clicks, fmt.Sprint(n, e.ClickCount)) }),
					On("pointerdown", func(PointerEvent) { pressed[n]++ }))
			}
			x := newScrollHost(t, div(Class("h-[100px] w-[300px] overflow-auto"),
				div(Class("flex h-[900px]"), key("a"), key("b"), key("c"))), 300, 100, Config{InstantScroll: true})
			presses, held := map[string]int{}, map[platform.PointerID]string{}
			for i, s := range tc.steps {
				x.b.Advance(tc.every)
				x.send(fingerEv(s.a, s.finger, float32(100*s.key+50), 50))
				n := string(rune('a' + s.key))
				if delete(held, s.finger); s.a == down {
					held[s.finger] = n
					presses[n]++
				}
				for _, k := range []string{"a", "b", "c"} {
					want := false
					for _, h := range held {
						want = want || h == k
					}
					if got := keyed(x.tree(), k).activeN > 0; got != want {
						t.Errorf("step %d: %s is active: %v", i, k, got)
					}
				}
			}
			if !slices.Equal(clicks, tc.want) {
				t.Errorf("clicks %v, want %v", clicks, tc.want)
			}
			if fmt.Sprint(pressed) != fmt.Sprint(presses) {
				t.Errorf("pointerdown %v, want %v", pressed, presses)
			}
		})
	}
}
