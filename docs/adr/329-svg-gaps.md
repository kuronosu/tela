# ADR-329: SVG gaps of the resvg suite

- **Date:** 2026-12-14
- **Status:** Accepted. Amends ADR-095.

## Decision

`internal/svg` closes the gaps the resvg cases showed (1698 → 1780 of 1850): `transform-origin`, `transform` in CSS and on the root, attribute selectors, combinators, `:first-child` and specificity, entities with markup, `mask-type`/`mask-mode`, a mask's own mask, `color-interpolation: linearRGB`, `pathLength` dashes, `mix-blend-mode` and `isolation` (a document with a blend mode draws as an isolated layer), curves along a line stroked as lines (ported from tiny-skia, as Skia strokes them), and cycles through `use` cut in the use's copy.

Where resvg and Chromium differ, Tela follows Chromium (ADR-095): images and pattern tiles keep bilinear sampling (closer to Chromium than resvg's bicubic in all 22 image and pattern cases: the mean absolute error of Tela's render against Chromium's is 0.04–0.68 of that of resvg's reference), so `gfx` gains no cubic sampling and `Img` is unchanged; `pathLength="0"` drops dashes; `rem` lengths, `rgba()` with a percent alpha, gradients without stops behind a FuncIRI fallback, `miter-clip`, negative `stroke-width`, `systemLanguage` on the root, non-SVG `switch` children, invalid gradient transforms and coordinates, and the non-separable blend modes follow Chromium. A mask on its own mask element applies (SVG, resvg; Chromium ignores it).

`shape-rendering` stays anti-aliased: every case passes, and aliased fills would need a flag in every backend.

## Why

The resvg suite is the conformance target; Chromium is the oracle where the two disagree.
