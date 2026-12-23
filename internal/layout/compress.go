package layout

// Compressible boxes (css-sizing-3 section 5.2.2): an image or a text field
// whose width is a percentage of a box that is sized by its content takes
// what is left there, however little, so its min-content contribution is
// that of a zero width, and the flex item or the grid track around a w-full
// field can become narrower than the field's own width. Any other box with
// such a percentage contributes its content's min-content width.
//
// Which elements compress, and by which properties, is Blink's
// (ContentMinimumInlineSize and ComputeMinAndMaxContentContributionForReplaced):
//
//   - A replaced element (Style.Replaced) by its width or its max width,
//     which every image has (max-width: 100%). Only what it contributes to
//     its container's size compresses: as a flex item it still does not
//     become narrower than its size.
//   - A text field of a fixed size (Style.Field) by its width only (the
//     specification has max-width too: csswg-drafts#6348). A calc() counts
//     with its length. Its min-content size itself compresses, and so the
//     automatic minimum size of one that is a flex item.
//
// The min width, the padding and the border are always kept.

// compressedField returns the min-content width of a text field whose width
// is a percentage: the length in it. pb is its horizontal padding and border.
func (s *Style) compressedField(pb float32) opt {
	if !s.Field || !s.Width.hasPercent() {
		return none
	}
	return some(fmax(s.Width.resolveSize(some(0)).or0(), pb))
}

// compressedWidth returns the min-content contribution of a box that
// compresses, without its margins.
func (s *Style) compressedWidth(pb float32) opt {
	w := s.compressedField(pb)
	if !w.ok {
		if !s.Replaced || !s.Width.hasPercent() && !s.MaxWidth.hasPercent() || s.MinWidth.isSizingKeyword() {
			return none
		}
		w = some(pb)
	}
	return some(fmax(fclampOpt(w.v, s.MinWidth.resolveSize(some(0)), s.MaxWidth.resolveSize(none)), pb))
}

// contribution returns what a box contributes to the width of a container
// that is sized by its content in space: w, its width measured there, unless
// it compresses.
func (s *Style) contribution(w, pb float32, space AvailableSpace) float32 {
	if !s.Field && !s.Replaced || space.Kind == MaxContentSpace {
		return w
	}
	c := s.compressedWidth(pb)
	switch {
	case !c.ok:
		return w
	case space.Kind == Definite: // fit-content
		return fmin(w, fmax(c.v, space.Value))
	}
	return c.v
}
