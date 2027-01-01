# Third-party code

Code ported from other projects and vendored data files. Ported files keep
their original copyright notice. Add one section per source project.

<!--
## <Project>

- **Source:** <URL> (<version, tag or commit>)
- **License:** <SPDX identifier>
- **Used in:** <repo paths>
- **Notes:** <what was ported or vendored, and how it diverges>
-->

## Wayland protocol XML

- **Source:** https://gitlab.freedesktop.org/wayland/wayland (wayland 1.26.0, `protocol/wayland.xml`) and https://gitlab.freedesktop.org/wayland/wayland-protocols (wayland-protocols 1.49)
- **License:** MIT (X11-style; each file carries its own `<copyright>` block)
- **Used in:** `internal/platform/wayland/protocols/xml/` (vendored unchanged), and the Go bindings generated from them in `internal/platform/wayland/protocols/*.go`
- **Notes:** Files: `wayland.xml`, `xdg-shell.xml`, `viewporter.xml`, `fractional-scale-v1.xml`, `xdg-decoration-unstable-v1.xml`, `cursor-shape-v1.xml`, `tablet-v2.xml` (needed by cursor-shape), `text-input-unstable-v3.xml`, `xdg-foreign-unstable-v2.xml`, `pointer-gestures-unstable-v1.xml` (ADR-358), `idle-inhibit-unstable-v1.xml` (ADR-375), `primary-selection-unstable-v1.xml`, `pointer-constraints-unstable-v1.xml` and `relative-pointer-unstable-v1.xml` (from wayland-protocols 1.50, ADR-404), `linux-dmabuf-v1.xml` (stable; MIT, Copyright 2014, 2015 Collabora, Ltd.; ADR-283), `linux-drm-syncobj-v1.xml` (staging, from 1.50; MIT, Copyright 2016 The Chromium Authors, 2017 Intel Corporation, 2018 Collabora, Ltd, 2021 Simon Ser; ADR-447), and the staging `xdg-activation-v1.xml`, `xdg-dialog-v1.xml`, `xdg-toplevel-icon-v1.xml`, `xdg-session-management-v1.xml` and `ext-background-effect-v1.xml` (MIT, ADR-261). Every generated Go file reproduces its protocol's copyright text in its header, as `wayland-scanner` does.

## go-wayland

- **Source:** https://github.com/rajveermalviya/go-wayland (design reference, shallow clone of `main` at the time of writing)
- **License:** BSD-2-Clause, Copyright 2021 go-wayland authors
- **Used in:** `internal/platform/wayland/wlgen/` and `internal/platform/wayland/wire/`
- **Notes:** Design reference only (XML-driven generator, one typed proxy per interface, request/event split). No source was copied: the generator and the wire runtime are written from scratch against `wayland.dtd` and libwayland's wire format and differ in API (typed event structs and handler setters, descriptor tables, zombie handling, explicit non-blocking `Flush`/`Read`/`Dispatch`). Listed here as a courtesy to the project.

## resvg / usvg

- **Source:** https://github.com/linebender/resvg (`crates/usvg/src/parser`, commit 5192641, design reference)
- **License:** Apache-2.0 OR MIT, Copyright 2018 the Resvg Authors
- **Used in:** `internal/svg/`
- **Notes:** Except for the ports listed below, design reference only, for the normalization rules of static SVG (`use` and `symbol` instancing and recursion checks, the attributes and stops gradients take from their `href` chains, units, invalid geometry and references). The parser, the cascade and the other converters are written from scratch against SVG 2 and CSS, and follow Chromium (the test oracle) where the two differ. The test SVGs in `internal/svg/testdata/chromium/cells` are written for Tela, not taken from resvg's test suite.
- **Notes (text, ADR-321):** The text of `internal/svg` is ported from usvg 0.51.0 (crates.io): `text.go` from `parser/svgtree/text.rs` (white space: `trim_text`, `trim_text_nodes`, `tref`) and `parser/text.rs` (chunks and spans, the position and rotate lists, decorations, baseline shifts, the font of a span); `textlayout.go` from `text/layout.rs` (`form_glyph_clusters`, `apply_letter_spacing`, `apply_word_spacing`, `apply_length_adjust`, `resolve_clusters_positions_horizontal`, `resolve_baseline`, the alignment baseline shifts, decorations and bounding boxes, `apply_writing_mode`); `textpath.go` from `resolve_clusters_positions_path`. Each file keeps the Resvg Authors' copyright header. Diverges from usvg: shaping, font matching and fallback are package text's (each font run shaped separately, as Chromium does, where usvg shapes a whole chunk with every span's font); a span's box takes only its own clusters (as the test suite's newer references do); `direction: rtl` sets the base direction and turns `text-anchor` around (SVG 2, Chromium; usvg ignores it); the default font size is 16 (Chromium's medium; usvg's is 12). The path measure of `textPath` is Tela's.
- **Notes (filters, ADR-322):** `internal/svg/filter.go` is ported from usvg 0.51.0's `parser/filter.rs` (filter and primitive regions, inputs and named results, the attributes of every primitive, the CSS filter functions) and its reference cycle search, keeping the Resvg Authors' copyright header. Where resvg's reference images of the test suite differ from that code (an invalid `url()` in a filter list makes the property ignored; a filter `href` to another element ends the chain), Tela follows the images.
- **Notes (images, markers and cycles, ADR-323):** ported from usvg 0.51.0: the angles of `marker.go` from `parser/marker.rs` (`calc_vertex_angles`, `start_tangent`, `end_tangent`, `calc_angle`, `get_subpath_start`, `get_prev_vertex`) and its rect and ellipse paths from `parser/shapes.rs`; `refs.go` from the cycle search of `parser/svgtree/parse.rs` (`CycleSearch`, `references`, `for_each_content_descendant`, `push_references`), following a `use` into its target where usvg has copied it; `fitImage` of `image.go` from `parser/image.rs` and `tree/geom.rs` (`fit_view_box`, `aligned_pos`); and, from earlier work, `conditionsPass` of `convert.go` from `parser/switch.rs` and `namedFontSize` of `textprops.go` from `parser/units.rs`. Each carries the Resvg Authors' copyright notice.
- **Notes (gaps, ADR-329):** ported from resvg 0.51.0: `linear_rgb_stops` of `crates/resvg/src/path.rs` (`linearRGBStops` in `internal/svg/gradient.go`, the stops of a `color-interpolation: linearRGB` gradient) and the sRGB to linearRGB table of `mask.rs` (computed, in `linearRGBGraph` of `internal/svg/clipmask.go`).

## svgtypes

- **Source:** https://github.com/linebender/svgtypes (0.16.2 on crates.io)
- **License:** Apache-2.0 OR MIT, Copyright 2018 the SVG Types Authors
- **Used in:** `internal/svg/marker.go`
- **Notes:** `parsePaintOrder` is ported from `paint_order.rs` (Copyright 2022), keeping the copyright header.

## tiny-skia

- **Source:** https://github.com/linebender/tiny-skia (tiny-skia-path 0.11.4 on crates.io), a port of Skia
- **License:** BSD-3-Clause, Copyright 2006 The Android Open Source Project, 2020 Yevhenii Reizner
- **Used in:** `internal/svg/strokelinear.go`
- **Notes:** Ported from `stroker.rs` (`check_cubic_linear`, `cubic_in_line`, `check_quad_linear`, `quad_in_line`, `pt_to_line`) and `path_geometry.rs` (`find_cubic_max_curvature`, `formulate_f1_dot_f2`, `solve_cubic_poly`, `find_quad_max_curvature`, `find_unit_quad_roots`): SVG curves whose control points lie along a line are stroked as lines through their points of maximum curvature, as Skia (Chromium) and resvg stroke them. Diverges: products are rounded explicitly (ADR-041), cosines, arc cosines and cube roots come from `internal/fmath`, and the lines between the reduction points take the shape's join instead of round ones.

## filtra (ported code)

- **Source:** https://github.com/LaurenzV/filtra (0.1.1 on crates.io: crates filtra, filtra_core, filtra_kernels)
- **License:** Apache-2.0 OR MIT, Copyright the filtra Authors
- **Used in:** `internal/gfx/raster/graphrun.go`, `graphops.go`, `graphlight.go`
- **Notes:** resvg's filter engine. Ported: the planning of a graph (subregions, color space conversions through 8-bit tables, which primitives keep their input's space), and the arithmetic of the primitives (composite arithmetic rounding, component transfer, color matrix, convolution, morphology, displacement, tile, offset, lighting with Sobel normals and light cone, turbulence from the SVG 1.1 reference code). Diverges: blurs above a standard deviation of 20 use the rasterizer's box and downsampled kernels; morphology uses a van Herk running extreme; filter space follows the rasterizer's device transform, and the resolution is lowered against Tela's cost limits; float to integer conversions saturate so that results are the same on every architecture.

## unicode-vo

- **Source:** https://crates.io/crates/unicode-vo (0.1.0)
- **License:** MIT OR Apache-2.0, Copyright 2018 Reizner Evgeniy
- **Used in:** `internal/svg/vertical_tables.go`
- **Notes:** The table of characters whose Unicode Vertical_Orientation is U (upright), generated from the crate's `lib.rs` (Unicode's VerticalOrientation data) as merged ranges, keeping the copyright line. Used for upright glyphs in vertical SVG text, as usvg does.

## kurbo

