package core

import (
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/style"
)

// ---------------------------------------------------------------------
// Hover follows a layout under a resting pointer (Chromium's fake mouse
// move). What each case expects was seen in Chromium but where it says so.

// hoverSteps shows the content that build returns for a step, 0 first, and
// returns what goes to another.
func hoverSteps(t *testing.T, build func(step int) []Child) (*inputHarness, func(int)) {
	t.Helper()
	var set Setter[int]
	x := newScrollHost(t, Component(func() Node {
		step, s := UseState(0)
		set = s
		return div(build(step)...)
	}), 300, 300, Config{})
	return x, func(step int) {
		t.Helper()
		set.Set(step)
		x.settle()
	}
}

// hoverRow is a row of 50 px that logs its enters and leaves.
func hoverRow(r *recorder, k, class string) Node {
	return div(append([]Child{Key(k), Class("h-[50px] cursor-default hover:bg-sky-500 " + class)}, hoverLog(r, k)...)...)
}

func TestHoverFollowsLayout(t *testing.T) {
	cover := "fixed left-0 top-0 w-[200px] h-[200px] "
	cases := []struct {
		name string
		// row a is under the pointer and b below it; extra returns what the
		// step has besides, above them, and a's classes.
		extra func(r *recorder, step int) (above Node, a string)
		// want has the events of step 1 and of step 2, and over what is
		// hovered in each.
		want, over [2]string
	}{
		{"a row inserted above, and removed", func(r *recorder, step int) (Node, string) {
			return If(step == 1, hoverRow(r, "n", "")), ""
		}, [2]string{"leave~:a enter~:n", "enter~:a"}, [2]string{"n", "a"}},
		{"an overlay that opens, and closes", func(r *recorder, step int) (Node, string) {
			return If(step == 1, hoverRow(r, "n", cover)), ""
		}, [2]string{"leave~:a enter~:n", "enter~:a"}, [2]string{"n", "a"}},
		{"display none", func(r *recorder, step int) (Node, string) {
			return nil, map[bool]string{true: "hidden"}[step == 1]
		}, [2]string{"leave~:a enter~:b", "leave~:b enter~:a"}, [2]string{"b", "a"}},
		{"a layout elsewhere", func(r *recorder, step int) (Node, string) {
			return div(Key("far"), Class("absolute top-[200px] h-[10px] "+map[bool]string{true: "w-[90px]"}[step == 1])), ""
		}, [2]string{"", ""}, [2]string{"a", "a"}},
		// Without a layout nothing is hit-tested: the next one tells.
		{"a transform alone", func(r *recorder, step int) (Node, string) {
			return nil, map[bool]string{true: "translate-x-[250px]", false: "translate-x-[1px]"}[step == 1]
		}, [2]string{"", ""}, [2]string{"a", "a"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var r recorder
			x, step := hoverSteps(t, func(step int) []Child {
				above, a := tc.extra(&r, step)
				return []Child{above, hoverRow(&r, "a", a), hoverRow(&r, "b", "")}
			})
			x.send(move(50, 20))
			x.settle()
			r.reset()
			for i := range 2 {
				step(i + 1)
				if got := r.String(); got != tc.want[i] {
					t.Errorf("step %d: %q, want %q", i+1, got, tc.want[i])
				}
				if el := keyed(x.tree(), tc.over[i]); el == nil || el.istate&style.StateHover == 0 {
					t.Errorf("step %d: %s is not hovered", i+1, tc.over[i])
				}
				r.reset()
			}
			if x.w.FrameRequested() {
				t.Error("a frame is requested at rest")
			}
		})
	}
}

// The cursor follows, and no move event is fired.
func TestCursorFollowsLayout(t *testing.T) {
	moves := 0
	x, step := hoverSteps(t, func(step int) []Child {
		return []Child{
			On("pointermove", func(PointerEvent) { moves++ }),
			If(step == 1, div(Key("n"), Class("h-[50px] cursor-pointer"))),
			div(Class("h-[50px] cursor-wait")),
		}
	})
	x.send(move(50, 20))
	x.settle()
	moves = 0
	step(1)
	if got := x.tree().Cursor(); got != platform.CursorPointer {
		t.Errorf("cursor %v after the insertion, want the pointer", got)
	}
	step(0)
	if got := x.tree().Cursor(); got != platform.CursorWait {
		t.Errorf("cursor %v after the removal, want wait", got)
	}
	if moves != 0 {
		t.Errorf("%d pointer moves", moves)
	}
}

