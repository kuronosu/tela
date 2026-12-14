// Package gfx holds Tela's basic graphics types and the DisplayList, the
// contract between the paint phase, the CPU rasterizer and any future GPU
// backend.
//
// gfx imports only the standard library and internal/fmath (ADR-189), and
// sits just above the platform layer (ARCHITECTURE section 5).
//
// # Coordinates
//
// Everything is float32 in logical pixels with the origin at the top-left and
// Y growing downward. Display scale is applied at raster time, never here.
// Rect is half-open: [X0, X1) x [Y0, Y1). Angles are radians, except hue in
// OKLCH, which follows CSS Color 4 and is in degrees. In this y-down system a
// positive rotation or sweep turns clockwise on screen.
//
// # Color
//
// Color is non-premultiplied, extended sRGB with float32 components: colors
// outside the sRGB gamut keep components below 0 or above 1. Colors are
// composited in sRGB space like browsers (ADR-007), with the blend modes of
// CSS and the Porter-Duff operators of Canvas (W3C Compositing and Blending
// Level 1 on sRGB-encoded premultiplied values; ADR-074, ADR-319). Oklab
// and OKLCH
// constructors convert with the CSS Color 4 matrices, fusion-safe, without
// gamut mapping. Like Chromium, a solid color paints clipped per channel to
// [0, 1], and a gradient interpolates its unclipped stops and clips each
// pixel. Gradients (linear, radial, conic and the two-point FocalGradient)
// carry their interpolation color space, Oklab by default (ADR-023);
// interpolation is done on premultiplied colors (CSS Color 4, section
// 12.3). Linear, radial and focal gradients pad, reflect or repeat
// beyond their ends (SpreadMode, SVG's spreadMethod; ADR-095).
//
// # Patterns
//
// ImagePattern is a Paint like a color or a gradient: an image that repeats
// along both axes, one or none, under a transform of its own (Canvas's
// createPattern). ListPattern repeats a display list (SVG's pattern),
// rendered at device resolution by rasterizers. Every command that takes a
// Paint draws with it.
//
// # Paths
//
// Path stores verbs and points compactly. Curves are flattened with kurbo's
// algorithm (Path.Flatten, or a reusable Flattener). Stroking is path to
// path (Path.Stroke, ADR-026): it returns a lines-only outline that a
// rasterizer fills with NonZero; StrokePath commands carry the style.
//
// Flattening, arcs, stroking and the Affine operations give the same points,
// bit for bit, on every architecture: products are rounded explicitly so
// that the compiler cannot fuse them into multiply-adds, and the elementary
// functions they need come from the deterministic ports in
// internal/fmath. (The color
// space conversions and Affine constructors such as Rotate still use the
// math package; their results are rounded to float32, which hides the
// last-bit differences in practice.)
//
// # The DisplayList
//
// A DisplayList is a flat, immutable slice of Command values: FillRect,
// FillRRect, FillPath, StrokePath, DrawImage, DrawGlyphRun, DrawShadow,
// BackdropFilter and the Push/Pop pairs for clips, transforms and layers. Push/Pop nest strictly
// as a single stack. Commands are plain structs so that a rasterizer can use a
// type switch.
//
// A Builder records the list. It validates nesting, copies every mutable
// input so the finished list is immutable and safe for concurrent readers, and
// computes a conservative root-space bounding rectangle for each command,
// which the rasterizer uses to cull commands per tile (DisplayList.Visit).
// Non-finite values never reach the list: the offending command, or the whole
// block for a push, is dropped. Dump and String give a deterministic text form
// for tests and tools.
//
// Lists compose: Builder.AppendList records the commands of another list at
// the current transform and clip, without copying their slices, and calls
// back for each Marker (a placeholder that paints nothing) so that the
// list it stands for is appended there. Every command carries a tag
// (Builder.SetTag) and, when appended, its index in the appended list
// (DisplayList.Source), and Equal compares commands by value: package core
// composes its layers this way and compares frames for damage.
//
// Semantics of the commands that need precision:
//
//   - Clip and transform shapes are given in the current, already transformed
//     coordinate space. PushTransform{T} makes current = current.Mul(T).
//   - PushLayer renders its content offscreen, applies the filters in order,
//     multiplies it by its mask (painted content used as alpha or luminance
//     coverage, Builder.PushMaskLayer), and composites with opacity and
//     blend mode. A mask applies to the group as a whole: for CSS
//     background-clip: text, the backgrounds go in a layer masked by the
//     glyph runs.
//   - The Porter-Duff operators that clear the backdrop where the source is
//     transparent (BlendMode.Unbounded: source-in, source-out,
//     destination-in, destination-atop, copy) change the whole clip active
//     at PushLayer: that clip is the layer's bounds, and an empty or fully
//     transparent layer is not a no-op. Every operator works on the pixels
//     of the enclosing group (or of the surface, outside any group).
//   - DrawShadow follows CSS box-shadow: Blur is the CSS blur radius (the
//     Gaussian standard deviation is Blur/2), an outer shadow is painted only
//     outside the box and an inset shadow only inside it.
//   - Blur filters take a standard deviation, like CSS filter: blur().
//
// # Text
//
// DrawGlyphRun draws positioned glyphs of one Font at one size. Font is an
// interface implemented by package text (on go-text/typesetting), so that gfx
// and the rasterizers do not depend on a font library: it gives each glyph's
// outline and bounds in em space (1 em = 1 unit, y down, origin at the pen
// position on the baseline), and color glyphs as DisplayLists in em space
// that receive the foreground color. One em-space outline serves every
// size; rasterizers cache the rendered glyphs by Font.FontKey.
package gfx
