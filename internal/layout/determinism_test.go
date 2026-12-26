package layout

import (
	"hash/fnv"
	"math"
	"math/rand/v2"
	"testing"
)

// wantLayoutDigest is layoutDigest() recorded on amd64 (GOAMD64=v1, no
// fused multiply-adds). Layout output feeds the rasterizer, so it must be
// bit-identical on every architecture (ADR-027); check with
//
//	GOARCH=arm64 go test -short -exec qemu-aarch64-static -run Deterministic ./internal/layout/
//	GOAMD64=v3 go test -run Deterministic ./internal/layout/
//
// Recorded again for ADR-157: its three new cases, and 73 of the 200
// random trees, each with a flex item that has an aspect ratio, a
// min-content or fit-content cross size, or an auto cross margin in a
// column; every Taffy fixture and earlier case hashes as before.
//
// Recorded again when the rounded layout was removed, which dropped the
// second half of every node's hash.
//
// Recorded again for ADR-268's transferred min and max sizes: its new case
// and 2 of the 200 random trees (a flex item with an aspect ratio and a
// max height) change; every Taffy fixture and earlier case hashes as
// before.
//
// Recorded again for ADR-268's ratio boxes (a container's height from its
// known width, grown by its content): its new case and 37 of the 200
// random trees change; every Taffy fixture and earlier case hashes as
// before.
//
// Recorded again for ADR-268's column items with an aspect ratio (measured
// at their fit-content width): its new case and 30 of the 200 random trees
// change; every Taffy fixture and earlier case hashes as before.
//
// Recorded again for ADR-268's grid percentage min sizes: only its new
// case changes.
//
// Recorded again for ADR-268's ratio heights that grow with the content of
// grid items, absolutely positioned boxes, flex row items and leaves with
// an explicit width (and are the ratio height, not the content's, under
// min-height): its new case and 61 of the 200 random trees change; every
// Taffy fixture and earlier case hashes as before.
//
// Recorded again for compressible boxes (compress.go): only their new cases
// (compressible_*) change it.
//
// Recorded again for the sizes of images (replaced.go): their new cases
// (replaced_*), and the images of the compressible_* ones, which no longer
// overflow by their natural size. Every Taffy fixture, other case and random
// tree hashes as before.
//
// Recorded again for text with a word wider than its box, whose height is
// that of its lines at the box's width: its new case (text_overflow) and 79
// of the 200 random trees; every Taffy fixture and earlier case hashes as
// before. (Of 4000 random trees laid out by Chromium too, 680 have more
// boxes of its size than before and none fewer.)
//
// Recorded again for auto margins of boxes that overflow and wrap-reverse
// lines that overflow: their new cases (*_auto_margins_overflow and
// flex_wrap_reverse_overflow) and 53 of the 200 random trees; every Taffy
// fixture and earlier case hashes as before.
//
// Recorded again for the widths of boxes with an aspect ratio (ratioSizes,
// ratioLimits): their new cases (ratio_*) and 53 of the 200 random trees;
// every Taffy fixture and earlier case hashes as before.
//
// Recorded again for the content of blocks that align-content moves (text
// too, and to the top when it does not fit): its new cases
// (text_align_content, block_align_content_overflow) and 16 of the 200
// random trees; every Taffy fixture and earlier case hashes as before.
//
// Recorded again for justify-self in blocks: its new case
// (block_justify_self) and 69 of the 200 random trees; every Taffy fixture
// and earlier case hashes as before.
//
// Recorded again for images with a ratio and no natural size: only their new
// cases (viewbox_*).
//
// Recorded again for fixed boxes in absolute ones that another box lays out:
// only its new case (fixed_in_absolute).
//
// Recorded again for the contributions of the items of grids and flex rows:
// their new cases (grid_item_minimum, flex_row_contributions) and 43 of the
// 200 random trees; every Taffy fixture and earlier case hashes as before.
//
// Recorded again for boxes with an aspect ratio in grids, and grids with one:
// their new case (ratio_grid_passes) and 30 of the 200 random trees; every
// Taffy fixture and earlier case hashes as before.
//
// Recorded again for the self alignment of absolutely positioned boxes and
// for images with a ratio and no natural size in flex containers: their new
// cases (abs_self_alignment, viewbox_flex) and 24 of the 200 random trees;
// every Taffy fixture and earlier case hashes as before.
//
// Recorded again for the margins of boxes sized by their content, columns
// that wrap at an auto height and the space items wrap in: their new cases
// (margins_*) and 65 of the 200 random trees; every Taffy fixture and
// earlier case hashes as before.
//
// Recorded again for flex items with padding in percent: only their new case
// (flex_percent_padding).
//
// Recorded again for wrapping flex containers with padding whose size comes from
// their content: their new case (flex_wrap_fit_content) and one of the 200 random
// trees; every Taffy fixture and earlier case hashes as before.
//
// Recorded again for the heights that come from the content, which are no basis
// for percentages: their new case (content_height_percent) and 12 of the 200
// random trees; every Taffy fixture and earlier case hashes as before.
//
// Recorded again for the rows in percent of a grid whose min or max height sets
// its height: only their new case (grid_percent_rows_limits).
//
// Recorded again for the width of a wrapping row from its content, which no
// longer counts the flex bases: its new case (flex_wrap_min_content) and 22 of
// the 200 random trees; every Taffy fixture and earlier case hashes as before.
//
// Recorded again for the columns of a grid sized by its content, which take the
// minimum contributions: their new case (grid_min_width_zero) and 6 of the 200
// random trees; every Taffy fixture and earlier case hashes as before.
//
// Recorded again for the block text fields, which no longer fill their block:
// only their new case (block_field_width).
//
// Recorded again for the absolute boxes sized by their content, whose height is
// that of the content at their width: their new case (absolute_percent_content)
// and 8 of the 200 random trees; every Taffy fixture and earlier case hashes as
// before.
const wantLayoutDigest uint64 = 0x6bd113f0562f3f42

