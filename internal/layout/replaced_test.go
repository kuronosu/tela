package layout

import (
	"math"
	"testing"
)

// TestReplacedRatio lays out images of 480 by 160 and 90 by 270 in a box 240
// wide. The sizes are Chromium's (measured with the harness of
// internal/webhtml/webhtmltest).
func TestReplacedRatio(t *testing.T) {
	type sz [2]float32
	for _, c := range []struct {
		name       string
		set        func(*Style)
		wide, tall sz
	}{
		{"max-w-full", func(*Style) {}, sz{240, 80}, sz{90, 270}},
		{"max-w-20", func(s *Style) { s.MaxWidth = Px(80) }, sz{80, 26.67}, sz{80, 240}},
		{"p-2 border-4", func(s *Style) {
			s.Padding = EdgesAll(Px(8))
			s.Border = EdgesAll(Px(4))
		}, sz{240, 96}, sz{114, 294}},
		{"min-w-20 max-h-20", func(s *Style) { s.MinWidth, s.MaxHeight = Px(80), Px(80) }, sz{240, 80}, sz{80, 80}},
		{"max-w-40 max-h-10", func(s *Style) { s.MaxWidth, s.MaxHeight = Px(160), Px(40) }, sz{120, 40}, sz{13.33, 40}},
		{"min-h-40", func(s *Style) { s.MinHeight = Px(160) }, sz{240, 160}, sz{90, 270}},
		{"min-w-full", func(s *Style) { s.MinWidth = Percent(1) }, sz{240, 80}, sz{240, 720}},
		{"aspect-square", func(s *Style) { s.AspectRatio = 1 }, sz{240, 240}, sz{90, 90}},
		{"aspect-video", func(s *Style) { s.AspectRatio = 16. / 9 }, sz{240, 135}, sz{90, 50.62}},
		{"h-10", func(s *Style) { s.Height = Px(40) }, sz{120, 40}, sz{13.33, 40}},
	} {
		for _, inline := range []bool{false, true} {
			for i, natural := range []sz{{480, 160}, {90, 270}} {
				want := [2]sz{c.wide, c.tall}[i]
				img := &testNode{style: styleOf(func(s *Style) {
					s.Replaced, s.MaxWidth = true, Percent(1)
					c.set(s)
				}), measure: naturalMeasure(natural[0], natural[1])}
				parent := Node(box(styleOf(func(s *Style) { s.Width = Px(240) }), img))
				if inline {
					parent = &rowNode{testNode: *box(styleOf(func(s *Style) { s.Width = Px(240) }), img)}
				}
				new(Engine).Compute(parent, DefiniteSpace(800), DefiniteSpace(600))
				got := layoutOf(img).Size
				if math.Abs(float64(got.W-want[0])) > 0.51 || math.Abs(float64(got.H-want[1])) > 0.51 {
					t.Errorf("%s, %v, inline %v: %gx%g, want %gx%g", c.name, natural, inline, got.W, got.H, want[0], want[1])
				}
			}
		}
	}
}

// TestReplacedInGrid checks that an image is not stretched to its area
// unless the container or the image asks for it.
func TestReplacedInGrid(t *testing.T) {
	for _, c := range []struct {
		items Align
		want  [2]float32
	}{{AlignNormal, [2]float32{90, 270}}, {AlignStretch, [2]float32{240, 720}}, {AlignStart, [2]float32{90, 270}}} {
		img := &testNode{style: styleOf(func(s *Style) {
			s.Replaced, s.MaxWidth = true, Percent(1)
		}), measure: naturalMeasure(90, 270)}
		grid := box(styleOf(func(s *Style) {
			s.Display, s.Width, s.JustifyItems, s.AlignItems = DisplayGrid, Px(240), c.items, c.items
		}), img)
		compute(new(Engine), grid, 800, 600)
		if got := layoutOf(img).Size; got.W != c.want[0] || got.H != c.want[1] {
			t.Errorf("justify-items %v: %gx%g, want %v", c.items, got.W, got.H, c.want)
		}
	}
}

// TestReplacedInText checks the height of a paragraph with an image that is
// wider than it and takes its width: the image's in the paragraph's width.
func TestReplacedInText(t *testing.T) {
	img := &testNode{style: styleOf(func(s *Style) {
		s.Replaced, s.MaxWidth = true, Percent(1)
	}), measure: naturalMeasure(480, 160)}
	p := &rowNode{testNode: *box(DefaultStyle(), img)}
	wrap := &wrapNode{style: styleOf(func(s *Style) { s.Width = Px(240) }), child: p}
	new(Engine).Compute(wrap, DefiniteSpace(800), DefiniteSpace(600))
	if got := p.data.Layout().Size; got.W != 240 || got.H != 80 {
		t.Errorf("the paragraph is %gx%g, want 240x80", got.W, got.H)
	}
}

// wrapNode is a block with one child of any kind.
type wrapNode struct {
	style Style
	child Node
	data  Data
}

func (n *wrapNode) LayoutStyle() *Style   { return &n.style }
func (n *wrapNode) LayoutChildCount() int { return 1 }
func (n *wrapNode) LayoutChild(int) Node  { return n.child }
func (n *wrapNode) LayoutData() *Data     { return &n.data }

// naturalMeasure measures an image of w by h, as core does.
func naturalMeasure(w, h float32) func(MeasureInput) Measurement {
	return func(in MeasureInput) Measurement {
		switch {
		case in.HasWidth && in.HasHeight:
			return Measurement{Width: in.Width, Height: in.Height}
		case in.HasWidth:
			return Measurement{Width: in.Width, Height: in.Width * h / w}
		case in.HasHeight:
			return Measurement{Width: in.Height * w / h, Height: in.Height}
		}
		return Measurement{Width: w, Height: h}
	}
}

// TestReplacedOverflow checks that an image that its container narrows does
// not scroll it by its natural size.
func TestReplacedOverflow(t *testing.T) {
	img := &testNode{style: styleOf(func(s *Style) {
		s.Replaced, s.MaxWidth = true, Percent(1)
	}), measure: naturalMeasure(480, 160)}
	p := box(styleOf(func(s *Style) {
		s.Width, s.Height, s.OverflowX, s.OverflowY = Px(240), Px(100), OverflowAuto, OverflowAuto
	}), img)
	compute(new(Engine), p, 800, 600)
	if got := layoutOf(p).ScrollableOverflow; got.X1 != 240 || got.Y1 != 80 {
		t.Errorf("scrollable overflow %v, want 240 by 80", got)
	}
}

// TestNoNaturalSizeInText checks the height of a paragraph with an image
// that has a ratio and no size, which is as wide as the paragraph.
func TestNoNaturalSizeInText(t *testing.T) {
	img := &testNode{style: styleOf(func(s *Style) {
		s.Replaced, s.NoNaturalSize, s.AspectRatio, s.MaxWidth = true, true, 3, Percent(1)
	}), measure: naturalMeasure(48, 16)}
	p := &rowNode{testNode: *box(DefaultStyle(), img)}
	wrap := &wrapNode{style: styleOf(func(s *Style) { s.Width = Px(240) }), child: p}
	new(Engine).Compute(wrap, DefiniteSpace(800), DefiniteSpace(600))
	if got := p.data.Layout().Size; got.W != 240 || got.H != 80 {
		t.Errorf("the paragraph is %gx%g, want 240x80", got.W, got.H)
	}
	if got := img.data.Layout().Size; got.W != 240 || got.H != 80 {
		t.Errorf("the image is %gx%g, want 240x80", got.W, got.H)
	}
}
