# ADR-321: SVG text

- **Date:** 2026-12-13
- **Status:** Accepted. Amends ADR-095 and §5 (layer order).

## Decision

`internal/svg` draws `text`, `tspan`, `tref` and `textPath` with the text properties resvg supports, laid out as usvg 0.51 does (ported, THIRD_PARTY.md) and shaped by `internal/text`. `svg` moves above `text`: `gfx → text → svg → canvas`.

`Parse` stays font independent: it checks the limits (2^20 characters; per draw 2^20 glyphs; 2^16 measured segments per path) and records the root dependencies of the text's paints. A document with text keeps its source tree; `Draw` and `Record` with `Options.Fonts` and `Options.FontsGen` convert it again, once per collection and generation (the last four cached). Without fonts, text is not drawn. Core passes the app's fonts to `Img`, `Icon`, `bg-[url()]` and canvas icons. Solid fills are glyph runs; strokes, gradients and clip paths use outlines.

`text` draws OpenType SVG glyphs through `text.RegisterSVGGlyphRenderer`, which `svg` calls from its `init`.

Where resvg and Chromium differ, Tela follows Chromium: default font size 16, `direction: rtl`, font runs shaped separately, negative `font-size` ignored.

## Why

Layout needs `text`'s shaping, fallback and metrics; `text` needs `svg` only for SVG glyphs, hence a registered function. Converting per collection keeps the boxes of gradients, clip paths and masks of text exact without fonts in `Parse`.
