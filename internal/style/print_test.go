package style

import (
	"errors"
	"strings"
	"testing"

	"github.com/kuronosu/tela/internal/gfx"
)

// TestPrintVariant: print: rules apply only in a context laid out on pages
// (Context.Print, ADR-328), stacked with the other environment variants
// like dark:.
func TestPrintVariant(t *testing.T) {
	c := mustCompile(t, "block bg-white print:hidden print:bg-black dark:print:bg-gray-800 md:print:text-red-500")
	in := Input{Kind: KindDiv, Classes: []*Classes{c}}
	th := DefaultTheme()
	for _, tt := range []struct {
		name    string
		cx      Context
		display Display
		bg      gfx.Color
		text    bool // text-red-500
	}{
		{"screen", Context{Viewport: gfx.Size{W: 800}}, DisplayBlock, gfx.White, false},
		{"print", Context{Viewport: gfx.Size{W: 800}, Print: true}, DisplayNone, gfx.Black, true},
		{"print dark", Context{Viewport: gfx.Size{W: 800}, Print: true, Dark: true}, DisplayNone, th.Colors["gray-800"], true},
		{"print narrow", Context{Viewport: gfx.Size{W: 500}, Print: true}, DisplayNone, gfx.Black, false},
		{"dark screen", Context{Viewport: gfx.Size{W: 800}, Dark: true}, DisplayBlock, gfx.White, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := Compute(&tt.cx, in)
			if s.Display != tt.display {
				t.Errorf("display %v, want %v", s.Display, tt.display)
			}
			if s.BackgroundColor != tt.bg {
				t.Errorf("background %v, want %v", s.BackgroundColor, tt.bg)
			}
			if red := s.Text.Color == th.Colors["red-500"]; red != tt.text {
				t.Errorf("text-red-500 applied: %v, want %v", red, tt.text)
			}
		})
	}
	if got, err := parseVariant(th, "print"); err != nil || got != (Condition{Print: true}) {
		t.Errorf("parseVariant(print) = %+v, %v", got, err)
	}
	if !(Condition{Print: true}).Matches(VariantContext{Print: true}) || (Condition{Print: true}).Matches(VariantContext{}) {
		t.Error("print: matches only in print")
	}
	// A typo suggests it.
	_, err := parseVariant(th, "prnt")
	var u *UnknownClassError
	if !errors.As(err, &u) || u.Suggestion != "print" {
		t.Errorf("prnt: %v, want a suggestion of print", err)
	}
	if d, err := DefaultParser().Describe("print:hidden"); err != nil || len(d.Variants) != 1 || !strings.Contains(d.Variants[0], "print") {
		t.Errorf("Describe(print:hidden) = %+v, %v", d, err)
	}
}

// TestBreakUtilities: Tailwind v4's break-before-*, break-after-* and
// break-inside-* set the fragmentation properties; the column values are
// auto (Tela lays out no columns), left, right and all force a page like
// page, avoid-page avoids like avoid; last wins.
func TestBreakUtilities(t *testing.T) {
	for _, tt := range []struct {
		class                 string
		before, after, inside Break
	}{
		{"", BreakAuto, BreakAuto, BreakAuto},
		{"break-before-page", BreakPage, BreakAuto, BreakAuto},
		{"break-before-all", BreakPage, BreakAuto, BreakAuto},
		{"break-before-left", BreakPage, BreakAuto, BreakAuto},
		{"break-before-right", BreakPage, BreakAuto, BreakAuto},
		{"break-before-avoid", BreakAvoid, BreakAuto, BreakAuto},
		{"break-before-avoid-page", BreakAvoid, BreakAuto, BreakAuto},
		{"break-before-column", BreakAuto, BreakAuto, BreakAuto},
		{"break-before-page break-before-auto", BreakAuto, BreakAuto, BreakAuto},
		{"break-before-page break-before-column", BreakAuto, BreakAuto, BreakAuto},
		{"break-after-page", BreakAuto, BreakPage, BreakAuto},
		{"break-after-avoid", BreakAuto, BreakAvoid, BreakAuto},
		{"break-after-right", BreakAuto, BreakPage, BreakAuto},
		{"break-inside-avoid", BreakAuto, BreakAuto, BreakAvoid},
		{"break-inside-avoid-page", BreakAuto, BreakAuto, BreakAvoid},
		{"break-inside-avoid-column", BreakAuto, BreakAuto, BreakAuto},
		{"break-inside-avoid break-inside-auto", BreakAuto, BreakAuto, BreakAuto},
		{"print:break-before-page", BreakAuto, BreakAuto, BreakAuto},
	} {
		s := style(t, tt.class)
		if s.BreakBefore != tt.before || s.BreakAfter != tt.after || s.BreakInside != tt.inside {
			t.Errorf("%q: before %v after %v inside %v, want %v %v %v", tt.class,
				s.BreakBefore, s.BreakAfter, s.BreakInside, tt.before, tt.after, tt.inside)
		}
	}
	s := styleIn(t, &Context{Viewport: gfx.Size{W: 800}, Print: true}, KindDiv, nil, "print:break-before-page")
	if s.BreakBefore != BreakPage {
		t.Errorf("print:break-before-page in print: %v", s.BreakBefore)
	}
	// Not inherited.
	parent := style(t, "break-inside-avoid break-before-page")
	if k := styleIn(t, testCx, KindDiv, parent, ""); k.BreakInside != BreakAuto || k.BreakBefore != BreakAuto {
		t.Errorf("a child inherits %v, %v", k.BreakInside, k.BreakBefore)
	}
	// Unknown values suggest the vocabulary; the classes are in it.
	for _, bad := range []string{"break-before-pag", "break-inside-page"} {
		c := Compile(bad)
		var u *UnknownClassError
		if !errors.As(c.Err, &u) || !strings.HasPrefix(u.Suggestion, "break-") {
			t.Errorf("%s: %v, want an unknown class with a break-* suggestion", bad, c.Err)
		}
	}
	for _, d := range []struct{ class, css string }{
		{"break-before-page", "break-before: page"},
		{"break-after-avoid-page", "break-after: avoid-page"},
		{"break-inside-avoid", "break-inside: avoid"},
	} {
		got, err := DefaultParser().Describe(d.class)
		if err != nil || len(got.Declarations) != 1 || got.Declarations[0].String() != d.css {
			t.Errorf("Describe(%s) = %+v, %v, want %q", d.class, got.Declarations, err, d.css)
		}
	}
}
