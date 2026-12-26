// Package layout is Tela's layout engine (ARCHITECTURE section 9): block
// layout without margin collapsing, flexbox, CSS grid, relative, absolute
// and fixed positioning, intrinsic sizes, leaf measurement by callback,
// caching and relayout boundaries. The algorithms are ported from Taffy
// v0.14.0 and checked against Taffy's fixtures with expected boxes measured
// by headless Chromium (ADR-039, ADR-073). Sticky positioning is relative
// positioning here (core moves sticky boxes when it paints, ADR-077);
// scrolling is core's.
//
// The package depends only on the standard library and internal/gfx (for
// result geometry). It knows nothing of styles, text or the Box tree:
// core implements Node on its Boxes and maps ComputedStyle onto Style.
//
// # Nodes and styles
//
// A Node gives its Style, its children and its Data, the per-node state
// layout keeps (results and caches; core embeds one in each Box). A leaf
// (a node without children) with content implements Measurer: text boxes
// measure with text.Layout, images return their intrinsic size. A
// paragraph whose children are its atomic inlines (inline-blocks, buttons
// in text) implements InlineContainer: it is laid out like a leaf whose
// measure sizes and places the children through Atoms (inline.go), and
// an atomic inline's baseline is its last line box's (CSS 2.1 section
// 10.8.1; the first baseline of a flex container), so every output also
// carries a last baseline.
//
// Style is a Taffy-like subset of CSS: display (block, flex, grid, none),
// position (static, relative, absolute), direction, overflow, sizes with
// min and max bounds, aspect-ratio, insets, margins (auto allowed),
// padding, borders, the flex container and item properties, gaps and
// order, and the grid container and item properties (grid_style.go: track
// lists with line names and repeat(), auto tracks, named areas,
// grid-auto-flow, placements by number, span or name, justify-items and
// justify-self). Values are Dims: lengths in logical px, percentages, auto
// and the sizing keywords (min-content, max-content, fit-content,
// stretch); grid tracks add fr. Box sizing is always border-box. Style
// holds computed values: core resolves inheritance (direction) and CSS's
// computed-value rules (overflow: visible next to a scrolling axis becomes
// auto).
//
// # Protocol
//
// Section 9 describes Flutter's protocol: constraints go down, sizes go
// up, the parent sets positions, intrinsic sizes are separate cached
// queries, and relayout boundaries stop invalidation. CSS needs richer
// constraints than Flutter's min/max box, so layout uses Taffy's: a request
// (input) carries known dimensions (sizes the node must take), available
// space per axis (a definite amount, or a min-content or max-content
// constraint), always for the node's border box: whoever asks takes the
// node's margins out of it (Taffy's containers differ in who does), the
// parent size (the percentage basis) and whether the
// node's own size styles apply; it either computes only a size (an
// intrinsic or hypothetical size query, which section 9 calls an intrinsic
// size) or lays the subtree out fully (which positions the children). The
// mapping to section 9:
//
//   - Flutter's Box.Layout(constraints) is a full layout request; tight
//     constraints are known dimensions in both axes; loose ones are
//     available space.
//   - Intrinsic sizes are size requests under min-content or max-content
//     constraints, cached like any other request.
//   - Each node caches its last full layout and nine size results, keyed by
//     the whole request (Taffy's cache, with an exact key).
//   - A parent sets each child's position (Data.Layout().Location, relative
//     to the parent's border box).
//
// Engine.Compute(root, width, height) lays out a tree into the given space
// (a window passes its size as definite space). Results are read from each
// node's Data: Layout returns the layout (location, size, border, padding,
// margin, scrollbar size, scrollable overflow, first baseline).
//
// # Incremental layout
//
// Engine.MarkDirty(n) records that n's style, content or children changed:
// it clears the caches of n and its ancestors up to the nearest relayout
// boundary. The next Compute runs the algorithms of the dirty nodes only;
// clean subtrees are reused from their caches (a second Compute with
// nothing dirty does no work). Engine.MarkContent(n) records that only the
// content of leaf n changed (its text, its picture): the next Compute lays n
// out again for the requests its cache holds and goes up only while the
// results change, the deepest containers first and each of them once, unless
// one has too many children to check (ADR-280). A request's
// parent height resolves only the node's own percentage heights, so it is
// not part of the request of a node without them: a column whose height
// changes keeps its items' layouts. A flex row with room for its items keeps
// theirs when its width changes (fits.go). CheckFull compares the layouts with
// a fresh layout (core's TELA_CHECK_LAYOUT).
//
// A grid of many items also keeps what it worked out from them: where each
// is placed, what it asks of its tracks and the sizes these got. When some
// items change, only those are measured again. The tracks are sized again if
// one asks for something else, and then only the items of the tracks that
// moved are laid out (grid_state.go).
//
// A relayout boundary is a node whose size cannot depend on its content: a
// fixed width and height in px and overflow other than visible or clip in
// both axes (section 9's "explicit size and overflow other than visible";
// the overflow matters because a flex item's automatic minimum size comes
// from its content unless it is a scroll container). Section 9's other
// boundary, tight constraints, is not one here: a flex item laid out with
// tight constraints was sized from its content's intrinsic sizes, which a
// change inside it invalidates (Flutter escalates in the same case when
// intrinsic sizes were queried). A change inside a boundary lays out only
// the boundary's subtree, from the boundary's previous request; if the
// boundary's first baseline changed (baseline alignment uses it) or it
// hoists absolutely positioned descendants to an ancestor, Compute marks
// its parent dirty and continues upwards.
//
// # Containing blocks
//
// Taffy places an absolutely positioned box against its parent. Tela, like
// CSS, places it against its nearest positioned ancestor (relative or
// absolute) or ancestor with Style.ContainingBlock (CSS's transform,
// filter, backdrop-filter) or, without one, against the root: a static
// parent records the box's static position (where it would be in flow)
// and reports it upwards; the containing block lays such boxes out after
// its own children. A fixed box (Style.Fixed) skips the positioned
// ancestors: its containing block is the nearest ancestor with
// ContainingBlock, or the root (the viewport), and fixed.go lays it out
// for any container algorithm, also from inside an absolute box that is
// hoisted itself. A box of a paragraph's inline content
// (InlineAnchored) is laid out by the block that holds the paragraph: its
// static position is its place on its line, and a positioned inline
// element of the paragraph can be its containing block (InlinePlacer,
// ADR-268).
// Absolutely positioned boxes are laid out by CSS 2's rules (10.3.7,
// 10.6.4): the available space and auto margins come from the insets that
// are set, percentages from the containing block's padding box; an auto
// width is fit-content, and an auto height is not definite for the box's
// content. Between two insets the box's own justify-self or align-self aligns
// it, and any other than normal and stretch makes its size fit-content; with
// none, they align it at its static position (css-position-3 section 4). One
// that does not fit is moved into the containing block, and safe alignment
// starts it there.
//
// # Rounding
//
// Layout computes in float32 and does not round: Taffy's round_layout pass
// is not ported. Chromium computes in LayoutUnits (1/64 px fixed point, so
// most of its sizes are multiples of 1/64) and snaps boxes to device pixels
// when painting; core's paint does the same, at the window's scale
// (ADR-045).
//
// # Determinism
//
// Layout output feeds the rasterizer, so it is bit-identical on every
// architecture (ADR-027): every product that feeds a sum is rounded with
// an explicit float32 conversion (the compiler may otherwise fuse it into
// a multiply-add on arm64 or amd64 v3), and no map iteration order affects
// results. TestLayoutDeterministic checks a digest of many layouts.
//
// # Conformance and deviations from Taffy
//
// TestTaffyFixtures lays out Taffy v0.14.0's block, flex, grid, blockflex,
// blockgrid, gridflex and leaf fixtures and compares every box with
// Chromium 152 within 0.5 px; testdata/taffy/excluded.txt lists the
// fixtures left out and why (margin collapsing, content-box, flex-wrap:
// balance, float, vertical writing modes, legacy text-align). TestTelaCases
// does the same for Tela's own cases (testdata/cases: containing blocks,
// order, and grid placement by name, named areas, auto-fill and auto-fit,
// dense packing, static positions, baselines and content-sized grids, zero
// percentages, flex items with an aspect ratio or a keyword cross size,
// boxes with an aspect ratio, grid percentage min sizes, compressible
// images and fields, the sizes of images), measured by Chromium 159 (the cases measured before
// by Chromium 152 to 155 measure the same). Where Chromium and Taffy
// disagree, layout follows Chromium:
//
//   - A flex container sized under definite available space is
//     fit-content sized (Taffy sums the flex bases).
//   - Intrinsic main sizes are Blink's: an item of a row counts with its
//     content contribution within its min and max widths, or with its
//     hypothetical width when it cannot grow or shrink to it, a scroll
//     container too (Taffy counts one with its flex base size), and an item
//     of a column with its hypothetical height.
//   - An item with an aspect ratio and a definite cross size has the
//     transferred size as its content size suggestion, which the min and
//     max cross sizes transferred through the ratio clamp.
//   - Min and max cross sizes transferred through an aspect ratio clamp
//     only a flex base size measured from content and the content size
//     suggestion, never a definite main size or flex basis, the
//     hypothetical main size or the flexed size; min and max main sizes
//     do not transfer into a definite cross size, and a definite size
//     transfers clamped by its own min and max (ADR-268; Taffy clamps
//     the hypothetical sizes with the transferred bounds).
//   - An item with an aspect ratio: a cross size the ratio transfers from
//     its own main size is not a known or definite cross size (a row of
//     w-full aspect-square items shrinks to fit), a stretched cross size
//     is used to measure it only when definite, and its hypothetical cross
//     size follows its used main size. A replaced item without a natural
//     size (Style.NoNaturalSize) has the width there is as its flex base
//     size and content size suggestion.
//   - A column item with an aspect ratio, no definite height and an auto
//     (not definitely stretched) or keyword width is measured at its
//     fit-content width, which the ratio turns into its flex base size;
//     the width is its contribution to a column of indefinite width, and
//     its cross size then follows its used main size (ADR-268; Taffy
//     measures its content height).
//   - An item with a min-content, max-content or fit-content cross size
//     is measured at that size for its flex base size and its content
//     contribution, not stretched; nor is one with an auto cross margin
//     (ADR-157).
//   - A percentage min main size of an indefinite basis counts as 0, not
//     as auto (ADR-157).
//   - Auto cross margins of an item that overflows its line are 0, and
//     align-content stretch and space-between fall back to flex-start, not
//     to a safe one, so that the lines of a wrap-reverse container overflow
//     it at the top.
//   - Percentage margins count as zero in a block's intrinsic width.
//   - An image or a text field whose width is a percentage compresses: it
//     contributes no more than its min width, padding and border to the
//     min-content size of its container (compress.go; Taffy's leaves have
//     no such rule).
//   - An image is sized as a whole by one function in every container,
//     which limits both axes and keeps its ratio (replaced.go). Taffy
//     knows only that a block does not stretch it. One with a ratio and no
//     natural size takes the width there is (an item of a row: ADR-157).
//   - A block, flex or grid container with an aspect ratio and a known
//     width (from its parent or its width style) takes its height from
//     the ratio; while its min-height is auto and it is neither a scroll
//     container nor replaced, taller content makes it taller, up to its
//     max height (css-sizing-4's automatic minimum size, as Chromium; a
//     block's children resolve percentages against the ratio height, so
//     do a flex container's items while its content is measured). Taffy
//     fixes the ratio height of a block and ignores the ratio of a flex
//     or grid container whose width its parent sets (ADR-268).
//   - A definite height gives an auto width through the aspect ratio, which
//     is at least the box's min-content width while its min-width is auto
//     (Engine.ratioSizes); the min and max heights limit a width through
//     the ratio only when both sizes are auto, and no width limits a height
//     (Style.ratioLimits). Taffy transfers every limit into the other axis
//     and has no content minimum. A width from the content gives the height
//     too, also of absolutely positioned boxes.
//   - A height that comes from the content, by auto or by a keyword and
//     whatever min height sets it, is not a basis for the percentages of the
//     children (CSS 2.1 section 10.5); one from an aspect ratio is.
//   - justify-self, and the container's justify-items, align the children
//     of a block; an auto width is then fit-content, as it always is for a
//     text field that they do not stretch.
//   - align-content also moves the lines of a block of text
//     (Layout.ContentShift), and the content of a block that does not fit
//     starts at its top whatever align-content says.
//   - Absolutely positioned boxes: see Containing blocks; Taffy gives them
//     the whole containing block as available space, has a flex variant
//     whose auto margins ignore the insets, and treats an auto height as
//     definite.
//   - There is no rounding pass (Taffy's round_layout); paint snaps boxes to
//     device pixels.
//   - order is supported; flex-wrap: balance is not.
//
// Grid (grid*.go, ADR-073), where it differs from Taffy:
//
//   - An auto width under definite available space is fit-content, from
//     the grid sized under max-content and min-content constraints, and
//     an auto height is a max-content constraint (CSS Grid 1 section
//     11.1); Taffy sizes the tracks in the available space. Size queries
//     include the second column and row passes (Taffy returns before
//     them).
//   - A track holding a span-1 item gets a finite growth limit even when
//     the item's contributions are zero; when space beyond the limits is
//     distributed, fit-content() arguments cap only max-content
//     contributions, and auto counts as a max-content maximum. A
//     fit-content() track is no wider than its argument but for the minimum
//     contribution of an item.
//   - The auto columns of a grid sized by its content are as wide as the
//     minimum contributions of the items, where CSS Grid 2 section 12.5
//     has the limited min-content ones.
//   - The automatic minimum size of an item looks at the tracks it spans,
//     and the min size of the other axis does not transfer through the
//     aspect ratio into its minimum contribution. A percentage min size
//     of an indefinite grid area counts as 0 (its length part for a
//     calc()) in the minimum contribution, not as auto, as for flex items
//     (ADR-268). That contribution is never less than the item's padding
//     and border, a definite size is within its min and max sizes in it, and
//     a min-content or max-content one counts whole (Blink).
//   - An item with an aspect ratio, no size and justify-self other than
//     stretch has the width that its row's height gives, and its column that
//     width in the second pass. The container's height is that of its rows
//     after that pass (Chromium keeps the one of the first, and an item of
//     an auto column that stretches overflows it).
//   - Named lines follow CSS Grid 1 section 8.3 (see grid_tracks.go).
//   - Absolutely positioned children use Tela's containing blocks: a
//     positioned grid lays them out in their grid area with CSS 2's rules;
//     a static grid gives them a static position in its content box,
//     aligned by justify-self and align-self.
//   - The container's first baseline is the first item's of its first
//     row (Taffy uses that item's bottom edge unless it is
//     baseline-aligned).
//   - box-sizing: content-box, subgrid and masonry are not supported.
//
// Three fixes to Taffy's machinery: Measure gets content-box known
// dimensions (Taffy passes the border box, so text with padding wrapped at
// the wrong width in size queries); a leaf narrower than its content, such
// as text with a word wider than its box, has the height of the content at
// the box's width (Taffy measures it at the content's); and a size query that lays children
// out fully (for flex baselines) drops the cached full layout of the nodes
// being measured, so a later cache hit never keeps the children positions
// of the query.
package layout
