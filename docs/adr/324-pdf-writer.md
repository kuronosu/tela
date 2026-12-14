# ADR-324: PDF writer

- **Date:** 2026-12-13
- **Status:** Accepted

## Decision

`internal/gfx/pdf` writes display lists as vector PDF 1.7: `pdf.New(w, Options)`, `AddPage(Page{Size, Transform, List})`, `Close()`. Options carry the document's metadata and `RasterDPI` (192 by default). Output is deterministic: no dates or IDs, fusion-safe float code (ADR-041).

- **Vector:** shapes, clips, transforms, solid paints, native strokes (Tela's outline when dashed); gradients as shadings whose sampled functions hold the rasterizer's own ramps (Oklab, extended sRGB, spreads), conic ones as meshes; tiled images as tiling patterns; layers as isolated groups with opacity, PDF's blend modes and alpha or luminosity soft masks; images with an alpha soft mask; sharp shadows.
- **Rasterized** with `gfx/raster`, over the smallest region and under the current clip: filters, backdrop filters, blurred shadows, plus-lighter and the Porter-Duff operators, gradients that would repeat too often.
- **Text:** glyph runs are text. Every outline font becomes a CIDFontType2 subset whose TrueType program is built from `GlyphOutline` (cubics split into quadratics within 1/16 unit of a 1000-unit em), never Type 3; color glyphs are forms under invisible text; fonts that forbid embedding are paths under invisible text. `DrawGlyphRun.Text` and `Glyph.Cluster` give the ToUnicode map, `gfx.FontSource` the widths and metrics.

## Why

Printing and exporting a UI needs selectable text and sharp vectors, not a bitmap. Fonts built from outlines treat every font kind alike (variable instances, synthetic faces, CFF) and need no font parser in `gfx`.

## Changes

`internal/gfx/pdf` (imports `gfx`, `gfx/raster`, `fmath`). `gfx`: `DrawGlyphRun.Text`, `Glyph.Cluster`, `FontSource`, filled by `internal/text`; rasterizers ignore them. CI installs poppler and Ghostscript for the viewer test. ARCHITECTURE §5 (repository layout; the package is part of the `gfx` layer, under `text`).
