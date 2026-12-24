package style

import (
	"strings"
	"testing"

	"github.com/kuronosu/tela/internal/text"
)

// TestSafeArea: the -safe classes, side by side.
func TestSafeArea(t *testing.T) {
	cx := *testCx
	cx.Safe = Sides[float32]{Top: 47, Right: 10, Bottom: 34, Left: 20}
	for _, c := range []struct {
		classes string
		want    Sides[float32]
	}{
		{"p-safe", Sides[float32]{47, 10, 34, 20}},
		{"px-safe", Sides[float32]{0, 10, 0, 20}},
		{"py-safe", Sides[float32]{47, 0, 34, 0}},
		{"pt-safe", Sides[float32]{47, 0, 0, 0}},
		{"pr-safe", Sides[float32]{0, 10, 0, 0}},
		{"pb-safe", Sides[float32]{0, 0, 34, 0}},
		{"pl-safe", Sides[float32]{0, 0, 0, 20}},
		{"ps-safe", Sides[float32]{0, 0, 0, 20}},
		{"pe-safe", Sides[float32]{0, 10, 0, 0}},
		{"p-safe-or-4", Sides[float32]{47, 16, 34, 20}},
		{"p-safe-or-[40px]", Sides[float32]{47, 40, 40, 40}},
		{"p-safe-offset-2", Sides[float32]{55, 18, 42, 28}},
		{"p-4 pb-safe", Sides[float32]{16, 16, 34, 16}},
		{"p-safe pt-4", Sides[float32]{16, 10, 34, 20}},
		{"max-md:p-safe", Sides[float32]{}},
		{"md:p-safe", Sides[float32]{47, 10, 34, 20}},
	} {
		if got := styleIn(t, &cx, KindDiv, nil, c.classes).Padding; got != (Sides[LP]{PxLP(c.want.Top), PxLP(c.want.Right), PxLP(c.want.Bottom), PxLP(c.want.Left)}) {
			t.Errorf("%s: padding %v, want %v", c.classes, got, c.want)
		}
	}

	cs := styleIn(t, &cx, KindDiv, nil, "-mt-safe mb-safe-or-10 mx-auto inset-x-safe top-safe-offset-1 -bottom-safe")
	if m := cs.Margin; m.Top != DimPx(-47) || m.Bottom != DimPx(40) || m.Left != Auto || m.Right != Auto {
		t.Errorf("margin %v", m)
	}
	if in := cs.Inset; in.Top != DimPx(51) || in.Bottom != DimPx(-34) || in.Left != DimPx(20) || in.Right != DimPx(10) {
		t.Errorf("insets %v", in)
	}

	rtl := cx
	parent := style(t, "")
	parent.Text.Direction = text.DirectionRTL
	if p := styleIn(t, &rtl, KindDiv, parent, "ps-safe").Padding; p.Right != PxLP(10) || p.Left != (LP{}) {
		t.Errorf("ps-safe, right to left: %v", p)
	}

	// Without insets they are zero, and so is the default.
	if p := style(t, "p-safe").Padding; p != (Sides[LP]{}) {
		t.Errorf("without insets: %v", p)
	}
	if p := style(t, "p-safe-or-4").Padding; p != AllSides(PxLP(16)) {
		t.Errorf("without insets, or: %v", p)
	}
}

func TestSafeAreaErrors(t *testing.T) {
	for _, c := range []struct{ class, want string }{
		{"-pt-safe", ""},
		{"pt-safe-or", ""},
		{"pt-safe-or-", ""},
		{"pt-safe/2", ""},
		{"pt-safe-or-[50%]", "takes a length"},
		{"w-safe", ""},
	} {
		if err := Compile(c.class).Err; err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", c.class, err)
		}
	}
	if err := Compile("pt-saef").Err; err == nil || !strings.Contains(err.Error(), "pt-safe") {
		t.Errorf("a typo: %v", err)
	}
}

func TestSafeAreaSymbols(t *testing.T) {
	var y Symbols
	cs := y.Compute(&Context{}, Input{Classes: []*Classes{Compile("pt-safe pb-safe-or-4 pl-safe-offset-2 -mt-safe")}})
	for _, c := range []struct {
		px   float32
		want string
	}{
		{cs.Padding.Top.Px, "env(safe-area-inset-top, 0px)"},
		{cs.Padding.Bottom.Px, "max(env(safe-area-inset-bottom, 0px), 1rem)"},
		{cs.Padding.Left.Px, "env(safe-area-inset-left, 0px) + 0.5rem"},
		{cs.Margin.Top.Px, "(env(safe-area-inset-top, 0px)) * -1"},
	} {
		if got, ok := y.Text(c.px); !ok || got != c.want {
			t.Errorf("%v is %q, want %q", c.px, got, c.want)
		}
	}
}
