# ADR-323: SVG images, patterns and markers

- **Date:** 2026-12-14
- **Status:** Accepted (the owner's scope: what resvg does). Amends ADR-095, §13.

## Decision

`internal/svg` draws `image` (PNG, JPEG, GIF, WebP and nested SVG, from `data:` URLs or files), `pattern`, markers, `paint-order` and `context-fill`/`context-stroke`, as usvg does. `ParseWith(data, ParseOptions{Resolve})` reads files through a resolver; `FSResolver(fsys, name)` resolves paths relative to the document inside one `fs.FS` and never leaves it. `Parse` resolves none. `core` passes the file system an SVG asset comes from, so an SVG from `tela.Assets` or `SrcFS` shows its images; bytes show none. Decoded pixels are capped at 64 Mi per document, and SVG images nest 4 deep.

`gfx.ListPattern{Tile, Transform}` is a paint: a display list repeated over a tile. The rasterizer and the GPU render the tile once per device scale at device resolution (resvg's `render_pattern_pixmap`; at most 8 Mi pixels; the last two sizes are cached in the `Tile`, 128 MiB over all tiles; shapes filled with one pattern share its tile) and sample it as an image pattern. The PDF writer emits a vector tiling pattern.

## Why

Repeating the list per tile would cost a draw per repetition, and rasterizing during `Draw` would fix the resolution before the scale is known. A device-resolution tile is what resvg does, so results match it, and is cheap per frame. Reading files only through an `fs.FS` keeps a document from reaching outside its asset folder.

## Changes

`gfx` (tile.go), `raster`/`gpu`/`pdf` (the paint), `svg` (image.go, pattern.go, marker.go, context.go, refs.go), `core` (media.go).