// A layout animation (a height that grows) is followed in the frame where
// the edge passes the pointer; a transform that moves is not hit-tested.
func TestHoverFollowsAnimatedLayout(t *testing.T) {
	var r recorder
	x, step := hoverSteps(t, func(step int) []Child {
		h := "h-0 "
		if step == 1 {
			h = "h-[200px] "
		}
		return []Child{
			hoverRow(&r, "n", "transition-[height] duration-200 "+h),
			hoverRow(&r, "a", ""),
		}
	})
	x.send(move(50, 20))
	x.settle()
	r.reset()
	step(1)
	if got := r.String(); got != "leave~:a enter~:n" {
		t.Errorf("a height that grows: %q", got)
	}

	x, step = hoverSteps(t, func(step int) []Child {
		return []Child{hoverRow(&r, "a", "transition-transform duration-200 translate-x-0"),
			hoverRow(&r, "n", map[bool]string{false: "fixed inset-0 transition-transform duration-200 translate-x-[300px]",
				true: "fixed inset-0 transition-transform duration-200 translate-x-0"}[step == 1])}
	})
	x.send(move(50, 20))
	x.settle()
	n := x.tree().in.hitTests
	step(1)
	if d := x.tree().in.hitTests - n; d > 1 {
		t.Errorf("%d hit tests in a transform transition", d)
	}
}

// A pressed pointer keeps its target until the release (Chromium's does
// not); a finger, a locked mouse and one that left hover nothing new.
func TestHoverAfterLayoutPressed(t *testing.T) {
	var r recorder
	x, step := hoverSteps(t, func(step int) []Child {
		return []Child{If(step == 1, hoverRow(&r, "n", "")), hoverRow(&r, "a", "")}
	})
	x.send(move(50, 20), ptr(platform.PointerDown, 50, 20, platform.ButtonPrimary, 1))
	x.settle()
	r.reset()
	step(1)
	if got := r.String(); got != "" {
		t.Errorf("while pressed: %q", got)
	}
	x.send(ptr(platform.PointerUp, 50, 20, platform.ButtonPrimary, 0))
	x.settle()
	if got := r.String(); got != "leave~:a enter~:n" {
		t.Errorf("after the release: %q", got)
	}
	x.send(ptr(platform.PointerLeave, 50, 20, platform.ButtonNone, 0))
	r.reset()
	step(0)
	if got := r.String(); got != "" || hoveredLeaf(x.tree()) != nil {
		t.Errorf("a pointer outside the window: %q", got)
	}
}

// What moves away or goes because it is hovered does not come and go at
// rest (in Chromium it does, in every frame).
func TestHoverLayoutLoopEnds(t *testing.T) {
	rest := func(t *testing.T, x *inputHarness) {
		t.Helper()
		x.send(move(50, 20))
		for range 6 {
			x.frame()
		}
		if x.w.FrameRequested() {
			t.Error("frames never stop")
		}
	}
	t.Run("style", func(t *testing.T) {
		x, _ := hoverSteps(t, func(int) []Child {
			return []Child{div(Class("h-0")), div(Key("a"), Class("h-[50px] hover:mt-[100px]"))}
		})
		rest(t, x)
	})
	t.Run("state", func(t *testing.T) {
		var set Setter[int]
		x, _ := hoverSteps(t, func(int) []Child {
			open, s := UseState(0)
			set = s
			return []Child{
				If(open == 1, div(Key("card"), Class("fixed inset-0"))),
				div(Key("a"), Class("h-[50px]"), On("pointerenter", func(PointerEvent) { set.Set(1) }), On("pointerleave", func(PointerEvent) { set.Set(0) })),
			}
		})
		rest(t, x)
	})
}

// A frame without a layout makes no hit test.
func TestNoRehoverWithoutLayout(t *testing.T) {
	x, step := hoverSteps(t, func(step int) []Child {
		return []Child{div(Key("a"), Class("h-[50px] cursor-default transition-colors duration-200"),
			Class(map[bool]string{false: "bg-red-500", true: "bg-sky-500"}[step == 1]))}
	})
	x.send(move(50, 20))
	x.settle()
	n := x.tree().in.hitTests
	step(1)
	x.runFor(300 * time.Millisecond)
	if d := x.tree().in.hitTests - n; d != 0 {
		t.Errorf("%d hit tests for a color", d)
	}
}