- **Source:** https://github.com/linebender/kurbo (v0.13.1, commit 9366cda)
- **License:** Apache-2.0 OR MIT
- **Used in:** `internal/gfx/flatten.go`, `internal/gfx/arc.go`, `internal/gfx/stroke.go`, `internal/gfx/dash.go`, `kurboArcs` in `internal/svg/geom.go`
- **Notes:** Ported from `bezpath.rs` (`flatten`), `quadbez.rs` (`estimate_subdiv`, `determine_subdiv_t`, the parabola-integral approximations), `cubicbez.rs` (`to_quads`, `subsegment`) and `arc.rs` (`Arc::append_iter`, `sample_ellipse`). Diverges from kurbo in `Flatten`: it works on float64 internally and emits float32 points; it spends 90% of the tolerance as a safety margin; it splits cubics at inflections and sharp turns (near-cusps) before subdividing, because kurbo's own output exceeds the tolerance across strong inflections and at cusp tips; and it emits the turning point of collinear curves that fold back on themselves. Each ported file keeps the Kurbo Authors' copyright header.
- **Notes (stroking):** `Path.Stroke` follows `stroke.rs` (`stroke`, `StrokeCtx::do_join`, `finish`, `finish_closed`, `round_cap`, `square_cap`: forward and backward offset paths, miter point and limit test, caps) and the `PathSeg::tangents` rule of `bezpath.rs`; dashing follows `stroke.rs` (`dash`, `DashIterator`: offset normalization, per-subpath restart, joining the dash that runs through the start of a closed subpath with the first one). Diverges from kurbo: curves are flattened (with `Flatten`'s algorithm) and stroked as polylines with round joins between their pieces, instead of fitting cubics to the offset curve (`offset_cubic`, `fit_to_bezpath_opt`); the first or last piece of a curve at a butt/square cap or a miter/bevel join is skewed onto the true end normal, splitting the curve near that end when needed; inner joins go through the center point unless the inner miter point is provably covered by both adjacent pieces, so the NonZero winding never drops to zero inside the stroke; round joins and caps are emitted as polygons (by angle bisection) and the output contains only lines; the tolerance is respected everywhere (kurbo uses a fixed 1e-3 for joins and caps); zero-length subpaths and zero-length dashes draw SVG dots with round or square caps; arc lengths use adaptive Gauss-Legendre quadrature instead of kurbo's `arclen`/`inv_arclen`; dashes are emitted in path order (no stash reordering); a pattern that would produce more than 65536 dashes is ignored.

## color.js (reference data only)

- **Source:** https://github.com/color-js/color.js (v0.7.1)
- **License:** MIT
- **Used in:** `internal/gfx/color.go` and `internal/gfx/raster/gradient.go` (matrices), `internal/gfx/color_test.go` and `internal/gfx/raster/gradient_test.go` (expected values)
- **Notes:** The Oklab / XYZ / linear sRGB matrices are the ones published in CSS Color 4 and used by color.js (recalculated for a consistent D65 white). Colors are not gamut-mapped (ADR-046). The test expectations were generated with color.js (unclipped conversions for colors; `a.mix(b, t, {space, premultiplied: true, outputSpace: "srgb"})` for gradient colors, run with node outside the repository); no color.js code was copied.

## Go standard library (math) and Cephes / FreeBSD msun

- **Source:** https://go.dev (`src/math/atan.go`, `atan2.go`, `log.go`, `exp.go`, `cbrt.go`, `sin.go`, `sincos.go`, `erf.go`, go1.27.2). `atan.go` and `sin.go` are based on the Cephes Mathematical Library by Stephen L. Moshier; `log.go` and `exp.go` on FreeBSD's `e_log.c` and `e_exp.c`, `erf.go` on FreeBSD's `s_erf.c`, and `cbrt.go` on fdlibm's `s_cbrt.c` (Sun Microsystems)
- **License:** BSD-3-Clause (Copyright The Go Authors); Cephes: "may be used freely but it comes with no support or guarantee"; Sun Microsystems: "Permission to use, copy, modify, and distribute this software is freely granted, provided that this notice is preserved"
- **Used in:** `internal/fmath/` (`atan.go`, `explog.go`, `cbrt.go`, `sincos.go`, `erf.go`)
- **Notes:** Ported with every product that feeds an addition wrapped in an explicit `float64` conversion, so that the compiler cannot fuse it into a multiply-add and the result is the same on every architecture (Go fuses on arm64, ppc64le, s390x, riscv64 and amd64 with `GOAMD64=v3`; `math.Exp` and `math.Log` are also assembly on some architectures). Special cases are reduced to what Tela needs; `Sincos` reduces arguments of 2^29 and more with `math.Mod` instead of Payne-Hanek. `Asin01`, `Pow` (as `Exp(y*Log(x))`) are new. `Erfc` keeps its rational approximations in small helper functions (same coefficients and branches as Go's); Go's `Erf` is not ported. `atan.go` moved here from `internal/gfx/raster`. Each file keeps the Go copyright header and the Cephes or Sun notice. The file keeps the Go copyright header and the Cephes notice.

## Inter (font)

- **Source:** https://github.com/rsms/inter (release v4.1, `Inter-4.1.zip`, sha256 `9883fdd4a49d4fb66bd8177ba6625ef9a64aa45899767dde3d36aa425756b11e`)
- **License:** OFL-1.1, Copyright 2016 The Inter Project Authors (`internal/assets/fonts/inter/OFL.txt`, the release's `LICENSE.txt`)
- **Used in:** `internal/assets/fonts/inter/InterVariable.ttf` (sha256 `4989b125924991b90d05b2d16e0e388c48f7d5bb8b30539bbf9c755278d0ccaf`) and `InterVariable-Italic.ttf` (sha256 `d6f1f6a172d9e588438db9f986fd5cfad7b30f644374080a8a9d4d91e344586f`)
- **Notes:** Vendored unchanged from the zip root. Embedded by the Go package `internal/assets/fonts/inter`, which only the packages that embed Inter import (the deterministic font set of tests, `internal/stdfonts`, where it is the sans-serif; ADR-244). Variable axes: `opsz`, `wght`.

## JetBrains Mono (font)

- **Source:** https://github.com/JetBrains/JetBrainsMono (release v2.304, `JetBrainsMono-2.304.zip`, sha256 `6f6376c6ed2960ea8a963cd7387ec9d76e3f629125bc33d1fdcd7eb7012f7bbf`)
- **License:** OFL-1.1, Copyright 2020 The JetBrains Mono Project Authors (`internal/assets/fonts/jetbrainsmono/OFL.txt`, the release's `OFL.txt`)
- **Used in:** `internal/assets/fonts/jetbrainsmono/JetBrainsMono-wght.ttf` (sha256 `662a196d58f1183bf2d77428b6d5283fe3f45161ab021bea4036bc98e5cac016`) and `JetBrainsMono-Italic-wght.ttf` (sha256 `f115aaa12113718c02ce72864fe6823b87241bc23d3e44cf1220155f861063f2`)
- **Notes:** Vendored unchanged from `fonts/variable/`; renamed from `JetBrainsMono[wght].ttf` and `JetBrainsMono-Italic[wght].ttf` to avoid brackets in `go:embed` paths. Embedded by the Go package `internal/assets/fonts/jetbrainsmono` (the monospace of `internal/stdfonts`; ADR-244). Variable axis: `wght`.

## Noto Sans Arabic (font)

- **Source:** https://github.com/google/fonts, `ofl/notosansarabic/` at commit `8b0a1d0f5983c89bc2b93f1b5fb55f9e252744b5` (font version 2.012; upstream https://github.com/notofonts/arabic)
- **License:** OFL-1.1, Copyright 2022 The Noto Project Authors (`internal/assets/fonts/notosansarabic/OFL.txt`)
- **Used in:** `internal/assets/fonts/notosansarabic/NotoSansArabic-wdth-wght.ttf` (sha256 `63111b5b2e074dd48cc67692e0a2726d86ee94c1c37fe8598257b7b4e87e869e`)
- **Notes:** Vendored unchanged; renamed from `NotoSansArabic[wdth,wght].ttf` to avoid brackets and a comma in `go:embed` paths. Embedded by the Go package `internal/assets/fonts/notosansarabic` (the Arabic fallback of `internal/stdfonts`; ADR-244). Variable axes: `wdth`, `wght`.

## Source Serif 4 (font)

- **Source:** https://github.com/google/fonts/tree/main/ofl/sourceserif4 (font version 4.004; upstream https://github.com/adobe-fonts/source-serif)
- **License:** OFL-1.1, Copyright 2014 The Source Serif 4 Project Authors (`internal/assets/fonts/sourceserif4/OFL.txt`)
- **Used in:** `internal/assets/fonts/sourceserif4/SourceSerif4-opsz-wght.ttf` (sha256 `97b2d4da6e3cb494b5a1e66ae176914d852ccabef49e0c02c0df25f3e39aca0b`) and `SourceSerif4-Italic-opsz-wght.ttf` (sha256 `15fbc7e4679489a501998c3669272637a6646388ef7e4bd77eebb5bf967a1f42`)
- **Notes:** Vendored unchanged; renamed from `SourceSerif4[opsz,wght].ttf` and `SourceSerif4-Italic[opsz,wght].ttf` to avoid brackets and a comma in `go:embed` paths. Embedded by the Go package `internal/assets/fonts/sourceserif4` (the serif of `internal/stdfonts` and of the package `fonts/sourceserif`; ADR-244). Variable axes: `opsz`, `wght`.

## Noto Color Emoji (font)

- **Source:** https://github.com/googlefonts/noto-emoji (tag v2.051, commit `8998f5dd683424a73e2314a8c1f1e359c19e8742`, `fonts/Noto-COLRv1.ttf`)
- **License:** OFL-1.1 (`internal/assets/fonts/notocoloremoji/OFL.txt`, the repository's `LICENSE`), Copyright 2022 Google Inc.
- **Used in:** `internal/assets/fonts/notocoloremoji/Noto-COLRv1.ttf` (sha256 `0ae57fe58645638523ba35f388d93739d292539a9acb84df5700c81b1e1a28d2`)
- **Notes:** Vendored unchanged. Embedded by the Go package `internal/assets/fonts/notocoloremoji` (the emoji family of `internal/stdfonts`; ADR-244). This is the COLRv1 (vector) build; the CBDT bitmap build is not used. The `fonts/` directory no longer exists on the repository's main branch, so the tag is pinned. Newer tags (such as v2026-09-24-unicode18_0) publish only the 3D fonts as release assets.

## Noto Color Emoji, CBDT build (font, test-only subset)

- **Source:** https://github.com/googlefonts/noto-emoji (release v2.057), the CBDT build `NotoColorEmoji.ttf` as packaged by Arch Linux (`noto-fonts-emoji` 1:2.057-1, sha256 `15671215ab769fdc7162a045d56fd7d7e477c51b04e6b3c761d914d8fdd6cc44`)
- **License:** OFL-1.1, Copyright 2021 Google Inc. (`internal/text/testdata/fonts/OFL.txt`)
- **Used in:** `internal/text/testdata/fonts/NotoColorEmoji-CBDT-Subset.ttf` (sha256 `c419c40501dcdbeed57c6741024059f126577c8fd221dd44509790c4896565c5`). Tests only; never embedded in a non-test package.
- **Notes:** Eight emoji whose PNG records, advances and `head`, `hhea`, `OS/2` and `post` tables are copied unchanged by a Go test (`internal/text/bitmapfont_gen_test.go`), which writes the other tables; the command is in `internal/text/testdata/fonts/README.md`. It tests the drawing of bitmap color glyphs (CBDT/CBLC).

## Noto Sans CJK JP (font, test-only subset)

- **Source:** https://github.com/notofonts/noto-cjk (release Sans2.004, `06_NotoSansCJKjp.zip` sha256 `bf5b26feb83ee02533d4eb4a127bd90ed9d42bdd7ca7cb6e4030b2f21ef55cc5`, file `NotoSansCJKjp-Regular.otf` sha256 `68a3fc98800b2a27b371f2fb79991daf3633bd89309d4ffaa6946fd587f375b5`)
- **License:** OFL-1.1, Copyright 2014-2021 Adobe (`internal/text/testdata/fonts/OFL.txt`, the release's `LICENSE`)
- **Used in:** `internal/text/testdata/fonts/NotoSansJP-Subset.otf` (sha256 `cc7759815817d9e0c4b875680bfaa3ee73373bfaa4bffc4661e5f65c6d9747c9`). Tests only; never embedded in a non-test package.
- **Notes:** Subset made with fontTools `pyftsubset` (a development tool, not a dependency) to ASCII, CJK Symbols and Punctuation, Hiragana, Katakana, Halfwidth and Fullwidth Forms and the characters of `cjk_sample.txt`; OpenType layout features and the `name` table kept, hinting dropped. The exact command is in `internal/text/testdata/fonts/README.md`. The full Pan-CJK JP file is the source instead of `SubsetOTF/JP/` because the latter lacks Simplified-only characters.

## go-text/typesetting (ported code)

- **Source:** https://github.com/go-text/typesetting (ported from v0.3.5; `go.mod` has since moved to commit `e49e2bd`, whose versions of these functions only add input validation, such as rejecting gvar point numbers out of range, which the port handles by skipping them, and small refactors; the ports were not updated)
- **License:** Unlicense OR BSD-3-Clause, Copyright 2021 The go-text authors (used under BSD-3-Clause)
- **Used in:** `internal/text/glyf.go`, `internal/text/hmtx.go`, `internal/text/vardelta.go`, `internal/text/gotext.go`, `internal/text/bitmap.go` (`parseSbixStrikes`)
- **Notes:** go-text is also an approved dependency; these files port parts of it so that variable outlines and metrics are bit-identical across architectures (ADR-027). Ported from `font/glyphs.go` (`getPointsForGlyphRec`, `transformPoints`: TrueType simple and composite glyphs with phantom points), `font/variations.go` (`parseGlyphVariationSerializedData`, `parsePointNumbers`, `unpackDeltas`, `calculateScalar`, `applyDeltasToPoints`, `inferDelta`: gvar deltas with IUP, itself adapted from HarfBuzz's `hb-ot-var-gvar-table.hh`), `font/renderer.go` (`buildSegments`: contours to quadratic paths) and `font/opentype/tables/xvar_src.go` (`ItemVarStore.GetDelta`, `RegionAxisCoordinates.evaluate`); `glyf.go` also repeats the table checks of `tables.ParseLoca`, `ParseGlyf` and `ParseGvar` (loca length and offsets, the gvar header and offsets) so that it can parse each glyph on demand with go-text's `tables.ParseGlyph` and `tables.ParseGlyphVariationData`. `hmtx.go` reads the raw hmtx table as `tables.ParseHmtx` and `tables.Hmtx` do (`Advance`, `SideBearing`, short tables). Diverges from go-text: arithmetic is float64 with every product that feeds an addition rounded explicitly (go-text uses float32 that Go fuses into multiply-adds on arm64); coordinate differences are taken in `int` (go-text subtracts `int16` values, which can overflow); invalid variation regions are ignored as in HarfBuzz; contours are emitted directly as em-space `gfx.Path`s and start at their first on-curve point. Each ported file keeps the go-text copyright notice. `gotext.go` (commit `e49e2bd`) repeats the bitmap-table checks and choices of `font/font.go` (`selectBitmapTable`), `font/bitmaps.go` (`loadBitmap`, `newBitmap`, `newBitmapSubtable`, the `parseIndexSubTable` functions, `parseBitmapDataMetrics`, `parseBitmapDataStandalone`, both `chooseStrike`s) and `font/glyphs.go` (`strikeGlyph`, `decodeBitmapConfig`), so that the stubs it gives go-text in place of the bitmap tables yield the same glyph extents; `parseSbixStrikes` in `bitmap.go` repeats the checks of `tables.ParseSbix`, `ParseStrike` and `parseGlyphDatas` to read sbix strikes on demand.

## Unicode emoji data

- **Source:** https://www.unicode.org/Public/17.0.0/ucd/emoji/emoji-data.txt (Unicode 17.0.0)
- **License:** Unicode License v3 (https://www.unicode.org/license.txt)
- **Used in:** `internal/text/emoji_tables.go`
- **Notes:** The `Emoji_Presentation`, `Emoji` and `Emoji_Modifier_Base` properties, converted to `unicode.RangeTable`s (adjacent ranges merged). The generated file names its source; regenerating it means re-running the same conversion on a newer `emoji-data.txt`.

## Parley (design reference)

- **Source:** https://github.com/linebender/parley (main branch, commit `46fcad3`, October 2026)
- **License:** Apache-2.0 OR MIT
- **Used in:** `internal/text/layout.go`, `prepare.go`, `shape.go`, `breaking.go`, `lines.go`, `paint.go`, `query.go`, `cursor.go`, `hittest.go`, `selection.go`, `navigation.go`
- **Notes:** Design reference only; no source was copied. Tela's paragraph layout follows Parley's model: shape a paragraph once, then break lines many times from per-cluster data; greedy line breaking with regular and emergency opportunities and hanging white space; alignment with start-aligned overflowing lines and justification of word separators; line boxes with ascent and descent rounded to whole pixels and the half-leading rounded down (Parley's `quantize`). Tela differs in its input model (byte-offset spans, white-space processing with a source map), in using go-text instead of HarfRust and ICU data, in its truncation (text-overflow and line-clamp) and in Blink's CJK justification opportunities. Listed here as a courtesy to the project.
- **Notes (editing):** Cursors, hit-testing, selection and navigation follow Parley's `editing/cursor.rs` and `editing/selection.rs` (commit `46fcad3`): a cursor is a byte index plus an affinity that attaches it to the cluster before or after it; a caret is at the trailing edge of the upstream cluster or the leading edge of the downstream one; hit-testing picks the nearer edge of the cluster under the point with the affinity that shows the caret there; visual movement crosses one cluster per step and attaches to it; selections keep an anchor, a focus, a goal column for vertical movement and the unit (word, line) of double and triple clicks for drags. Tela's code is written from scratch on its own layout data and differs: ligatures split their advance by grapheme cluster inside one cluster; offsets snap out of collapsed white space; affinities are canonical; positions after forced breaks and collapsed spaces at soft wraps belong to the next line (Chromium's rule); hidden text (text-overflow, line-clamp) maps to the ellipsis; lines without caret positions are skipped; selection rectangles extend crossed line breaks by a space for soft wraps too (Chromium's painting); word movement uses UAX #29 words and skips punctuation.

## Tailwind CSS (theme and Preflight)

- **Source:** https://github.com/tailwindlabs/tailwindcss, npm package `tailwindcss@4.3.3` (`theme.css`, `preflight.css`)
- **License:** MIT, Copyright (c) Tailwind Labs, Inc.
- **Used in:** `internal/style/gen/tailwind/` (vendored unchanged, with `LICENSE`), and the Go theme generated from it in `internal/style`
- **Notes:** The generator reads the theme's CSS custom properties (colors, spacing, radii, shadows, type scale...) and converts OKLCH colors to sRGB. Preflight is the reference for the primitives' default styles (ADR-038). Utility class names follow Tailwind's documentation; no Tailwind code is ported.

## Taffy (layout algorithms and test fixtures)

- **Source:** https://github.com/DioxusLabs/taffy (tag v0.14.0, commit 77f3856)
- **License:** MIT, Copyright (c) 2018 Visly Inc. and Taffy contributors
- **Used in:** `internal/layout/testdata/taffy/` (fixtures `block`, `flex`, `grid`, `blockflex`, `blockgrid`, `gridflex`, `leaf`, and `gentest/test_base_style.css`, `gentest/test_helper.js`, vendored unchanged, with `LICENSE`)
- **Notes:** The fixtures are HTML pages derived from Web Platform Tests. Expected layouts are measured from them with headless Chromium (ADR-039, ADR-073). `test_base_style.css` embeds the Ahem test font (public domain, https://github.com/Kozea/Ahem). Two grid fixtures set a style from a `<script>`; the measuring page inserts fixtures with `innerHTML`, which does not run scripts, so both Chromium and the fixture parser see them without it.
- **Ported code:** `internal/layout/{cache,compute,leaf,align,block,flex,absolute}.go` are ports of Taffy's `src/tree/cache.rs`, `src/tree/layout.rs`, `src/compute/mod.rs` (dispatch), `src/compute/leaf.rs`, `src/compute/common/{alignment,scrollable_overflow,sizing_keyword}.rs`, `src/compute/block.rs` and `src/compute/flexbox.rs` (absolute layout from both), with Taffy's MIT notice and source paths in each file. Left out: margin collapsing, floats, `flex-wrap: balance`, `box-sizing: content-box`. `calc()` of a length and a percentage (`layout.UnitCalc`) is Tela's own. Deviations to match Chromium (ADR-043) are listed in `internal/layout/doc.go`; two fixes over Taffy: leaves are measured with content-box known sizes in size queries, and cached full layouts measured during baseline queries are dropped.
- **Ported code (grid, ADR-073):** `internal/layout/{grid,grid_state,grid_tracks,grid_placement,grid_item,grid_sizing,grid_align}.go` port `src/compute/grid/` (`mod.rs`, `explicit_grid.rs`, `implicit_grid.rs`, `placement.rs`, `track_sizing.rs`, `alignment.rs`, `types/{coordinates,grid_track,grid_track_counts,grid_item,cell_occupancy,named}.rs`), with Taffy's MIT notice in each file. Left out: subgrid, masonry, layout containment, detailed grid information, `box-sizing: content-box`. Deviations to match Chromium (fit-content sizing of auto-width grids, growth limits of tracks with zero-size items, distribution beyond limits, automatic minimum sizes, a row estimate for aspect-ratio items, named lines per CSS Grid 1 section 8.3, Tela's containing blocks for absolutely positioned children, the container baseline) are listed in `internal/layout/doc.go`.

## Chromium / Blink (reference behavior)

- **Source:** https://chromium.googlesource.com/chromium/src (`third_party/blink/renderer/core/paint/`, behavior of Chromium 152)
- **License:** BSD-3-Clause, Copyright The Chromium Authors
- **Used in:** `internal/core/decorate.go`, `internal/core/paint.go`, `internal/gfx/raster/backdrop.go`
- **Notes:** No code is copied. The dash-gap fitting of dashed and dotted borders re-expresses the formula of Blink's `SelectBestDashGap`; pixel snapping, the 1px shadow clip inset, background bleed avoidance and backdrop-filter edge mirroring reproduce Chromium's observable output (ADR-045).

## Chromium / Blink (ported code: line breaks between ASCII characters)

- **Source:** https://chromium.googlesource.com/chromium/src (`third_party/blink/renderer/platform/text/character_property_data_generator.cc` (`LineBreakData::FillAscii`), at `main`; checked against Chromium 159)
- **License:** BSD-3-Clause, Copyright 2016 The Chromium Authors
- **Used in:** `internal/text/asciibreak.go`
- **Notes:** Ported: the table of the pairs of printable ASCII characters between which a line can break, as conditions (`asciiPairBreaks`). The file keeps the Chromium copyright header. The two rules around it, a break after every run of white space and between a hyphen and a digit only after a letter or a digit, reproduce Chromium's observable behavior (`TestChromiumBreaks`); Blink implements them in `text_break_iterator.cc`, which is LGPL: nothing of it is copied. Everything else follows UAX #14 through go-text.

## Chromium / Blink (ported code: text-wrap balance and pretty)

- **Source:** https://chromium.googlesource.com/chromium/src (`third_party/blink/renderer/core/layout/inline/score_line_breaker.cc`, `paragraph_line_breaker.cc`, `line_break_candidate.cc`, `inline_layout_algorithm.cc` (`LineBreakStrategy`), `score_line_break_context.h`, at `main` commit `41d3eb7`; checked against Chromium 154)
- **License:** BSD-3-Clause, Copyright 2023 The Chromium Authors
- **Used in:** `internal/text/wrapstyle.go`
- **Notes:** Ported: the score line breaker's candidates, scores and break points (`ComputeScores`, `ComputeBreakPoints`, Minikin's penalties, the orphan penalty, the 6- and 4-line limits) and the bisection of the available width (`AttemptParagraphBalancing`, `EstimateNumLines`, `BisectAvailableWidth`), with the conditions under which Blink uses each. Rewritten on Tela's clusters and greedy breaker, at zoom 1 and in logical px; line widths come from Tela's line breaking (inline edges count at line ends, and line ends are not reshaped). The file keeps the Chromium copyright header. Blink's `ScoreLineBreaker` is itself based on Android's Minikin `OptimalLineBreaker` (Apache-2.0); only its parameters reach Tela through Blink.


## Chromium / Blink (ported code: hyphenation)

- **Source:** https://chromium.googlesource.com/chromium/src (`main` in November 2026, read through the GitHub mirror: `third_party/blink/renderer/platform/text/hyphenation.h`, `hyphenation.cc`, `hyphenation/hyphenation_minikin.cc`, `platform/fonts/shaping/shaping_line_breaker.cc` (`Hyphenate`, `ShouldHyphenate`), `core/layout/inline/line_breaker.cc` (`BreakText`, `HandleTextForFastMinContent`, `AppendCandidates`), `core/layout/inline/hyphen_result.cc`, `core/style/computed_style.cc` (`HyphenString`), `platform/text/text_break_iterator.cc`); checked against Chromium 155
- **License:** BSD-3-Clause, Copyright The Chromium Authors
- **Used in:** `internal/text/hyphen.go` (with the Chromium header), `internal/text/breaking.go`, `internal/text/lines.go`, `internal/text/wrapstyle.go`
- **Notes:** Ported: the hyphenation limits (5, 2 and 2 characters, under Minikin's 2 and 3), `WordToHyphenate`'s trimming, `ShouldHyphenateWord` (no capitalized English words), the locale fallback map of `HyphenationMinikin::MapLocale` (CLDR data compiled by AOSP), and, rewritten on Tela's clusters, the backward and forward hyphenation of the overflowing word (`ShapingLineBreaker::Hyphenate`, no last word of a paragraph), the retry in the width less the hyphen (`BreakText`), the min-content parts and the score line breaker's hyphenation candidates, penalties and orphan rule. The hyphen string and its shaping follow `HyphenString` and `HyphenResult::Shape`. Tela's Liang search is its own (a sorted table, not Minikin's packed trie).

## Android Minikin hyphenator (ported code, tests only)

- **Source:** https://android.googlesource.com/platform/frameworks/minikin (`libs/minikin/Hyphenator.cpp`, as copied into Chromium's `third_party/blink/renderer/platform/text/hyphenation/hyphenator_aosp.cc`, and the `.hyb` format of `tools/mk_hyb_file.py`)
- **License:** Apache-2.0, Copyright (C) 2015 The Android Open Source Project
- **Used in:** `internal/text/hyphen_minikin_test.go` (with the AOSP header)
- **Notes:** A reader of `.hyb` dictionaries and Minikin's `hyphenate`, so that a test (run where Chromium has downloaded its hyphen-data component) compares Tela's dictionaries with Chromium's on every word of a word list and random words, and writes the sample of `testdata/hyphenation/*.txt`.

## TeX hyphenation patterns (vendored data)

- **Source:** the patterns of Chromium's hyphen-data component (version 120.0.6050.0, which Chromium 155 downloads): AOSP's https://android.googlesource.com/platform/external/hyphenation-patterns at commit `9ee8012e3501eb35082ddb3d2bec11eed20903aa` (`TeX/de`, `TeX/en-US`, `TeX/es`, `TeX/fr`; files of the hyph-utf8 project), and hyph-utf8's https://github.com/hyphenation/tex-hyphen (`master`, `hyph-utf8/tex/generic/hyph-utf8/patterns/txt/hyph-en-gb.*.txt`, identical to AOSP's `TeX/en-GB`). Each decoded `.hyb` file of Chromium holds exactly these patterns and exceptions (checked with the reader above)
- **License:** per language, each kept next to its files in `internal/assets/hyphen/src/<lang>/`:
  - de: MIT, Copyright (c) 2013-2017 Stephan Hennig, Werner Lemberg, Guenter Milde, Sander van Geloven, Georg Pfeiffer, Gisbert W. Selke, Tobias Wendorf (`dehyphn-x` 2017-03-31, the reformed spelling of 2006; `hyph-de-1996.lic.txt`)
  - en-US (`hyph-en-us.pat.txt`, `hyph-en-us.hyp.txt`): Copyright (C) 1990, 2004, 2005 Gerard D.C. Kuiken, "Copying and distribution of this file, with or without modification, are permitted in any medium without royalty provided the copyright notice and this notice are preserved" (an all-permissive notice, more permissive than MIT; accepted as such, ADR-270); the exceptions of `ushyphex.tex` that AOSP appends, Copyright 2008 TeX Users Group, "You may freely use, modify and/or distribute this file" (`hyph-en-us.lic.txt`, `NOTICE`)
  - en-GB: MIT, Copyright (C) 1992, 1996, 2005, 2016 Dominik Wujastyk, Graham Toal (hyph-utf8's notice in `hyph-en-gb.lic.txt`; AOSP carries the same patterns under the Unicode license, not used)
  - es: MIT, Copyright (c) 1993, 1997 Javier Bezos, Copyright (c) 2001-2015 Javier Bezos and CervanTeX (`hyph-es.tex` 4.7; `hyph-es.lic.txt`, `NOTICE`)
  - fr: MIT, Daniel Flipo, Bernard Gaulle 1994-2002 (`hyph-fr.tex` V2.12; `hyph-fr.lic.txt`)
- **Used in:** `internal/assets/hyphen/src/` (vendored unchanged), compiled by `internal/assets/hyphen/gen` (`go generate`) into `internal/assets/hyphen/de/de.hyph` (69.9 KB), `en/en-us.hyph` (20.7 KB), `en-gb.hyph` (25.9 KB), `es/es.hyph` (9.4 KB) and `fr/fr.hyph` (3.7 KB), embedded by `hyphen/de`, `hyphen/en`, `hyphen/es` and `hyphen/fr`
- **Notes:** The compiled form is the patterns and exceptions without comments, sorted, DEFLATE-compressed (`text.EncodeHyphenPatterns`). sha256 of the sources: `hyph-de-1996.pat.txt` `0e8179835f508cdbb0a4ec6f5337f6e2583b31ccedfa16734c05659250865a1f`, `hyph-en-us.pat.txt` `adc1dcd2c788a837abdd1269efb815333dc96c8686acc10023fd3d2091c7e3c7`, `hyph-en-us.hyp.txt` `f2c28f00700099564674e1d0a3c96921c120b6c0da267e7a923d5dab886e34ac`, `hyph-en-gb.pat.txt` `651b89b4a0d4051995db8586e81ab109a4c7395d7706c06483893ebab5af013b`, `hyph-en-gb.hyp.txt` `947b7b8e76f6a0d8ebe296178ff92ad624e4912ffbaaf59b26f81a395124e366`, `hyph-es.pat.txt` `b084bacb1d866b72486c5288e2e0f838c9c82f233a5aa1ac5531b3993e11176c`, `hyph-fr.pat.txt` `8c1879d5ccba078694881ae5bb3fef0c4eedb0743327c88faf2a355202867086`. Newer hyph-utf8 releases of de, en-US (491 more patterns) and es (5.0) are not used: Chromium hyphenates with these.

## Unicode line break classes (data)

- **Source:** https://www.unicode.org/Public/16.0.0/ucd/LineBreak.txt (Unicode 16.0.0)
- **License:** Unicode License v3 (https://www.unicode.org/license.txt)
- **Used in:** `internal/text/hyphen.go` (`lineBreakOPQU`)
- **Notes:** The code points of the classes OP and QU, which Blink strips from the start of a word before hyphenating it, as a `unicode.RangeTable`.

## winit (design reference)

- **Source:** https://github.com/rust-windowing/winit (v0.30.13)
- **License:** Apache-2.0
- **Used in:** `internal/platform/key.go`, `internal/platform/keycode.go`, `internal/platform/internal/evdev/`, `internal/platform/internal/keyboard/`, `internal/platform/x11/xi2.go`, `internal/platform/x11/keyboard.go`
- **Notes:** Design reference only; no source was copied. The keyboard model follows winit's `KeyEvent` (physical key, logical key and text as separate fields; a `PhysicalKey` that keeps the native scancode of unidentified keys; logical key and text ignoring Ctrl) and its synthetic releases on focus loss. The X11 backend's XInput2 handling follows winit's `platform_impl/linux/x11/event_processor.rs` (scroll valuator deltas divided by the increment, dropping emulated wheel buttons, resetting scroll baselines on enter) and its use of XKB detectable auto-repeat. The evdev table in `internal/platform/internal/evdev` covers the keys of winit's `scancode_to_physicalkey` (`platform_impl/linux/common/xkb/keymap.rs`) and adds more, checked against `linux/input-event-codes.h` and the USB HID usages of the kernel's `hid-input.c`. Differences from winit are listed in `internal/platform/doc.go` ("Keyboard") and `key.go`. Listed here as a courtesy to the project.

## W3C UI Events key and code values (identifiers)

- **Source:** https://www.w3.org/TR/uievents-code/ and https://www.w3.org/TR/uievents-key/
- **License:** W3C Software and Document License
- **Used in:** `internal/platform/keycode.go` (`KeyCode` names), `internal/platform/key.go` (named `Key` values)
- **Notes:** Only the value names are used, as identifiers and `String()` results, so that they match the DOM's `KeyboardEvent.code` and `KeyboardEvent.key`. No specification text is reproduced; the comments are Tela's own.

## libxkbcommon (keysym tables; reference behavior)

- **Source:** https://github.com/xkbcommon/libxkbcommon (1.13.2, as installed by the distribution: `/usr/include/xkbcommon/xkbcommon-keysyms.h`)
- **License:** MIT (libxkbcommon); the keysym header carries the X11 notices of The Open Group (1987, 1994, 1998) and Digital Equipment Corporation (1987), reproduced in the generated file
- **Used in:** `internal/platform/internal/xkb/keysyms_table.go` (generated by `gen_keysyms.go`), `internal/platform/internal/xkb/` (behavior), `internal/platform/internal/xkb/testdata/oracle/oracle.c` (expected results)
- **Notes:** The keysym names, their canonical names and the Unicode mapping of the legacy keysyms are generated from the header's machine-readable `#define` lines and comments (the mapping matches libxkbcommon's `xkb_keysym_to_utf32`, which comes from Markus Kuhn's public-domain `keysym2ucs.c`, except for two angle brackets that libxkbcommon maps to their canonical equivalents; the test checks every keysym against the library). No libxkbcommon code was copied: the keymap compiler and state lookup are written from scratch following libxkbcommon's documented and observed behavior (automatic key types, interpretation matching order, virtual modifier mapping, Caps Lock transformation, Compose file conflict rules), with libxkbcommon 1.13.2 as the test oracle through the C program in `testdata/oracle` (a development tool, never built by Go). Parts of libxkbcommon's source were read to match its behavior (`FindAutomaticType` in `src/xkbcomp/symbols.c`, `xkb_keysym_from_name` in `src/keysym.c`).

## xkeyboard-config (test keymaps)

- **Source:** https://gitlab.freedesktop.org/xkeyboard-config/xkeyboard-config (2.48), compiled with libxkbcommon 1.13.2 (`xkbcli compile-keymap --output-format 1 --layout … [--variant …] [--options …]`)
- **License:** xkeyboard-config's COPYING (MIT/X11-style permissive notices of its many contributors)
- **Used in:** `internal/platform/internal/xkb/testdata/keymaps/*.xkb.gz` (tests only)
- **Notes:** Resolved keymaps, gzip-compressed, as a Wayland compositor sends them; the exact commands are in `internal/platform/internal/xkb/testdata/README`.

## libX11 Compose file (test fixture subset)

- **Source:** https://gitlab.freedesktop.org/xorg/lib/libx11 (1.8.13, `nls/en_US.UTF-8/Compose`)
- **License:** MIT AND X11
- **Used in:** `internal/platform/internal/xkb/testdata/compose/locale/en_US.UTF-8/Compose` (tests only)
- **Notes:** About 35 lines of the file, plus lines written for the parser tests; `compose.dir` and `locale.alias` next to it are short hand-written files in the format of libX11's.

## XGB (vendored X11 client)

- **Source:** https://github.com/jezek/xgb (v1.3.1), a fork of BurntSushi's xgb, itself a fork of Google's X Go Binding
- **License:** BSD-3-Clause, Copyright (c) 2009 The XGB Authors (`internal/platform/x11/internal/xgb/LICENSE`, with `AUTHORS`, `CONTRIBUTORS` and `README` from the module)
- **Used in:** `internal/platform/x11/internal/xgb/` (the core package: `auth.go`, `conn.go`, `cookie.go`, `doc.go`, `help.go`, `sync.go`, `xgb.go`), `internal/platform/x11/internal/xgb/xproto/xproto.go` and `internal/platform/x11/internal/xgb/bigreq/bigreq.go` (ADR-025)
- **Notes:** Copied unchanged except for: a copyright header on each Go file (the originals carry the license only in `LICENSE`); the import paths of `xproto` and `bigreq`, rewritten to the vendored location; and Tela's patch to the reader in `xgb.go`, marked "Tela patch": (1) a GenericEvent (code 35) is read whole, the 32-byte header plus the extra 4-byte units its length field announces, and delivered as `RawEvent` (v1.3.1 read every event as 32 bytes, so an XInput2 or Present event desynchronized the connection); (2) an event without a registered constructor (an extension without a Go package, such as XKB) is delivered as `RawEvent` instead of being logged and dropped; (3) an error without a registered constructor (XInput2's BadDevice, XKB errors) becomes a `RawError` and is matched to its request's cookie (v1.3.1 skipped it, so the request's `Reply` blocked forever). `RawEvent`, `RawError` and `GenericEventCode` are in the new file `raw.go`, tested by `raw_test.go`. (4) File descriptors travel with requests and replies over the connection's unix socket (SCM_RIGHTS), which DRI3 needs (ADR-283): `NewRequestFds` sends a request's descriptors with its first byte in one `sendmsg`, the reader takes ancillary data on every read (`readFull` in place of `io.ReadFull`) and hands the descriptors of a reply to the cookie made by `NewCookieFds` (`ReplyFds`), as many as the reply's second byte announces, as libxcb does; `CanPassFds` tells a unix socket from another transport. The code is in the new files `fd.go`, `fd_unix.go` and `fd_other.go`, tested by `fd_test.go`; in `xgb.go` and `cookie.go` it adds two fields to `Conn`, one to `request` and one to `Cookie`, and changes the request writer and the reader's three reads. The unreachable `panic` at the end of `readAuthority` (`auth.go`) is removed so that `go vet` passes. The other xgb extension packages, `xgbgen`, the examples and xgb's own tests are not vendored. `doc.go` is kept as upstream wrote it (not gofmt-formatted).

## XIM: libX11, xcb-imdkit and the xim crate (reference behavior; a test vector)

- **Source:** https://gitlab.freedesktop.org/xorg/lib/libx11 (`modules/im/ximcp`, `src/xlibi18n/XimProto.h`, `XimTrX.h`; MIT/X11 notices of Sun, Fujitsu and others), https://github.com/fcitx/xcb-imdkit (LGPL-2.1, reference only), https://github.com/fcitx/fcitx5 (`src/frontend/xim/xim.cpp`, LGPL-2.1+, reference only) and https://github.com/Riey/xim-rs (MIT, Copyright (c) 2020 Riey)
- **License:** see each source; nothing LGPL is copied
- **Used in:** `internal/platform/x11/internal/xim/` and `internal/platform/x11/ime.go`; `internal/platform/x11/internal/xim/proto_test.go`
- **Notes:** No code is copied. The XIM messages, the X transport and the COMPOUND_TEXT rules are written from the X Input Method Protocol and Compound Text specifications, checked against libX11's client (opcodes, transport version 0.0, the encoding negotiation, locale names), xcb-imdkit and fcitx5's XIM frontend (property reads by offset, sync mode, `UTF8_STRING`, the styles fcitx5 offers, how it sends preedits and commits) and the xim crate's message layouts. `proto_test.go` uses the xim crate's `OPEN_REPLY` byte vector and the expected bytes of a few of its tests (`read_open`, `read_query`, `set_event_mask`, `write_create_ic`, `read_error`, `spot_attr`), under its MIT license.

## X.Org server (reference behavior)

- **Source:** https://gitlab.freedesktop.org/xorg/xserver (`xkb/xkbUtils.c`: `XkbGetCoreMap`; `xkb/XKBMisc.c`: `XkbKeyTypesForCoreSymbols`; `dix/getevents.c` and `Xi/` for XInput2 smooth-scrolling behavior) and the X protocol headers (`XI2proto.h`, `XKBproto.h` from xorgproto, `xinput.xml`, `xkb.xml` from xcb-proto)
- **License:** MIT/X11 (X.Org and contributors' notices)
- **Used in:** `internal/platform/internal/xkb/core.go` and `core_test.go`, `internal/platform/x11/xi2.go`, `internal/platform/x11/xkbext.go`
- **Notes:** No code is copied. `NewCoreKeymap` reads core keysym lists in the order `XkbGetCoreMap` writes them and applies XKB's single-keysym rule; `core_test.go` re-expresses `XkbGetCoreMap`'s layout to export test keymaps as a server does. The XInput2 and XKB request and event layouts are written from the protocol headers.

## Playwright (ported code; reference behavior)

- **Source:** https://github.com/microsoft/playwright (v1.61.1: `packages/injected/src/ariaSnapshot.ts`, `packages/injected/src/roleUtils.ts`, `packages/isomorphic/yaml.ts`)
- **License:** Apache-2.0, Copyright (c) Microsoft Corporation
- **Used in:** `internal/semantics/snapshot.go` (ported, with the notice), `internal/semantics/roles.go` and `internal/core/semantics.go` (reference behavior)
- **Notes:** `snapshot.go` ports the aria snapshot's tree normalization and YAML rendering (`generateAriaTree`'s text handling, `normalizeStringChildren`, `normalizeGenericRoles`, `renderAriaTree`'s keys, `yamlEscapeKeyIfNeeded`, `yamlEscapeValueIfNeeded`, `yamlStringNeedsQuotes`, `normalizeWhiteSpace`) to Go, with JavaScript's white space, `JSON.stringify` and `Number()` semantics written out. `roles.go` lists the ARIA role vocabulary and role groups as `roleUtils.ts` does; `core/semantics.go` follows its role, name (`getTextAlternativeInternal`) and state rules without copying code. The default mode only: no refs, AI mode, regex templates or snapshot matching. Test expectations in `internal/core/semantics_test.go` and `internal/semantics/snapshot_test.go` were compared with Playwright 1.61.1 running Chromium 149. `telatest` follows Playwright's locator and actionability behavior without copying code: `getByText` (`elementMatchesText`: the deepest element whose normalized text matches, case-insensitive substring or exact), `getByRole` (hidden and implicit generic elements excluded), strict mode, `locator.click`'s checks (visible, enabled, receives events), `keyboard.press` syntax and the US layout key definitions, `toMatchAriaSnapshot` and the auto-wait of `expect`.

## Ebitengine and winit (Win32 backend)

- **Source:** https://github.com/hajimehoshi/ebiten (no-cgo Windows code) and https://github.com/rust-windowing/winit (Windows backend)
- **License:** Apache-2.0
- **Used in:** `internal/platform/win32/`
- **Notes:** Design references only (syscall-based window class, message loop and DPI setup; mouse capture, leave tracking and DPI quirks). No source was copied; the backend is written against the Win32 documentation. Listed as a courtesy. The keyboard (`scancode.go`, `vkey.go`, `keyboard.go`, `layout.go`) follows winit 0.30's Windows keyboard (`keyboard.rs`, `keyboard_layout.rs`): the scan code to W3C code table and the virtual-key to named-key table are the same facts (and the same W3C and Firefox sources) written out again in Go, and the techniques (character messages complete the key, a peek at the queue, the fake left Ctrl before AltGr, `ToUnicodeEx` on the layout) are winit's. No Rust code was translated.

## AccessKit (Windows adapter)

- **Source:** https://github.com/AccessKit/accesskit (`platforms/windows`, now `adapters/windows/src/{node,text,adapter,util}.rs`, shallow clone of `main`, November 2026)
- **License:** Apache-2.0 OR MIT, Copyright 2022 The AccessKit Authors; its role mapping is derived from Chromium's accessibility code (BSD-3-Clause, Copyright The Chromium Authors)
- **Used in:** `internal/platform/win32/uia.go`, `internal/platform/win32/uiatext.go` (ported logic, with AccessKit's notice in each file), and `uia_windows.go`, `uia_text_windows.go` (design)
- **Notes:** Ported to Go on Tela's flat `platform.AccessNode`: the ARIA role to UIA control type table (merged with W3C Core-AAM 1.2's localized control types and landmarks), the rules for which node gets the Toggle, SelectionItem, Invoke, Value, RangeValue, ExpandCollapse and Text patterns, the AriaProperties string, the selection events (ElementSelected, AddedToSelection, RemovedFromSelection), and the text range moves (`move_position`, `Move`, `MoveEndpointByUnit`, `ExpandToEnclosingUnit` with its document-end quirk). Taken as design: free-threaded providers answering from an immutable tree, the root as fragment root with the window's host provider, activation at the first `WM_GETOBJECT` for `UiaRootObjectId`, one COM object per node cached by ID. The text units are Tela's own (code points, words and hard lines over a node's value, no layout data); the COM objects are Go servers (`comserver_windows.go`).

## Ebitengine and purego (Cocoa backend)

- **Source:** https://github.com/hajimehoshi/ebiten (v2.10.5: `internal/cocoa`, the pure-Go GLFW port's `internal/glfw/cocoa_*_darwin.go`, `internal/graphicsdriver/metal/ca`) and https://github.com/ebitengine/purego (v0.11.2: `objc`, a dependency)
- **License:** Apache-2.0
- **Used in:** `internal/darwin/`, `internal/platform/cocoa/`
- **Notes:** Design references only (opening the frameworks explicitly under `CGO_ENABLED=0`, message sends with struct arguments and `objc_msgSend_stret` on amd64, registered NSWindow, delegate and view classes, the application-defined event that makes `[NSApp run]` return after `stop:`, not declaring `NSApplicationDelegate` on macOS 14, Ebitengine issue #3451). No source was copied; the bindings and the backend are written against Apple's documentation. Listed as a courtesy.

## winit, Chromium and SDL (macOS keyboard)

- **Source:** https://github.com/rust-windowing/winit (macOS keyboard: `platform_impl/macos/event.rs`, `view.rs`), https://chromium.googlesource.com/chromium/src (`ui/events/keycodes/dom/dom_code_data.inc`, mac column; `ui/events/keycodes/keyboard_code_conversion_mac.mm`) and https://github.com/libsdl-org/SDL (`src/video/cocoa/SDL_cocoakeyboard.m`)
- **License:** Apache-2.0 (winit), BSD-3-Clause (Chromium), zlib (SDL)
- **Used in:** `internal/platform/internal/keyboard/mac.go`
- **Notes:** Design references only; no source was copied. The virtual key code table is written from the kVK_* names of Apple's `HIToolbox/Events.h` and the W3C UI Events code table, the same facts as Chromium's mac column and winit's `scancode_to_physicalkey`; the function-key characters come from `NSEvent.h`. Taken as techniques: the logical key from `characters`, or `charactersIgnoringModifiers` while Command or Control is held (winit); press or release of a modifier from the device-dependent bits of `modifierFlags`, Caps Lock as a press and a release per change of the lock, and the swap of `kVK_ISO_Section` and `kVK_ANSI_Grave` on ISO keyboards (SDL). Listed as a courtesy.

## Motion (springs)

- **Source:** https://github.com/motiondivision/motion (formerly framer-motion; `packages/motion-dom/src/animation/generators/spring/`: `index.ts`, `find.ts`)
- **License:** MIT, Copyright (c) 2018 Framer B.V.
- **Used in:** `internal/anim/spring.go`
- **Notes:** The spring model (stiffness, damping, mass, initial velocity), its closed-form solution for under-damped, critically damped and over-damped springs, the rest thresholds (`restSpeed` and `restDelta` defaults for small and large distances) and the `duration`/`bounce` parametrization (`findSpring`: Newton iteration on the envelope, damping ratio clamped to 0.05-1, duration to 0.01-10 s) are ported to Go. Tela works in seconds, also returns the velocity, uses `internal/fmath` and explicit rounding of products (ADR-041), and finds the settle time by sampling instead of Motion's `calcGeneratorDuration`. The file keeps Motion's copyright notice. The explicit animations (`internal/anim/motion.go`, `internal/core/valueanim.go`, `internal/core/presence.go`, ADR-080) follow Motion's behavior without copying code: the spring defaults (stiffness 100, damping 10; 800 ms and bounce 0.3 for a spring defined by its duration, from `springDefaults` in `generators/spring.ts`), physics options winning over duration/bounce, velocity by a 5 ms finite difference for tweens (`utils/velocity.ts`), retargeting from the current position and velocity, and `AnimatePresence`'s merge of exiting children at their previous indices.

## WebKit UnitBezier / Chromium CubicBezier (reference behavior)

- **Source:** https://github.com/WebKit/WebKit (`Source/WebCore/platform/graphics/UnitBezier.h`) and https://chromium.googlesource.com/chromium/src (`ui/gfx/geometry/cubic_bezier.cc`)
- **License:** BSD-2-Clause (Apple) and BSD-3-Clause (Chromium Authors)
- **Used in:** `internal/anim/curve.go`
- **Notes:** No code is copied. The solver (Newton's method on x(t) with bisection as the fallback, then y(t)) is the one both engines use for CSS `cubic-bezier()`, written from the CSS Easing Functions Level 1 formulas with Tela's explicit rounding. `steps()` follows the same specification.

## Unicode CLDR (vendored data)

- **Source:** https://github.com/unicode-org/cldr-json (tag 48.0.0, packages `cldr-dates-full` `ca-gregorian.json` and `cldr-misc-full` `listPatterns.json`, per locale, `cldr-core` `supplemental/weekData.json`, and, for numbers, `cldr-units-full` `units.json` of the 113 locales, `cldr-numbers-full` `numbers.json` and `currencies.json` of every locale and `cldr-core` `supplemental/numberingSystems.json`, `supplemental/currencyData.json`, `supplemental/likelySubtags.json`, `supplemental/plurals.json` and `supplemental/ordinals.json`); https://github.com/unicode-org/cldr (tag release-48, `common/main/root.xml`, for the root's arab and arabext number symbols, which cldr-json leaves out); https://github.com/unicode-org/icu (tag release-78.1, `tools/cldr/cldr-to-icu/config.xml`, Unicode License v3, for the language-region locale IDs ICU aliases to a script; ADR-266)
- **License:** Unicode License v3, Copyright (c) 1991-2025 Unicode, Inc. (`i18n/internal/gen/cldr/LICENSE`, the repository's `LICENSE`)
- **Used in:** `i18n/internal/gen/cldr/<locale>.json` (113 locales, trimmed to the parts the generator reads: month and weekday names in their format and stand-alone forms, AM/PM markers, era names, date, time and date-time patterns, the yMMMM available format (a month and a year, ADR-134), standard list patterns, under their original JSON paths), `i18n/internal/gen/cldr/supplemental/weekData.json` (only `supplemental.weekData.firstDay`, ADR-131), `i18n/internal/gen/cldr/defaultNumberingSystems.json` (each locale's `defaultNumberingSystem`), `i18n/internal/gen/cldr/supplemental/numberingSystems.json` (the digits of the numeric systems; ADR-251, ADR-266), `i18n/internal/gen/cldr/numberFormats.json` (each locale's number symbols and standard decimal, percent, currency and accounting patterns and currency spacing for every numbering system it has data for, plus root.xml's arab and arabext, one line per locale; ADR-259, ADR-266), `i18n/internal/gen/cldr/currencySymbols.json` (the symbol and narrow symbol of the currencies countries use or have used, per locale where they differ from its ancestor by truncation), `i18n/internal/gen/cldr/localeNumbers.json` (the 113 locales' compact decimal and currency patterns, currency unit patterns, currency names and the short patterns of the percent and per mille units by plural form, regional variants as differences from their language), `i18n/internal/gen/cldr/supplemental/currencyData.json` (the fractions and each region's current tender currencies), `i18n/internal/gen/cldr/supplemental/likelySubtags.json` and `i18n/internal/gen/cldr/icuLocaleIds.json` (only the entries and the language-region IDs `scriptAliases` is made from) `i18n/internal/gen/cldr/supplemental/plurals.json` and `ordinals.json` (whole; ADR-429) and the tables generated from them, `i18n/dates_gen.go`, `i18n/plurals_gen.go`, `i18n/numbering_gen.go`, `i18n/numberformats_gen.go`, `i18n/currencies_gen.go` and `i18n/localenumbers_gen.go`
- **Notes:** The files are CLDR data reduced to a subset and merged (one file per locale holds both source files' subtrees); `go run ./internal/gen -fetch` from `i18n` rebuilds them from the tag above, `go generate ./i18n` regenerates the table. The generated file keeps a copyright and license notice in its header.

## Go modules without ported code (dependencies)

Module dependencies (ARCHITECTURE §2), not vendored. The modules with a section of their own below, and go-text/typesetting above, are not repeated here.

| Module | Version | License | Used in |
|---|---|---|---|
| `golang.org/x/sys` | v0.46.0 (v0.49.0 in `examples/notes` and `examples/texture`) | BSD-3-Clause, Copyright 2009 The Go Authors | system calls |
| `golang.org/x/image` | v0.23.0 | BSD-3-Clause, Copyright 2009 The Go Authors | image decoders, font utilities |
| `github.com/ebitengine/purego` | v0.11.2 | Apache-2.0, Copyright The Ebitengine Authors | `internal/darwin`, `internal/platform/cocoa`, `internal/audio/device/coreaudio`, `internal/camera/device/avf`, `internal/camera/device/avcapture`, `internal/platform/uikit`, `internal/metal`, `internal/gamepad/gamecontroller`, `internal/video/videotoolbox`, `internal/video/audiotoolbox`, `internal/vk` (not with the build tag `telacpu`), `examples/texture`; a later version for Android and iOS, with `cmd/tela/purego.patch` |
| `github.com/godbus/dbus/v5` | v5.2.4 | BSD-2-Clause, Copyright (c) 2013 Georg Reinke, Google | Linux desktop services and accessibility |

## golang.org/x/text (dependency)

- **Source:** https://go.googlesource.com/text (v0.43.0)
- **License:** BSD-3-Clause, Copyright 2009 The Go Authors
- **Used in:** `i18n` (`language`), a module dependency, not vendored code (ARCHITECTURE §2). Its CLDR 32 tables give language tags and matching; plural rules, number formats and date patterns do not come from it (ADR-266, ADR-429; it keeps its date tables private). Also `internal/platform/x11/internal/xim/charsets.bin`, the decoding tables of `encoding/japanese`, `encoding/korean`, `encoding/simplifiedchinese` and `encoding/charmap` (themselves made from the WHATWG Encoding Standard's) for the COMPOUND_TEXT the X11 input methods send (ADR-231): `charsets_test.go` writes the file from those packages and checks it against them, and no app links them.

## goldmark (dependency)

- **Source:** https://github.com/yuin/goldmark (v1.8.7)
- **License:** MIT, Copyright (c) 2019 Yusuke Inuzuka
- **Used in:** `kit/markdown.go` (`kit.Markdown` parses CommonMark with the GFM extensions: tables, task lists, strikethrough, linkify, footnotes), a module dependency, not vendored code (ARCHITECTURE §2, ADR-298), except the parsers of the extensions, ported to `internal/gfm` (the package that has them brings a renderer of HTML to every program that links it, ADR-353), and those of links, emphasis and link definitions, ported there with the stacks and the limits of cmark so that a document costs in proportion to its length (`link.go`, `definition.go`). Its types stay out of Tela's API. The decoding of backslash escapes and entities of a text is goldmark's own HTML writer; the default look follows Tailwind CSS Typography's `prose` (MIT, Copyright (c) Tailwind Labs, Inc.), scaled to an app.

## jfreymuth/vorbis (ported code)

- **Source:** https://github.com/jfreymuth/vorbis (commit 8e67b20ce3e838bb7a92123fe7992a25b9fcdbfe)
- **License:** MIT, Copyright (c) 2016 Johann Freymuth
- **Used in:** `internal/audio/vorbis/`
- **Notes:** Ported: the decoding of the packets of Vorbis (bit reader, codebooks, floors of type 0 and 1, residues, coupling, window) and the inverse MDCT, which is after stb_vorbis by Sean Barrett (public domain). Each file keeps the copyright notice. Diverges: the headers are checked (codebooks of no entries or dimensions, overfull codes, indices of books, floors, residues, submaps, mappings and channels that do not exist, books without vectors where vectors are read, floors with two points in one place, block sizes) and their tables are limited, where upstream panicked or allocated gigabytes; codewords are assigned as libvorbis does, with a table of 9 bits; floors of type 0 are corrected (four mistakes, see `floor0.go`); a packet that ends early counts up to there; nothing is allocated per packet; the overlap is per channel and by the sizes of the blocks.

  ```
  MIT License

  Copyright (c) 2016 Johann Freymuth

  Permission is hereby granted, free of charge, to any person obtaining a copy
  of this software and associated documentation files (the "Software"), to deal
  in the Software without restriction, including without limitation the rights
  to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
  copies of the Software, and to permit persons to whom the Software is
  furnished to do so, subject to the following conditions:

  The above copyright notice and this permission notice shall be included in all
  copies or substantial portions of the Software.

  THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
  IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
  FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
  AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
  LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
  OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
  SOFTWARE.
  ```

## pion/opus (dependency)

- **Source:** https://github.com/pion/opus (v0.2.0)
- **License:** MIT, Copyright (c) 2026 The Pion community; parts are after libopus, BSD-2-Clause and BSD-3-Clause (Copyright Xiph.Org Foundation, Skype Limited, CSIRO, Jean-Marc Valin, Gregory Maxwell, Mark Borgerding)
- **Used in:** `internal/audio/opus/`
- **Notes:** A Go module dependency, not vendored, with no dependencies of its own in a build (its tests use testify). Decodes the packets of one or two channels; the container, the streams of more channels, the gain and the choice of what to conceal are Tela's.

## gen2brain/vpx (dependency)

- **Source:** https://github.com/gen2brain/vpx (v0.4.1), a port of libvpx and libwebp to Go
- **License:** BSD-3-Clause, Copyright (c) 2010 The WebM Project authors (libvpx) and Google Inc. (libwebp); with parts after webpkit (see its `COPYING.webpkit`)
- **Used in:** `video/vp8` and `video/vp9`
- **Notes:** A Go module dependency, not vendored, with no dependencies of its own. Its VP8 and VP9 decoders are the codecs of the video player (ADR-341); Tela uses only its `vp8` and `vp9` packages, not its `webp`. Hot loops are Go assembly for amd64, arm64 and riscv64 (Go's own toolchain, no cgo); `-tags noasm` gives pure Go. The WebM patent grant (its `PATENTS` file) applies to the codecs. The version is pinned and checked against the VP8 and VP9 test vectors of libvpx (`TestVectors`, read from the user cache, not vendored).

## gen2brain/gav1d (dependency)

- **Source:** https://github.com/gen2brain/gav1d (v0.4.1), a port of dav1d to Go
- **License:** BSD-2-Clause, Copyright (c) 2018-2025 VideoLAN and dav1d authors, and (c) 2016 Alliance for Open Media (libaom, which its encoder's transform follows)
- **Used in:** `video/av1`
- **Notes:** A Go module dependency, not vendored, with no dependencies of its own. Its AV1 decoder is the codec of the video player (ADR-341); Tela uses only its `av1` package, not its `avif`. Hot loops are Go assembly for amd64, arm64 and riscv64 (Go's own toolchain, no cgo); `-tags noasm` gives pure Go. The AV1 patent notice of its `PATENTS` file applies. The version is pinned and checked against the AV1 test vectors of libaom (`TestVectors`, read from the user cache, not vendored).

## libopus opus_compare (ported test code)

- **Source:** https://gitlab.xiph.org/xiph/opus (tag v1.6.1, `src/opus_compare.c`)
- **License:** BSD-2-Clause, Copyright (c) 2011-2012 Xiph.Org Foundation, Mozilla Corporation
- **Used in:** `internal/audio/opus/compare_test.go`
- **Notes:** The quality measure of the test vectors of RFC 8251, for 48 kHz, with a fast Fourier transform in place of the sums. Keeps the copyright notice. The vectors (https://www.ietf.org/proceedings/98/slides/materials-98-codec-opus-newvectors-00.tar.gz) are not vendored: `TestVectors` reads them from the user cache.

## modernc.org/sqlite (dependency of examples/notes)

- **Source:** https://gitlab.com/cznic/sqlite (v1.62.0), SQLite translated to Go; it pulls `modernc.org/libc`, `modernc.org/mathutil` and `modernc.org/memory` (BSD-3-Clause, Copyright (c) The Sqlite, Libc, Mathutil and Memory Authors), `github.com/google/uuid` (BSD-3-Clause, Google LLC), `github.com/remyoudompheng/bigfft` (BSD-3-Clause, The Go Authors), `github.com/mattn/go-isatty` and `github.com/dustin/go-humanize` and `github.com/ncruces/go-strftime` (MIT)
- **License:** BSD-3-Clause, Copyright (c) 2017 The Sqlite Authors; the SQLite code it translates is in the public domain
- **Used in:** `examples/notes` only (the separate module `github.com/kuronosu/tela/examples/notes`, ADR-298): its library is a SQLite database (`store.go`, `docs/wiki/SQLite.md`). A module dependency, not vendored code; the core module does not depend on it.

## Floating UI (ported code; test oracle)

- **Source:** https://github.com/floating-ui/floating-ui (`@floating-ui/core` 1.7.5 and `@floating-ui/utils` 0.2.11)
- **License:** MIT, Copyright (c) 2021-present Floating UI contributors
- **Used in:** `aria/floating_position.go` (`computePosition`, `computeCoordsFromPlacement`, `detectOverflow` and the placement helpers of `@floating-ui/utils`), `aria/floating_middleware.go` (`offset`, `flip`, `shift` with `limitShift`, `size`, `arrow`, `hide`, `autoPlacement`); test data in `aria/testdata/floatingui/`
- **Notes:** Ported function by function from the published `@floating-ui/core` sources, keeping their names and structure. It diverges where Tela's engine does the work: it is synchronous and works on the rectangles of a frame (`core.FloatInput`) instead of a platform object, always with the fixed strategy and float32 window coordinates; `detectOverflow` takes the clipping rectangle of the floating element and of the reference from the engine; the `size` middleware does not measure the element again (it records the limits that its `apply` function asks for, and the engine lays out again and calls the position function again, ADR-099); the `arrow` middleware uses the floating element's border box for its client size; the `inline` middleware, `boundary`, `rootBoundary`, `elementContext` options, per-side padding and derivable options are not ported. `aria/testdata/floatingui/gen.mjs` runs the real `@floating-ui/core` over seeded random rectangles, placements and middleware stacks and writes `cases.json`, which `aria/floating_oracle_test.go` compares with the port; the package is not vendored (`npm install` in that directory fetches it).

  ```text
  MIT License

  Copyright (c) 2021-present Floating UI contributors

  Permission is hereby granted, free of charge, to any person obtaining a copy
  of this software and associated documentation files (the "Software"), to deal
  in the Software without restriction, including without limitation the rights
  to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
  copies of the Software, and to permit persons to whom the Software is
  furnished to do so, subject to the following conditions:

  The above copyright notice and this permission notice shall be included in all
  copies or substantial portions of the Software.

  THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
  IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
  FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
  AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
  LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
  OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
  SOFTWARE.
  ```

## React Aria (ported behavior)

- **Source:** https://github.com/adobe/react-spectrum (`@react-aria/interactions`: `usePress`, `useHover`; `@react-aria/focus`: `useFocusRing`, `FocusScope`, `useFocusManager`; `@react-aria/button`: `useButton`, `useToggleButton`; `@react-aria/checkbox`, `@react-aria/switch`, `@react-aria/toggle` and `@react-stately/toggle`: `useCheckbox`, `useSwitch`, `useToggle`, `useToggleState`; `@react-aria/overlays`: `useOverlay`, `useModalOverlay`, `usePopover`, `useOverlayTrigger`, `ariaHideOutside`; `@react-aria/dialog`: `useDialog`; `@react-aria/menu`: `useMenuTrigger`; `@react-aria/tooltip`: `useTooltipTrigger`, `useTooltip`; `@react-stately/overlays`, `@react-stately/menu` and `@react-stately/tooltip`: `useOverlayTriggerState`, `useMenuTriggerState`, `useTooltipTriggerState`; `@react-aria/selection`: `useSelectableCollection`, `useSelectableList`, `useSelectableItem`, `useTypeSelect`, `ListKeyboardDelegate`; `@react-stately/selection` and `@react-stately/list`: `SelectionManager`, `Selection`, `useListState`; `@react-aria/listbox`: `useListBox`, `useOption`, `useListBoxSection`; `@react-aria/menu`: `useMenu`, `useMenuItem`, `useMenuSection`, `useSubmenuTrigger`, `useSafelyMouseToSubmenu`; `@react-stately/menu`: `useSubmenuTriggerState`; `@react-stately/tree`: `useTreeState`; `@react-aria/tabs` and `@react-stately/tabs`: `useTabList`, `useTab`, `useTabPanel`, `useTabListState`; `@react-aria/select` and `@react-stately/select`: `useSelect`, `useSelectState`; `@react-aria/combobox` and `@react-stately/combobox`: `useComboBox`, `useComboBoxState`; `@react-aria/i18n`: `useFilter`; `@react-aria/calendar` and `@react-stately/calendar`: `useCalendar`, `useRangeCalendar`, `useCalendarGrid`, `useCalendarCell`, `useCalendarState`, `useRangeCalendarState`; `@react-aria/radio` and `@react-stately/radio`: `useRadioGroup`, `useRadio`, `useRadioGroupState`; `@react-aria/button`, `@react-aria/toolbar` and `@react-stately/toggle`: `useToggleButtonGroup`, `useToggleButtonGroupItem`, `useToolbar`, `useToggleGroupState`; `@react-aria/slider` and `@react-stately/slider`: `useSlider`, `useSliderThumb`, `useSliderState`; `@react-aria/progress` and `@react-aria/meter`: `useProgressBar`, `useMeter`; `@react-aria/color` and `@react-stately/color`: `useColorArea`, `useColorSlider`, `useColorField`, `useColorFieldState`, `useColorPickerState`; `@react-aria/numberfield`, `@react-stately/numberfield` and `@internationalized/number`: `useNumberField`, `useNumberFieldState`, `NumberParser`; `@react-aria/spinbutton`: `useSpinButton`)
- **License:** Apache-2.0, Copyright 2020 Adobe. Licensed under the Apache License, Version 2.0 (http://www.apache.org/licenses/LICENSE-2.0)
- **Used in:** `aria/press.go`, `aria/hover.go`, `aria/focus.go`, `aria/focusscope.go`, `aria/button.go`, `aria/checkbox.go`, `aria/overlay.go`, `aria/dialog.go`, `aria/popover.go`, `aria/menutrigger.go`, `aria/tooltip.go`, `aria/collection.go`, `aria/selection.go`, `aria/listbox.go`, `aria/menu.go`, `aria/submenu.go`, `aria/menubar.go`, `aria/contextmenu.go`, `aria/tabs.go`, `aria/color.go`, `aria/colorstate.go`, `aria/colorarea.go`, `aria/colorslider.go`, `aria/colorfield.go`, `aria/calendar.go`, `aria/radio.go`, `aria/select.go`, `aria/combobox.go`, `aria/togglegroup.go`, `aria/rover.go`, `aria/slider.go`, `aria/progress.go`, `aria/filter.go`, `aria/typeahead.go`, `kit/number.go`, `kit/numberinput.go` (each file names the hooks it follows in its header)
- **Notes:** The rules and the event sequences are ported, not the source: React Aria works on DOM events and Tela's handlers receive its own (pointer events with the engine's capture and `Bounds` instead of document listeners and `getBoundingClientRect`; key and click events; `ElementRef` instead of refs to DOM nodes). It diverges where the owner or the engine decided: options structs and `Props` (merged with `core.MergeProps`) instead of prop getters; the state of toggles and overlays is integrated, controlled when its pointer (`Selected`, `Open`) is non-nil (no react-stately layer); Enter presses on the key down and Space on the key up, where React Aria completes both on the key up; a virtual press is a click with no preceding pointer release; link handling, text-selection control or `useFocusVisible` global listeners; the focus manager takes `FocusOptions` and has no `accept` filter; no indeterminate state; overlays are one hook for modal and non-modal (no underlay props; the engine's overlay stack and `inert` do `ariaHideOutside`), the tooltip is Escape-only on the overlay stack and has no separate `useTooltip`, and presses outside a popover's trigger are told apart by the trigger's bounds. The collections (list box, menu, tabs) keep one `collState` per hook call and one `ElementRef` per key instead of a collection object and a hook per item: selection is the immutable `aria.Selection`, with React Aria's "all"; the item press is a pointer down that records the pointer type plus a click (selection on release, as React Aria's `onPress`), and Enter and Space are handled by the collection's key handler on the focused key; typeahead is case-insensitive prefix matching without a collator, its timer on the frame clock; page keys count items by the stride of those that are rendered; menus have no `closeOnSelect` per item or press-drag-release selection (`allowsDifferentPressOrigin`); a submenu's state lives in its parent menu's `collState` (one open per level) and its pointer grace ignores the parent's item hovers instead of setting `pointer-events: none`, hovering the item it crossed when the grace ends (`aria/submenu.go`). The select and the combobox compose the menu trigger, the popover and the collection engine; the select has no hidden native select and chooses an item on the click (no `shouldSelectOnPressUp`); the combobox's filters fold case and diacritics (NFD without combining marks, with `golang.org/x/text/unicode/norm`) instead of using a collator, its effect is the `sync` method run after every build, and its popover is not dismissed by a press outside (the blur commits). The radio group and the toggle group (`aria/rover.go`) keep one `rover` per hook call and one `ElementRef` per key, check or toggle on the click (no hidden input, no form value), and move the focus with the group's own arrow handler; the slider has no hidden range input, keeps its state in the hook and repaints through a Value while dragging (`aria/slider.go`), with react-stately's `snapValueToStep` and `roundToStepPrecision`, neighbor limits and closest-thumb rule ported; progress and meter percentages go from 0 to 100; the menu bar (`aria/menubar.go`) and the context menu trigger (`aria/contextmenu.go`) compose the menu trigger rules with the WAI-ARIA Authoring Practices menubar pattern and the behavior of Radix UI's Menubar and ContextMenu (MIT, no code copied), one press handler and one `presser` per trigger key. The color hooks (`aria/color*.go`) keep one `ColorState` (an `HSB` that keeps the hue and, for black, the saturation) shared by the area, the sliders and the field; the area has one `slider` thumb with a value text for both channels, where React Aria has two hidden range inputs, and the color slider is built on `UseSlider`; the hex field commits on blur and Enter and cancels characters that cannot be part of a code before they are typed. The number field (`kit/numberinput.go`) reads the symbols of a language from numbers that `i18n` writes, as `NumberParser` does with `Intl.NumberFormat`, computes with exact fractions (`math/big`) and changes the value while typing, where React Aria commits on blur. The tests are written for Tela, not taken from React Aria's suite.

## Lucide (icons, redistributed as data)

- **Source:** https://lucide.dev (`lucide-static` 1.61.0 from npm, https://github.com/lucide-icons/lucide; tarball integrity `sha512-yLAiQB3MWUJEstsEDAwenSA3m7vr1tdLvgnC16Q/XMxRRma0DWwMs8M2bWlvgShrIs1m2mWMJ+0AiahqQO4GrA==`)
- **License:** ISC, Copyright (c) 2026 Lucide Icons and Contributors; the icons Lucide derived from Feather (listed in the license file) are MIT, Copyright (c) 2013-present Cole Bemis
- **Used in:** the drawings unaltered in every place, each folder with Lucide's `LICENSE` (which has the Feather notice) and an `icons_gen.go` made by `tela icons gen`:
  - `icons/lucide/` (the separate module `github.com/kuronosu/tela/icons/lucide`): all the icons, as Go string data in `icons_gen.go`.
  - Subsets, because the root module cannot import `icons/lucide`: `examples/{canvas,chat,dashboard,kit,login,notes,player,whiteboard}/icons/`, `examples/settings/lucide/` (also for the code blocks of `docs/llms.txt`), the templates of `tela new` made from them (`cmd/tela/templates/{dashboard,notes}/icons/` and `cmd/tela/templates/settings/lucide/`) and `looks/gallery/icons/` (in the separate module `github.com/kuronosu/tela/looks`).
  - Single icons as Go literals: `looks/aqua/icon.go` (chevrons-up-down), `cmd/tela/internal/devtools/icons.go` (nine icons; the record and stop marks beside them are drawn there) and `kit` (see the notes).
- **Notes:** The SVG files are minified by `tela icons gen` (comments, class attributes and white space removed; the minified document is checked to draw the same display lists as the original) and wrapped in one `tela.Icon` variable each; the drawings are not altered. The license text is copied into the header of `icons_gen.go`. The root module (`github.com/kuronosu/tela`) contains none of it, except the icons kit draws by default, copied unaltered (every icon slot of the kit can be replaced; the kit cannot import `icons/lucide`): check and circle in `kit/choice.go` (checkbox, radio group), x in `kit/dialog.go` (the close button of `kit.Dialog`), chevron-right in `kit/menu.go` (a submenu's trigger), arrow-up-down, arrow-up and arrow-down in `kit/table.go` (the sort arrows of `kit.Table`, ADR-139), and play, pause, rotate-ccw, volume-2, volume-1, volume-x, maximize, minimize and triangle-alert in `kit/video.go` (the controls of `kit.Video`); and, as test fixtures, six icons (mail, chevron-right, arrow-right, circle-alert, check, x) in `kit/icons_test.go`, three (bold, italic, underline) in `kit/icons_toggle_test.go` and the table's arrows in `kit/table_test.go`.

## shadcn/ui (class strings and markup; test oracle)

- **Source:** https://github.com/shadcn-ui/ui, `apps/v4/registry/new-york-v4/ui/*.tsx` and the theming CSS of `apps/v4`, at commit `617134d5810bba521803b3ed787190bacbb80b35` (branch main, 2026-10-24). Every component of `kit` follows this one commit (`kit.ShadcnCommit`)
- **License:** MIT, Copyright (c) 2023 shadcn
- **Used in:** `kit/` (the class strings of the recipes in `button.go`, `badge.go`, `card.go`, `avatar.go`, `label.go`, `input.go`, `fileinput.go`, `textarea.go`, `separator.go`, `skeleton.go`, `field.go`, `fieldset.go`, `checkbox.go`, `switch.go`, `radiogroup.go`, `toggle.go`, `togglegroup.go`, `slider.go`, `progress.go`, `dialog.go`, `alertdialog.go`, `popover.go`, `tooltip.go`, `menu.go` (the items and panel of `dropdownmenu.go`, `menubar.go` and `contextmenu.go`), `table.go` and the theme tokens in `kit.go`; each of these files carries the notice in its header), and the tests' copies of shadcn's own strings and markup in `kit/*_test.go`, `kit/harness_test.go` (the theme CSS) and `kit/testdata/chromium/`
- **Notes:** The class strings are ported, translated for what Tela does not have (`data-[state=...]:` to `checked:` or `aria-*:`, `[&_svg]:` to classes on the icon slots, `has-[>svg]:` to a Go condition, `border` to `border border-border`; `kit/doc.go` and ADR-130 list every deviation). The recipes are data in Go, not shadcn's cva code; the components are written for Tela's hooks. The pages in `kit/testdata/chromium/` are shadcn's markup rendered by headless Chromium with Tailwind CSS 4.3.3 (MIT), as the oracle of the conformance tests.

  ```
  MIT License

  Copyright (c) 2023 shadcn

  Permission is hereby granted, free of charge, to any person obtaining a copy
  of this software and associated documentation files (the "Software"), to deal
  in the Software without restriction, including without limitation the rights
  to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
  copies of the Software, and to permit persons to whom the Software is
  furnished to do so, subject to the following conditions:

  The above copyright notice and this permission notice shall be included in all
  copies or substantial portions of the Software.

  THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
  IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
  FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
  AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
  LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
  OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
  SOFTWARE.
  ```

## Sonner (default styles; test oracle for the toast stack)

- **Source:** https://github.com/emilkowalski/sonner (sonner 2.0.7, the version shadcn/ui's `sonner.tsx` at the pinned commit depends on, `^2.0.0`)
- **License:** MIT, Copyright (c) 2023 Emil Kowalski
- **Used in:** `kit/toast.go` (the sizes, gaps, stacking rule, timings and the dark-theme colors of `kit.Toaster`'s recipe are sonner's default stylesheet's, ported as classes), and `kit/testdata/sonner/` (`styles.css`, sonner's stylesheet unchanged, and the DOM it renders in a React page, captured with `capture.jsx`, as the Chromium conformance page of `kit/toast_test.go`)
- **Notes:** The stack's behavior (the newest toast in front, the others `translateY(gap * n) scale(1 - 0.05 n)` behind it, fanned out by their measured heights while the pointer is over them, timers paused meanwhile) follows sonner's `Toaster`; the code is written for Tela. Swipe to dismiss, promise toasts and rich colors are not ported.

  ```
  MIT License

  Copyright (c) 2023 Emil Kowalski

  Permission is hereby granted, free of charge, to any person obtaining a copy
  of this software and associated documentation files (the "Software"), to deal
  in the Software without restriction, including without limitation the rights
  to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
  copies of the Software, and to permit persons to whom the Software is
  furnished to do so, subject to the following conditions:

  The above copyright notice and this permission notice shall be included in all
  copies or substantial portions of the Software.

  THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
  IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
  FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
  AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
  LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
  OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
  SOFTWARE.
  ```

## shadcn/ui Select, Tabs and Sonner wrapper; Lucide icons in `kit`

- **Source:** shadcn/ui `select.tsx`, `tabs.tsx` and `sonner.tsx` at the commit of the shadcn/ui section above; Lucide (`lucide-static` 1.61.0, see the Lucide section)
- **License:** MIT (shadcn/ui); ISC (Lucide), Copyright (c) 2026 Lucide Icons and Contributors
- **Used in:** `kit/select.go`, `kit/tabs.go`, `kit/toast.go` (the class strings of the recipes) and their tests
- **Notes:** `kit/select.go` draws chevron-down and check, `kit/numberinput.go` chevron-up, plus and minus (not replaceable), and `kit/toast.go` circle-check, info, triangle-alert, octagon-x, loader-circle and x, as unexported `tela.Icon` literals copied unaltered from the files `icons/lucide` holds (ADR-129, K7); each of the others is replaceable by a field of the component. The ISC notice is in `icons/lucide/LICENSE`.

## shadcn/ui Calendar and date picker; react-day-picker (test oracle); Lucide icons in `kit`

- **Source:** shadcn/ui `calendar.tsx` and the date picker examples (`date-picker-demo.tsx`) at the commit of the shadcn/ui section above; react-day-picker 9.14.0 (https://github.com/gpbl/react-day-picker), whose markup `calendar.tsx` renders; Lucide (`lucide-static` 1.61.0, see the Lucide section)
- **License:** MIT (shadcn/ui); MIT, Copyright (c) 2014-2025 Giampaolo Bellavite and contributors (react-day-picker); ISC (Lucide), Copyright (c) 2026 Lucide Icons and Contributors
- **Used in:** `kit/calendar.go` and `kit/datepicker.go` (the class strings of the recipes, ported from `calendar.tsx`'s `classNames` and the date picker demo), their tests, and `kit/testdata/daypicker/` (`capture.jsx`, the React page that renders shadcn's unmodified Calendar with react-day-picker to static markup, `build.sh` and its two shims, and the markup it produced, one file per scenario, as the Chromium conformance pages of `kit/calendar_test.go`)
- **Notes:** react-day-picker's code is not included or ported: only the markup it renders is test data (MIT; its license text is the one in the package). `kit/calendar.go` draws chevron-left, chevron-right and calendar as unexported `tela.Icon` literals copied unaltered from the files `icons/lucide` holds, each replaceable by a field of the component (ADR-129, K7). The ISC notice is in `icons/lucide/LICENSE`. The calendar's behavior is package `aria`'s (React Aria, see its section).

  ```
  The MIT License (MIT)

  Copyright (c) 2014-2025 Giampaolo Bellavite <io@gpbl.dev> and contributors

  Permission is hereby granted, free of charge, to any person obtaining a copy
  of this software and associated documentation files (the "Software"), to deal
  in the Software without restriction, including without limitation the rights
  to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
  copies of the Software, and to permit persons to whom the Software is
  furnished to do so, subject to the following conditions:

  The above copyright notice and this permission notice shall be included in all
  copies or substantial portions of the Software.

  THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
  IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
  FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
  AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
  LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
  OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
  SOFTWARE.
  ```

## Vulkan headers (declarations)

- **Source:** https://github.com/KhronosGroup/Vulkan-Headers (`include/vulkan/vulkan_core.h`, header version 1.4.363 as packaged by the distribution)
- **License:** Apache-2.0 OR MIT, Copyright 2015-2026 The Khronos Group Inc.
- **Used in:** `internal/vk/` (`structs.go`, `enums.go`, `handles.go`, the command names of `funcs.go`; `layout_table_test.go` and `internal/layoutgen/c/layout.c`, which are generated)
- **Notes:** The hand-written Vulkan bindings of the GPU backend (ADR-281). The structs, constants and command names of the subset Tela uses are transcribed from the header: same members in the same order, same values, the names in Go's form. The header itself is not vendored and no generator of bindings is used; `internal/vk/internal/layoutgen` reads an installed copy to write the C program and the table that check every struct layout and constant value against it. `structs.go` and `enums.go` carry the notice. The comments are Tela's own.

## minimp3 (ported code)

- **Source:** https://github.com/lieff/minimp3 (commit 71eb11b5cd7c22f33204188610ace5fdcb92e6c3, `minimp3.h` and `minimp3_ex.h`)
- **License:** CC0-1.0 (public domain dedication)
- **Used in:** `internal/audio/mp3/` (`header.go`, `layer12.go`, `layer3.go`, `frame.go`, `tables.go`, `sync.go`, `info.go`)
- **Notes:** The MP3 decoder of `audio` (ADR-338): the scalar code of `minimp3.h` with its float output (headers, Layers I, II and III, the synthesis filter bank, the tables), which gives the same samples bit by bit on amd64, and from `minimp3_ex.h` the Xing and LAME tag. Each file keeps the notice. Diverges from minimp3: the Huffman decoder reads 64 bits at a time; free format goes up to 640 kbit/s at 32 kHz; the bands of mixed blocks at 8 kHz add up; a damaged frame, or one without its bit reservoir, is silence instead of nothing; the filter bank keeps both channels of a mono stream for a stereo frame that follows; the sync accepts fewer headers at the start and while playing, and asks more of those after garbage. The reading of the source, the index, the seeking and the trimming of several files in a row (`stream.go`, `mp3.go`) are Tela's. Its test vectors are not included.

  ```
  https://github.com/lieff/minimp3
  To the extent possible under law, the author(s) have dedicated all copyright and related and neighboring rights to this software to the public domain worldwide.
  This software is distributed without any warranty.
  See <http://creativecommons.org/publicdomain/zero/1.0/>.
  ```

## SDL (gamepad reports, ported code)

- **Source:** https://github.com/libsdl-org/SDL (branch `release-3.4.x`, commit faeec83325cffec2b3e0fbe819d7fd5238352f2b; `src/joystick/hidapi/SDL_hidapi_ps4.c`, `SDL_hidapi_ps5.c`, `SDL_hidapi_switch.c`; and, as a reference, `src/hidapi/windows/hid.c`)
- **License:** zlib, Copyright (C) 1997-2026 Sam Lantinga
- **Used in:** `internal/gamepad/hid/` (`sony.go`, `nintendo.go`)
- **Notes:** The reports of the DualShock 4, the DualSense and the Switch Pro Controller, the commands that ready the last one, its calibration and the steps of its rumble (ADR-427). Both files keep the notice. Diverges from SDL: no lights, sensors, touchpads, Joy-Cons nor other makes; a stick goes by its calibration as it is, without extents that grow; a Switch Pro always sends its full report. The driver (`hid.go`) and the calls to Windows (`system_windows.go`) are Tela's.

## PipeWire (ported code)

- **Source:** https://gitlab.freedesktop.org/pipewire/pipewire (tag 1.6.2: `spa/include/spa/pod`, `spa/include/spa/param`, `src/modules/module-protocol-native`, `src/modules/module-client-node/remote-node.c`, `src/pipewire/stream.c`, `src/pipewire/private.h`)
- **License:** MIT, Copyright © 2018 Wim Taymans
- **Used in:** `internal/camera/device/pipewire/` (`pod.go`, `conn.go`, `registry.go`, `format.go`, `memory.go`, `stream.go`)
- **Notes:** The client for the cameras of Linux (ADR-428): the message header and the opcodes, the encoding of SPA POD, the numbers of types, parameters and formats, the layout of a node's activation and of its buffers, and the steps by which a node of a client takes its turns, written again in Go for what a camera needs. The bytes of the PODs in `pod_test.go` were written by a C program with the installed headers. PipeWire itself is not linked, loaded or included.

  ```
  Copyright © 2018 Wim Taymans

  Permission is hereby granted, free of charge, to any person obtaining a
  copy of this software and associated documentation files (the "Software"),
  to deal in the Software without restriction, including without limitation
  the rights to use, copy, modify, merge, publish, distribute, sublicense,
  and/or sell copies of the Software, and to permit persons to whom the
  Software is furnished to do so, subject to the following conditions:

  The above copyright notice and this permission notice (including the next
  paragraph) shall be included in all copies or substantial portions of the
  Software.

  THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
  IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
  FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT.  IN NO EVENT SHALL
  THE AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
  LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING
  FROM, OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER
  DEALINGS IN THE SOFTWARE.
  ```

## Apple's public certificates (data)

- **Source:** https://www.apple.com/certificateauthority/ (`AppleWWDRCAG3.cer` and `AppleIncRootCertificate.cer`)
- **License:** public certificates that Apple Inc. gives for use with its certification authority, under https://www.apple.com/certificateauthority/
- **Used in:** `cmd/tela/internal/ipa/certs/` (unchanged)
- **Notes:** The chain that goes in the signature of an iPhone app (ADR-452): the Worldwide Developer Relations intermediate G3 (SHA-256 `dcf21878c77f4198e4b4614f03d696d89c66c66008d4244e1b99161aac91601f`, to 2030-02-20), which issues the certificates of iOS development and distribution, and the Apple Root CA that signed it (SHA-256 `b0b1730ecbc7ff4505142c49f1295e6eda6bcaed7e2c68c5be91b5a11001f024`, to 2035-02-09).