// layoutDigest hashes the layouts of the Taffy
// fixtures, Tela's cases and random trees with fractional sizes.
func layoutDigest(t *testing.T) uint64 {
	h := fnv.New64a()
	put := func(vs ...float32) {
		for _, v := range vs {
			b := math.Float32bits(v)
			h.Write([]byte{byte(b), byte(b >> 8), byte(b >> 16), byte(b >> 24)})
		}
	}
	var hashTree func(n *testNode)
	hashTree = func(n *testNode) {
		l := n.data.Layout()
		put(l.Location.X, l.Location.Y, l.Size.W, l.Size.H, l.FirstBaseline,
			l.ScrollableOverflow.X0, l.ScrollableOverflow.Y0, l.ScrollableOverflow.X1, l.ScrollableOverflow.Y1,
			l.Margin.Left, l.Margin.Right, l.Margin.Top, l.Margin.Bottom, l.Padding.Left, l.Padding.Top)
		for _, c := range n.children {
			hashTree(c)
		}
	}
	for _, set := range []fixtureSet{taffyFixtures, telaCases} {
		for _, name := range set.files(t) {
			ft, err := buildFixture(set.source(t, name), 800, 513)
			if err != nil || len(ft.unsupported) > 0 {
				continue
			}
			var e Engine
			e.Compute(ft.viewport, DefiniteSpace(800), DefiniteSpace(513))
			hashTree(ft.viewport)
		}
	}
	rng := rand.New(rand.NewPCG(5, 5))
	for i := 0; i < 200; i++ {
		root := randomTree(rng, 4)
		root.style.Padding = EdgesAll(Px(float32(rng.Float64() * 7)))
		var e Engine
		w := float32(100 + rng.Float64()*500)
		e.Compute(root, DefiniteSpace(w), DefiniteSpace(w*0.7))
		hashTree(root)
	}
	return h.Sum64()
}

func TestLayoutDeterministic(t *testing.T) {
	if got := layoutDigest(t); got != wantLayoutDigest {
		t.Errorf("layoutDigest = %#x, want %#x (the same on every architecture)", got, wantLayoutDigest)
	}
}
