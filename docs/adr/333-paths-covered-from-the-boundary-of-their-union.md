# ADR-333: Paths that are not monotone are covered from the boundary of their union

- **Date:** 2026-12-14
- **Status:** Accepted. Amends ADR-326 and ARCHITECTURE §13 (GPU backend).

## Decision

A path whose flattened polygon is not one monotone polygon (stars, rings, stroked polylines and dashes, glyph outlines) is covered by the quad shader from the boundary of its union: an exact integer sweep on the rasterizer's grid cuts the edges where they meet, a ray from each chain gives the winding beside it, and the chains with the rule's inside on one side only are kept, turned one way; seams (opposite edges along one line) are dropped. Its winding is 0 or 1, so the shader's sum is the union coverage of ADR-325. The boundary, cut into pieces of at most 64 px along the edges, is kept with the shape's atlas entry for the frames after. The atlas still takes edges along one line the same way, more than 16 crossings per edge or 4096 edges in the boundary, an analysis costlier than rasterizing the picture, more than 128 contours (a long dashed line, which would sum many edges at every pixel), and paths under a color matrix that colors transparent pixels.

Amended the same day: a piece reads the winding of its left side (the edges left of it summed) and is drawn only in the rows and columns its edges reach, and the pieces of a row that read nothing else, the same, are one; a panel's border, 1 px thick, is drawn in its rows, not in 16 px cells, its long sides by one instance each. And the crossings per edge go from 4 to 16: wide strokes on tight curves and square-capped dashes overlapping along a curve, 5 to 10 per edge, cost a third of their first picture in the atlas (TestEdgeCoverage's dashes 87 -> 91 of 100).

## Why

examples/canvas at 2400x1900 rasterized and uploaded 9.5 pictures a frame: p95 18.1 → 5.3 ms (RTX 3060 Ti) and 22.6 → 11.8 ms (UHD 630), frames over 16.7 ms 52 → 0 and 85 → 2, within two levels of the rasterizer. The dashboard's atlas peak goes from 20 to 4 MiB. The amendment: the dashboard's settle frames on the UHD 630 draw in 1.30 ms (1.47 before it, 1.27 from the atlas).

## Changes

`internal/gfx/gpu`: `overlap.go`, `edges.go`, `cover.go`; the shader set is unchanged.
