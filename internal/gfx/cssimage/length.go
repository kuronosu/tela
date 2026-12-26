package cssimage

import "fmt"

// LP is a length-percentage: Px logical pixels plus Pct percent of a
// reference length that only layout knows (the containing block's width or
// height, the box's own size for translate and border-radius, the gradient
// line for gradient stops). It covers CSS lengths, percentages and
// calc(a + b) of one of each.
//
// An LP cannot tell 0% from 0px, and does not need to: for every property
// that stores a bare LP (padding, gaps, radii, translate, positions) the
// two resolve to the same length. Dim and TrackBreadth, whose percentages
// can meet an indefinite basis and then behave unlike a length, keep that
// distinction in a field of their own (ADR-157).
type LP struct {
	Px  float32
	Pct float32 // percent: 50 means 50%
}

// PxLP returns a length-percentage of v logical pixels.
func PxLP(v float32) LP { return LP{Px: v} }

// PctLP returns a length-percentage of v percent.
func PctLP(v float32) LP { return LP{Pct: v} }

// Resolve returns the length in logical pixels given the reference length
// basis that the percentage refers to.
func (l LP) Resolve(basis float32) float32 {
	p := float32(basis * l.Pct) // explicit rounding: fusion-safe (ADR-027)
	return l.Px + p/100
}

// HasPercent reports whether the value depends on a reference length. A
// zero percentage does not count here; see Dim.HasPercent.
func (l LP) HasPercent() bool { return l.Pct != 0 }

// String formats the value as CSS: "12px", "50%" or "calc(50% + 12px)".
func (l LP) String() string {
	switch {
	case l.Pct == 0:
		return fmt.Sprintf("%gpx", l.Px)
	case l.Px == 0:
		return fmt.Sprintf("%g%%", l.Pct)
	}
	return fmt.Sprintf("calc(%g%% + %gpx)", l.Pct, l.Px)
}
